package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

const commandOfferDelay = 2 * time.Second

// 同一会话只允许一个执行占用交接槽。锁仅保护下列内存状态。
type commandSlot struct {
	uncertain  atomic.Bool
	mu         sync.Mutex
	activation protocol.RequestID
	current    *commandWork
	wake       chan struct{}
	finished   uint64
}

type commandWork struct {
	slot                                  *commandSlot
	target                                protocol.ShellTarget
	activity                              protocol.ToolActivityPayload
	command                               session.BackgroundCommand
	receipt, result                       tool.InvocationResult
	cancel                                context.CancelFunc
	notify, done                          chan struct{}
	foreground                            <-chan struct{}
	offerAt, deadline                     time.Time
	latest                                tool.ExecProgress
	pending, offered, accepted, paired    bool
	stopping, draining, finished, waiting bool
}

func signalCommand(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (w *commandWork) signal() {
	signalCommand(w.notify)
	signalCommand(w.slot.wake)
}
func (w *commandWork) ready(deadline time.Time) {
	now := time.Now()
	w.slot.mu.Lock()
	if w.slot.current == w && w.offerAt.IsZero() {
		w.offerAt, w.deadline = now.Add(commandOfferDelay), deadline
	}
	w.slot.mu.Unlock()
	signalCommand(w.notify)
}

// 原超时或流错误同样撤销交接。进程尚未退出时继续显示正在停止。
func (w *commandWork) stopRequested() {
	w.slot.mu.Lock()
	w.stopping = true
	w.slot.mu.Unlock()
	w.signal()
}

func (w *commandWork) drain() {
	w.slot.mu.Lock()
	w.draining = true
	w.slot.mu.Unlock()
	w.signal()
}
func (w *commandWork) progress(p tool.ExecProgress) {
	if p.Validate() != nil {
		return
	}
	w.slot.mu.Lock()
	if !w.finished {
		w.latest, w.pending = p, true
	}
	accepted := w.accepted
	w.slot.mu.Unlock()
	if accepted {
		signalCommand(w.slot.wake)
	} else {
		signalCommand(w.notify)
	}
}

func (w *commandWork) run(ctx context.Context, executor tool.ExecExecutor, candidate tool.ExecCandidate) {
	result := executor.Execute(ctx, candidate, tool.ExecObserver{Ready: w.ready, Stopping: w.stopRequested, Draining: w.drain, Progress: w.progress})
	w.slot.mu.Lock()
	accepted := w.accepted
	w.draining = true
	w.slot.mu.Unlock()
	if result.Status() == tool.ResultBackgrounded && !accepted {
		result = tool.InvocationResult{}
	}
	if accepted && (result.Status() == tool.ResultBackgrounded || result.Validate() != nil || result.InvocationID() != candidate.Invocation().InvocationID() || result.ExecMetadata().Workdir() != candidate.Invocation().Input().Workdir()) {
		result = tool.NewExecErrorResult(candidate.Invocation(), tool.ResultOutcomeUncertain, "invalid_process_result", "Invalid process result")
	}
	w.slot.mu.Lock()
	w.finished, w.result = true, result
	if accepted && result.Status() == tool.ResultOutcomeUncertain {
		w.slot.uncertain.Store(true)
	}
	w.slot.mu.Unlock()
	w.cancel()
	close(w.done)
	w.signal()
}

// executeWithProgress 只在前台持有回合投影和上下文。交接后同一次执行由会话收取。
func executeWithProgress(ctx context.Context, executor tool.ExecExecutor, candidate tool.ExecCandidate, w *commandWork, emit func(tool.ExecProgress)) tool.InvocationResult {
	base := ctx
	if w.target.Started != 0 {
		base = context.WithoutCancel(ctx)
	}
	run, cancel := context.WithCancel(base)
	w.notify, w.done, w.cancel = make(chan struct{}, 1), make(chan struct{}), cancel
	w.foreground = ctx.Done()
	w.command = session.BackgroundCommand{TurnID: w.target.Turn, Invocation: candidate.Invocation(), Allowance: candidate.PreviewAllowance()}
	s := w.slot
	s.mu.Lock()
	if s.activation != "" && s.current == nil && w.target.Started != 0 {
		w.target.Activation = s.activation
		s.current = w
	}
	s.mu.Unlock()
	if w.target.Started != 0 {
		// 进度投影可能阻塞，前台取消不能依赖投影返回。交接返回前解除关联并等候已开始的回调。
		closed := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			cancel()
			close(closed)
		})
		defer func() {
			if !stop() {
				<-closed
			}
		}()
		if ctx.Err() != nil {
			cancel()
		}
	}
	go w.run(run, executor, candidate)
	var timer *time.Timer
	var tick <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-w.notify:
		case <-tick:
			tick = nil
		}
		now, live := time.Now(), ctx.Err() == nil
		s.mu.Lock()
		if w.accepted {
			s.mu.Unlock()
			return w.receipt
		}
		latest, pending, finished := w.latest, w.pending, w.finished
		w.pending = false
		if finished && s.current == w {
			s.current = nil
		}
		at := w.offerAt
		schedule, offer := w.advanceOffer(now, live)
		s.mu.Unlock()
		if offer {
			signalCommand(s.wake)
		} else if schedule && timer == nil {
			timer = time.NewTimer(time.Until(at))
			tick = timer.C
		}
		if pending {
			emit(latest)
		}
		if finished {
			<-w.done
			return w.result
		}
	}
}

// advanceOffer 在同一时钟上判定提示和截止时间，由前台持锁调用。
func (w *commandWork) advanceOffer(now time.Time, live bool) (schedule, offer bool) {
	if !live || w.offerAt.IsZero() || w.offered || w.stopping || w.draining || w.finished || !w.offerAt.Before(w.deadline) || !now.Before(w.deadline) {
		return false, false
	}
	if now.Before(w.offerAt) {
		return true, false
	}
	w.offered = true
	return false, true
}

func (w *commandWork) controllable(now time.Time) bool {
	return w.offered && !signalClosed(w.foreground) && !w.stopping && !w.draining && !w.finished && now.Before(w.deadline)
}

func (s *commandSlot) control(target protocol.ShellTarget, stop bool, cancelled <-chan struct{}) bool {
	s.mu.Lock()
	w := s.current
	if w == nil || w.target != target || !w.controllable(time.Now()) || stop != w.accepted || stop && w.command.Receipt == 0 || signalClosed(cancelled) {
		s.mu.Unlock()
		return false
	}
	if stop {
		w.stopping = true
	} else {
		w.accepted, w.foreground = true, nil
	}
	s.mu.Unlock()
	if stop {
		w.cancel()
	}
	w.signal()
	return true
}

func (s *commandSlot) cancelTurn(turn domain.TurnID) {
	s.mu.Lock()
	w := s.current
	if w == nil || turn != "" && w.target.Turn != turn || w.finished || w.stopping {
		s.mu.Unlock()
		return
	}
	w.stopping = true
	s.mu.Unlock()
	w.cancel()
	w.signal()
}

func (s *commandSlot) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current != nil && s.current.accepted
}
