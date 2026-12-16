package runtime

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func (runtime *Runtime) resultAllowance(capability tool.CapabilityID) (int, error) {
	if runtime.toolTurn.resultTicket != nil {
		if runtime.toolTurn.resultTicketCapability != capability {
			return 0, errors.New("result ticket capability mismatch")
		}
		return runtime.toolTurn.resultTicket.BaseAllowance(), nil
	}
	if runtime.toolTurn.resultBudget != nil {
		return runtime.toolTurn.resultBudget.Allowance(capability)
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
func (runtime *Runtime) freezeResult(result tool.InvocationResult) (tool.InvocationResult, error) {
	evidence, err := runtime.resultEvidence(result)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	return runtime.freezeResultUsingEvidence(result, evidence)
}
func (runtime *Runtime) freezeResultUsingEvidence(result tool.InvocationResult, evidence tool.InputResultEvidence) (tool.InvocationResult, error) {
	if runtime.toolTurn.resultBudget == nil {
		return tool.FreezeInputRewriteResult(result, evidence, result.Budget().Allowance(), result.Budget().Reason())
	}
	if runtime.toolTurn.resultTicket == nil {
		ticket, err := runtime.toolTurn.resultBudget.Reserve(result.Capability(), domain.ModelFeedbackCount(evidence.Selection().Plan().Hooks) > 0)
		if err != nil {
			return tool.InvocationResult{}, err
		}
		runtime.toolTurn.resultTicket = ticket
		runtime.toolTurn.resultTicketInvocation = result.InvocationID()
		runtime.toolTurn.resultTicketCapability = result.Capability()
		runtime.toolTurn.resultTicketPost = false
	}
	if runtime.toolTurn.resultTicketInvocation != result.InvocationID() || runtime.toolTurn.resultTicketCapability != result.Capability() {
		return tool.InvocationResult{}, errors.New("result ticket invocation mismatch")
	}
	if state := runtime.toolTurn.toolCalls[result.InvocationID()]; state != nil && len(state.preFeedback) > 0 {
		var plan *domain.PostHookPlan
		if post := state.post; post != nil {
			plan = &post.plan
		}
		var err error
		result, err = tool.FreezePreFeedback(result, evidence, state.preFeedback, runtime.toolTurn.resultTicket.Reservation(), plan)
		state.preFeedback = nil
		if err != nil {
			return tool.InvocationResult{}, err
		}
	}
	return tool.FreezeInputRewriteResult(result, evidence, runtime.toolTurn.resultTicket.BaseAllowance(), result.Budget().Reason())
}

func (runtime *Runtime) resultBodyAllowance(invocation tool.Invocation) (int, error) {
	allowance, err := runtime.resultAllowance(invocation.Capability())
	if err != nil {
		return 0, err
	}
	state := runtime.toolTurn.toolCalls[invocation.InvocationID()]
	if state == nil {
		return 0, errors.New("tool input has no source")
	}
	selection, err := state.selection()
	if err != nil {
		return 0, err
	}
	return tool.InputRewriteBodyAllowance(selection, allowance)
}

func (runtime *Runtime) commitResultBudget(result tool.InvocationResult, sequence uint64) error {
	if runtime.toolTurn.resultBudget == nil {
		return nil
	}
	if runtime.toolTurn.resultTicket == nil || runtime.toolTurn.resultTicketInvocation != result.InvocationID() {
		return errors.New("missing result budget ticket")
	}
	if err := runtime.toolTurn.resultTicket.CommitBase(result.Budget()); err != nil {
		return err
	}
	if used := result.PreFeedbackBytes(); used > 0 {
		if err := runtime.toolTurn.resultTicket.CommitFeedback(sequence, used); err != nil {
			return err
		}
	}
	if !runtime.toolTurn.resultTicketPost {
		return runtime.closeResultTicket()
	}
	return nil
}
func (runtime *Runtime) closeResultTicket() error {
	if runtime.toolTurn.resultTicket == nil {
		return nil
	}
	if err := runtime.toolTurn.resultTicket.Close(); err != nil {
		return err
	}
	runtime.toolTurn.resetResultTicket()
	return nil
}
