package tui

import (
	"context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

// cancellingSkillSession 模拟准备阶段收到取消，取消后不能进入 admission。
type cancellingSkillSession struct {
	fakeChatSession
	called, admitted bool
}

func (s *cancellingSkillSession) Append(ctx context.Context, draft domain.InputDraft) (protocol.CommandResult, error) {
	s.called = true
	if err := ctx.Err(); err != nil {
		return protocol.CommandResult{}, err
	}
	s.admitted = true
	return s.fakeChatSession.Append(ctx, draft)
}
func TestSkillPreparationCancellationAndStaleResponse(t *testing.T) {
	session := &cancellingSkillSession{}
	model := NewModel(testOperations{context.Background()}, "test", session)
	model.editor.composer.replace(0, 0, "/demo args")
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(Model)
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	message := cmd()
	model = updateModel(t, model, message)
	if session.called || session.admitted || model.editor.composer.text != "/demo args" || model.queue.pending != nil {
		t.Fatal("cancelled preparation admitted or lost draft")
	}
	model.queue.submissionGeneration++
	model.editor.composer.replace(0, len(model.editor.composer.text), "new draft")
	model = updateModel(t, model, message)
	if model.editor.composer.text != "new draft" {
		t.Fatal("stale failure overwrote draft")
	}
}
