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

// WatchStatus 在接纳时建立本次交互会话的观察，调用结束后仍由控制循环交付。
func (session *ChatSession) WatchStatus(ctx context.Context, id protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewWatchStatusCommand(id)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// statusView 只从控制循环已安装的设置和窗口取值，活动期间不读取 worker 的会话。
func (state *agentLoopRunState) statusView() (protocol.StatusUpdatePayload, error) {
	effort, err := state.effortSnapshot(state.selectedProfile, state.choice, state.selectionRevision)
	if err != nil {
		return protocol.StatusUpdatePayload{}, err
	}
	view := protocol.StatusUpdatePayload{
		Model: state.selectedProfile.Model(), WorkMode: state.selectedProfile.WorkMode(), Effort: effort,
	}
	if state.contextSnapshotErr == nil {
		window := protocol.NewStatusWindowPayload(state.contextSnapshot)
		view.Window = &window
	}
	return view, nil
}

func (state *agentLoopRunState) queryStatus(request loopCommandRequest) {
	if !state.acceptInteractiveControl(request) {
		return
	}
	view, err := state.statusView()
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	r := state.loop.runtime
	payload := protocol.StatusSnapshotPayload{
		ParentThreadID: r.parentThreadID, Model: view.Model,
		WorkMode: view.WorkMode, Effort: view.Effort, Window: view.Window,
		Usage: protocol.NewThreadUsagePayload(*state.threadUsage),
	}
	event, err := protocol.NewStatusSnapshot(r.sessionID, r.threadID, payload)
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	item, err := protocol.NewCorrelatedStatusItem(request.command.RequestID(), event)
	state.finishQuery(request, item, err)
}

// statusObservation 由控制循环独占。首份经有序输出直接交付，后续只保留最新待发项。
type statusObservation struct {
	id      protocol.RequestID
	last    protocol.StatusUpdatePayload
	dirty   bool
	send    chan<- protocol.ControlItem
	pending protocol.ControlItem
}

func (state *agentLoopRunState) statusItem(id protocol.RequestID, view protocol.StatusUpdatePayload) (protocol.ControlItem, error) {
	r := state.loop.runtime
	return protocol.NewStatusUpdateItem(id, r.sessionID, r.threadID, view)
}

func (state *agentLoopRunState) watchStatus(request loopCommandRequest) {
	if state.status.id != "" {
		if state.acceptInteractiveControl(request) {
			state.reject(request, protocol.ControlErrorSessionBusy, true)
		}
		return
	}
	id := request.command.RequestID()
	view, err := state.statusView()
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	first, firstErr := state.statusItem(id, view)
	result, resultErr := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionWatching)
	receipt, err := protocol.NewCommandResultItem(result)
	if firstErr != nil || resultErr != nil || err != nil {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	// 构造完毕后才确认接纳。后续只观察宿主寿命，原请求身份保留至退役。
	if !state.acceptInteractiveControl(request) {
		return
	}
	state.status = statusObservation{id: id, last: view}
	state.emitResultItem(request, receipt)
	state.loop.outputs <- first
}

func (state *agentLoopRunState) retireStatus() {
	if state.status.id != "" {
		state.completeRequest(state.status.id)
		state.status = statusObservation{}
	}
}

// prepareStatus 在完整控制转换和队列调度后运行，普通文本与推理分片不构造投影。
func (state *agentLoopRunState) prepareStatus() error {
	watch := &state.status
	if watch.id == "" || !watch.dirty && watch.send == nil {
		return nil
	}
	if state.mode == loopModeClosing || state.hostClosed(state.loop.interactiveStopped) {
		state.retireStatus()
		return nil
	}
	if !watch.dirty {
		return nil
	}
	watch.dirty = false
	view, err := state.statusView()
	if err != nil {
		return err
	}
	if sameStatus(&watch.last, &view) {
		return nil
	}
	watch.pending, err = state.statusItem(watch.id, view)
	if err != nil {
		return err
	}
	// 比较相邻转换而非上一次发送。早期失败回到原空闲值时仍要送出清理确认。
	watch.last, watch.send = view, state.loop.outputs
	return nil
}

// 启动设置、家族与可选档位固定。选择、来源、活动值和可选窗口按内容比较。
func sameStatus(a, b *protocol.StatusUpdatePayload) bool {
	if a.Model != b.Model || a.WorkMode != b.WorkMode || a.Effort.SelectionRevision != b.Effort.SelectionRevision ||
		a.Effort.Selected != b.Effort.Selected || a.Effort.Source != b.Effort.Source ||
		a.Effort.Activity != b.Effort.Activity || !sameStatusValue(a.Effort.Active, b.Effort.Active) {
		return false
	}
	if a.Window == nil || b.Window == nil {
		return a.Window == b.Window
	}
	left, right := *a.Window, *b.Window
	if !sameStatusValue(left.Total.Tokens, right.Total.Tokens) {
		return false
	}
	left.Total.Tokens, right.Total.Tokens = nil, nil
	return left == right
}

func sameStatusValue[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}
