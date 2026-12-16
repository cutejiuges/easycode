package runtime

import (
	"context"
	"errors"
	"slices"

	"easycode/internal/domain"
)

func (r *Runtime) readyHookFeedback() []domain.AsyncHookItem {
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := deliveryByteLimit
	var out []domain.AsyncHookItem
	for _, v := range b.ready {
		if v.size > remaining {
			break
		}
		remaining -= v.size
		out = append(out, v.item)
	}
	return out
}
func (b *hookBackground) removeFeedback(match func(readyFeedback) bool, phase string, code domain.HookCode) {
	b.ready = slices.DeleteFunc(b.ready, func(v readyFeedback) bool {
		if !match(v) {
			return false
		}
		key := v.item.Reference.Key()
		a := b.status[key]
		if a.RunID == v.item.RunID {
			a.Phase = phase
			a.Code = code
			b.status[key] = a
		}
		b.bytes -= v.size
		return true
	})
}
func (r *Runtime) resolveHookFeedback(items []domain.AsyncHookItem, committed bool) {
	if len(items) == 0 {
		return
	}
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	phase, code := "failed", domain.HookFeedbackBudgetExceeded
	if committed {
		phase, code = "delivered", domain.HookOK
	}
	b.removeFeedback(func(v readyFeedback) bool { return slices.Contains(items, v.item) }, phase, code)
}
func (r *Runtime) dropHookFeedback(ref domain.HookReference, removed bool) {
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removeFeedback(func(v readyFeedback) bool { return v.item.Reference == ref }, "invalidated", domain.HookCancelled)
	if removed {
		delete(b.status, ref.Key())
	}
}

// cancelHookWork 在锁内撤销尚未消费的资格，锁外取消已取得执行权的进程。
func (r *Runtime) cancelHookWork(turn domain.TurnID) {
	b := &r.background
	var cancels []context.CancelFunc
	b.mu.Lock()
	if turn == "" {
		b.stopping = true
	} else {
		b.cancelled = turn
		b.removeFeedback(func(v readyFeedback) bool { return v.turn == turn }, "invalidated", domain.HookCancelled)
	}
	matches := func(j *hookJob) bool { return turn == "" || j.turn == turn && !j.cleanupOnly() }
	b.waiting = slices.DeleteFunc(b.waiting, func(j *hookJob) bool {
		if !matches(j) {
			return false
		}
		b.update(j, "invalidated", domain.HookCancelled)
		return true
	})
	for _, j := range b.running {
		if matches(j) {
			j.invalid = true
			if j.cancel != nil {
				cancels = append(cancels, j.cancel)
			}
		}
	}
	b.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// quiesceHookWork 在交接前结算已接纳运行，已完成的待投正文保留到接管确认。
func (r *Runtime) quiesceHookWork() error {
	b := &r.background
	r.cancelHookWork("")
	var err error
	for {
		b.mu.Lock()
		if len(b.running) == 0 {
			b.stopping = false
			b.mu.Unlock()
			return err
		}
		b.mu.Unlock()
		err = errors.Join(err, r.settleHook(context.Background(), <-b.finished))
	}
}
