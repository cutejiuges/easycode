package runtime

import (
	"context"

	"easycode/internal/domain"
)

func (r *Runtime) dispatchSessionStart(ctx context.Context, t domain.SessionStartTarget) error {
	cfg := r.captureHookExecution()
	if !cfg.snapshot.HasAsync(domain.HookSessionStart) {
		return nil
	}
	target, err := domain.NewSessionStartHookTarget(t)
	if err != nil {
		return err
	}
	input, err := domain.NewSessionStartHookInput(r.sessionID, r.threadID, t, cfg.workspace)
	if err != nil {
		return nil
	}
	return r.dispatchAsync(ctx, cfg, target, input, nil)
}

func (r *Runtime) dispatchStop(ctx context.Context, turn domain.TurnID, index uint32, active bool) error {
	cfg := r.captureHookExecution()
	if !cfg.snapshot.HasAsync(domain.HookStop) || ctx.Err() != nil {
		return nil
	}
	sample := domain.AssistantSampleReference{TurnID: turn, SampleIndex: index}
	text, err := r.conversation.ProjectAssistantSample(sample)
	if err != nil {
		return nil
	}
	stop, err := domain.NewStopInput(r.sessionID, r.threadID, sample, cfg.workspace, active, text.Text())
	if err != nil {
		return nil
	}
	input, err := domain.NewStopHookInput(stop)
	if err != nil {
		return nil
	}
	target, _ := domain.NewStopHookTarget(sample)
	return r.dispatchAsync(ctx, cfg, target, input, nil)
}

func (r *Runtime) dispatchCompact(ctx context.Context, id domain.CompactionID, scope domain.CompactionScope, instructions string, summary *domain.ContextSummary) error {
	cfg := r.captureHookExecution()
	var input domain.HookInput
	var err error
	if summary == nil {
		if !cfg.snapshot.HasAsync(domain.HookPreCompact) {
			return nil
		}
		input, err = domain.NewPreCompactHookInput(r.sessionID, r.threadID, id, scope, cfg.workspace, instructions)
	} else {
		if !cfg.snapshot.HasAsync(domain.HookPostCompact) {
			return nil
		}
		input, err = domain.NewPostCompactHookInput(r.sessionID, r.threadID, id, scope, cfg.workspace, *summary)
	}
	if err != nil {
		return nil
	}
	target, _ := domain.NewCompactionHookTarget(id, scope)
	return r.dispatchAsync(ctx, cfg, target, input, nil)
}
