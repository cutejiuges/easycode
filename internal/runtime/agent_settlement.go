package runtime

import (
	"context"
	"errors"

	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// collectBackground 只由当前父提交者在工具准入前、配对后或空闲时调用。
func (r *Runtime) collectBackground(ctx context.Context, wait bool) error {
	if err := r.collectCommand(ctx, wait); err != nil {
		return err
	}
	return r.collectAgent(ctx, wait)
}

func (r *Runtime) collectAgent(ctx context.Context, wait bool) error {
	s := &r.agents
	s.mu.Lock()
	w := s.current
	if w == nil || !w.paired {
		s.mu.Unlock()
		return nil
	}
	w.waiting = wait
	s.mu.Unlock()
	if wait {
		signalCommand(s.wake)
		select {
		case <-ctx.Done():
			s.mu.Lock()
			w.waiting = false
			s.mu.Unlock()
			signalCommand(s.wake)
			return r.requireExecution()
		case <-w.done:
		}
	} else if !signalClosed(w.done) {
		return nil
	}
	if err := r.requireExecution(); err != nil || w.err != nil {
		return errors.Join(err, w.err)
	}
	if err := r.commitAgent(context.WithoutCancel(ctx), w.source, tool.InputResultExecution, w.result); err != nil {
		return err
	}
	w.slot.Release()
	return nil
}

func (r *Runtime) commitAgent(ctx context.Context, b session.BackgroundAgent, source tool.InputResultOrigin, result tool.InvocationResult) (err error) {
	defer func() {
		if err != nil {
			r.blockExecution()
		}
	}()
	d, p, err := session.NewBackgroundAgentFinishedDraft(b, source, result)
	if err != nil {
		return err
	}
	records, err := r.journal.AppendBatch(ctx, []session.RecordDraft{d})
	if err != nil || !receiptsAfter(records, 1, b.Receipt) {
		return fault.Wrap(fault.CodeSessionWrite, "persist background agent failed", err)
	}
	settlement := session.AgentSettlement{Sequence: records[0].Sequence, Outcome: p}
	if r.toolHistory != nil {
		if err := r.toolHistory.AgentFinished(settlement); err != nil {
			return err
		}
	}
	report := b.Report(settlement)
	s := &r.agents
	s.mu.Lock()
	s.current, s.pending, s.finished = nil, &report, settlement.Sequence
	s.mu.Unlock()
	signalCommand(s.wake)
	return nil
}

func (r *Runtime) closeAgent(ctx context.Context) error {
	s := &r.agents
	s.cancel("")
	s.mu.Lock()
	w := s.current
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	<-w.done
	if w.paired && !r.executionUnavailable() && w.err == nil {
		if err := r.collectAgent(ctx, false); err == nil {
			return nil
		} else {
			w.slot.Release()
			return err
		}
	}
	w.slot.Release()
	return w.err
}

// ReconcileBackgroundAgent 只接纳已核验的独立义务，恢复时不重启子操作。
func (r *Runtime) ReconcileBackgroundAgent(ctx context.Context, b session.BackgroundAgent, source tool.InputResultOrigin, result tool.InvocationResult) error {
	if b.Parent.ThreadID != r.threadID || b.Parent.SessionID != r.sessionID || !r.beginPreparation() {
		return errors.New("invalid agent recovery owner")
	}
	defer r.endPreparation()
	return r.commitAgent(ctx, b, source, result)
}

func (r *Runtime) RestoreAgentReport(high uint64, report *session.PendingAgentReport) error {
	if !r.beginPreparation() {
		return errors.New("invalid agent report owner")
	}
	defer r.endPreparation()
	if report != nil {
		p := *report
		if p.Source.Thread != r.threadID || p.Source.Finished != high || p.Origin.SessionID != r.sessionID {
			return errors.New("invalid restored agent identity")
		}
		r.agents.pending = &p
	}
	r.agents.finished = high
	return nil
}
