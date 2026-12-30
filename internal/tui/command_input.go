package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
)

// 终端可能把按住的回车连续上报为独立按键。只在审批决定后暂时保护后继界面。
func (m *Model) repeatedApprovalEnter(k tea.KeyMsg, now time.Time) bool {
	if m.approvalEnter.IsZero() {
		return false
	}
	if k.Paste || k.Alt || k.Type != tea.KeyEnter || now.Sub(m.approvalEnter) > time.Second {
		m.approvalEnter = time.Time{}
		return false
	}
	m.approvalEnter = now
	if o := m.approval; o != nil && !o.submitted {
		o.note = "Release Enter or reselect"
	} else {
		switch m.focus() {
		case focusComposer:
			m.selectionNotice = "Release Enter to continue"
		case focusPromptSearch:
			m.selectionNotice = "Release Enter"
		}
	}
	return true
}

func (m Model) approvalKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	o := m.approval
	e := o.exec
	if !key.Paste && (key.Type == tea.KeyCtrlC || key.Type == tea.KeyEsc && (!o.editing || o.submitted)) {
		return m.requestTurnCancellation(o.turnID)
	}
	if o.submitted || key.Paste && !o.editing {
		return m, nil
	}
	if o.editing && !key.Paste && key.Type == tea.KeyEsc {
		o.editing = false
		o.note = ""
		return m, nil
	}
	p := m.approvalPanel()
	if p.disabled {
		return m, nil
	}
	o.note = ""
	if !o.editing {
		rows := p.area.bottom - p.area.top
		switch key.Type {
		case tea.KeyCtrlG:
			if e != nil {
				e.full = !e.full
			}
			return m, nil
		case tea.KeyPgUp, tea.KeyPgDown:
			if key.Type == tea.KeyPgUp {
				rows = -rows
			}
			o.move(p, rows)
			return m, nil
		}
		if e != nil && e.full {
			switch key.Type {
			case tea.KeyHome:
				o.move(p, -p.count)
			case tea.KeyEnd:
				o.move(p, p.count)
			case tea.KeyUp:
				o.move(p, -1)
			case tea.KeyDown:
				o.move(p, 1)
			}
			return m, nil
		}
		n := len(o.request.Decisions)
		if o.request.MCP != nil {
			n = 2
		}
		switch key.Type {
		case tea.KeyHome:
			o.move(p, -p.count)
		case tea.KeyEnd:
			o.move(p, p.count)
		case tea.KeyLeft, tea.KeyUp:
			if e != nil || o.selected > 0 {
				o.selected = (o.selected + n - 1) % n
			}
		case tea.KeyRight, tea.KeyDown:
			if e != nil || o.selected+1 < n {
				o.selected = (o.selected + 1) % n
			}
		case tea.KeyTab:
			o.editing = o.request.Decisions[o.selected] == protocol.ApprovalDeny
		}
	} else if key.Type != tea.KeyEnter || key.Paste || key.Alt {
		c := &o.feedback
		if key.Type == tea.KeyRunes && (len(key.Runes) > 16<<10 || len(c.text)+len(normalizeComposerText(string(key.Runes))) > 16<<10) ||
			len(c.text) == 16<<10 && (key.Type == tea.KeyCtrlJ || key.Type == tea.KeySpace || key.Alt && key.Type == tea.KeyEnter) {
			o.note = "Feedback exceeds 16 KiB"
			return m, nil
		}
		if _, err := c.input(key); err != nil {
			o.note = "Invalid feedback"
		}
		return m, nil
	}
	if key.Type == tea.KeyEnter && !key.Alt && !key.Paste {
		if o.request.MCP != nil {
			if o.selected == 0 && o.seen < p.count {
				o.scroll = o.seen
				o.atEnd = false
				o.note = "Review all arguments · PgDn"
				return m, nil
			}
			if o.selected == 1 && secret.SensitiveText(o.feedback.text) {
				o.note = "Remove sensitive feedback"
				return m, nil
			}
		}
		if o.selected == 0 && p.pathHidden {
			o.note = "Review path with Ctrl+G"
			return m, nil
		}
		m.approvalEnter = time.Now()
		cmd := m.submitApproval()
		return m, cmd
	}
	return m, nil
}

func (o *approvalOverlay) move(p approvalPanel, delta int) {
	last := p.count - (p.area.bottom - p.area.top)
	next := max(0, min(p.scroll+delta, last))
	switch {
	case !o.command():
		o.scroll, o.atEnd = next, next == last && delta > 0
	case o.exec.full:
		o.exec.reviewScroll = next
	default:
		o.exec.scroll = next
	}
}

// 在处理事件前拷贝决定相关值，不能用可变指针推断当前选择已经画出。
type approvalFrame struct {
	owner                                                    *approvalOverlay
	review                                                   string
	allow                                                    bool
	selection, scroll, reviewScroll, cursor                  int
	revision                                                 uint64
	editing, submitted, full, atEnd, stopping, blurred, plan bool
	note                                                     string
}

func (f approvalFrame) active() bool { return f.owner != nil || f.review != "" }

func (m StartupModel) approvalFrame() approvalFrame {
	if m.closing || m.phase != shellChat || m.chat == nil {
		return approvalFrame{}
	}
	focus := m.chat.focus()
	if focus == focusMCP {
		b := &m.chat.mcp
		if b.page != mcpConfirm || b.pending != nil {
			return approvalFrame{}
		}
		return approvalFrame{review: b.view.Review.Ref, allow: b.yes, scroll: b.scroll, note: b.notice, blurred: m.terminal.blurred}
	}
	if focus != focusApproval {
		return approvalFrame{}
	}
	o := m.chat.approval
	f := approvalFrame{
		owner: o, selection: o.selected, scroll: o.scroll, atEnd: o.atEnd,
		cursor: o.feedback.cursor, revision: o.feedback.revision, editing: o.editing,
		submitted: o.submitted, stopping: m.chat.turnStop != nil, blurred: m.terminal.blurred,
		plan: m.chat.workMode.mode == domain.WorkModePlan, note: o.note,
	}
	if e := o.exec; e != nil {
		f.scroll, f.reviewScroll, f.full = e.scroll, e.reviewScroll, e.full
	}
	return f
}
