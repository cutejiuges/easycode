package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type mouseSwitched bool
type mouseMode struct {
	supported, enabled, switching, paused bool
	press                                 *tea.MouseMsg
}

func (m StartupModel) canToggleMouse() bool {
	f := m.terminal.frame
	return m.terminal.mouse.supported && f.focus == focusComposer && !f.blurred && m.chat != nil && m.chat.editor.candidateRows() == 0 && m.chat.workMode.pending == nil
}

// 前一条模式指令送达后再核对最新意图，避免快速切换让开关乱序。
func (m *StartupModel) mouseCommand() tea.Cmd {
	t := &m.terminal
	mode := &t.mouse
	want := mode.supported && !mode.paused && t.measured && !t.blurred && t.frame.controls
	if mode.switching || mode.enabled == want {
		return nil
	}
	mode.switching = true
	cmd := tea.DisableMouse
	if want {
		cmd = tea.EnableMouseCellMotion
	}
	return tea.Sequence(cmd, func() tea.Msg { return mouseSwitched(want) })
}

func (m *StartupModel) acceptPointer(msg tea.MouseMsg) bool {
	t := &m.terminal
	mode := &t.mouse
	press := mode.press
	mode.press = nil
	f := t.exchange.shown.Load()
	if mode.switching || mode.paused || !mode.enabled || f == nil || f.epoch != t.frame.epoch || !f.controls || msg.Ctrl || msg.Shift || msg.Alt {
		return false
	}
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		return msg.Action == tea.MouseActionPress && f.body.contains(msg.X, msg.Y)
	}
	if !f.latest.contains(msg.X, msg.Y) && !f.question.contains(msg.X, msg.Y) {
		if m.chat == nil || f.focus != focusComposer || f.foldRevision == 0 {
			return false
		}
		if _, ok := m.chat.pointerFold(msg.X, msg.Y); !ok {
			return false
		}
	}
	if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress {
		mode.press = &msg
	}
	return msg.Action == tea.MouseActionRelease && (msg.Button == tea.MouseButtonLeft || msg.Button == tea.MouseButtonNone) && press != nil && press.X == msg.X && press.Y == msg.Y
}

func (m Model) readPointer(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !m.mouseEnabled {
		return m, nil
	}
	var cmd tea.Cmd
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		delta, key := 1, tea.KeyDown
		if msg.Button == tea.MouseButtonWheelUp {
			delta, key = -1, tea.KeyUp
		}
		switch m.focus() {
		case focusApproval:
			if o := m.approval; !o.submitted && !o.editing && m.turnStop == nil {
				o.move(m.approvalPanel(), delta)
			}
			return m, nil
		case focusTranscript:
			var read *detailRead
			if m.history.browser.detail {
				read = m.history.handleTranscriptBrowserKey(tea.KeyMsg{Type: key})
			} else {
				read = m.history.scrollDetailList(delta)
			}
			cmd = m.readDetail(read)
		case focusComposer:
			cmd = m.moveHistory(delta)
		default:
			return m, nil
		}
	} else {
		if r, ok := m.pointerFold(msg.X, msg.Y); ok {
			m.selectFold(r, true)
			return m, m.updateReminder(msg, time.Now())
		}
		a := m.auxiliaryLayout(0)
		switch {
		case a.latest.contains(msg.X, msg.Y):
			cmd = m.jumpHistory(latestPage, transcriptAnchor{})
		case a.question.contains(msg.X, msg.Y):
			cmd = m.navigateTranscript(tea.KeyMsg{Type: tea.KeyCtrlUp})
		default:
			return m, nil
		}
	}
	projection := m.refreshChatProjection(tea.KeyMsg{Type: tea.KeyPgUp})
	notice := m.updateReminder(msg, time.Now())
	return m, tea.Batch(cmd, projection, notice)
}

func (m *Model) toggleSelection() {
	v := &m.history.reading
	if m.mouseEnabled {
		start, _ := v.visibleRange(len(v.anchors), m.transcriptHeight())
		v.resumeFollow = !v.detached
		v.paused = true
		v.setTop(start)
	} else {
		v.paused = false
		if v.resumeFollow && !v.newContent && !v.activityChanged && !m.history.main.newer {
			v.follow()
		}
	}
}
