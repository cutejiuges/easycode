package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

const helpCommandName = "help"

type helpSurface uint8

const (
	helpClosed helpSurface = iota
	helpPanel
	helpShortcuts
)

type helpPage uint8

const (
	helpGeneral helpPage = iota
	helpCommands
	helpSkills
	helpPageCount
)

type helpState struct {
	page      helpPage
	positions [helpPageCount]int
	surface   helpSurface
}

func (m Model) helpEligible() bool {
	return m.chatComposerEditable() && !m.planReview.waiting() && m.compaction.stop == nil
}

// consumeHelpKey 只在帮助独占本次按键时返回 true。速查后的首键和活动中断仍交给原处理者。
func (m *Model) consumeHelpKey(focus chatFocus, key tea.KeyMsg) bool {
	switch focus {
	case focusHelp:
		if key.Paste {
			return true
		}
		switch key.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			m.help = helpState{}
			return key.Type == tea.KeyEsc || !m.hasActiveOperation()
		default:
			keys, items := m.helpEntries()
			m.help.navigate(key, m.helpPageSize(), len(keys)+len(items))
			return true
		}
	case focusComposer:
		question := !key.Paste && !key.Alt && key.Type == tea.KeyRunes && len(key.Runes) == 1 && key.Runes[0] == '?'
		if m.help.surface == helpShortcuts {
			if key.Paste && len(key.Runes) == 0 {
				return true
			}
			m.help = helpState{}
			return question || !key.Paste && key.Type == tea.KeyEsc
		}
		if question && m.shortcutsAvailable() {
			m.help = helpState{surface: helpShortcuts}
			return true
		}
	}
	return false
}

func (h *helpState) navigate(key tea.KeyMsg, step, count int) {
	switch key.Type {
	case tea.KeyTab, tea.KeyRight:
		h.page = (h.page + 1) % helpPageCount
		return
	case tea.KeyShiftTab, tea.KeyLeft:
		h.page = (h.page + helpPageCount - 1) % helpPageCount
		return
	}
	last := count - 1
	if step == 0 || last < 0 {
		return
	}
	index := h.positions[h.page]
	switch key.Type {
	case tea.KeyUp:
		index--
	case tea.KeyDown:
		index++
	case tea.KeyPgUp:
		index -= step
	case tea.KeyPgDown:
		index += step
	case tea.KeyHome:
		index = 0
	case tea.KeyEnd:
		index = last
	}
	h.positions[h.page] = max(0, min(index, last))
}

// submitHelp 只补全名称，参数沿用提交前的完整后缀。
func (m *Model) submitHelp(key tea.KeyMsg, remainder string) {
	original := m.editor.composer
	if m.editor.completion.rows > 0 {
		if _, submit, err := m.editor.handleCompletionKey(key); !submit {
			if err != nil {
				m.errorSummary = "invalid_input: " + err.Error()
			}
			// 替换超限会新增错误行，按当前预算重排候选，不调度文件或正文读取。
			m.editor.completion.layout(m.widthOrDefault(), m.completionSpace())
			return
		}
	}
	switch {
	case !m.helpEligible():
		m.errorSummary = "session_busy: help is unavailable while starting or cancelling work"
	case strings.TrimSpace(remainder) != "":
		m.errorSummary = "invalid_command: /help does not accept arguments"
	default:
		m.errorSummary = ""
		m.editor.composer.clear()
		m.editor.completion = completionState{catalog: m.editor.completion.catalog}
		m.help = helpState{surface: helpPanel}
		return
	}
	if original.revision != m.editor.composer.revision {
		m.restoreComposer(original)
	}
	m.editor.completion.suppress(completionDismissed)
}
