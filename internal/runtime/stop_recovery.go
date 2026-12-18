package runtime

import (
	"context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
)

// ReconcileStopTurn 只消费已验证的 durable 事实，不读取当前配置、输入队列或网络。
func (r *Runtime) ReconcileStopTurn(ctx context.Context, plan session.StopRecoveryPlan) error {
	if ctx == nil || r == nil || r.journal == nil || plan.Validate() != nil {
		return fault.New(fault.CodeSessionCorruption, "invalid stop recovery")
	}
	if err := r.beginRecovery(); err != nil {
		return err
	}
	defer r.endRecovery()
	op := operation{session: r}
	state := plan.State()
	if err := r.providerOperations.checkStopRecovery(state); err != nil {
		return err
	}
	check := &stopCheck{state: state}
	if state.Decision == nil {
		disposition, code, source := domain.StopCancelled, domain.HookStopInterrupted, domain.NewStopPlanSource()
		var prefix []session.RecordDraft
		if state.Started != nil {
			disposition, code = domain.StopUncertain, domain.HookOutcomeUncertain
			source, _ = domain.NewStopHookSource(state.Started.Ordinal)
			result := domain.HookRunResult{Identity: *state.Started, Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain, Origin: "recovery"}
			finished, err := domain.NewEmptyHookFinished(result, state.Plan.Checks()[state.Started.Ordinal])
			if err != nil {
				return err
			}
			draft, err := session.NewHookExecutionFinishedDraft(plan.TurnID(), finished)
			if err != nil {
				return err
			}
			check.state.Finished = append(check.state.Finished, finished)
			prefix = append(prefix, draft)
		} else if state.Plan.Kind() == domain.StopPlanUnavailable {
			disposition, code = domain.StopError, state.Plan.UnavailableCode()
		}
		_, err := op.decideStop(ctx, check, disposition, code, domain.HookOriginRecovery, source, prefix, domain.StopFeedback{}, nil)
		return err
	}
	if state.PendingFeedback() {
		feedback, _ := state.Decision.Feedback()
		candidate, err := domain.NewStopFeedbackOnly(feedback)
		if err != nil {
			return err
		}
		preparer := r.providerOperations.stop
		prepared, err := preparer.PrepareStopContinuation(candidate)
		if err != nil {
			return fault.New(fault.CodeSessionCorruption, "stop feedback recovery encoding failed")
		}
		defer discardStopCandidate(prepared)
		drafts, err := stopDeliveryDrafts(prepared)
		if err != nil {
			return err
		}
		records, err := r.commitHookFacts(ctx, drafts)
		if err != nil {
			return err
		}
		if err := r.installStopDelivery(prepared, records); err != nil {
			return err
		}
		check.state.DeliverySequence, check.state.DetailSequence = records[0].Sequence, records[0].Sequence
		if err := op.publishStop(plan.TurnID(), check.state, protocol.StopHookDelivered); err != nil {
			return err
		}
	}
	failed, err := session.NewTurnFailedDraft(plan.TurnID(), session.TurnFailedPayload{Code: "session_interrupted", Message: "session turn was interrupted"})
	if err != nil {
		return err
	}
	_, err = r.commitHookFacts(ctx, []session.RecordDraft{failed})
	return err
}
