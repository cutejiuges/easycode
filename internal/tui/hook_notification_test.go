package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
)

type reminderHost struct {
	fakeChatSession
	count int
}

func (*reminderHost) NotificationEnabled(string) bool                           { return true }
func (h *reminderHost) NotifyHook(domain.TurnID, string, string, time.Duration) { h.count++ }

func TestNotificationTracksActivityWithoutChangingFocus(t *testing.T) {
	host := &reminderHost{}
	turn, _ := domain.GenerateTurnID()
	m := Model{session: host, approval: &approvalOverlay{turnID: turn, selected: 2}}
	m.approval.request.RequestID = "real-wait"
	now := time.Unix(1, 0)
	if m.updateReminder(nil, now) == nil {
		t.Fatal("no reminder scheduled")
	}
	timer := noticeTick{m.reminder.key}
	m.updateReminder(tea.KeyMsg{Type: tea.KeyPgDown}, now.Add(5*time.Second))
	if m.updateReminder(timer, now.Add(6*time.Second)) == nil || m.reminder.shown {
		t.Fatal("diff interaction did not defer reminder")
	}
	m.updateReminder(tea.WindowSizeMsg{}, now.Add(10*time.Second))
	cmd := m.updateReminder(timer, now.Add(11*time.Second))
	if cmd == nil || m.noticeText() == "" || m.approval.selected != 2 {
		t.Fatal("no prompt or focus changed")
	}
	cmd()
	if m.updateReminder(timer, now.Add(13*time.Second)) != nil || host.count != 1 {
		t.Fatal("duplicate reminder")
	}
	m.approval = nil
	m.idleTurn = turn
	m.updateReminder(nil, now)
	timer = noticeTick{m.reminder.key}
	m.updateReminder(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}, now.Add(time.Second))
	if m.updateReminder(timer, now.Add(time.Minute)) != nil || m.noticeText() != "" {
		t.Fatal("late idle reminder after editing")
	}
	m.question = &questionOverlay{turnID: turn}
	m.updateReminder(nil, now)
	timer = noticeTick{m.reminder.key}
	m.question = nil
	if m.updateReminder(timer, now.Add(time.Minute)) != nil || m.noticeText() != "" {
		t.Fatal("late question reminder")
	}
}
