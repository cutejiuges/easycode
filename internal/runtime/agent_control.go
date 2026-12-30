package runtime

import (
	"context"

	"easycode/internal/protocol"
)

// StopForegroundSubagent 只请求本项取消。与其余交互控制共用有序回执。
func (session *ChatSession) StopForegroundSubagent(ctx context.Context, id protocol.RequestID, target protocol.ForegroundTarget) (protocol.CommandResult, error) {
	command, err := protocol.NewStopForegroundSubagentCommand(id, target)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

func (state *agentLoopRunState) stopForegroundSubagent(request loopCommandRequest) {
	if !state.acceptInteractiveControl(request) {
		return
	}
	r, a := state.loop.runtime, state.active
	target, ok := request.command.ForegroundTarget()
	switch {
	case !ok:
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	case r.executionUnavailable():
		state.reject(request, protocol.ControlErrorSessionFailed, true)
		return
	case a == nil || a.turnID == "" || a.terminalSeen || a.stopping || a.worker.cancelRequested:
		state.reject(request, protocol.ControlErrorNoActiveTurn, true)
		return
	case target.Session != r.sessionID || target.Parent != r.threadID || target.Turn != a.turnID:
		state.reject(request, protocol.ControlErrorTurnMismatch, true)
		return
	}
	// 在取走取消权之前准备回执。控制循环不等待子写入、收流或关闭。
	result, err := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionStopping)
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	item, err := protocol.NewCommandResultItem(result)
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	var stop context.CancelFunc
	var blocked bool
	if r.tree != nil {
		stop, blocked = r.tree.TakeStop(target.Invocation, target.Child, request.cancelled, request.hostStopped, state.loop.hostLifetimeDone, state.runContextDone)
		if stop != nil {
			stop()
			if state.agents.id != "" {
				state.agents.send, state.agents.pending = nil, protocol.ControlItem{}
				signalCommand(r.agents.wake)
			}
			state.emitResultItem(request, item)
			state.completeRequest(request.command.RequestID())
			return
		}
	}
	// 等待树锁期间提交、宿主或批次都可能被撤销。
	if !state.acceptInteractiveControl(request) {
		return
	}
	code := protocol.ControlErrorSubagentMismatch
	if blocked || r.executionUnavailable() {
		code = protocol.ControlErrorSessionFailed
	}
	state.reject(request, code, true)
}
