package runtime

import (
	"context"
	"fmt"
	"slices"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// ActivateHooks 仅由宿主在真正接管会话后调用。
func (r *Runtime) ActivateHooks() {
	b := &r.background
	b.mu.Lock()
	b.active = true
	b.mu.Unlock()
}

// retireHooks 只登记原因，实际退役由持有控制权的循环在交还 writer 前完成。
func (r *Runtime) retireHooks(reason string) bool {
	b := &r.background
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active && !b.retired && b.retireReason == "" {
		b.retireReason = reason
		return true
	}
	return false
}

func (r *Runtime) closeHookOwner() error {
	err := r.quiesceHookWork()
	b := &r.background
	b.mu.Lock()
	active, reason := b.active && !b.retired, b.retireReason
	b.retired = true
	b.ready = nil
	b.bytes = 0
	b.mu.Unlock()
	if active && err == nil {
		if reason == "" {
			reason = "shutdown"
		}
		r.observe(context.Background(), domain.HookObservation{Event: domain.HookSessionEnd, Reason: reason})
	}
	return err
}

// observationEnabled 在一次加锁内检查同一入口可能触发的事件，派发时再按具体目标复核。
func (r *Runtime) observationEnabled(events ...domain.HookEvent) bool {
	h := &r.hooks
	if !r.interactiveApprovals || r.executionBlocked.Load() || h.cleanupUncertain.Load() {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, d := range h.snapshot.Declarations() {
		if slices.Contains(events, d.Reference.Event) {
			key := d.Reference.Key()
			if !h.disabled[key] && h.trust[key] == protocol.HookTrustSession {
				return true
			}
		}
	}
	return false
}

func observationDetail(o domain.HookObservation) string {
	if !o.Provider.Valid() {
		return o.Filter()
	}
	text := fmt.Sprintf("%s · %s · %s #%d", o.Kind, o.Model, o.RequestID, o.Attempt)
	if o.Duration != nil {
		text += fmt.Sprintf(" · %s %d ms · sent=%t", o.Status, *o.Duration, *o.Sent)
	}
	if o.Usage != nil {
		metric := func(v domain.UsageMetricFields) string {
			if v.Value == nil {
				return string(v.State)
			}
			return fmt.Sprint(*v.Value)
		}
		u := o.Usage
		text += fmt.Sprintf(" · input=%s read=%s write=%s output=%s reasoning=%s", metric(u.InputUncached), metric(u.CacheRead), metric(u.CacheWrite), metric(u.Output), metric(u.ReasoningOutput))
	}
	return text
}

// observe 不持久化、不弹窗，所有模式共用触发时刻和绝对期限。
func (r *Runtime) observe(ctx context.Context, o domain.HookObservation) {
	if !r.observationEnabled(o.Event) || ctx.Err() != nil || r.journal.Poisoned() {
		return
	}
	cfg := r.captureHookExecution()
	budget := time.Second
	if o.Event == domain.HookSessionEnd {
		budget = 1500 * time.Millisecond
	}
	deadline := cfg.now().Add(budget)
	o.SessionID, o.ThreadID, o.CWD = r.sessionID, r.threadID, cfg.workspace
	input, err := domain.NewObservationInput(o)
	if err != nil {
		return
	}
	target, _ := input.ObservationTarget()
	activation, err := r.hookActivation()
	if err != nil {
		return
	}
	syncChecks, asyncChecks, err := cfg.snapshot.SelectChecks(input, target)
	if err == domain.HookMatchLimit {
		r.background.skipExcess(cfg.snapshot, input, target)
	}
	if err != nil {
		return
	}
	for i, d := range append(syncChecks, asyncChecks...) {
		if ctx.Err() != nil || r.executionBlocked.Load() {
			return
		}
		if o.Event == domain.HookNotification && !r.noticeCurrent(&o) {
			return
		}
		if !r.hookTrusted(d) {
			continue
		}
		id, err := domain.NewIndependentHookIdentity(target, d.Reference, activation, i)
		if err != nil {
			return
		}
		j := &hookJob{id: id, input: input, declaration: d, turn: o.TurnID, config: cfg, deadline: deadline, detail: observationDetail(o)}
		if o.Event == domain.HookNotification {
			notice := o
			j.notice = &notice
		}
		if d.Reference.Async {
			_ = r.queueHook(ctx, j)
			continue
		}
		r.runObservation(ctx, j)
	}
}

func (r *Runtime) runObservation(ctx context.Context, j *hookJob) {
	b := &r.background
	remaining, code := r.prepareHookJob(ctx, j)
	if code != domain.HookOK {
		b.syncStatus(j, "skipped", code)
		return
	}
	b.syncStatus(j, "running", domain.HookOK)
	execution, _ := j.config.runTimedHook(ctx, remaining, j.id, j.declaration, j.input)
	if execution.Result.Status == domain.HookContinue {
		b.syncStatus(j, "completed", domain.HookOK)
	} else {
		b.syncStatus(j, "failed", execution.Result.Code)
	}
}
