package runtime

import (
	"context"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func agentTarget(activation protocol.RequestID, w *singleAgent) protocol.BackgroundTarget {
	p := w.source
	return protocol.BackgroundTarget{Activation: activation, Session: p.Parent.SessionID, Thread: p.Parent.ThreadID, Turn: p.Parent.TurnID, Invocation: string(p.Invocation.InvocationID()), Child: p.Link.Child, Started: p.Started, Receipt: p.Receipt}
}

func (s *agentSlot) view(rev uint64, now time.Time) protocol.BackgroundAgentUpdatePayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := protocol.BackgroundAgentUpdatePayload{Activation: s.activation, Revision: rev, Finished: s.finished}
	if r := s.pending; r != nil {
		p.Current = &protocol.BackgroundAgentActivity{Phase: protocol.BackgroundAgentPending, Role: r.Report.Role, Limited: s.limited, Target: protocol.BackgroundTarget{Activation: s.activation, Session: r.Origin.SessionID, Thread: r.Source.Thread, Turn: r.Origin.TurnID, Invocation: r.Source.Invocation, Child: r.Source.Child, Started: r.Started, Receipt: r.Source.Receipt}}
		return p
	}
	w := s.current
	if w == nil {
		return p
	}
	phase := protocol.BackgroundAgentOffered
	switch {
	case !w.claimed:
		if w.offerAt.IsZero() || now.Before(w.offerAt) || w.stopping || !w.slot.Runnable() {
			return p
		}
		if w.offerRevision == 0 {
			w.offerRevision = rev
		}
	case !w.paired:
		phase = protocol.BackgroundAgentTransferring
	case signalClosed(w.done):
		phase = protocol.BackgroundAgentSaving
	case w.stopping:
		phase = protocol.BackgroundAgentStopping
	case !w.slot.Runnable():
		phase = protocol.BackgroundAgentDraining
	default:
		phase = protocol.BackgroundAgentRunning
	}
	p.Current = &protocol.BackgroundAgentActivity{Target: agentTarget(s.activation, w), Phase: phase, Waiting: w.waiting, Role: w.source.Link.Role, Stats: w.stats}
	return p
}

func (s *agentSlot) control(t protocol.BackgroundTarget, stop bool, revoked ...<-chan struct{}) bool {
	s.mu.Lock()
	w := s.current
	if w == nil || w.stopping || t != agentTarget(s.activation, w) || stop != w.claimed || stop != w.paired {
		s.mu.Unlock()
		return false
	}
	var cancel context.CancelFunc
	if stop {
		cancel = w.slot.TakeBackgroundStop(revoked...)
		if cancel == nil {
			s.mu.Unlock()
			return false
		}
		w.stopping = true
	} else {
		if w.offerRevision == 0 || w.offerRevision > s.observed || !w.slot.ClaimBackground(revoked...) {
			s.mu.Unlock()
			return false
		}
		w.claimed = true
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	} else {
		signalCommand(w.changed)
	}
	signalCommand(s.wake)
	return true
}

func (state *agentLoopRunState) retireAgents() {
	if state.agents.id == "" {
		return
	}
	state.completeRequest(state.agents.id)
	state.agents = commandObservation{}
	s := &state.loop.runtime.agents
	s.mu.Lock()
	s.activation, s.observed = "", 0
	s.mu.Unlock()
}

// 首份直接交付，后续只替换待发送项。确认序号用于补取被合并的多个终态。
func (state *agentLoopRunState) refreshAgents() error {
	v := &state.agents
	if v.id == "" || state.mode == loopModeClosing {
		return nil
	}
	r := state.loop.runtime
	v.revision++
	item, err := protocol.NewBackgroundAgentUpdateItem(v.id, r.sessionID, r.threadID, r.agents.view(v.revision, time.Now()))
	if err != nil {
		return err
	}
	v.pending, v.send = item, state.loop.outputs
	return nil
}

// 合并中的候选尚未送入控制流，不能据此接受交接。
func (state *agentLoopRunState) sentAgentUpdate() {
	s := &state.loop.runtime.agents
	s.mu.Lock()
	s.observed = state.agents.revision
	s.mu.Unlock()
	state.agents.send, state.agents.pending = nil, protocol.ControlItem{}
}

func (state *agentLoopRunState) controlAgent(request loopCommandRequest) {
	if !state.acceptInteractiveControl(request) {
		return
	}
	r := state.loop.runtime
	c := request.command
	if r.executionUnavailable() {
		state.reject(request, protocol.ControlErrorSessionFailed, true)
		return
	}
	if c.Kind() == protocol.CommandWatchBackgroundAgent {
		id, err := domain.GenerateTurnID()
		if state.agents.id != "" || err != nil {
			state.reject(request, protocol.ControlErrorSessionBusy, true)
			return
		}
		r.agents.mu.Lock()
		r.agents.activation = protocol.RequestID(id)
		r.agents.mu.Unlock()
		state.agents.id = c.RequestID()
		if state.refreshAgents() != nil {
			r.agents.mu.Lock()
			r.agents.activation = ""
			r.agents.mu.Unlock()
			state.agents = commandObservation{}
			state.reject(request, protocol.ControlErrorSessionFailed, true)
			return
		}
		result, _ := protocol.NewAcceptedCommandResult(c, protocol.CommandDispositionWatching)
		state.emitResult(request, result)
		state.loop.outputs <- state.agents.pending
		state.sentAgentUpdate()
		return
	}
	stop := c.Kind() == protocol.CommandStopBackgroundAgent
	a, t := state.active, c.BackgroundTarget()
	valid := stop || a != nil && a.turnID == t.Turn && !a.terminalSeen && !a.stopping && !a.worker.cancelRequested
	if !valid || !r.agents.control(t, stop, request.cancelled, request.hostStopped, state.loop.hostLifetimeDone, state.runContextDone) {
		if state.acceptInteractiveControl(request) {
			code := protocol.ControlErrorBackgroundAgentMismatch
			if r.executionUnavailable() {
				code = protocol.ControlErrorSessionFailed
			}
			state.reject(request, code, true)
		}
		return
	}
	// 不让接纳前准备的旧帧越过回执。控制已经唤醒观察，下一帧从当前槽重新取得。
	state.agents.send, state.agents.pending = nil, protocol.ControlItem{}
	disposition := protocol.CommandDispositionResolving
	if stop {
		disposition = protocol.CommandDispositionStopping
	}
	result, _ := protocol.NewAcceptedCommandResult(c, disposition)
	state.emitResult(request, result)
	state.completeRequest(c.RequestID())
}
