package runtime

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

func readStatusUpdate(t *testing.T, ctx context.Context, host *ChatSession) protocol.StatusUpdatePayload {
	t.Helper()
	for {
		item := receivePlanControl(t, ctx, host)
		event, ok := item.ContextEvent()
		if !ok || event.Kind != protocol.EventStatusUpdated {
			continue
		}
		if item.RequestID() != "watch" {
			t.Fatal("status update changed observation identity")
		}
		update, err := protocol.DecodeStatusUpdated(event)
		requireNoError(t, err)
		return update
	}
}

func readThreadStatus(t *testing.T, ctx context.Context, host *ChatSession, id protocol.RequestID) protocol.StatusSnapshotPayload {
	t.Helper()
	result, err := host.QueryStatus(ctx, id)
	if err != nil || result.Disposition() != protocol.CommandDispositionQueried {
		t.Fatal("status admission failed", result, err)
	}
	for {
		item := receivePlanControl(t, ctx, host)
		if item.RequestID() != id {
			continue
		}
		if ack, ok := item.CommandResult(); !ok || ack != result {
			t.Fatal("missing status receipt before snapshot")
		}
		snapshot := receivePlanControl(t, ctx, host)
		event, ok := snapshot.ContextEvent()
		payload, err := protocol.DecodeStatusSnapshot(event)
		if !ok || snapshot.RequestID() != id || err != nil {
			t.Fatal("status snapshot correlation failed", err)
		}
		return payload
	}
}

func TestStatusQueryKeepsUsageAndWindowAtOnePublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	var projections atomic.Int32
	var recovered atomic.Bool
	// 在独立缓存通知之后阻塞窗口计算，随后模拟估算失败。
	sample := newPreparedSample(t, func() {})
	c := &fakeConversation{stream: fixedStream(completedProviderEventWithSample(t, sample))}
	c.footprint = func() (domain.NativeHistoryFootprint, error) {
		if !sample.Finalized() {
			return (&fakeConversation{}).HistoryFootprint()
		}
		if recovered.Load() {
			unknown, _ := domain.NewUnknownTokenEstimate("byte_heuristic_v1")
			return domain.NewNativeHistoryFootprint(domain.ProviderOpenAI, 0, unknown)
		}
		if projections.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return domain.NativeHistoryFootprint{}, errors.New("window unavailable")
	}
	journal := &fakeJournal{}
	config := testRuntimeConfig(t, journal)
	settings, _ := domain.NewOpenAIInference("", "", 8000)
	config.ContextProfile, _ = config.ContextProfile.WithInferenceSettings(settings)
	config.ContextBudget, _ = contextplan.NewBudget(100000, 8000, 2000)
	r, err := newFixtureRuntime(c, config)
	requireNoError(t, err)
	host := NewChatSession(r)
	requireNoError(t, host.StartInteractive(ctx))
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	input, _ := domain.NewLiteralInputDraft("status")
	turn, err := host.Append(ctx, input)
	requireNoError(t, err)
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("missing publication barrier")
	}
	before := len(journal.snapshot())
	choice, _ := domain.NewExplicitEffortChoice("high")
	_, err = host.SetEffort(ctx, "select", choice)
	requireNoError(t, err)
	got := readThreadStatus(t, ctx, host, "pending")
	if got.Window == nil || got.Usage.Samples.Count != 0 || !got.Effort.Pending ||
		got.Effort.Active == nil || got.Effort.Selected.Value != "high" || projections.Load() != 1 {
		t.Fatal("query mixed an unpublished sample with the previous window or replanned")
	}
	// 登记短调用结束且窗口已继续推进时，首份仍须对应接纳时的视图。
	registration, stopRegistration := context.WithCancel(ctx)
	result, err := host.WatchStatus(registration, "watch")
	stopRegistration()
	requireNoError(t, err)
	close(release)
	if ack, ok := receivePlanControl(t, ctx, host).CommandResult(); !ok || ack != result || ack.Disposition() != protocol.CommandDispositionWatching {
		t.Fatal("watching receipt did not precede the first update")
	}
	first := readStatusUpdate(t, ctx, host)
	if !reflect.DeepEqual(first.Window, got.Window) || !reflect.DeepEqual(first.Effort, got.Effort) || first.Model != got.Model || first.WorkMode != got.WorkMode {
		t.Fatal("first update differed from the last complete publication")
	}
	receiveTurnEvent(t, host.Outputs(), turn.RequestID(), protocol.EventTurnCompleted)
	for {
		update := readStatusUpdate(t, ctx, host)
		if update.Window != nil || update.Effort.Selected.Value != "high" {
			t.Fatal("failed window retained stale numbers or lost effort")
		}
		if update.Effort.Active == nil {
			break
		}
	}
	got = readThreadStatus(t, ctx, host, "finished")
	if got.Window != nil || got.Usage.Samples.Count != 1 || c.calls.Load() != 1 || len(journal.snapshot()) != before {
		t.Fatal("failed window hid usage or query produced side effects")
	}
	recovered.Store(true)
	_, err = host.SetWorkMode(ctx, "plan", domain.WorkModePlan)
	requireNoError(t, err)
	if update := readStatusUpdate(t, ctx, host); update.Window == nil || update.WorkMode != domain.WorkModePlan ||
		update.Window.Window != 100000 || update.Window.Total.State != domain.TokenEstimateUnknown || update.Window.Total.Tokens != nil {
		t.Fatal("mode switch lost the configured window or reused an obsolete estimate", update)
	}
	cmd, _ := protocol.NewQueryStatusCommand("foreign")
	watch, _ := protocol.NewWatchStatusCommand("foreign")
	for _, other := range []<-chan struct{}{nil, make(chan struct{})} {
		if _, err := host.loop.submit(ctx, cmd, other); fault.Project(err).Code != fault.CodeInvalidInput {
			t.Fatal("non-owner status query admitted")
		}
		if _, err := host.loop.submit(ctx, watch, other); fault.Project(err).Code != fault.CodeInvalidInput {
			t.Fatal("non-owner status watch admitted")
		}
	}
	duplicate, err := host.QueryStatus(ctx, "finished")
	requireNoError(t, err)
	assertRejectedCode(t, duplicate, protocol.ControlErrorDuplicateRequest)
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := host.QueryStatus(cancelled, "cancelled"); fault.Project(err).Code != fault.CodeUserCancelled {
		t.Fatal("cancelled status query admitted")
	}
	requireNoError(t, host.Shutdown(ctx))
	if _, err := host.QueryStatus(ctx, "closed"); err == nil {
		t.Fatal("query survived shutdown")
	}
}

func TestStatusWatchConvergesAfterBackpressure(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	loop := newControlledAgentLoop(t, newControlledConversation(), &fakeJournal{})
	loop.config.RecentRequests = 1
	loop.interactiveStopped = make(chan struct{})
	loop.outputs = make(chan protocol.ControlItem, 2)
	go func() { _ = loop.Run(ctx) }()
	defer func() {
		cancel()
		for range loop.outputs {
		}
		<-loop.Done()
	}()
	<-loop.Ready()
	submit := func(command protocol.Command, err error) protocol.CommandResult {
		t.Helper()
		requireNoError(t, err)
		result, err := loop.submit(ctx, command, loop.interactiveStopped)
		requireNoError(t, err)
		return result
	}
	readPair := func(result protocol.CommandResult, kind protocol.EventKind) {
		t.Helper()
		if ack, ok := (<-loop.outputs).CommandResult(); !ok || ack != result {
			t.Fatal("required receipt was overtaken")
		}
		item := <-loop.outputs
		if event, ok := item.ContextEvent(); !ok || event.Kind != kind || item.RequestID() != result.RequestID() {
			t.Fatal("missing correlated snapshot", kind)
		}
	}
	readPair(submit(protocol.NewWatchStatusCommand("watch")), protocol.EventStatusUpdated)
	for _, id := range []protocol.RequestID{"one", "two"} {
		readPair(submit(protocol.NewQueryStatusCommand(id)), protocol.EventStatusSnapshot)
	}
	assertRejectedCode(t, submit(protocol.NewQueryStatusCommand("watch")), protocol.ControlErrorDuplicateRequest)
	assertRejectedCode(t, submit(protocol.NewWatchStatusCommand("other")), protocol.ControlErrorSessionBusy)
	<-loop.outputs
	<-loop.outputs

	// 两个槽恰好容纳一组必达消息。确认 owner 已收到下一个命令再腾出空间，刷新只能合并。
	previous := submit(protocol.NewSetEffortCommand("auto", domain.NewAutomaticEffortChoice()))
	for _, level := range []domain.EffortLevel{"high", "low"} {
		choice, _ := domain.NewExplicitEffortChoice(level)
		command, _ := protocol.NewSetEffortCommand(protocol.RequestID(level), choice)
		request := loopCommandRequest{command: command, result: make(chan loopCommandResponse, 1)}
		select {
		case loop.requests <- request:
		case <-ctx.Done():
			t.Fatal("pending update blocked command admission")
		}
		readPair(previous, protocol.EventEffortSnapshot)
		previous = (<-request.result).result
	}
	readPair(previous, protocol.EventEffortSnapshot)
	select {
	case item := <-loop.outputs:
		event, _ := item.ContextEvent()
		got, err := protocol.DecodeStatusUpdated(event)
		if err != nil || item.RequestID() != "watch" || got.Effort.Selected.Value != "low" {
			t.Fatal("observation did not converge on the final selection", got, err)
		}
	case <-ctx.Done():
		t.Fatal("observation did not resume after backpressure cleared")
	}
}

// 在两次确定的 worker 发布之间检查待发值，保持输出端不接收被动刷新。
func pendingStatus(t *testing.T, state *agentLoopRunState) protocol.StatusUpdatePayload {
	t.Helper()
	requireNoError(t, state.runErr)
	requireNoError(t, state.prepareStatus())
	if state.status.send == nil {
		t.Fatal("changed status was not scheduled for delivery")
	}
	event, _ := state.status.pending.ContextEvent()
	view, err := protocol.DecodeStatusUpdated(event)
	requireNoError(t, err)
	return view
}

func TestStatusWatchRestoresIdenticalIdleAfterEarlyFailure(t *testing.T) {
	loop := newControlledAgentLoop(t, newControlledConversation(), &fakeJournal{})
	state := newAgentLoopRunState(t.Context(), loop)
	state.refreshContextSnapshot()
	command, _ := protocol.NewWatchStatusCommand("watch")
	state.handleCommand(t.Context(), loopCommandRequest{command: command, result: make(chan loopCommandResponse, 1)})
	<-loop.outputs
	event, _ := (<-loop.outputs).ContextEvent()
	initial, err := protocol.DecodeStatusUpdated(event)
	requireNoError(t, err)
	state.refreshContextSnapshot()
	requireNoError(t, state.prepareStatus())
	if state.status.send != nil {
		t.Fatal("equivalent window with fresh storage produced a duplicate update")
	}
	state.active = &activeLoopTurn{profile: state.selectedProfile, requestID: "start", worker: loopWorker{cancel: func() {}}}
	failed, _ := protocol.NewTurnFailed("turn_failed", "input not committed", false)
	state.handleTurnEvent(loop.runtime.publishContext(state.selectedProfile, loop.runtime.decorate(failed, runtimeTurnID)), true)
	if active := pendingStatus(t, state).Effort.Active; active == nil || active.RequestID() != "start" || active.Phase() != "finishing" {
		t.Fatal("failure before input commitment lost its active identity")
	}
	state.handleTurnFinished(errors.New("failed"), true)
	if final := pendingStatus(t, state); !reflect.DeepEqual(initial, final) {
		t.Fatal("cleanup did not replace the unsent finishing update with the original idle state")
	}
}
