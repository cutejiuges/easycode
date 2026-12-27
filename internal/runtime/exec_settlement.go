package runtime

import (
	"context"
	"errors"

	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (s *commandSlot) acknowledge(id tool.InvocationID, sequence uint64) error {
	s.mu.Lock()
	w := s.current
	if w == nil || !w.accepted || w.target.Invocation != string(id) || w.command.Receipt != 0 {
		s.mu.Unlock()
		return errors.New("background receipt lost its execution")
	}
	w.command.Receipt = sequence
	s.mu.Unlock()
	signalCommand(s.wake)
	return nil
}

func (s *commandSlot) pair(sequence uint64) {
	s.mu.Lock()
	if w := s.current; w != nil && w.command.Receipt == sequence {
		w.paired = true
	}
	s.mu.Unlock()
	signalCommand(s.wake)
}

// collectCommand 由正在提交的回合或空闲循环独占，不能在审批、检查或原生批次中途调用。
func (r *Runtime) collectCommand(ctx context.Context, wait bool) error {
	s := &r.commands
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
			return nil
		case <-w.done:
		}
	} else {
		select {
		case <-w.done:
		default:
			return nil
		}
	}
	if r.executionBlocked.Load() || r.journal.Poisoned() {
		return fault.New(fault.CodeSessionWrite, "background command cannot be settled")
	}
	seq, err := r.commitCommand(ctx, w.command, tool.InputResultExecution, w.result)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.current, s.finished = nil, seq
	s.mu.Unlock()
	signalCommand(s.wake)
	if s.uncertain.Load() {
		r.blockExecution()
		return fault.New(fault.CodeSessionWrite, "background command outcome is uncertain")
	}
	return nil
}

// 关闭始终等候原始清理信号。未确认配对的结果只能由下次激活补偿。
func (r *Runtime) closeCommand(ctx context.Context) error {
	s := &r.commands
	s.cancelTurn("")
	s.mu.Lock()
	w := s.current
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	<-w.done
	return r.collectCommand(ctx, false)
}

// ReconcileBackgroundCommand 在工具配对和延后检查补偿后封存孤立回执，不再启动进程。
func (r *Runtime) ReconcileBackgroundCommand(ctx context.Context, b session.BackgroundCommand) error {
	if !r.beginPreparation() {
		return fault.New(fault.CodeSessionBusy, "session is already active")
	}
	defer r.endPreparation()
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := r.commitCommand(ctx, b, tool.InputResultRecovery, b.Interrupted())
	return err
}

func (r *Runtime) commitCommand(ctx context.Context, b session.BackgroundCommand, source tool.InputResultOrigin, result tool.InvocationResult) (seq uint64, err error) {
	defer func() {
		if err != nil {
			r.blockExecution()
		}
	}()
	if err := r.validateResultArtifacts(result); err != nil {
		return 0, err
	}
	draft, err := session.NewBackgroundExecFinishedDraft(b, source, result)
	if err != nil {
		return 0, err
	}
	records, err := r.journal.AppendBatch(context.WithoutCancel(ctx), []session.RecordDraft{draft})
	if err != nil {
		return 0, fault.Wrap(fault.CodeSessionWrite, "persist background command failed", err)
	}
	if !receiptsAfter(records, 1, b.Receipt) {
		return 0, fault.New(fault.CodeSessionWrite, "missing command settlement sequence")
	}
	seq = records[0].Sequence
	if r.toolHistory != nil {
		if err := r.toolHistory.CommandFinished(b.Receipt, session.CommandOutcome{Sequence: seq, Source: source, Result: result}); err != nil {
			return 0, err
		}
	}
	if r.artifactReferences != nil {
		if err := r.artifactReferences.AuthorizeCommitted(result); err != nil {
			return 0, err
		}
	}
	return seq, nil
}
