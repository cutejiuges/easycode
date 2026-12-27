package runtime

import (
	"context"
	"errors"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func TestExecShutdownTimeoutRetainsTurnUntilExecutorCleanup(t *testing.T) {
	t.Run("handoff", func(t *testing.T) {
		r := newTestRuntime(t, &fakeConversation{}, &fakeJournal{})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		w := &commandWork{slot: &r.commands, accepted: true, cancel: cancel, done: make(chan struct{})}
		r.commands.current = w
		state := agentLoopRunState{loop: &AgentLoop{runtime: r}, mode: loopModeAccepting}
		state.handleLifecycle(loopLifecycleRequest{kind: loopLifecycleDrain, accepted: make(chan struct{})})
		if ctx.Err() != nil || state.mode != loopModeDraining {
			t.Fatal("input drain cancelled command before queued turns")
		}
		chat := NewChatSession(r)
		requireNoError(t, chat.Start(t.Context()))
		deadline, stop := context.WithCancel(t.Context())
		stop()
		if !errors.Is(chat.Shutdown(deadline), context.Canceled) {
			t.Fatal("shutdown did not time out")
		}
		<-ctx.Done()
		select {
		case <-chat.done:
			t.Fatal("lost unpaired cleanup owner")
		default:
		}
		close(w.done)
		requireNoError(t, chat.Shutdown(t.Context()))
	})
	journal := &fakeJournal{}
	_, invocation, executor := runtimeExecFixture(t, journal)
	exec, _ := invocation.Exec()
	ready, err := tool.NewExecReadyCall(exec.ProviderCallID(), exec.Input())
	requireNoError(t, err)
	conversation := &fakeConversation{stream: fixedStream(completedProviderEventWithSample(t, newPreparedSampleWithReady(t, ready)))}
	config := testRuntimeConfig(t, journal)
	config.ToolBinding = testRuntimeToolBinding(t, func(tools *tool.Components) { tools.PrepareExec, tools.Exec = executor, executor })
	config.InteractiveApprovals = true
	config.GenerateInvocationID = func() (tool.InvocationID, error) { return invocation.InvocationID(), nil }
	config.GenerateTurnID = func() (domain.TurnID, error) { return runtimeTurnID, nil }
	runtime, err := newFixtureRuntime(conversation, config)
	requireNoError(t, err)
	entered, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	executor.onExecute = func(ctx context.Context) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		<-release
	}
	facade := NewChatSession(runtime)
	if err := facade.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = facade.Shutdown(context.Background()) })
	events, err := facade.Submit(context.Background(), "run")
	requireNoError(t, err)
	for event := range events {
		if event.Kind == protocol.EventToolStarted {
			break
		}
		if event.Kind != protocol.EventToolApprovalRequested {
			continue
		}
		payload, err := protocol.DecodeToolApprovalRequested(event)
		requireNoError(t, err)
		if err := facade.ResolveApproval(context.Background(), event.TurnID, payload, protocol.ApprovalAllowOnce, ""); err != nil {
			t.Fatal(err)
		}
	}
	<-entered
	facade.Interrupt()
	<-cancelled
	if _, err := facade.Submit(context.Background(), "too early"); err == nil {
		t.Fatal("next turn admitted before command cleanup")
	}
	deadline, cancel := context.WithCancel(context.Background())
	cancel()
	if err := facade.Shutdown(deadline); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown deadline = %v", err)
	}
	facade.mu.Lock()
	ownedDone, active := facade.done, facade.started
	facade.mu.Unlock()
	if !active || ownedDone == nil {
		t.Fatal("timed-out shutdown abandoned command owner")
	}
	select {
	case <-ownedDone:
		t.Fatal("cleanup completion published too early")
	default:
	}
	close(release)
	if err := facade.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-ownedDone
	for range events {
	}
	if executor.calls != 1 {
		t.Fatalf("executor calls = %d", executor.calls)
	}
}
