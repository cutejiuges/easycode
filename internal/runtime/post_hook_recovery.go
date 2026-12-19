package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// reconcilePostHooks 只重用 durable 前缀，不读取配置、artifact 或进程状态。
func (tg *toolGroup) reconcilePostHooks(ctx context.Context, turn domain.TurnID, result tool.InvocationResult) (bool, error) {
	owner := tg.toolCalls[result.InvocationID()]
	state := owner.post
	if state == nil {
		return false, nil
	}
	g := &state.history
	route, err := tool.SelectPostHookRoute(result, owner.admission)
	if err != nil {
		return false, err
	}
	state.route = route
	if g.Terminal != nil {
		terminal := g.Terminal.Clone()
		state.terminal = &terminal
		return terminal.Disposition == domain.PostHookUncertain, nil
	}
	disposition, code := domain.PostHookSkipped, domain.HookToolNotSuccessful
	var prefix []session.RecordDraft
	if route != domain.PostHookRouteNone && len(state.branch().Hooks) == 0 {
		code = domain.HookEventUnmatched
	}
	if len(state.branch().Hooks) > 0 {
		disposition, code = domain.PostHookCancelled, domain.HookPostInterrupted
		if g.Started != nil {
			disposition, code = domain.PostHookUncertain, domain.HookOutcomeUncertain
			stats := domain.HookRunResult{Identity: *g.Started, Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain, Origin: "recovery"}
			frozen, err := domain.NewEmptyHookFinished(stats, state.branch().Hooks[g.Started.Ordinal])
			if err != nil {
				return false, err
			}
			finished, err := session.NewHookExecutionFinishedDraft(turn, frozen)
			if err != nil {
				return false, err
			}
			state.finished = append(state.finished, frozen)
			prefix = append(prefix, finished)
		}
	}
	err = tg.completePostHooks(ctx, turn, result, state, disposition, code, "recovery", prefix)
	return disposition == domain.PostHookUncertain, err
}
