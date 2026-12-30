package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

type recentRequestLedger struct {
	capacity int
	order    []protocol.RequestID
	entries  map[protocol.RequestID]struct{}
}

func newRecentRequestLedger(capacity int) recentRequestLedger {
	return recentRequestLedger{capacity: capacity, order: make([]protocol.RequestID, 0, capacity), entries: make(map[protocol.RequestID]struct{}, capacity)}
}

func (ledger *recentRequestLedger) contains(requestID protocol.RequestID) bool {
	_, ok := ledger.entries[requestID]
	return ok
}

func (ledger *recentRequestLedger) add(requestID protocol.RequestID) {
	if ledger.contains(requestID) {
		return
	}
	if len(ledger.order) == ledger.capacity {
		delete(ledger.entries, ledger.order[0])
		copy(ledger.order, ledger.order[1:])
		ledger.order = ledger.order[:len(ledger.order)-1]
	}
	ledger.order = append(ledger.order, requestID)
	ledger.entries[requestID] = struct{}{}
}

func (state *agentLoopRunState) completeRequest(requestID protocol.RequestID) {
	delete(state.outstanding, requestID)
	state.recent.add(requestID)
}

// finishQuery 在关联项构造成功后才接纳只读查询，保证回执先于对应快照。
func (state *agentLoopRunState) finishQuery(request loopCommandRequest, snapshot protocol.ControlItem, snapshotErr error) {
	result, err := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionQueried)
	if snapshotErr != nil || err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	state.emitResult(request, result)
	state.loop.outputs <- snapshot
	state.completeRequest(request.command.RequestID())
}

func (state *agentLoopRunState) emitResult(request loopCommandRequest, result protocol.CommandResult) {
	item, err := protocol.NewCommandResultItem(result)
	if err != nil {
		request.result <- loopCommandResponse{err: fault.New(fault.CodeTurnFailed, "command result is invalid")}
		return
	}
	state.emitResultItem(request, item)
}

// emitResultItem 复用接纳前已校验的回执，先进入控制流再结束提交调用。
func (state *agentLoopRunState) emitResultItem(request loopCommandRequest, item protocol.ControlItem) {
	result, _ := item.CommandResult()
	state.loop.outputs <- item
	request.result <- loopCommandResponse{result: result}
}

func (state *agentLoopRunState) reject(request loopCommandRequest, code protocol.ControlErrorCode, complete bool) {
	result, err := protocol.NewRejectedCommandResult(request.command, code)
	if err != nil {
		request.result <- loopCommandResponse{err: fault.New(fault.CodeTurnFailed, "command rejection is invalid")}
		return
	}
	state.emitResult(request, result)
	if complete {
		state.completeRequest(request.command.RequestID())
	}
}

// handleCommand 串行登记请求，再按关闭、交接和输入预检的顺序决定是否分派。
func (state *agentLoopRunState) handleCommand(ctx context.Context, request loopCommandRequest) {
	requestID := request.command.RequestID()
	if _, duplicate := state.outstanding[requestID]; duplicate || state.recent.contains(requestID) {
		state.reject(request, protocol.ControlErrorDuplicateRequest, false)
		return
	}
	state.outstanding[requestID] = struct{}{}

	if state.mode == loopModeClosing {
		if request.command.Kind() == protocol.CommandShutdown {
			result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionClosing)
			state.emitResult(request, result)
			state.completeRequest(requestID)
		} else {
			state.reject(request, protocol.ControlErrorSessionClosing, true)
		}
		return
	}
	if state.mode == loopModeDraining {
		state.reject(request, protocol.ControlErrorSessionClosing, true)
		return
	}
	if state.resumePermit != nil && !allowsCommandDuringResume(request.command.Kind()) && !request.controlsHooks(state.resumePermit) && !request.controlsMCP(state.resumePermit) {
		state.reject(request, protocol.ControlErrorSessionBusy, true)
		return
	}
	if request.inputRejected {
		state.reject(request, protocol.ControlErrorInvalidInput, true)
		return
	}

	// 原 worker 可能仍在结算和通知。封锁后拒绝新工作，查询、取消和退出仍按原路径处理。
	switch request.command.Kind() {
	case protocol.CommandSubmitInput, protocol.CommandSubmitConversationalInput, protocol.CommandCompactContext,
		protocol.CommandRenameSession, protocol.CommandSetWorkMode, protocol.CommandApprovePlan, protocol.CommandSetEffort, protocol.CommandManageHooks, protocol.CommandManageMCP:
		if state.loop.runtime.executionUnavailable() {
			state.reject(request, protocol.ControlErrorSessionFailed, true)
			return
		}
	}

	switch request.command.Kind() {
	case protocol.CommandWatchBackgroundAgent, protocol.CommandBackgroundAgent, protocol.CommandStopBackgroundAgent:
		state.controlAgent(request)
	case protocol.CommandStopForegroundSubagent:
		state.stopForegroundSubagent(request)
	case protocol.CommandWatchCommands, protocol.CommandBackgroundExec, protocol.CommandStopBackgroundExec:
		state.controlCommand(request)
	case protocol.CommandSetWorkMode:
		state.setWorkMode(request)
	case protocol.CommandApprovePlan:
		state.approvePlan(ctx, request)
	case protocol.CommandRenameSession:
		state.renameSession(ctx, request)
	case protocol.CommandQueryTasks:
		state.queryTasks(request)
	case protocol.CommandQueryStatus:
		state.queryStatus(request)
	case protocol.CommandWatchStatus:
		state.watchStatus(request)
	case protocol.CommandQueryEffort, protocol.CommandSetEffort:
		state.controlEffort(request)
	case protocol.CommandQueryCache:
		state.queryCache(request)
	case protocol.CommandQueryContext:
		state.queryContext(request)
	case protocol.CommandCompactContext:
		state.compactContext(ctx, request)
	case protocol.CommandCancelCompaction:
		state.cancelCompaction(request)
	case protocol.CommandSubmitInput, protocol.CommandSubmitConversationalInput:
		state.submitInput(ctx, request)
	case protocol.CommandRetractInputs:
		state.retract(request)
	case protocol.CommandInterrupt, protocol.CommandStopTurn:
		state.interruptTurn(ctx, request)
	case protocol.CommandResolveUserQuestion:
		state.resolveQuestion(request)
	case protocol.CommandResolveHookTrust:
		response := request.command.HookTrustResponse()
		if !state.canResolveHookTrust(response) || state.loop.runtime.ResolveHookTrust(response) != nil {
			state.reject(request, protocol.ControlErrorApprovalMismatch, true)
			return
		}
		result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionResolving)
		state.emitResult(request, result)
		state.completeRequest(request.command.RequestID())
	case protocol.CommandManageMCP:
		state.manageMCP(request)
	case protocol.CommandManageHooks:
		state.manageHooks(request)
	case protocol.CommandResolveToolApproval:
		state.resolveApproval(request)
	case protocol.CommandShutdown:
		state.loop.runtime.agents.cancel("")
		state.loop.runtime.commands.cancelTurn("")
		state.clearResumePermit()
		state.mode = loopModeClosing
		state.cancelActive()
		result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionClosing)
		state.emitResult(request, result)
		state.completeRequest(requestID)
		state.discardQueue(protocol.ControlErrorSessionShutdown)
	}
}

func (state *agentLoopRunState) interruptTurn(ctx context.Context, request loopCommandRequest) {
	requestID := request.command.RequestID()
	if state.active == nil || state.active.turnID == "" {
		state.reject(request, protocol.ControlErrorNoActiveTurn, true)
		return
	}
	if request.command.ExpectedTurnID() != state.active.turnID {
		state.reject(request, protocol.ControlErrorTurnMismatch, true)
		return
	}
	disposition := protocol.CommandDispositionInterrupting
	if request.command.Kind() == protocol.CommandStopTurn {
		disposition = protocol.CommandDispositionStopping
		state.active.stopping = true
	}
	effective := !state.active.terminalSeen && !state.active.worker.cancelRequested
	if effective {
		state.loop.runtime.agents.cancel(state.active.turnID)
	}
	state.cancelActiveTurn()
	if effective {
		state.loop.runtime.cancelHookWork(state.active.turnID)
	}
	result, _ := protocol.NewAcceptedCommandResult(request.command, disposition)
	state.emitResult(request, result)
	state.completeRequest(requestID)
	if effective {
		state.loop.runtime.observe(context.WithoutCancel(ctx), domain.HookObservation{Event: domain.HookInterrupt, TurnID: state.active.turnID, Reason: string(request.command.Kind()), RequestID: string(requestID)})
	}
	if request.command.Kind() == protocol.CommandStopTurn {
		state.returnAutomatic(protocol.InputReasonStopped)
	}
}

func (state *agentLoopRunState) resolveQuestion(request loopCommandRequest) {
	if state.active == nil || state.active.turnID == "" || state.active.stopping || state.active.worker.cancelRequested {
		state.reject(request, protocol.ControlErrorNoActiveQuestion, true)
		return
	}
	if request.command.ExpectedTurnID() != state.active.turnID {
		state.reject(request, protocol.ControlErrorTurnMismatch, true)
		return
	}
	if code := state.loop.runtime.acceptQuestionAnswer(state.active.turnID, request.command.QuestionResponse()); code != "" {
		state.reject(request, code, true)
		return
	}
	result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionResolving)
	state.emitResult(request, result)
	state.completeRequest(request.command.RequestID())
}

func (state *agentLoopRunState) resolveApproval(request loopCommandRequest) {
	if state.active == nil || state.active.turnID == "" || state.active.stopping || state.active.worker.cancelRequested {
		state.reject(request, protocol.ControlErrorNoActiveApproval, true)
		return
	}
	if request.command.ExpectedTurnID() != state.active.turnID {
		state.reject(request, protocol.ControlErrorTurnMismatch, true)
		return
	}
	requestID, requestErr := tool.ParseApprovalRequestID(request.command.ApprovalRequestID())
	invocationID, invocationErr := tool.ParseInvocationID(request.command.InvocationID())
	fingerprint, fingerprintErr := tool.ParseCandidateFingerprint(request.command.Fingerprint())
	decision := tool.ApprovalDecision(request.command.ApprovalDecision())
	if requestErr != nil || invocationErr != nil || fingerprintErr != nil {
		state.reject(request, protocol.ControlErrorApprovalMismatch, true)
		return
	}
	response, responseErr := tool.NewApprovalResponse(requestID, state.active.turnID, invocationID, fingerprint, decision, request.command.Feedback())
	if responseErr != nil {
		state.reject(request, protocol.ControlErrorApprovalMismatch, true)
		return
	}
	if resolveErr := state.loop.runtime.ResolveToolApproval(response); resolveErr != nil {
		code := protocol.ControlErrorApprovalMismatch
		if errors.Is(resolveErr, errNoActiveApproval) {
			code = protocol.ControlErrorNoActiveApproval
		}
		state.reject(request, code, true)
		return
	}
	result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionResolving)
	state.emitResult(request, result)
	state.completeRequest(request.command.RequestID())
	if request.command.ApprovalDecision() == protocol.ApprovalAbort {
		state.active.stopping = true
		state.returnAutomatic(protocol.InputReasonStopped)
	}
}

func (state *agentLoopRunState) manageHooks(request loopCommandRequest) {
	if !request.controlsHooks(state.resumePermit) || signalClosed(request.cancelled) || state.hostClosed(request.hostStopped) ||
		!state.loop.runtime.applyHookChange(request.command.HookControl(), request.hookChange) {
		state.reject(request, protocol.ControlErrorSessionBusy, true)
		return
	}
	result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionResolving)
	state.emitResult(request, result)
	state.completeRequest(request.command.RequestID())
}
