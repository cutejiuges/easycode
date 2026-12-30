package runtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

// agentSlot 只保留一项实时执行或一份待交付报告。控制资格由执行树最终裁决。
type agentSlot struct {
	mu         sync.Mutex
	wake       chan struct{}
	activation protocol.RequestID
	observed   uint64
	current    *singleAgent
	pending    *session.PendingAgentReport
	limited    bool
	finished   uint64
	gate       agentGate
}

type singleAgent struct {
	slot                          *subagent.Reservation
	source                        session.BackgroundAgent
	stop                          context.CancelFunc
	done                          chan struct{}
	changed                       chan struct{}
	offerRevision                 uint64
	claimed, paired               bool
	stopping, waiting, closedTurn bool
	stats                         *domain.AgentStats
	offerAt, lastProgress         time.Time
	result                        tool.InvocationResult
	err                           error
}

const agentOfferDelay = 2 * time.Second

func (s *agentSlot) canOffer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activation != "" && s.current == nil && s.pending == nil
}

func (s *agentSlot) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current != nil && s.current.claimed
}

// runSingle 在交接时只交出等待责任。关闭前的最终结果始终由执行者写一次。
func (g *toolGroup) runSingle(ctx context.Context, c *toolExecutionCall, plan agentCandidate, slot *subagent.Reservation, allowance int) (err error) {
	r := g.session
	s := &r.agents
	deadline := slot.Deadline()
	if earlier, ok := ctx.Deadline(); ok && earlier.Before(deadline) {
		deadline = earlier
	}
	child, stop := context.WithDeadlineCause(context.Background(), deadline, errAgentTimeout)
	w := &singleAgent{slot: slot, stop: stop, done: make(chan struct{}), changed: make(chan struct{}, 1)}
	// 父 started 的接收直接受原调用约束。异步取消桥只能管理执行，不能决定写入准入。
	admission, release := context.WithDeadline(ctx, deadline)
	control := subagent.ExecutionControl{Done: child.Done(), Cancel: stop}
	run, err := g.admitAgent(admission, control, c, plan, nil, slot, allowance)
	release()
	if err != nil || run == nil {
		stop()
		slot.Release()
		if err != nil {
			return err
		}
		result := agentFailure(plan.inv, "cancelled")
		return g.deliverAgent(context.WithoutCancel(ctx), c, &result)
	}
	bridgeDone := make(chan struct{})
	bridge := context.AfterFunc(ctx, func() {
		if slot.CancelForeground() {
			stop()
		}
		close(bridgeDone)
	})
	defer func() {
		if !bridge() {
			<-bridgeDone
		}
	}()
	if ctx.Err() != nil {
		stop()
	}
	w.source = session.BackgroundAgent{Parent: c.origin, Invocation: plan.inv, Link: c.agent.Link, Started: c.agent.Started}
	s.mu.Lock()
	s.current = w
	s.mu.Unlock()
	run.abort = r.abortSingleAgent
	initial, progress := s.observeSingle(w, run)
	go func() {
		w.result, w.err = r.executeReservedAgent(child, run, plan, stop)
		close(w.done)
		signalCommand(s.wake)
	}()
	defer func() {
		s.mu.Lock()
		owned := w.source.Receipt != 0
		if !owned {
			s.current = nil
		}
		s.mu.Unlock()
		if err != nil {
			r.abortSingleAgent()
			stop()
		}
		if !owned {
			<-w.done
			slot.Release()
		}
		signalCommand(s.wake)
	}()
	var due <-chan time.Time
	for {
		select {
		case start := <-initial:
			at := start.Add(agentOfferDelay)
			s.mu.Lock()
			w.offerAt = at
			s.mu.Unlock()
			timer := time.NewTimer(time.Until(at))
			defer timer.Stop()
			due = timer.C
		case <-due:
			due = nil
			signalCommand(s.wake)
		case p := <-progress:
			if g.emit != nil && ctx.Err() == nil {
				if event, e := protocol.NewAgentProgress(p); e == nil {
					g.emit(r.decorate(event, c.origin.TurnID))
				}
			}
		case <-w.changed:
		case <-w.done:
		}
		finished := signalClosed(w.done)
		s.mu.Lock()
		claimed := w.claimed
		s.mu.Unlock()
		if claimed {
			h, e := tool.NewAgentHandoff(plan.inv, w.source.Started, allowance)
			if e != nil {
				return e
			}
			return g.deliverAgent(context.WithoutCancel(ctx), c, &h)
		}
		if finished {
			if w.err != nil {
				return w.err
			}
			return g.deliverAgent(context.WithoutCancel(ctx), c, &w.result)
		}
	}
}

// observeSingle 在首输入确认后启动提示计时。交接后只刷新观察快照，脱离父回合的通道。
func (s *agentSlot) observeSingle(w *singleAgent, run *agentRun) (<-chan time.Time, <-chan protocol.AgentProgress) {
	progress := make(chan protocol.AgentProgress, 1)
	initial := make(chan time.Time, 1)
	run.started = func(t time.Time) { initial <- t }
	run.withdrawn = func() { signalCommand(s.wake) }
	run.report = func(p protocol.AgentProgress) {
		s.mu.Lock()
		w.stats = &p.Stats
		claimed := w.claimed
		now := time.Now()
		notify := claimed && now.Sub(w.lastProgress) >= agentProgressInterval
		if notify {
			w.lastProgress = now
		}
		s.mu.Unlock()
		if claimed {
			if notify {
				signalCommand(s.wake)
			}
			return
		}
		select {
		case progress <- p:
		default:
		}
	}
	return initial, progress
}

// abortSingleAgent 不等待界面、父提交者或子连接关闭。
func (r *Runtime) abortSingleAgent() {
	r.executionBlocked.Store(true)
	r.agents.gate.fail()
	r.agents.cancel("")
	signalCommand(r.agents.wake)
}

func (s *agentSlot) cancel(turn domain.TurnID) {
	s.mu.Lock()
	w := s.current
	if w == nil || turn != "" && (w.closedTurn || w.source.Parent.TurnID != turn) {
		s.mu.Unlock()
		return
	}
	w.stopping = true
	s.mu.Unlock()
	w.stop()
	signalCommand(s.wake)
}

func (s *agentSlot) acknowledge(id tool.InvocationID, seq uint64) error {
	s.mu.Lock()
	w := s.current
	if w == nil || !w.claimed || w.source.Receipt != 0 || w.source.Invocation.InvocationID() != id || seq <= w.source.Started {
		s.mu.Unlock()
		return errors.New("subagent handoff lost its execution")
	}
	w.source.Receipt = seq
	s.mu.Unlock()
	signalCommand(s.wake)
	return nil
}

func (s *agentSlot) pair(seq uint64) error {
	s.mu.Lock()
	w := s.current
	if w == nil || w.source.Receipt != seq || w.paired {
		s.mu.Unlock()
		return errors.New("subagent receipt not installed")
	}
	w.paired = true
	s.mu.Unlock()
	signalCommand(s.wake)
	return nil
}
