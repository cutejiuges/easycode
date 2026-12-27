package tui

import (
	"strings"
	"unicode"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

type completionSuppression uint8

const (
	completionNotSuppressed completionSuppression = iota
	completionDismissed
	completionPasted
	completionModal
	completionAccepted
	completionCancelled
)

type completionState struct {
	catalog         *completionCatalog
	target          completionTarget
	valid, parsed   bool
	revision        uint64
	cursor          int
	suppression     completionSuppression
	suppressedToken string
	suppressedStart int
	matches         []completionMatch
	selected, top   int
	view            string
	rows            int
	layoutKey       completionLayoutKey
	layoutReady     bool
	generation      uint64
}

func (m Model) completionBlocked() bool {
	return !m.chatComposerEditable() || m.queue.pendingContext != ""
}

func (s *completionState) current(c composer) bool {
	return s.parsed && s.revision == c.revision && s.cursor == c.cursor
}

func (s *completionState) refreshTarget(c composer) {
	if s.current(c) {
		return
	}
	previous, previousValid := s.target, s.valid
	var selected completionIdentity
	if s.catalog != nil && len(s.matches) > 0 {
		selected = s.selectedCandidate().id
	}
	s.target, s.valid = findCompletionTarget(c.text, c.cursor)
	s.parsed, s.revision, s.cursor = true, c.revision, c.cursor
	if !s.valid {
		if c.text == "" {
			s.suppressedToken = ""
		}
		s.matches = nil
		s.selected, s.top = 0, 0
		s.layoutReady = false
		return
	}
	if s.target.token != s.suppressedToken || s.target.start != s.suppressedStart {
		s.suppression = completionNotSuppressed
	}
	// 刚输完精确命令时让高亮和提交意图一致，之后的显式改选仍然有效。
	exactBuiltin := c.cursor == s.target.end && previous.token != s.target.token &&
		(isStatusSlash(s.target.token) || s.target.token == "/"+contextCommandName || s.target.token == "/"+modelCommandName ||
			s.target.token == "/"+changesCommandName || s.target.token == "/"+diffCommandName || isCommandsSlash(s.target.token) ||
			s.catalog != nil && s.catalog.handoffEnabled && isFreshSlash(s.target.token))
	sameTarget := previousValid && previous.start == s.target.start && previous.sigil == s.target.sigil
	if sameTarget && !exactBuiltin && previous.query == s.target.query {
		return
	}
	s.matches = s.catalog.match(s.target)
	s.selected, s.top = 0, 0
	if sameTarget && !exactBuiltin {
		for i, match := range s.matches {
			if s.catalog.entries[match.index].id == selected {
				s.selected = i
				break
			}
		}
	}
	s.generation++
	s.layoutReady = false
}

func (s *completionState) selectedCandidate() completionCandidate {
	return s.catalog.entries[s.matches[s.selected].index]
}

// submissionHead 只认当前屏幕上的高亮。没有可见选择时才沿用手输首词，技能只回填。
func (s *completionState) submissionHead(typed string) string {
	if s.rows == 0 {
		return typed
	}
	id := s.selectedCandidate().id
	if id.kind != completionBuiltin {
		return ""
	}
	return "/" + id.name
}

func (s *completionState) suppress(reason completionSuppression) {
	if s.valid {
		s.suppressedToken = strings.Clone(s.target.token)
		s.suppressedStart = s.target.start
		s.suppression = reason
	}
	s.view, s.rows, s.layoutReady = "", 0, false
}

func (s *completionState) suppressPastedInput(c composer) {
	s.refreshTarget(c)
	// 粘贴把光标移入参数时，仍绑定首词，返回名称区不能接受粘贴前的候选。
	start := len(c.text) - len(strings.TrimLeftFunc(c.text, unicode.IsSpace))
	if target, ok := findCompletionTarget(c.text, start+1); ok {
		s.suppressedToken = target.token
		s.suppressedStart = target.start
		s.suppression = completionPasted
	}
	s.view, s.rows, s.layoutReady = "", 0, false
}

func (m *Model) prepareCompletion(allowQuery bool) {
	m.editor.prepare(m.widthOrDefault(), m.completionSpace(), m.completionBlocked(), allowQuery)
}

func (m *editorState) prepare(width, space int, blocked, allowQuery bool) {

	s := &m.completion
	s.refreshTarget(m.composer)
	if !s.valid {
		s.view, s.rows = "", 0
	}
	if allowQuery {
		m.prepareFiles(blocked)
	}
	m.layoutFiles(width, space)
	if blocked {
		s.suppress(completionModal)
		return
	}
	if m.composer.rewind.intent != domain.InputSkillDefault || m.files.valid || !s.valid || s.suppression != completionNotSuppressed || len(s.matches) == 0 {
		s.view, s.rows = "", 0
		return
	}
	s.layout(width, space)
}

func (m *editorState) chooseCandidate(key tea.KeyMsg) (handled, submit bool, err error) {
	if hit, problem := m.handleFileKey(key); hit {
		return true, false, problem
	}
	return m.handleCompletionKey(key)
}

// handleCompletionKey 只返回编辑结果或共享提交意图，不访问运行时。
func (m *editorState) handleCompletionKey(key tea.KeyMsg) (handled, submit bool, err error) {
	s := &m.completion
	if key.Paste || key.Alt || key.Type == tea.KeyCtrlJ {
		return false, false, nil
	}
	if key.Type == tea.KeyCtrlC {
		s.suppress(completionCancelled)
		return false, false, nil
	}
	if key.Type == tea.KeyTab && s.valid && s.suppression != completionNotSuppressed &&
		s.suppression != completionAccepted && s.suppression != completionCancelled {
		s.suppression = completionNotSuppressed
		return true, false, nil
	}
	if s.rows == 0 {
		return false, false, nil
	}
	switch key.Type {
	case tea.KeyEsc:
		s.suppress(completionDismissed)
		return true, false, nil
	case tea.KeyUp:
		s.selected = (s.selected + len(s.matches) - 1) % len(s.matches)
		return true, false, nil
	case tea.KeyDown:
		s.selected = (s.selected + 1) % len(s.matches)
		return true, false, nil
	case tea.KeyTab, tea.KeyEnter:
		candidate := s.selectedCandidate()
		if err := m.composer.complete(s.target, candidate); err != nil {
			return true, false, err
		}
		// 接受后的光标已位于分隔符之后；保留短名称身份防止移动时误重开。
		s.suppressedToken = string(s.target.sigil) + candidate.id.name
		s.suppressedStart = s.target.start
		s.suppression = completionAccepted
		s.view, s.rows, s.layoutReady = "", 0, false
		return true, key.Type == tea.KeyEnter && candidate.id.kind == completionBuiltin, nil
	}
	return false, false, nil
}
