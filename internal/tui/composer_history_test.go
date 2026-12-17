package tui

import (
	"context"
	"testing"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

func TestIdenticalHistoryRecallPreservesRewindDraftIntent(t *testing.T) {
	model := NewModel(context.Background(), "test", &fakeChatSession{})
	model.handoffEnabled = true
	model.composer.history.add("other committed prompt")
	model.composer.history.add("/rewind")
	if err := model.installRewindDraft(RewindDraft{Text: "/rewind"}); err != nil {
		t.Fatal(err)
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	model, submit := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if submit != nil || model.pending != nil || model.handoffIntent != nil || model.recalledSend != rewindBack ||
		model.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("identical history text lost its send guard or original intent")
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	if model.composer.text != "other committed prompt" || model.composer.rewind != (recalledDraft{}) {
		t.Fatal("selecting different history kept the historical draft intent")
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyDown})
	if model.composer.text != "/rewind" || !model.composer.rewind.unedited || model.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("returning to identical text did not restore its original intent")
	}
}

func TestRecallPreservesCollidingFreshInput(t *testing.T) {
	for _, skill := range []bool{true, false} {
		session := &rewindInputSession{}
		old := domain.SemanticMessage{Role: domain.SemanticUser, Text: "/new before", HasSkill: !skill}
		last := old
		last.HasSkill = skill
		history := func(message domain.SemanticMessage) domain.SemanticHistoryView {
			return domain.SemanticHistoryView{Turns: []domain.SemanticTurn{{Messages: []domain.SemanticMessage{message}}}}
		}
		base := NewModel(context.Background(), "test", session).WithInputHistory(history(old))
		m := base.WithInputHistory(history(last))
		if base.composer.history.entries[0].intent != historicalInputIntent(old.HasSkill) {
			t.Fatal("loading history changed the previous snapshot")
		}
		m.handoffEnabled = true
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" edit")})
		changed := m
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd == nil || len(m.composer.history.entries) != 1 || m.handoffIntent != nil {
			t.Fatal("history entry became a command")
		}
		_ = testAdmissionMessage(m, cmd)
		want := domain.InputSkillLiteral
		if skill {
			want = domain.InputSkillRequired
		}
		if session.last.SkillIntent() != want || session.last.Text() != "/new before edit" {
			t.Fatal("the most recent original intent was not preserved")
		}
		if err := changed.composer.replace(0, 4, "/clear"); err != nil {
			t.Fatal(err)
		}
		changed = updateModel(t, changed, tea.KeyMsg{Type: tea.KeyEnter})
		if changed.handoffIntent == nil || changed.handoffIntent.operation != PickerFresh {
			t.Fatal("editing the first word did not restore normal dispatch")
		}
	}
}
