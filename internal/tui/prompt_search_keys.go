package tui

import (
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type promptAction uint8

const (
	promptUnavailable promptAction = iota
	promptTake
	promptFind
)

// 终端可能合并同一刷新间隔内的多次选择。只接受本次挂载真正写出的选择，
// 离开时也要等编辑框重新显示，避免连续确认键落入普通提交。
func (m *StartupModel) blockSearchKey(msg tea.Msg) bool {
	t := &m.terminal
	if t.exchange == nil || m.phase != shellChat || m.chat == nil {
		return false
	}
	focus := m.chat.focus()
	if focus != focusPromptSearch && !(t.leavingSearch && focus == focusComposer) {
		return false
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return false
	}
	if focus == focusPromptSearch && (t.blurred || !t.measured) {
		return key.Paste || key.Type != tea.KeyEsc && key.Type != tea.KeyCtrlC
	}
	shown := t.exchange.shown.Load()
	visible := t.measured && !t.blurred && shown != nil && shown.focus == focus &&
		shown.scope == m.chat.scope && shown.epoch == t.frame.epoch
	if focus == focusComposer && visible && shown.caret && shown.serial >= t.frame.stableSince {
		t.leavingSearch = false
	}
	if key.Paste || key.Alt || key.Type != tea.KeyEnter && key.Type != tea.KeyTab {
		return false
	}
	if focus == focusComposer {
		return t.leavingSearch
	}
	return !visible || !shown.searchSelectable || shown.searchRevision != m.chat.editor.search.revision
}

// 速查和实际按键依据同一份队列状态，不依赖终端能否放下返还提示。
func (m Model) promptShortcut() promptAction {
	if !m.chatComposerEditable() {
		return promptUnavailable
	}
	if m.queue.firstInput(protocol.InputReturned) >= 0 {
		return promptTake
	}
	if m.planReview.waiting() || m.compaction.stop != nil || m.handoffIntent != nil ||
		m.activeRequest != "" && !m.activeTurnID.Valid() {
		return promptUnavailable
	}
	return promptFind
}

func (m Model) promptSearchKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Alt || key.Paste && len(key.Runes) == 0 {
		return m, nil
	}
	s := &m.editor.search
	switch key.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		*s = promptSearch{}
		if key.Type == tea.KeyCtrlC && m.hasActiveOperation() && m.turnStop == nil && m.compaction.stop == nil {
			return m.handleCancelKey()
		}
		return m, nil
	}
	layout := m.promptLayout()
	if !layout.editable {
		return m, nil
	}
	switch key.Type {
	case tea.KeyUp, tea.KeyCtrlR, tea.KeyDown:
		if layout.selectable {
			if key.Type == tea.KeyDown {
				s.move(-1)
			} else {
				s.move(1)
			}
		}
	case tea.KeyEnter, tea.KeyTab:
		if layout.selectable {
			if err := m.editor.acceptPrompt(); err != nil {
				s.failure = "Cannot restore this input"
				s.revision++
			}
		}
	default:
		s.edit(key)
	}
	return m, nil
}
