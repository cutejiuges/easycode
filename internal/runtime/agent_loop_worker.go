package runtime

import (
	"context"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// loopWorker 把一次操作交给会话循环等待，关闭顺序与具体操作无关。
type loopWorker struct {
	cancelRequested bool
	cancel          context.CancelFunc
	events          <-chan runtimePublication
	finished        <-chan error
}

// operation 固定 worker 的模型设置和出口。自动压缩沿用所属回合的设置。
type operation struct {
	catalog  tool.CatalogSnapshot
	session  *Runtime
	profile  contextplan.ProviderProfile
	emit     Emitter
	publish  func(runtimePublication)
	progress chan<- runtimePublication
}

// tryProgress 只用于可丢弃的快照。各段均为单一发送者，已有待交付项时
// 不再积压过期快照，也不让进度等待宿主读取而挡住取消或后续终态。
func tryProgress[T runtimePublication | protocol.ControlItem | protocol.Event](out chan<- T, value T) {
	if len(out) != 0 {
		return
	}
	select {
	case out <- value:
	default:
	}
}

func startLoopWorker(ctx context.Context, runtime *Runtime, profile contextplan.ProviderProfile, run func(context.Context, *operation) error) loopWorker {
	operationCtx, cancel := context.WithCancel(ctx)
	events := make(chan runtimePublication)
	finished := make(chan error, 1)
	release := runtime.agents.gate.register(&runtime.agents.gate.worker, cancel)
	catalog, captureErr := runtime.captureCatalog(profile)
	go func() {
		op := operation{session: runtime, profile: profile, catalog: catalog, progress: events,
			publish: func(publication runtimePublication) { events <- publication },
			emit: func(event protocol.Event) {
				publication := runtime.publishContext(profile, event)
				if event.Kind == protocol.EventAgentProgress || event.Kind == protocol.EventMCPCallProgress {
					tryProgress(events, publication)
					return
				}
				events <- publication
			},
		}
		err := captureErr
		if err == nil {
			err = run(operationCtx, &op)
		}
		release()
		close(events)
		finished <- err
		close(finished)
	}()
	return loopWorker{cancel: cancel, events: events, finished: finished}
}

func (worker *loopWorker) requestCancel() bool {
	if worker.cancelRequested {
		return false
	}
	worker.cancelRequested = true
	worker.cancel()
	return true
}

func (worker *loopWorker) finish(open bool) bool {
	worker.finished = nil
	if open {
		worker.cancel()
	}
	return open
}

type activeLoopTurn struct {
	progress           agentProgressWindow
	profile            contextplan.ProviderProfile
	selectionRevision  uint64
	autoCompactionSeen bool
	compactionID       domain.CompactionID
	compactionScope    domain.CompactionScope
	compactionPhase    loopCompactionPresentation
	claim              []queuedInput
	inputControl       *loopInputControl
	stopping           bool
	requestID          protocol.RequestID
	worker             loopWorker
	turnID             domain.TurnID
	terminalSeen       bool
	completed          bool
	lastSample         domain.AssistantSampleReference
}

func (state *agentLoopRunState) startTurn(ctx context.Context, inputs []queuedInput) *activeLoopTurn {
	profile, revision := state.selectedProfile, state.selectionRevision
	control := &loopInputControl{loop: state.loop, reply: make(chan []domain.UserInput, 1), resolved: make(chan bool, 1)}
	runtime := state.loop.runtime
	values := queuedDomainInputs(inputs)
	worker := startLoopWorker(ctx, runtime, profile, func(ctx context.Context, op *operation) error {
		return op.runTurn(ctx, values, control)
	})
	return &activeLoopTurn{profile: profile, selectionRevision: revision, requestID: inputs[0].requestID, claim: inputs, inputControl: control, worker: worker}
}

func (state *agentLoopRunState) startNext(ctx context.Context) {
	if state.active != nil || state.compaction != nil || len(state.queue) == 0 || state.mode == loopModeClosing {
		return
	}
	// worker 完成与宿主取消可能同时可读。排空只允许已接纳输入继续，取消则不再领取。
	if ctx.Err() != nil || state.hostClosed(state.loop.interactiveStopped) {
		state.handleContextDone(ctx)
		return
	}
	count := state.prefixSize(domain.TurnID(state.queue[0].value.ID()), 0, true)
	if count != 0 {
		state.revokeNotice()
		state.refreshContextSnapshot()
	}
	// 编码和窗口投影期间输入仍在队列中。领取前最后一次判定宿主是否已关闭。
	if ctx.Err() != nil || state.hostClosed(state.loop.interactiveStopped) {
		state.handleContextDone(ctx)
		return
	}
	if count == 0 {
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
		return
	}
	state.active = state.startTurn(ctx, state.takePrefix(count))
}

func (state *agentLoopRunState) activeChannels() (<-chan runtimePublication, <-chan error, <-chan time.Time) {
	if state.active == nil {
		return nil, nil, nil
	}
	return state.active.worker.events, state.active.worker.finished, state.active.progress.due
}

func (state *agentLoopRunState) cancelActive() {
	if state.compaction != nil {
		if state.compaction.fork != nil {
			state.compaction.fork.stop()
		}
		state.compaction.worker.requestCancel()
	}
	state.cancelActiveTurn()
}

func (state *agentLoopRunState) cancelActiveTurn() {
	if state.active != nil && state.active.worker.requestCancel() {
		state.active.progress.clear()
		if state.active.turnID.Valid() {
			state.loop.runtime.commands.cancelTurn(state.active.turnID)
		}
		state.status.dirty = true
		state.revokeNotice()
		state.loop.runtime.interruptToolApproval(state.active.turnID)
	}
}

func (state *agentLoopRunState) handleTurnEvent(publication runtimePublication, open bool) {
	event := publication.event
	if !open {
		state.active.progress.clear()
		state.active.worker.events = nil
		return
	}
	if publication.cacheOnly {
		state.cacheSnapshot = publication.cacheSnapshot
		return
	}
	item, err := protocol.NewCorrelatedTurnItem(state.active.requestID, event)
	if event.CompactionID.Valid() {
		item, err = state.correlateCompactionEvent(state.active.requestID, event)
		if err == nil {
			err = state.active.acceptCompactionEvent(publication)
		}
	}
	if err != nil {
		state.runErr = fault.New(fault.CodeTurnFailed, "runtime emitted an invalid control event")
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
		state.cancelActive()
		return
	}
	// 采样交接可能阻塞在停止命令之前。控制循环已受理停止时，只丢弃尚未交付的草稿。
	if event.Kind == protocol.EventPatchDraftUpdated && state.active.worker.cancelRequested {
		return
	}
	if !protocol.IsTransientPresentation(event.Kind) {
		state.installPublication(publication)
	}
	if event.Kind == protocol.EventTurnStarted {
		state.lastIdle = ""
		state.active.turnID = event.TurnID
	}
	if event.Kind == protocol.EventTurnCompleted || event.Kind == protocol.EventTurnFailed {
		state.lastIdle = event.TurnID
		state.active.terminalSeen = true
		state.active.completed = event.Kind == protocol.EventTurnCompleted
	}
	if event.Kind == protocol.EventTranscriptCommitted && state.active.profile.WorkMode() == domain.WorkModePlan {
		if commit, err := protocol.DecodeTranscriptCommitted(event); err == nil && commit.Sample != nil {
			state.active.lastSample = domain.AssistantSampleReference{TurnID: event.TurnID, SampleIndex: commit.Sample.SampleIndex}
		}
	}
	switch event.Kind {
	case protocol.EventAgentProgress:
		if state.active.worker.cancelRequested || state.loop.runtime.executionUnavailable() {
			state.active.progress.clear()
		} else if p, err := protocol.DecodeAgentProgress(event); err == nil {
			state.active.progress.update(p, item, state.loop.outputs, time.Now())
		}
		return
	case protocol.EventToolTerminal:
		if state.active.progress.hasEntries() {
			if a, err := protocol.DecodeToolActivity(event); err == nil && a.Tool == protocol.ToolAgent {
				state.active.progress.finish(a.InvocationID)
			}
		}
	case protocol.EventTurnFailed, protocol.EventTurnCompleted:
		state.active.progress.clear()
	}
	state.loop.outputs <- item
	if event.Kind == protocol.EventTurnStarted {
		for _, input := range state.active.claim {
			state.emitInputStatus(input, event.TurnID, protocol.InputClaimed, "")
		}
	}
}

func (state *agentLoopRunState) handleTurnFinished(workerErr error, open bool) {
	if !state.active.worker.finish(open) {
		return
	}
	if workerErr != nil && state.active.autoCompactionSeen {
		state.returnAutomatic(protocol.InputReasonFailed)
	}
	if !state.active.terminalSeen && state.runErr == nil {
		state.runErr = fault.New(fault.CodeTurnFailed, "runtime turn ended without a terminal event")
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
	}
	if state.loop.runtime.executionUnavailable() {
		if state.runErr == nil {
			state.runErr = fault.New(fault.CodeSessionWrite, "session cannot continue")
		}
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
	}
	for _, input := range state.active.claim {
		state.emitInputStatus(input, state.active.turnID, protocol.InputReturned, protocol.InputReasonFailed)
		state.releaseClaimedInput(input)
	}
	state.active.claim = nil
	finished := state.active
	state.completeRequest(finished.requestID)
	state.active = nil
	state.refreshContextSnapshot()
	if workerErr == nil {
		state.offerPlanReview(finished)
	}
}
