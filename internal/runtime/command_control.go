package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// ControlCommand 仅转交当前交互宿主的命令观察和定向控制。
func (session *ChatSession) ControlCommand(ctx context.Context, c protocol.Command) (protocol.CommandResult, error) {
	switch c.Kind() {
	case protocol.CommandWatchBackgroundAgent, protocol.CommandBackgroundAgent, protocol.CommandStopBackgroundAgent, protocol.CommandWatchCommands, protocol.CommandBackgroundExec, protocol.CommandStopBackgroundExec:
		return session.submitInteractive(ctx, c)
	default:
		return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "invalid background control")
	}
}

type commandObservation struct {
	id       protocol.RequestID
	revision uint64
	send     chan<- protocol.ControlItem
	pending  protocol.ControlItem
}

func (s *commandSlot) view(rev uint64, now time.Time) protocol.CommandUpdatePayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := protocol.CommandUpdatePayload{Revision: rev, Finished: s.finished}
	w := s.current
	if w == nil {
		return p
	}
	phase := protocol.ShellRunning
	switch {
	case !w.accepted:
		if !w.controllable(now) {
			return p
		}
		phase = protocol.ShellOffered
	case w.command.Receipt == 0:
		phase = protocol.ShellTransferring
	case w.finished:
		phase = protocol.ShellSaving
	case w.draining:
		phase = protocol.ShellDraining
	case w.stopping || !now.Before(w.deadline):
		phase = protocol.ShellStopping
	}
	progress := execProgressActivity(w.activity, w.latest)
	progress.ElapsedMillis = max(progress.ElapsedMillis, now.Sub(w.offerAt.Add(-commandOfferDelay)).Milliseconds())
	p.Current = &protocol.ShellActivity{Target: w.target, Phase: phase, Waiting: w.waiting, Progress: progress}
	return p
}

func (state *agentLoopRunState) retireCommands() {
	if state.commands.id == "" {
		return
	}
	state.completeRequest(state.commands.id)
	state.commands = commandObservation{}
	s := &state.loop.runtime.commands
	s.mu.Lock()
	s.activation = ""
	s.mu.Unlock()
}

// 首份直接交付，后续只替换待发送项。确认序号用于补取被合并的多个终态。
func (state *agentLoopRunState) refreshCommands() error {
	v := &state.commands
	if v.id == "" || state.mode == loopModeClosing {
		return nil
	}
	r := state.loop.runtime
	v.revision++
	item, err := protocol.NewCommandUpdateItem(v.id, r.sessionID, r.threadID, r.commands.view(v.revision, time.Now()))
	if err != nil {
		return err
	}
	v.pending, v.send = item, state.loop.outputs
	return nil
}

func (state *agentLoopRunState) controlCommand(request loopCommandRequest) {
	if !state.acceptInteractiveControl(request) {
		return
	}
	r := state.loop.runtime
	c := request.command
	if !r.interactiveApprovals || r.executionUnavailable() {
		state.reject(request, protocol.ControlErrorInvalidCommand, true)
		return
	}
	if c.Kind() == protocol.CommandWatchCommands {
		id, err := domain.GenerateTurnID()
		if state.commands.id != "" || err != nil {
			state.reject(request, protocol.ControlErrorSessionBusy, true)
			return
		}
		r.commands.mu.Lock()
		r.commands.activation = protocol.RequestID(id)
		r.commands.mu.Unlock()
		state.commands.id = c.RequestID()
		if state.refreshCommands() != nil {
			r.commands.mu.Lock()
			r.commands.activation = ""
			r.commands.mu.Unlock()
			state.commands = commandObservation{}
			state.reject(request, protocol.ControlErrorInvalidCommand, true)
			return
		}
		result, _ := protocol.NewAcceptedCommandResult(c, protocol.CommandDispositionWatching)
		state.emitResult(request, result)
		state.loop.outputs <- state.commands.pending
		state.commands.send, state.commands.pending = nil, protocol.ControlItem{}
		return
	}
	stop := c.Kind() == protocol.CommandStopBackgroundExec
	if !r.commands.control(c.ShellTarget(), stop, request.cancelled) {
		if state.acceptInteractiveControl(request) {
			state.reject(request, protocol.ControlErrorTurnMismatch, true)
		}
		return
	}
	// 不让接纳前准备的旧帧越过回执。控制已经唤醒观察，下一帧从当前槽重新取得。
	state.commands.send, state.commands.pending = nil, protocol.ControlItem{}
	disposition := protocol.CommandDispositionResolving
	if stop {
		disposition = protocol.CommandDispositionStopping
	}
	result, _ := protocol.NewAcceptedCommandResult(c, disposition)
	state.emitResult(request, result)
	state.completeRequest(c.RequestID())
}
