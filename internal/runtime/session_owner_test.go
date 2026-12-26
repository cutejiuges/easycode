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

func TestHostDetachDrainsFullOutputBuffer(t *testing.T) {
	produced := make(chan struct{})
	release := make(chan struct{})
	delivered := make(chan struct{})
	conversation := &fakeConversation{stream: func(ctx context.Context, _ provider.TurnInput) (<-chan provider.StreamEvent, error) {
		output := make(chan provider.StreamEvent)
		go func() {
			defer close(output)
			defer close(produced)
			<-release
			for index := range 1000 {
				semantic, _ := protocol.NewAssistantTextDelta("buffered")
				event, err := provider.NewSemanticStreamEvent(semantic)
				if err != nil {
					return
				}
				select {
				case output <- event:
					if index == 0 {
						close(delivered)
					}
				case <-ctx.Done():
					return
				}
			}
			<-ctx.Done()
		}()
		return output, nil
	}}
	journal := &fakeJournal{}
	host := NewChatSession(newTestRuntime(t, conversation, journal))
	if err := host.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	stream, err := host.Submit(context.Background(), "hello")
	requireNoError(t, err)
	if event := <-stream; event.Kind != protocol.EventTurnStarted {
		t.Fatal(event.Kind)
	}
	// 在 Provider 仍受 barrier 控制时填满宿主 buffer，确定性模拟已退出消费者。
	host.mu.Lock()
	var destination chan protocol.Event
	for _, value := range host.streams {
		destination = value
	}
	host.mu.Unlock()
	for range cap(destination) {
		destination <- protocol.Event{Kind: protocol.EventAssistantTextDelta}
	}
	close(release)
	<-delivered
	// 消费者退出后关闭必须排空内部流，不能等待宿主再次读取。
	if err := host.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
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
