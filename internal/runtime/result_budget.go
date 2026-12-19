package runtime

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func (tg *toolGroup) resultAllowance(inv tool.Invocation) (int, error) {
	call := tg.toolCalls[inv.InvocationID()]
	if tg.recovery || tg.resultBudget == nil || call == nil || call.resultSequence != 0 || call.original.Capability() != inv.Capability() {
		return 0, errors.New("result allowance has no matching source")
	}
	if call.ticket != nil {
		base := call.ticket.BaseAllowance()
		if base == 0 {
			return 0, errors.New("result reservation is no longer active")
		}
		return base, nil
	}
	return tg.resultBudget.Allowance(inv.Capability())
}

// freezeResult 仅处理在线提交，依据真实调用所属的回合账本冻结。
func (tg *toolGroup) freezeResult(result tool.InvocationResult) (tool.InvocationResult, error) {
	evidence, err := tg.resultEvidence(result)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	return tg.freezeResultUsingEvidence(result, evidence)
}
func (tg *toolGroup) freezeResultUsingEvidence(result tool.InvocationResult, evidence tool.InputResultEvidence) (tool.InvocationResult, error) {
	state := tg.toolCalls[result.InvocationID()]
	if tg.recovery || tg.resultBudget == nil || state == nil || state.original.Capability() != result.Capability() || state.resultSequence != 0 {
		return tool.InvocationResult{}, errors.New("result ticket invocation mismatch")
	}
	if state.ticket == nil {
		ticket, err := tg.resultBudget.Reserve(result.Capability(), domain.ModelFeedbackCount(evidence.Selection().Plan().Hooks) > 0)
		if err != nil {
			return tool.InvocationResult{}, err
		}
		state.ticket = ticket
	}
	if len(state.preFeedback) > 0 {
		var plan *domain.PostHookPlan
		if post := state.post; post != nil {
			plan = &post.plan
		}
		var err error
		result, err = tool.FreezePreFeedback(result, evidence, state.preFeedback, state.ticket.Reservation(), plan)
		state.preFeedback = nil
		if err != nil {
			return tool.InvocationResult{}, err
		}
	}
	return tool.FreezeInputRewriteResult(result, evidence, state.ticket.BaseAllowance(), result.Budget().Reason())
}

func (call *toolExecutionCall) commitResultBudget(result tool.InvocationResult, sequence uint64) error {
	if call.ticket == nil {
		return errors.New("missing result budget ticket")
	}
	if err := call.ticket.CommitBase(result.Budget()); err != nil {
		return err
	}
	if used := result.PreFeedbackBytes(); used > 0 {
		if err := call.ticket.CommitFeedback(sequence, used); err != nil {
			return err
		}
	}
	if call.post == nil {
		return call.closeResultTicket()
	}
	return nil
}

func (call *toolExecutionCall) closeResultTicket() error {
	if err := call.ticket.Close(); err != nil {
		return err
	}
	call.ticket = nil
	return nil
}
