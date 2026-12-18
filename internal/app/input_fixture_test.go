package app

import (
	"context"

	"fmt"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"

	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
)

// submitInteractiveFixture 为已有单轮工具验收收集长期控制流中的 turn 事件。
func submitInteractiveFixture(t *testing.T, host *chatRuntime.ChatSession, ctx context.Context, text string) (<-chan protocol.Event, error) {
	t.Helper()
	result, err := appendInteractiveText(ctx, host, text)
	if err != nil {
		return nil, err
	}
	if result.Status() != protocol.CommandStatusAccepted {
		return nil, fmt.Errorf("input was rejected")
	}
	events := make(chan protocol.Event, 256)
	go func() {
		defer close(events)
		for item := range host.Outputs() {
			event, ok := item.TurnEvent()
			if !ok {
				continue
			}
			select {
			case events <- event:
			case <-host.Done():
				return
			}
			if event.Kind == protocol.EventTurnCompleted || event.Kind == protocol.EventTurnFailed {
				return
			}
		}
	}()
	return events, nil
}

func appendFixtureInitialInput(t *testing.T, writer interface {
	AppendBatch(context.Context, []session.RecordDraft) ([]session.Record, error)
}, turnID domain.TurnID) {
	t.Helper()
	association, err := domain.NewInputAssociation(turnID, domain.InputInitial, 0, []domain.InputID{domain.InputID(turnID)})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := session.NewTurnInputsCommittedDraft(association)
	if err != nil {
		t.Fatal(err)
	}
	native, err := session.NewProviderNativeCommitDraft(turnID, session.NativeCommitPayload{Provider: domain.ProviderOpenAI, Wire: "responses", Payload: []byte(`{"kind":"user_inputs"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.AppendBatch(context.Background(), []session.RecordDraft{draft, native}); err != nil {
		t.Fatal(err)
	}
}

// appendInteractiveText 为既有宿主测试显式创建当前交互草稿。
func appendInteractiveText(ctx context.Context, host *chatRuntime.ChatSession, text string) (protocol.CommandResult, error) {
	draft, err := domain.NewInteractiveInputDraft(text)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return host.Append(ctx, draft)
}
