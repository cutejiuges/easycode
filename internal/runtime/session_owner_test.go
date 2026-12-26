package runtime

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
)

func TestHostReportsOnlyRetainedProjectInstructions(t *testing.T) {
	root, err := domain.NewProjectInstructionDocument("AGENTS.md", "")
	requireNoError(t, err)
	check := func(docs []domain.ProjectInstructionDocument, limit int, truncated bool, want ...string) domain.ProjectInstructionsSnapshot {
		t.Helper()
		snapshot, err := domain.NewProjectInstructionsSnapshot(docs, limit)
		requireNoError(t, err)
		host := ChatSession{runtime: &Runtime{projectInstructions: snapshot}}
		got, cut := host.ProjectInstructionSources()
		if !slices.Equal(got, want) || cut != truncated {
			t.Fatalf("limit %d: sources %q, truncated %t", limit, got, cut)
		}
		if len(got) > 0 {
			got[0] = "changed"
			if again, _ := host.ProjectInstructionSources(); !slices.Equal(again, want) {
				t.Fatal("caller changed frozen sources")
			}
		}
		return snapshot
	}
	check(nil, 1, false)
	for content, prefix := range map[string]string{"AB": "A", "字": ""} {
		leaf, err := domain.NewProjectInstructionDocument("pkg/AGENTS.md", content)
		requireNoError(t, err)
		docs := []domain.ProjectInstructionDocument{root, leaf}
		first := check(docs[:1], 1024, false, root.Source())
		check(docs, 1, true)
		check(docs, len(first.RenderedText()), true, root.Source())
		full := check(docs, 1024, false, root.Source(), leaf.Source())
		size := len(full.RenderedText())
		check(docs, size, false, root.Source(), leaf.Source())
		cut := check(docs, size-1, true, root.Source(), leaf.Source())
		if cut.Documents()[1].Content() != prefix {
			t.Fatal("unexpected retained UTF-8 prefix")
		}
	}
}

func receiveHostInputCommit(t *testing.T, ctx context.Context, stream <-chan protocol.Event) {
	t.Helper()
	for _, kind := range []protocol.EventKind{protocol.EventTurnStarted, protocol.EventTranscriptCommitted} {
		select {
		case event := <-stream:
			if event.Kind != kind || event.TurnID != runtimeTurnID {
				t.Fatal("unexpected host event before draft", event.Kind)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestHostDetachDrainsFullOutputBuffer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	produced := make(chan struct{})
	delivered := make(chan struct{})
	progress, collected := patchDraftEvents(t)
	text, _ := protocol.NewAssistantTextDelta("buffered")
	delta := semanticProviderEvent(t, text)
	terminal := cancelledProviderEvent(t, context.Canceled)
	conversation := &fakeConversation{stream: func(ctx context.Context, _ provider.TurnInput) (<-chan provider.StreamEvent, error) {
		output := make(chan provider.StreamEvent)
		go func() {
			defer close(output)
			defer close(produced)
			// 宿主停读后依次占住分发器、控制队列、循环和 worker 的同步交接点。
			for i := range agentLoopOutputBuffer + 3 {
				event := delta
				switch i {
				case 0:
					event = progress
				case 1:
					event = collected
				}
				select {
				case output <- event:
				case <-ctx.Done():
					return
				}
			}
			close(delivered)
			<-ctx.Done()
			output <- terminal
		}()
		return output, nil
	}}
	journal := &fakeJournal{}
	host := NewChatSession(newTestRuntime(t, conversation, journal))
	requireNoError(t, host.Start(ctx))
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	stream, err := host.Submit(ctx, "hello")
	requireNoError(t, err)
	receiveHostInputCommit(t, ctx, stream)
	select {
	case <-delivered:
		if len(host.loop.outputs) != cap(host.loop.outputs) {
			t.Fatal("host output queue did not fill")
		}
	case <-ctx.Done():
		t.Fatal("provider did not reach the backpressure barrier")
	}
	// 消费者退出后关闭必须排空内部流，不能等待宿主再次读取。
	requireNoError(t, host.Shutdown(ctx))
	<-produced
	<-host.Done()
	assertSingleTurnFailure(t, journal)
	if err := host.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStatusWatchDetachWithUnreadFirstUpdate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conversation, journal := newControlledConversation(), &fakeJournal{}
	host := NewChatSession(newTestRuntime(t, conversation, journal))
	requireNoError(t, host.StartInteractive(ctx))
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	draft, _ := domain.NewLiteralInputDraft("hello")
	_, err := host.Append(ctx, draft)
	requireNoError(t, err)
	receiveInvocation(t, conversation.calls)
	_, err = host.WatchStatus(ctx, "watch")
	requireNoError(t, err)
	for receivePlanControl(t, ctx, host).RequestID() != "watch" {
	}
	// 首份被挡在宿主分发器。用必达消息填满控制流，最后一次选择产生待发刷新。
	for i := range agentLoopOutputBuffer/2 - 1 {
		_, err = host.QueryStatus(ctx, protocol.RequestID(fmt.Sprintf("status-%d", i)))
		requireNoError(t, err)
	}
	high, _ := domain.NewExplicitEffortChoice("high")
	_, err = host.SetEffort(ctx, "high", high)
	requireNoError(t, err)
	requireNoError(t, host.loop.CloseInput(ctx))
	requireNoError(t, host.Shutdown(ctx))
	assertSingleTurnFailure(t, journal)
}

func assertSingleTurnFailure(t *testing.T, journal *fakeJournal) {
	t.Helper()
	terminals := 0
	for _, batch := range journal.snapshot() {
		for _, draft := range batch {
			if draft.EventKind() == session.EventTurnFailed {
				terminals++
			}
		}
	}
	if terminals != 1 {
		t.Fatalf("terminal count=%d", terminals)
	}
}
