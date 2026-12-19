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
	m := Model{operations: testOperations{t.Context()}, session: host, approval: &approvalOverlay{turnID: turn, selected: 2}}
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

	m = NewModel(testOperations{t.Context()}, "test", host)
	m.idleTurn = turn
	m.updateReminder(nil, now)
	timer = noticeTick{m.reminder.key}
	small := updateModel(t, m, tea.WindowSizeMsg{Width: 1, Height: 1})
	delayed := small.updateReminder(timer, now.Add(time.Minute))
	if delayed == nil || small.View() != "|\n" {
		t.Fatal("idle reminder displaced the input cursor")
	}
	small.updateReminder(tea.KeyMsg{Type: tea.KeySpace}, now.Add(time.Minute))
	delayed()
	if host.count != 1 {
		t.Fatal("obsolete reminder reached host")
	}
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if cmd != nil || m.help.surface != helpShortcuts || m.reminder.pending || m.updateReminder(timer, now.Add(time.Minute)) != nil {
		t.Fatal("opening shortcuts did not revoke the pending idle reminder")
	}
	completed := mustRuntimeCompleted(t)
	completed.TurnID = turn
	m, cmd = updateModelWithCommand(t, m, RuntimeEventMsg{Event: completed})
	if cmd != nil || m.help.surface != helpShortcuts || m.noticeText() != "" {
		t.Fatal("a turn ending under the shortcut guide scheduled an idle reminder")
	}
}
