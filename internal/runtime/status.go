package runtime

import (
	"context"

	"easycode/internal/protocol"
)

// QueryStatus 通过当前交互会话的唯一输出流交付一份线程状态和计量。
func (session *ChatSession) QueryStatus(ctx context.Context, id protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewQueryStatusCommand(id)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

func (state *agentLoopRunState) queryStatus(request loopCommandRequest) {
	if !state.acceptInteractiveControl(request) {
		return
	}
	effort, err := state.effortSnapshot(state.selectedProfile, state.choice, state.selectionRevision)
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	r := state.loop.runtime
	payload := protocol.StatusSnapshotPayload{
		ParentThreadID: r.parentThreadID, Model: state.selectedProfile.Model(),
		WorkMode: state.selectedProfile.WorkMode(), Effort: effort,
		Usage: protocol.NewThreadUsagePayload(*state.threadUsage),
	}
	if state.contextSnapshotErr == nil {
		window := protocol.NewStatusWindowPayload(state.contextSnapshot)
		payload.Window = &window
	}
	event, err := protocol.NewStatusSnapshot(r.sessionID, r.threadID, payload)
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	item, err := protocol.NewCorrelatedStatusItem(request.command.RequestID(), event)
	state.finishQuery(request, item, err)
}
