package runtime

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func (tg *toolTurnState) resultAllowance(capability tool.CapabilityID) (int, error) {
	if tg.resultTicket != nil {
		if tg.resultTicketCapability != capability {
			return 0, errors.New("result ticket capability mismatch")
		}
		return tg.resultTicket.BaseAllowance(), nil
	}
	if tg.resultBudget != nil {
		return tg.resultBudget.Allowance(capability)
	}
	if capability == tool.CapabilityGlob || capability == tool.CapabilityGrep {
		return tool.MaxSearchPreviewBytes, nil
	}
	if capability == tool.CapabilityQuestion {
		return tool.MaxQuestionPreviewBytes, nil
	}
	if capability == tool.CapabilityTaskProgress {
		return tool.MaxTaskPreviewBytes, nil
	}
	return tool.MaxModelPreviewBytes, nil
}

// freezeResult 由 turn owner 在提交前执行一次；恢复只重用已有预算事实。
func (tg *toolTurnState) freezeResult(result tool.InvocationResult) (tool.InvocationResult, error) {
	evidence, err := tg.resultEvidence(result)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	return tg.freezeResultUsingEvidence(result, evidence)
}
func (tg *toolTurnState) freezeResultUsingEvidence(result tool.InvocationResult, evidence tool.InputResultEvidence) (tool.InvocationResult, error) {
	if tg.resultBudget == nil {
		return tool.FreezeInputRewriteResult(result, evidence, result.Budget().Allowance(), result.Budget().Reason())
	}
	if tg.resultTicket == nil {
		ticket, err := tg.resultBudget.Reserve(result.Capability(), domain.ModelFeedbackCount(evidence.Selection().Plan().Hooks) > 0)
		if err != nil {
			return tool.InvocationResult{}, err
		}
		tg.resultTicket = ticket
		tg.resultTicketInvocation = result.InvocationID()
		tg.resultTicketCapability = result.Capability()
		tg.resultTicketPost = false
	}
	if tg.resultTicketInvocation != result.InvocationID() || tg.resultTicketCapability != result.Capability() {
		return tool.InvocationResult{}, errors.New("result ticket invocation mismatch")
	}
	if state := tg.toolCalls[result.InvocationID()]; state != nil && len(state.preFeedback) > 0 {
		var plan *domain.PostHookPlan
		if post := state.post; post != nil {
			plan = &post.plan
		}
		var err error
		result, err = tool.FreezePreFeedback(result, evidence, state.preFeedback, tg.resultTicket.Reservation(), plan)
		state.preFeedback = nil
		if err != nil {
			return tool.InvocationResult{}, err
		}
	}
	return tool.FreezeInputRewriteResult(result, evidence, tg.resultTicket.BaseAllowance(), result.Budget().Reason())
}

func (tg *toolTurnState) resultBodyAllowance(invocation tool.Invocation) (int, error) {
	allowance, err := tg.resultAllowance(invocation.Capability())
	if err != nil {
		return 0, err
	}
	state := tg.toolCalls[invocation.InvocationID()]
	if state == nil {
		return 0, errors.New("tool input has no source")
	}
	selection, err := state.selection()
	if err != nil {
		return 0, err
	}
	return tool.InputRewriteBodyAllowance(selection, allowance)
}

func (tg *toolTurnState) commitResultBudget(result tool.InvocationResult, sequence uint64) error {
	if tg.resultBudget == nil {
		return nil
	}
	if tg.resultTicket == nil || tg.resultTicketInvocation != result.InvocationID() {
		return errors.New("missing result budget ticket")
	}
	if err := tg.resultTicket.CommitBase(result.Budget()); err != nil {
		return err
	}
	if used := result.PreFeedbackBytes(); used > 0 {
		if err := tg.resultTicket.CommitFeedback(sequence, used); err != nil {
			return err
		}
	}
	if !tg.resultTicketPost {
		return tg.closeResultTicket()
	}
	return nil
}
func (tg *toolTurnState) closeResultTicket() error {
	if tg.resultTicket == nil {
		return nil
	}
	if err := tg.resultTicket.Close(); err != nil {
		return err
	}
	tg.resetResultTicket()
	return nil
}
