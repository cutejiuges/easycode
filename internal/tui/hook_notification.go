package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
)

type notificationSession interface {
	NotificationEnabled(string) bool
	NotifyHook(domain.TurnID, string, string, time.Duration)
}

type noticeKey struct {
	turn     domain.TurnID
	kind, id string
}
type reminder struct {
	delivery *operationHandle
	key      noticeKey
	since    time.Time
	pending  bool
	shown    bool
}
type noticeTick struct{ key noticeKey }

func (m Model) noticeKey() noticeKey {
	switch m.focus() {
	case focusApproval:
		if !m.approval.submitted && m.turnStop == nil {
			return noticeKey{m.approval.turnID, "permission_prompt", m.approval.request.RequestID}
		}
	case focusQuestion:
		if !m.question.submitted && m.turnStop == nil {
			return noticeKey{m.question.turnID, "question_prompt", string(m.question.request.RequestID)}
		}
	case focusComposer:
		if m.idleTurn.Valid() && m.help.surface == helpClosed && m.state == stateIdle && len(m.queue.inputs) == 0 && m.editor.composer.text == "" && m.queue.pending == nil && m.activeCompactionID == "" && !m.quitRequested && m.handoffIntent == nil {
			return noticeKey{m.idleTurn, "idle_prompt", string(m.idleTurn)}
		}
	}
	return noticeKey{}
}

// updateReminder 对同一等待最多保留一个定时器。真实操作重置截止时间，重绘不计入。
func (m *Model) updateReminder(message tea.Msg, now time.Time) tea.Cmd {
	host, ok := m.session.(notificationSession)
	if !ok {
		return nil
	}
	interaction := false
	switch message.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		interaction = true
		m.idleTurn = ""
	case eventStreamClosedMsg:
		m.idleTurn = ""
		m.reminder.revoke()
		m.reminder = reminder{}
		return nil
	}
	key := m.noticeKey()
	if key.kind != "idle_prompt" {
		m.idleTurn = ""
	}
	n := &m.reminder
	if n.key != key || interaction {
		n.revoke()
	}
	if n.key != key {
		*n = reminder{}
		if key.kind == "" || !host.NotificationEnabled(key.kind) {
			return nil
		}
		n.key, n.since = key, now
	}
	if n.key.kind == "" || n.shown {
		return nil
	}
	if interaction {
		n.since = now
	}
	if tick, ok := message.(noticeTick); ok && tick.key == key {
		n.pending = false
	}
	if n.pending {
		return nil
	}
	delay := 6 * time.Second
	if key.kind == "idle_prompt" {
		delay = time.Minute
	}
	elapsed := now.Sub(n.since)
	if elapsed < delay {
		n.pending = true
		return tea.Tick(delay-elapsed, func(time.Time) tea.Msg { return noticeTick{key} })
	}
	if !host.NotificationEnabled(key.kind) {
		*n = reminder{}
		return nil
	}
	n.shown = true
	n.delivery = &operationHandle{}
	return m.operation(n.delivery, func(context.Context) tea.Msg { host.NotifyHook(key.turn, key.kind, key.id, elapsed); return nil }, nil)
}
func (m Model) noticeText() string {
	if m.reminder.shown {
		switch m.reminder.key.kind {
		case "idle_prompt":
			return "Ready for your next message"
		case "permission_prompt":
			return "Waiting for your approval"
		case "question_prompt":
			return "Waiting for your answer"
		}
	}
	return ""
}
