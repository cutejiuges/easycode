package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

type queuedInput struct {
	value     domain.UserInput
	automatic bool
	requestID protocol.RequestID
}

type inputClaimRequest struct {
	turnID  domain.TurnID
	index   uint32
	control *loopInputControl
}
type inputResolution struct {
	turnID   domain.TurnID
	inputs   []domain.UserInput
	state    protocol.InputState
	reason   protocol.InputReason
	rejected []promptSubmitRejection
	control  *loopInputControl
}

// loopInputControl 的固定通道由一个 turn worker 持有，owner 在同一事件循环处理握手。
type loopInputControl struct {
	loop     *AgentLoop
	reply    chan []domain.UserInput
	resolved chan bool
}

func (control *loopInputControl) claim(ctx context.Context, turnID domain.TurnID, index uint32) ([]domain.UserInput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case control.loop.claims <- inputClaimRequest{turnID: turnID, index: index, control: control}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return <-control.reply, nil
}
func (control *loopInputControl) resolve(turnID domain.TurnID, inputs []domain.UserInput, state protocol.InputState, reason protocol.InputReason) {
	control.loop.resolutions <- inputResolution{turnID: turnID, inputs: inputs, state: state, reason: reason, control: control}
	<-control.resolved
}

// filter 先结算明确拒绝的输入，保留通过项对原 claim 的所有权。
func (control *loopInputControl) filter(turnID domain.TurnID, inputs []domain.UserInput, rejected []promptSubmitRejection) bool {
	control.loop.resolutions <- inputResolution{turnID: turnID, inputs: inputs, rejected: rejected, control: control}
	return <-control.resolved
}

func queuedDomainInputs(inputs []queuedInput) []domain.UserInput {
	values := make([]domain.UserInput, len(inputs))
	for i, input := range inputs {
		values[i] = input.value
	}
	return values
}

func (state *agentLoopRunState) enqueueInput(input queuedInput) {
	state.planReview = protocol.PlanReviewOffer{}
	state.queue = append(state.queue, input)
	state.queuedBytes += input.value.ByteSize()
}

func (state *agentLoopRunState) emitInputStatus(input queuedInput, turnID domain.TurnID, status protocol.InputState, reason protocol.InputReason) {
	if !input.automatic {
		return
	}
	value, err := protocol.NewInputStatus(input.requestID, input.value.ID(), status, turnID, reason)
	if err != nil {
		return
	}
	item, err := protocol.NewInputStatusItem(value)
	if err == nil {
		state.loop.outputs <- item
	}
}

// prefixSize 只试算可编码的连续前缀，保留后续取消或拒绝时的队列归属。
func (state *agentLoopRunState) prefixSize(turnID domain.TurnID, index uint32, initial bool) int {
	count := 0
	for i, input := range state.queue {
		if state.hostClosed(state.loop.interactiveStopped) || !input.automatic && (!initial || i > 0) {
			break
		}
		inputs := queuedDomainInputs(state.queue[:i+1])
		a, err := inputAssociation(turnID, index, inputs)
		if err != nil || !state.loop.runtime.inputEncodingFits(a, inputs) {
			break
		}
		count = i + 1
		if !input.automatic {
			break
		}
	}
	return count
}

func (state *agentLoopRunState) takePrefix(count int) []queuedInput {
	taken := append([]queuedInput(nil), state.queue[:count]...)
	copy(state.queue, state.queue[count:])
	clear(state.queue[len(state.queue)-count:])
	state.queue = state.queue[:len(state.queue)-count]
	return taken
}

func (state *agentLoopRunState) handleInputClaim(request inputClaimRequest) {
	var claimed []queuedInput
	if state.active != nil && state.active.inputControl == request.control && state.active.turnID == request.turnID && !state.active.worker.cancelRequested && len(state.active.claim) == 0 && !state.active.terminalSeen {
		count := state.prefixSize(request.turnID, request.index, false)
		if count > 0 && !state.hostClosed(state.loop.interactiveStopped) && !state.loop.runtime.executionUnavailable() {
			claimed = state.takePrefix(count)
			state.active.claim = claimed
			for _, input := range claimed {
				state.emitInputStatus(input, request.turnID, protocol.InputClaimed, "")
			}
		}
	}
	request.control.reply <- queuedDomainInputs(claimed)
}

func (state *agentLoopRunState) handleInputResolution(resolution inputResolution) {
	if state.active == nil || state.active.inputControl != resolution.control {
		resolution.control.resolved <- false
		return
	}
	claim := state.active.claim
	matches := state.active.turnID == resolution.turnID && len(claim) == len(resolution.inputs)
	for i := range claim {
		if !matches {
			break
		}
		matches = claim[i].value.ID() == resolution.inputs[i].ID()
	}
	if matches && resolution.rejected != nil {
		matches = state.filterInputClaim(resolution.turnID, resolution.rejected)
	} else if matches {
		for _, input := range claim {
			state.emitInputStatus(input, resolution.turnID, resolution.state, resolution.reason)
			state.releaseClaimedInput(input)
		}
		state.active.claim = nil
	}
	if !matches {
		state.runErr = fault.New(fault.CodeTurnFailed, "input settlement does not match the active claim")
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
		state.cancelActive()
	}
	resolution.control.resolved <- matches
}

func (state *agentLoopRunState) releaseClaimedInput(input queuedInput) {
	state.queuedBytes -= input.value.ByteSize()
	if input.requestID != state.active.requestID {
		state.completeRequest(input.requestID)
	}
}

func (state *agentLoopRunState) filterInputClaim(turnID domain.TurnID, rejected []promptSubmitRejection) bool {
	claim := state.active.claim
	if len(claim) != len(rejected) {
		return false
	}
	items := make([]protocol.ControlItem, len(claim))
	for i, input := range claim {
		rejection := rejected[i]
		if rejection.code == "" || !input.automatic {
			continue
		}
		status, err := protocol.NewHookRejectedInputStatus(input.requestID, input.value.ID(), turnID,
			rejection.code, rejection.ref.Source, rejection.ref.ID)
		if err != nil {
			return false
		}
		items[i], err = protocol.NewInputStatusItem(status)
		if err != nil {
			return false
		}
	}
	kept := claim[:0]
	for i, input := range claim {
		if rejected[i].code == "" {
			kept = append(kept, input)
			continue
		}
		if input.automatic {
			state.loop.outputs <- items[i]
		}
		state.releaseClaimedInput(input)
	}
	clear(claim[len(kept):])
	state.active.claim = kept
	return true
}

func (state *agentLoopRunState) returnAutomatic(reason protocol.InputReason) {
	kept := state.queue[:0]
	for _, input := range state.queue {
		if input.automatic {
			state.queuedBytes -= input.value.ByteSize()
			state.emitInputStatus(input, "", protocol.InputReturned, reason)
			state.completeRequest(input.requestID)
		} else {
			kept = append(kept, input)
		}
	}
	clear(state.queue[len(kept):])
	state.queue = kept
}

func (state *agentLoopRunState) retract(request loopCommandRequest) {
	ids := request.command.InputIDs()
	targets := make(map[domain.InputID]bool, len(ids))
	for _, id := range ids {
		targets[id] = false
	}
	for _, input := range state.queue {
		if _, ok := targets[input.value.ID()]; ok && input.automatic {
			targets[input.value.ID()] = true
		}
	}
	for _, found := range targets {
		if !found {
			state.reject(request, protocol.ControlErrorInputNotQueued, true)
			return
		}
	}
	result, _ := protocol.NewAcceptedCommandResult(request.command, protocol.CommandDispositionRetracted)
	state.emitResult(request, result)
	state.completeRequest(request.command.RequestID())
	kept := state.queue[:0]
	for _, input := range state.queue {
		if targets[input.value.ID()] {
			state.queuedBytes -= input.value.ByteSize()
			state.emitInputStatus(input, "", protocol.InputReturned, protocol.InputReasonRetracted)
			state.completeRequest(input.requestID)
		} else {
			kept = append(kept, input)
		}
	}
	clear(state.queue[len(kept):])
	state.queue = kept
}

func (state *agentLoopRunState) submitInput(ctx context.Context, request loopCommandRequest) {
	requestID := request.command.RequestID()
	automatic := request.command.Kind() == protocol.CommandSubmitConversationalInput
	if automatic && state.active != nil && state.active.stopping {
		state.reject(request, protocol.ControlErrorInputStopping, true)
		return
	}
	count := len(state.queue)
	if state.active != nil {
		count += len(state.active.claim)
	}
	if count >= state.loop.config.MaxQueuedInputs || state.queuedBytes+request.command.InputByteSize() > state.loop.config.MaxQueuedBytes {
		state.reject(request, protocol.ControlErrorInputQueueFull, true)
		return
	}
	id, err := domain.GenerateInputID()
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidInput, true)
		return
	}
	value, err := domain.NewUserInput(id, request.command.Text())
	if a, ok := request.command.SkillAttachment(); ok && err == nil {
		value, err = value.WithSkillAttachment(a)
	}
	if err == nil && request.command.FileAttachments().Len() > 0 {
		value, err = value.WithFileAttachments(request.command.FileAttachments())
	}
	if err != nil {
		state.reject(request, protocol.ControlErrorInvalidInput, true)
		return
	}
	a, _ := inputAssociation(domain.TurnID(id), 15, []domain.UserInput{value})
	if !state.loop.runtime.inputEncodingFits(a, []domain.UserInput{value}) {
		state.reject(request, protocol.ControlErrorInputEncodingLimit, true)
		return
	}
	disposition := protocol.CommandDispositionQueued
	if state.active == nil && state.compaction == nil && len(state.queue) == 0 {
		disposition = protocol.CommandDispositionStarting
	}
	var result protocol.CommandResult
	if automatic {
		result, _ = protocol.NewAcceptedInputResult(request.command, disposition, id)
	} else {
		result, _ = protocol.NewAcceptedCommandResult(request.command, disposition)
	}
	state.enqueueInput(queuedInput{requestID: requestID, value: value, automatic: automatic})
	state.emitResult(request, result)
	state.startNext(ctx)
}

func (state *agentLoopRunState) discardQueue(code protocol.ControlErrorCode) {
	for _, input := range state.queue {
		state.queuedBytes -= input.value.ByteSize()
		if input.automatic {
			reason := protocol.InputReasonShutdown
			if code == protocol.ControlErrorSessionFailed {
				reason = protocol.InputReasonFailed
			}
			state.emitInputStatus(input, "", protocol.InputReturned, reason)
			state.completeRequest(input.requestID)
			continue
		}
		item, err := protocol.NewInputDiscardItem(input.requestID, code)
		if err == nil {
			state.loop.outputs <- item
		}
		state.completeRequest(input.requestID)
	}
	clear(state.queue)
	state.queue = state.queue[:0]
}
