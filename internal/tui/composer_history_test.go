package tui

import (
	"context"
	"testing"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

func TestIdenticalHistoryRecallPreservesRewindDraftIntent(t *testing.T) {
	model := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{})
	model.handoffEnabled = true
	model.editor.composer.history.add("other committed prompt")
	model.editor.composer.history.add("/rewind")
	if err := model.editor.installRewindDraft(RewindDraft{Text: "/rewind"}); err != nil {
		t.Fatal(err)
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	model, submit := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if submit != nil || model.queue.pending != nil || model.handoffIntent != nil || model.editor.recalledSend != rewindBack ||
		model.editor.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("identical history text lost its send guard or original intent")
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	if model.editor.composer.text != "other committed prompt" || model.editor.composer.rewind != (recalledDraft{}) {
		t.Fatal("selecting different history kept the historical draft intent")
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyDown})
	if model.editor.composer.text != "/rewind" || !model.editor.composer.rewind.unedited || model.editor.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("returning to identical text did not restore its original intent")
	}
}

func TestRecallPreservesCollidingFreshInput(t *testing.T) {
	for _, head := range []string{"/new", "/diff", "/model"} {
		for _, skill := range []bool{true, false} {
			session := &rewindInputSession{}
			old := domain.SemanticMessage{Role: domain.SemanticUser, Text: head + " before", HasSkill: !skill}
			last := old
			last.HasSkill = skill
			history := func(message domain.SemanticMessage) domain.SemanticHistoryView {
				return domain.SemanticHistoryView{Turns: []domain.SemanticTurn{{Messages: []domain.SemanticMessage{message}}}}
			}
			base := NewModel(testOperations{context.Background()}, "test", session).WithInputHistory(history(old))
			m := base.WithInputHistory(history(last))
			if base.editor.composer.history.entries[0].intent != historicalInputIntent(old.HasSkill) {
				t.Fatal("loading history changed the previous snapshot")
			}
			m.handoffEnabled = true
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" edit")})
			changed := m
			m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil || len(m.editor.composer.history.entries) != 1 || m.handoffIntent != nil {
				t.Fatal("history entry became a command")
			}
			_ = testAdmissionMessage(m, cmd)
			want := domain.InputSkillLiteral
			if skill {
				want = domain.InputSkillRequired
			}
			if session.last.SkillIntent() != want || session.last.Text() != head+" before edit" {
				t.Fatal("the most recent original intent was not preserved")
			}
			if err := changed.editor.composer.replace(0, len(head), "/clear"); err != nil {
				t.Fatal(err)
			}
			changed = updateModel(t, changed, tea.KeyMsg{Type: tea.KeyEnter})
			if changed.handoffIntent == nil || changed.handoffIntent.operation != PickerFresh {
				t.Fatal("editing the first word did not restore normal dispatch")
			}
		}
	}
}
