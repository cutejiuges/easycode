package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/subagent"
)

type controlledInvocation struct {
	settings domain.InferenceSettings
	history  domain.SemanticHistoryView
	input    string
	ctx      context.Context
	release  chan provider.StreamEvent
}

type controlledConversation struct {
	fixtureToolOutputs
	history        domain.SemanticHistoryView
	calls          chan controlledInvocation
	cancelObserved chan struct{}
	cancelRelease  <-chan struct{}
	active         atomic.Int32
	maxActive      atomic.Int32
}

func newControlledConversation() *controlledConversation {
	return &controlledConversation{calls: make(chan controlledInvocation, 16)}
}

func (*controlledConversation) Family() domain.ProviderFamily { return domain.ProviderOpenAI }

func (*controlledConversation) Capabilities() provider.Capabilities {
	return (&fakeConversation{}).Capabilities()
}

func (conversation *controlledConversation) ProjectHistory() domain.SemanticHistoryView {
	if conversation.history.Provider.Valid() {
		return conversation.history.Clone()
	}
	return domain.SemanticHistoryView{Provider: domain.ProviderOpenAI, Turns: make([]domain.SemanticTurn, 0)}
}

func (*controlledConversation) HistoryFootprint() (domain.NativeHistoryFootprint, error) {
	estimateValue, _ := domain.NewEstimatedTokenEstimate("byte_heuristic_v1", 0)
	return domain.NewNativeHistoryFootprint(domain.ProviderOpenAI, 0, estimateValue)
}

func (conversation *controlledConversation) Stream(ctx context.Context, input provider.TurnInput) (provider.StreamEvents, error) {
	active := conversation.active.Add(1)
	for {
		maximum := conversation.maxActive.Load()
		if active <= maximum || conversation.maxActive.CompareAndSwap(maximum, active) {
			break
		}
	}
	stream := make(chan provider.StreamEvent, 1)
	invocation := controlledInvocation{settings: input.InferenceSettings(), history: conversation.history.Clone(), input: conversation.history.Turns[len(conversation.history.Turns)-1].Messages[0].Text, ctx: ctx, release: make(chan provider.StreamEvent, 1)}
	conversation.calls <- invocation
	go func() {
		defer conversation.active.Add(-1)
		select {
		case event := <-invocation.release:
			stream <- event
		case <-ctx.Done():
			if conversation.cancelObserved != nil {
				select {
				case conversation.cancelObserved <- struct{}{}:
				default:
				}
			}
			if conversation.cancelRelease != nil {
				<-conversation.cancelRelease
			}
			event, err := provider.NewCancelledStreamEvent(ctx.Err())
			if err == nil {
				stream <- event
			}
		}
		close(stream)
	}()
	return testStreamEvents(stream), nil
}

func TestAgentLoopFIFOQueueCapacityDedupeAndDrain(t *testing.T) {
	conversation := newControlledConversation()
	config := testRuntimeConfig(t, &fakeJournal{})
	config.GenerateTurnID = sequentialTurnIDs()
	runtimeValue, err := newFixtureRuntime(conversation, config)
	requireNoError(t, err)
	loopConfig := DefaultAgentLoopConfig()
	loopConfig.MaxQueuedInputs = 2
	loopConfig.MaxQueuedBytes = 12
	loopConfig.RecentRequests = 4
	loop, err := NewAgentLoop(runtimeValue, loopConfig)
	requireNoError(t, err)
	loop.interactiveStopped = make(chan struct{})
	runDone := make(chan error, 1)
	go func() { runDone <- loop.Run(context.Background()) }()
	<-loop.Ready()
	collected := make(chan []protocol.ControlItem, 1)
	go func() { collected <- drainControlItems(loop.Outputs()) }()
	t.Cleanup(func() { _ = loop.Stop(context.Background()) })

	firstResult := submitLoopCommand(t, loop, "input-1", "first")
	if firstResult.Disposition() != protocol.CommandDispositionStarting {
		t.Fatalf("first disposition = %s", firstResult.Disposition())
	}
	firstCall := receiveInvocation(t, conversation.calls)
	watch, _ := protocol.NewWatchStatusCommand("watch")
	if result, err := loop.submit(t.Context(), watch, loop.interactiveStopped); err != nil || result.Disposition() != protocol.CommandDispositionWatching {
		t.Fatal("active observation failed", result, err)
	}
	secondResult := submitLoopCommand(t, loop, "input-2", "second")
	thirdResult := submitLoopCommand(t, loop, "input-3", "third3")
	if secondResult.Disposition() != protocol.CommandDispositionQueued || thirdResult.Disposition() != protocol.CommandDispositionQueued {
		t.Fatalf("queued dispositions = %s/%s", secondResult.Disposition(), thirdResult.Disposition())
	}
	duplicate := submitLoopCommand(t, loop, "input-2", "second")
	assertRejectedCode(t, duplicate, protocol.ControlErrorDuplicateRequest)
	overflow := submitLoopCommand(t, loop, "input-4", "x")
	assertRejectedCode(t, overflow, protocol.ControlErrorInputQueueFull)
	if err := loop.CloseInput(context.Background()); err != nil {
		t.Fatal(err)
	}
	late, _ := protocol.NewWatchStatusCommand("draining")
	rejected, err := loop.submit(t.Context(), late, loop.interactiveStopped)
	requireNoError(t, err)
	assertRejectedCode(t, rejected, protocol.ControlErrorSessionClosing)

	firstCall.release <- completedProviderEvent(t)
	secondCall := receiveInvocation(t, conversation.calls)
	secondCall.release <- completedProviderEvent(t)
	thirdCall := receiveInvocation(t, conversation.calls)
	thirdCall.release <- completedProviderEvent(t)
	if got := []string{firstCall.input, secondCall.input, thirdCall.input}; fmt.Sprint(got) != "[first second third3]" {
		t.Fatalf("provider input order = %v", got)
	}
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	items := <-collected
	assertTurnOrdering(t, items, []protocol.RequestID{"input-1", "input-2", "input-3"})
	for _, item := range items {
		if event, ok := item.ContextEvent(); ok && event.Kind == protocol.EventStatusUpdated {
			if update, err := protocol.DecodeStatusUpdated(event); err != nil || update.Effort.Active == nil {
				t.Fatal("queued handoff published a spurious idle state", err)
			}
		}
	}
	if conversation.maxActive.Load() != 1 || conversation.active.Load() != 0 {
		t.Fatalf("provider concurrency max=%d active=%d", conversation.maxActive.Load(), conversation.active.Load())
	}
}

func TestAgentLoopSerializesConcurrentIdleSubmissions(t *testing.T) {
	conversation := newControlledConversation()
	loop := newControlledAgentLoop(t, conversation, &fakeJournal{})
	runDone := startAgentLoop(t, loop)
	start := make(chan struct{})
	type concurrentResult struct {
		result protocol.CommandResult
		err    error
	}
	results := make(chan concurrentResult, 2)
	for index := 1; index <= 2; index++ {
		index := index
		command, err := protocol.NewSubmitInputCommand(protocol.RequestID(fmt.Sprintf("concurrent-%d", index)), fmt.Sprintf("input-%d", index))
		requireNoError(t, err)
		go func() {
			<-start
			result, submitErr := loop.Submit(context.Background(), command)
			results <- concurrentResult{result: result, err: submitErr}
		}()
	}
	close(start)
	firstResponse, secondResponse := <-results, <-results
	if firstResponse.err != nil || secondResponse.err != nil {
		t.Fatalf("concurrent Submit() errors = %v/%v", firstResponse.err, secondResponse.err)
	}
	starting, queued := 0, 0
	for _, result := range []protocol.CommandResult{firstResponse.result, secondResponse.result} {
		switch result.Disposition() {
		case protocol.CommandDispositionStarting:
			starting++
		case protocol.CommandDispositionQueued:
			queued++
		}
	}
	if starting != 1 || queued != 1 {
		t.Fatalf("concurrent dispositions: starting=%d queued=%d", starting, queued)
	}
	first := receiveInvocation(t, conversation.calls)
	if err := loop.CloseInput(context.Background()); err != nil {
		t.Fatal(err)
	}
	first.release <- completedProviderEvent(t)
	second := receiveInvocation(t, conversation.calls)
	second.release <- completedProviderEvent(t)
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	if first.input == second.input || conversation.maxActive.Load() != 1 {
		t.Fatalf("concurrent execution = %q/%q max=%d", first.input, second.input, conversation.maxActive.Load())
	}
}

func TestAgentLoopTargetedInterruptIsRaceSafe(t *testing.T) {
	conversation := newControlledConversation()
	cancelObserved := make(chan struct{}, 1)
	cancelRelease := make(chan struct{})
	conversation.cancelObserved = cancelObserved
	conversation.cancelRelease = cancelRelease
	loop := newControlledAgentLoop(t, conversation, &fakeJournal{})
	var interrupts int
	installProbes(t, loop.runtime, func(ctx context.Context, id domain.HookRunIdentity, _ domain.HookInput, budget time.Duration) domain.HookExecution {
		if ctx.Err() != nil || budget > time.Second {
			t.Error("interrupt did not use independent deadline")
		}
		interrupts++
		return probeSuccess(id)
	}, probeDeclaration(t, domain.HookInterrupt, false))
	runDone := startAgentLoop(t, loop)
	submitLoopCommand(t, loop, "interrupt-input-1", "first")
	firstCall := receiveInvocation(t, conversation.calls)
	started := receiveTurnEvent(t, loop.Outputs(), "interrupt-input-1", protocol.EventTurnStarted)
	submitLoopCommand(t, loop, "interrupt-input-2", "second")

	stale, _ := protocol.NewInterruptCommand("interrupt-stale", domain.TurnID("00000000-0099-7000-8000-000000000099"))
	staleResult, err := loop.Submit(context.Background(), stale)
	requireNoError(t, err)
	assertRejectedCode(t, staleResult, protocol.ControlErrorTurnMismatch)
	select {
	case <-firstCall.ctx.Done():
		t.Fatal("stale interrupt cancelled active turn")
	default:
	}

	valid, _ := protocol.NewInterruptCommand("interrupt-valid", started.TurnID)
	validResult, err := loop.Submit(context.Background(), valid)
	if err != nil || validResult.Disposition() != protocol.CommandDispositionInterrupting {
		t.Fatalf("valid interrupt = %#v, %v", validResult, err)
	}
	<-cancelObserved
	repeated, _ := protocol.NewInterruptCommand("interrupt-repeat", started.TurnID)
	repeatedResult, err := loop.Submit(context.Background(), repeated)
	if err != nil || repeatedResult.Disposition() != protocol.CommandDispositionInterrupting {
		t.Fatalf("repeated interrupt = %#v, %v", repeatedResult, err)
	}
	<-firstCall.ctx.Done()
	close(cancelRelease)
	secondCall := receiveInvocation(t, conversation.calls)
	secondStarted := receiveTurnEvent(t, loop.Outputs(), "interrupt-input-2", protocol.EventTurnStarted)
	if secondStarted.TurnID == started.TurnID {
		t.Fatal("follow-up reused turn ID")
	}
	staleAgain, _ := protocol.NewInterruptCommand("interrupt-old-target", started.TurnID)
	staleAgainResult, err := loop.Submit(context.Background(), staleAgain)
	requireNoError(t, err)
	assertRejectedCode(t, staleAgainResult, protocol.ControlErrorTurnMismatch)
	select {
	case <-secondCall.ctx.Done():
		t.Fatal("old target cancelled the new turn")
	default:
	}
	if err := loop.CloseInput(context.Background()); err != nil {
		t.Fatal(err)
	}
	secondCall.release <- completedProviderEvent(t)
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	items := drainControlItems(loop.Outputs())
	if interrupts != 1 {
		t.Fatal("expected one accepted interrupt", interrupts)
	}
	if terminalCount(items, "interrupt-input-2") != 1 || conversation.maxActive.Load() != 1 {
		t.Fatalf("terminal counts are invalid: %#v", items)
	}
}

func TestAgentLoopShutdownDiscardsQueueAndRetainsCleanupOwner(t *testing.T) {
	providerStarted := make(chan struct{})
	providerCancelled := make(chan struct{})
	releaseCleanup := make(chan struct{})
	var cancelOnce sync.Once
	conversation := &fakeConversation{stream: func(ctx context.Context, _ provider.TurnInput) (<-chan provider.StreamEvent, error) {
		stream := make(chan provider.StreamEvent, 1)
		close(providerStarted)
		go func() {
			<-ctx.Done()
			cancelOnce.Do(func() { close(providerCancelled) })
			<-releaseCleanup
			stream <- cancelledProviderEvent(t, ctx.Err())
			close(stream)
		}()
		return stream, nil
	}}
	loop := newControlledAgentLoop(t, conversation, &fakeJournal{})
	runDone := startAgentLoop(t, loop)
	submitLoopCommand(t, loop, "shutdown-input-1", "first")
	receiveTurnEvent(t, loop.Outputs(), "shutdown-input-1", protocol.EventTurnStarted)
	// TurnStarted 只证明 turn 已提交；必须等 Provider 进入 Stream 后才能验证其取消清理。
	<-providerStarted
	submitLoopCommand(t, loop, "shutdown-input-2", "second")
	shutdown, _ := protocol.NewShutdownCommand("shutdown-command")
	result, err := loop.Submit(context.Background(), shutdown)
	if err != nil || result.Disposition() != protocol.CommandDispositionClosing {
		t.Fatalf("shutdown result = %#v, %v", result, err)
	}
	repeatedShutdown, _ := protocol.NewShutdownCommand("shutdown-command-repeat")
	repeatedResult, err := loop.Submit(context.Background(), repeatedShutdown)
	if err != nil || repeatedResult.Disposition() != protocol.CommandDispositionClosing {
		t.Fatalf("repeated shutdown result = %#v, %v", repeatedResult, err)
	}
	<-providerCancelled

	waitContext, cancelWait := context.WithCancel(context.Background())
	cancelWait()
	if err := loop.Stop(waitContext); !errors.Is(err, context.Canceled) {
		t.Fatalf("timed-out Stop() error = %v", err)
	}
	select {
	case <-loop.Done():
		t.Fatal("owner exited before Provider cleanup")
	default:
	}
	close(releaseCleanup)
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
	items := drainControlItems(loop.Outputs())
	if !containsDiscard(items, "shutdown-input-2", protocol.ControlErrorSessionShutdown) {
		t.Fatalf("missing shutdown discard: %#v", items)
	}
	if terminalCount(items, "shutdown-input-1") != 1 || conversation.calls.Load() != 1 {
		t.Fatalf("shutdown terminal/calls = %d/%d", terminalCount(items, "shutdown-input-1"), conversation.calls.Load())
	}
}

func TestAgentLoopWaitsForProviderChannelCloseBeforeFollowUp(t *testing.T) {
	t.Parallel()
	firstStarted := make(chan struct{})
	firstCancelled := make(chan struct{})
	releaseFirstCleanup := make(chan struct{})
	firstDone := make(chan struct{})
	secondStarted := make(chan struct{})
	var calls atomic.Int32
	conversation := &fakeConversation{stream: func(ctx context.Context, _ provider.TurnInput) (<-chan provider.StreamEvent, error) {
		stream := make(chan provider.StreamEvent)
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			go func() {
				defer close(firstDone)
				defer close(stream)
				stream <- provider.StreamEvent{}
				<-ctx.Done()
				close(firstCancelled)
				<-releaseFirstCleanup
			}()
		case 2:
			close(secondStarted)
			completed := completedProviderEvent(t)
			go func() {
				stream <- completed
				close(stream)
			}()
		default:
			close(stream)
		}
		return stream, nil
	}}
	loop, err := NewAgentLoop(newTestRuntime(t, conversation, &fakeJournal{}), DefaultAgentLoopConfig())
	requireNoError(t, err)
	runDone := make(chan error, 1)
	go func() { runDone <- loop.Run(context.Background()) }()
	<-loop.Ready()

	firstCommand, _ := protocol.NewSubmitInputCommand("cleanup-first", "first")
	firstResult, err := loop.Submit(context.Background(), firstCommand)
	if err != nil || firstResult.Disposition() != protocol.CommandDispositionStarting {
		t.Fatalf("first submit = %#v, %v", firstResult, err)
	}
	<-firstStarted
	secondCommand, _ := protocol.NewSubmitInputCommand("cleanup-second", "second")
	secondResult, err := loop.Submit(context.Background(), secondCommand)
	if err != nil || secondResult.Disposition() != protocol.CommandDispositionQueued {
		t.Fatalf("second submit = %#v, %v", secondResult, err)
	}
	<-firstCancelled
	select {
	case <-secondStarted:
		t.Fatal("follow-up started before provider channel closed")
	default:
	}
	close(releaseFirstCleanup)
	<-firstDone
	<-secondStarted
	if err := loop.CloseInput(context.Background()); err != nil {
		t.Fatal(err)
	}
	for range loop.Outputs() {
	}
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
}

func newControlledAgentLoop(t *testing.T, conversation provider.Conversation, journal Journal) *AgentLoop {
	t.Helper()
	config := testRuntimeConfig(t, journal)
	config.GenerateTurnID = sequentialTurnIDs()
	runtimeValue, err := newFixtureRuntime(conversation, config)
	requireNoError(t, err)
	loop, err := NewAgentLoop(runtimeValue, DefaultAgentLoopConfig())
	requireNoError(t, err)
	return loop
}

func startAgentLoop(t *testing.T, loop *AgentLoop) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- loop.Run(context.Background()) }()
	<-loop.Ready()
	return done
}

func sequentialTurnIDs() TurnIDGenerator {
	var sequence atomic.Uint32
	return func() (domain.TurnID, error) {
		value := sequence.Add(1)
		return domain.TurnID(fmt.Sprintf("00000000-%04x-7000-8000-%012x", value, value)), nil
	}
}

func submitLoopCommand(t *testing.T, loop *AgentLoop, requestID protocol.RequestID, text string) protocol.CommandResult {
	t.Helper()
	command, err := protocol.NewSubmitInputCommand(requestID, text)
	requireNoError(t, err)
	result, err := loop.Submit(context.Background(), command)
	requireNoError(t, err)
	return result
}

func assertRejectedCode(t *testing.T, result protocol.CommandResult, want protocol.ControlErrorCode) {
	t.Helper()
	summary, ok := result.Error()
	if result.Status() != protocol.CommandStatusRejected || !ok || summary.Code() != want {
		t.Fatalf("rejection = %#v/%#v, want %s", result, summary, want)
	}
}

func receiveInvocation(t *testing.T, calls <-chan controlledInvocation) controlledInvocation {
	t.Helper()
	select {
	case invocation := <-calls:
		return invocation
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Provider invocation")
		return controlledInvocation{}
	}
}

func completedProviderEvent(t *testing.T) provider.StreamEvent {
	t.Helper()
	return completedProviderEventWithSample(t, newPreparedSample(t, func() {}))
}

func receiveTurnEvent(t *testing.T, outputs <-chan protocol.ControlItem, requestID protocol.RequestID, kind protocol.EventKind) protocol.Event {
	t.Helper()
	for {
		select {
		case item, open := <-outputs:
			if !open {
				t.Fatal("control output closed before expected event")
			}
			event, ok := item.TurnEvent()
			if ok && item.RequestID() == requestID && event.Kind == kind {
				return event
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %s/%s", requestID, kind)
		}
	}
}

func drainControlItems(outputs <-chan protocol.ControlItem) []protocol.ControlItem {
	var items []protocol.ControlItem
	for item := range outputs {
		items = append(items, item)
	}
	return items
}

func assertTurnOrdering(t *testing.T, items []protocol.ControlItem, inputs []protocol.RequestID) {
	t.Helper()
	position := make(map[protocol.RequestID]map[protocol.EventKind]int, len(inputs))
	for index, item := range items {
		event, ok := item.TurnEvent()
		if !ok {
			continue
		}
		if position[item.RequestID()] == nil {
			position[item.RequestID()] = make(map[protocol.EventKind]int)
		}
		position[item.RequestID()][event.Kind] = index
	}
	for index, input := range inputs {
		started, hasStarted := position[input][protocol.EventTurnStarted]
		terminal, completed := position[input][protocol.EventTurnCompleted]
		if !completed {
			terminal, completed = position[input][protocol.EventTurnFailed]
		}
		if !hasStarted || !completed || started >= terminal {
			t.Fatalf("invalid lifecycle for %s: %#v", input, position[input])
		}
		if index > 0 {
			previous := inputs[index-1]
			previousTerminal := position[previous][protocol.EventTurnCompleted]
			if failed, ok := position[previous][protocol.EventTurnFailed]; ok {
				previousTerminal = failed
			}
			if previousTerminal >= started {
				t.Fatalf("%s started before %s terminal", input, previous)
			}
		}
	}
}

func containsDiscard(items []protocol.ControlItem, requestID protocol.RequestID, code protocol.ControlErrorCode) bool {
	for _, item := range items {
		summary, ok := item.DiscardError()
		if ok && item.RequestID() == requestID && summary.Code() == code {
			return true
		}
	}
	return false
}

func terminalCount(items []protocol.ControlItem, requestID protocol.RequestID) int {
	count := 0
	for _, item := range items {
		event, ok := item.TurnEvent()
		if ok && item.RequestID() == requestID && (event.Kind == protocol.EventTurnCompleted || event.Kind == protocol.EventTurnFailed) {
			count++
		}
	}
	return count
}

// ProjectAssistantSample 在不模拟原生采样的测试替身中明确失败，不猜测展示列表。
func (*controlledConversation) ProjectAssistantSample(domain.AssistantSampleReference) (domain.AssistantSampleText, error) {
	return domain.AssistantSampleText{}, domain.HookConfigInvalid
}

// 用恢复的写入接纳点和真实循环就绪信号覆盖接管竞争，不依赖调度时序。
func TestRuntimeControlCoversRecoveryIdleAndRetirement(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	j := &fakeJournal{}
	loop := newControlledAgentLoop(t, newControlledConversation(), j)
	r := loop.runtime
	reject := func() {
		t.Helper()
		host := NewChatSession(r)
		if err := host.StartInteractive(ctx); err == nil || ctx.Err() != nil || !signalClosed(host.Done()) || signalClosed(host.loop.Ready()) || !signalClosed(host.loop.Done()) {
			t.Fatal("competing host failed to retire", err)
		}
		draft, _ := domain.NewLiteralInputDraft("unadmitted")
		if _, err := host.Append(ctx, draft); err == nil {
			t.Fatal("competing host admitted input")
		}
		host.MarkHookExit()
		if _, open := <-host.loop.Outputs(); open {
			t.Fatal("competing host published output")
		}
	}
	plan, err := session.NewToolRecoveryPlan(runtimeTurnID, 1, nil, session.ToolOutputsPaired)
	requireNoError(t, err)
	j.hook = func([]session.RecordDraft) { reject() }
	requireNoError(t, r.ReconcileToolTurn(ctx, plan))
	j.hook = nil
	if r.skillInstallation.started {
		t.Fatal("failed host froze input sources during recovery")
	}
	done := startAgentLoop(t, loop)
	r.ActivateHooks()
	r.approvals.writeGrant.Store(true)
	reject()
	if !r.retireHooks("resume") {
		t.Fatal("failed host claimed retirement")
	}
	if loop.Run(ctx) == nil || r.ReconcileToolTurn(ctx, plan) == nil || r.InstallSessionStartSource(domain.SessionStartResume) == nil || j.calls != 1 || !r.approvals.writeGrant.Load() {
		t.Fatal("idle control lost")
	}
	requireNoError(t, loop.CloseInput(ctx))
	requireNoError(t, <-done)
	reject()
	if r.approvals.writeGrant.Load() {
		t.Fatal("owner failed to clear grants")
	}
}

func TestHostCancellationDuringPrefixSelection(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loop := newControlledAgentLoop(t, newControlledConversation(), &fakeJournal{})
	state := newAgentLoopRunState(ctx, loop)
	state.enqueueInput(queuedInput{value: runtimeInputs("pending")[0], automatic: true, requestID: "queued"})
	loop.runtime.userInputCommitted = func(input domain.UserInput) (protocol.Event, error) {
		cancel()
		return protocol.NewUserInputCommitted(input)
	}
	state.startNext(ctx)
	if state.active != nil || state.queuedBytes != 0 || len(loop.outputs) != 1 {
		t.Fatal("cancelled input was claimed or not settled")
	}
	if status, ok := (<-loop.outputs).InputStatus(); !ok || status.Reason() != protocol.InputReasonShutdown {
		t.Fatal("cancelled input was not returned for shutdown")
	}
}

// 直接推进单一控制循环，区分提交取消、宿主退役、目标消失与整轮中断。
func TestAgentLoopForegroundStop(t *testing.T) {
	r := newTestRuntime(t, &fakeConversation{}, &fakeJournal{})
	loop, err := NewAgentLoop(r, DefaultAgentLoopConfig())
	requireNoError(t, err)
	state := newAgentLoopRunState(t.Context(), loop)
	state.recent = newRecentRequestLedger(1)
	host := make(chan struct{})
	loop.interactiveStopped = host
	child, _ := domain.GenerateThreadID()
	target := protocol.ForegroundTarget{Session: r.sessionID, Parent: r.threadID, Turn: runtimeTurnID, Invocation: string(runtimeTurnID), Child: child}
	cmd, _ := protocol.NewStopForegroundSubagentCommand("foreign", target)
	if _, err = loop.Submit(t.Context(), cmd); !errors.Is(err, &fault.Error{Code: fault.CodeInvalidInput}) {
		t.Fatal("accepted unbound control")
	}
	var revoked <-chan struct{}
	try := func(id protocol.RequestID, want protocol.ControlErrorCode) {
		t.Helper()
		command, err := protocol.NewStopForegroundSubagentCommand(id, target)
		requireNoError(t, err)
		req := loopCommandRequest{command: command, hostStopped: host, cancelled: revoked, result: make(chan loopCommandResponse, 1)}
		state.handleCommand(t.Context(), req)
		got := <-req.result
		if len(state.outstanding) != 0 {
			t.Fatal("leaked request")
		}
		if revoked != nil {
			if !errors.Is(got.err, &fault.Error{Code: fault.CodeUserCancelled}) || len(loop.outputs) != 0 {
				t.Fatal("revoked request reached controls")
			}
			return
		}
		requireNoError(t, got.err)
		item := <-loop.outputs
		if result, ok := item.CommandResult(); !ok || result != got.result || result.RequestID() != id {
			t.Fatal("wrong reply")
		}
		if want != "" {
			assertRejectedCode(t, got.result, want)
		} else if got.result.Disposition() != protocol.CommandDispositionStopping {
			t.Fatal("not accepted")
		}
	}
	state.active = &activeLoopTurn{}
	try("early", protocol.ControlErrorNoActiveTurn)
	state.active.turnID = target.Turn
	try("disabled", protocol.ControlErrorSubagentMismatch)
	target.Parent, _ = domain.GenerateThreadID()
	try("branch", protocol.ControlErrorTurnMismatch)
	target.Parent = r.threadID
	state.resumePermit = &ResumePermit{}
	try("busy", protocol.ControlErrorSessionBusy)
	state.resumePermit = nil
	r.tree = subagent.NewTree(r.threadID)
	slot := r.tree.Reserve(&subagent.Turn{}, r.threadID, time.Now(), subagent.Position{Ready: 1, Child: child})[0]
	defer slot.Release()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	seal := make(chan struct{})
	if !slot.Confirm(seal, subagent.ExecutionControl{Invocation: target.Invocation, Cancel: cancel, Done: ctx.Done()}) {
		t.Fatal("missing reservation")
	}
	expired := make(chan struct{})
	close(expired)
	revoked = expired
	try("revoked", "")
	revoked = nil
	if ctx.Err() != nil {
		t.Fatal("revocation stopped child")
	}
	try("once", "")
	if ctx.Err() == nil || state.active.worker.cancelRequested || state.active.stopping {
		t.Fatal("incorrect cancellation scope")
	}
	try("once", protocol.ControlErrorDuplicateRequest)
	try("again", protocol.ControlErrorSubagentMismatch)
	try("once", protocol.ControlErrorSubagentMismatch)
	close(seal)
	try("sealed", protocol.ControlErrorSessionFailed)
	state.active.worker.cancelRequested = true
	try("parent", protocol.ControlErrorNoActiveTurn)
	r.blockExecution()
	try("failed", protocol.ControlErrorSessionFailed)
	close(host)
	try("retired", protocol.ControlErrorSessionClosing)
}
