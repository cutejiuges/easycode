package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// ReconcileToolTurn 在宿主接收新输入前，根据已持久化的事实收口中断的工具回合。
func (runtime *Runtime) ReconcileToolTurn(ctx context.Context, plan session.ToolRecoveryPlan) error {
	if ctx == nil {
		return fault.New(fault.CodeSessionCorruption, "tool recovery context is required")
	}
	if runtime == nil || runtime.conversation == nil || runtime.journal == nil {
		return fault.New(fault.CodeSessionCorruption, "tool recovery runtime is not configured")
	}
	if err := plan.Validate(); err != nil {
		return fault.Wrap(fault.CodeSessionCorruption, "tool recovery plan is invalid", err)
	}
	if err := runtime.beginRecovery(); err != nil {
		return err
	}
	defer runtime.endRecovery()
	defer runtime.clearTurnObservations()

	reconcileContext := context.WithoutCancel(ctx)
	runtime.clearFileState()
	if outputs := plan.Outputs(); outputs.Committed() {
		return runtime.appendFailedToolTurn(reconcileContext, plan.TurnID(), outputs == session.ToolOutputsPairedUncertain)
	}
	tg := toolTurnState{session: runtime}
	calls := plan.Calls()
	for _, call := range calls {
		if err := tg.registerToolCall(call.Origin, call.Invocation); err != nil {
			return err
		}
		state := tg.toolCalls[call.Invocation.InvocationID()]
		state.resultOrigin = tool.InputResultRecovery
		if call.Hooks != nil {
			g := call.Hooks.Clone()
			state.pre = &g
		}
		admission, err := call.ExecutionAdmission()
		if err != nil {
			return err
		}
		state.admission = admission
		if call.State == session.ReplayedToolCallResult {
			if call.Result.Budget().Reason() != tool.BudgetRecovery {
				state.resultOrigin = tool.InputResultExecution
			}
			if _, err := tg.rememberToolResult(plan.TurnID(), call.Result); err != nil {
				return err
			}
		}
	}
	results := make([]tool.InvocationResult, 0, len(calls))
	outcomeUncertain := false
	for _, call := range calls {
		recoveryAllowance := tool.SafetyResultBytes
		if call.PostHooks != nil {
			recoveryAllowance = call.PostHooks.Plan.Allowance - call.PostHooks.Plan.Reservation
		}
		if call.Hooks != nil && call.Hooks.Decision == nil {
			result, err := tg.reconcileHookGate(reconcileContext, plan.TurnID(), call)
			if err != nil {
				return err
			}
			results = append(results, result)
			outcomeUncertain = outcomeUncertain || call.Hooks.Started != nil
			continue
		}
		effective, effectiveErr := call.ResultInvocation()
		if effectiveErr != nil {
			return effectiveErr
		}
		var result tool.InvocationResult
		switch call.State {
		case session.ReplayedToolCallReady:
			code := "session_interrupted_before_execution"
			preview := "Tool cancelled: session interrupted before execution"
			if call.Invocation.Capability().RequiresApproval() && call.ApprovalSequence == 0 {
				code = "session_interrupted_before_approval"
				preview = "Tool cancelled: session interrupted before approval"
				if call.Invocation.Capability() == tool.CapabilityExec {
					preview = "Exec cancelled: session interrupted before approval"
				}
			}
			result = tool.NewInvocationErrorResult(
				effective, tool.ResultCancelled, code, preview,
			)
			result, _ = tool.FinalizeResult(result, recoveryAllowance, tool.BudgetRecovery)
			if err := tg.persistToolResult(reconcileContext, plan.TurnID(), &result); err != nil {
				return err
			}
		case session.ReplayedToolCallStarted:
			result = tool.NewInvocationErrorResult(
				effective, tool.ResultOutcomeUncertain, "outcome_uncertain",
				"Tool failed: execution outcome is uncertain",
			)
			result, _ = tool.FinalizeResult(result, recoveryAllowance, tool.BudgetRecovery)
			if err := tg.persistToolResult(reconcileContext, plan.TurnID(), &result); err != nil {
				return err
			}
			outcomeUncertain = true
		case session.ReplayedToolCallResult:
			result = call.Result
			outcomeUncertain = outcomeUncertain || call.OutcomeUncertain()
		default:
			return fault.New(fault.CodeSessionCorruption, "tool recovery call state is invalid")
		}
		postUncertain, err := tg.reconcilePostHooks(reconcileContext, plan.TurnID(), call, result)
		if err != nil {
			return err
		}
		outcomeUncertain = outcomeUncertain || postUncertain
		results = append(results, result)
	}
	if err := tg.commitToolOutputs(reconcileContext, plan.TurnID(), results); err != nil {
		return err
	}
	return runtime.appendFailedToolTurn(reconcileContext, plan.TurnID(), outcomeUncertain)
}

func (runtime *Runtime) appendFailedToolTurn(
	ctx context.Context,
	turnID domain.TurnID,
	outcomeUncertain bool,
) error {
	code := "session_interrupted"
	message := "session tool turn was interrupted"
	if outcomeUncertain {
		code = "outcome_uncertain"
		message = "tool turn outcome is uncertain"
	}
	draft, err := session.NewTurnFailedDraft(turnID, session.TurnFailedPayload{
		Code: code, Message: message,
	})
	if err != nil {
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeSessionWrite, "build tool turn failure failed", err)
	}
	if _, err := runtime.journal.AppendBatch(ctx, []session.RecordDraft{draft}); err != nil {
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeSessionWrite, "persist tool turn failure failed", err)
	}
	return nil
}
