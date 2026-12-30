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
	if err := plan.CheckAgentEvidence(); err != nil {
		return err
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
	calls := plan.Calls()
	tg := toolGroup{session: runtime, recovery: true, phase: groupExecuting, ordered: make([]*toolExecutionCall, 0, len(calls))}
	for _, call := range calls {
		if err := tg.registerToolCall(call.Origin, call.Invocation, call.ReadySequence); err != nil {
			return err
		}
		state := tg.toolCalls[call.Invocation.InvocationID()]
		state.approvalSequence = call.ApprovalSequence
		state.resultOrigin = tool.InputResultRecovery
		if call.Hooks != nil {
			g := call.Hooks.Clone()
			state.pre = &g
			state.detailSequence = max(g.PlanSequence, g.StartedSequence, g.DecisionSequence)
		}
		// 审批或执行前中断时，已写入的 Post 计划也约束下一张回执。
		if g := call.PostHooks; g != nil {
			state.post = &postHookCall{
				plan: g.Plan.Clone(), history: g.Clone(),
				finished:       append([]domain.HookFinished(nil), g.Finished...),
				detailSequence: max(g.PlanSequence, g.StartedSequence, g.TerminalSequence),
			}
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
			if err := state.rememberToolResult(call.Result, call.ResultSequence); err != nil {
				return err
			}
		}
	}

	outcomeUncertain := false
	for _, call := range calls {
		if call.Hooks != nil && call.Hooks.Decision == nil {
			_, err := tg.reconcileHookGate(reconcileContext, plan.TurnID(), call)
			if err != nil {
				return err
			}

			outcomeUncertain = outcomeUncertain || call.Hooks.Started != nil
			continue
		}
		result := call.Result
		if call.State != session.ReplayedToolCallResult {
			var err error
			if call.State == session.ReplayedToolCallStarted && call.Invocation.Capability() == tool.CapabilityAgent {
				result, err = plan.AgentEvidenceFor(call.Invocation.InvocationID())
				if err != nil {
					return err
				}
			}
			if result.InvocationID() != "" {
				tg.toolCalls[result.InvocationID()].resultOrigin = tool.InputResultExecution
				err = tg.appendFrozenResult(reconcileContext, plan.TurnID(), &result)
			} else {
				result, err = tg.compensateToolResult(reconcileContext, call)
			}
			if err != nil {
				return err
			}
		}
		outcomeUncertain = outcomeUncertain || call.OutcomeUncertain() || result.Status() == tool.ResultOutcomeUncertain
		postUncertain, err := tg.reconcilePostHooks(reconcileContext, plan.TurnID(), result)
		if err != nil {
			return err
		}
		outcomeUncertain = outcomeUncertain || postUncertain
	}
	if err := tg.commitToolOutputs(reconcileContext, plan.TurnID()); err != nil {
		return err
	}
	return runtime.appendFailedToolTurn(reconcileContext, plan.TurnID(), outcomeUncertain)
}

// compensateToolResult 只对已验证的缺口生成一次安全结果，依据原计划冻结改参说明与正文。
func (tg *toolGroup) compensateToolResult(ctx context.Context, call session.ReplayedToolCall) (tool.InvocationResult, error) {
	inv, err := call.ResultInvocation()
	if err != nil {
		return tool.InvocationResult{}, err
	}
	var result tool.InvocationResult
	switch call.State {
	case session.ReplayedToolCallReady:
		code := "session_interrupted_before_execution"
		preview := "Tool cancelled: session interrupted before execution"
		if inv.Capability().RequiresApproval() && call.ApprovalSequence == 0 {
			code = "session_interrupted_before_approval"
			preview = "Tool cancelled: session interrupted before approval"
			if inv.Capability() == tool.CapabilityExec {
				preview = "Exec cancelled: session interrupted before approval"
			}
		}
		result = tool.NewInvocationErrorResult(inv, tool.ResultCancelled, code, preview)
	case session.ReplayedToolCallStarted:
		result = tool.NewInvocationErrorResult(inv, tool.ResultOutcomeUncertain, "outcome_uncertain", "Tool failed: execution outcome is uncertain")
	default:
		return tool.InvocationResult{}, fault.New(fault.CodeSessionCorruption, "tool recovery call state is invalid")
	}
	allowance := tool.SafetyResultBytes
	if call.PostHooks != nil {
		allowance = call.PostHooks.Plan.Allowance - call.PostHooks.Plan.Reservation
	}
	evidence, err := tg.resultEvidence(result)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	frozen, err := tool.FreezeInputRewriteResult(result, evidence, allowance, tool.BudgetRecovery)
	if err != nil {
		return tool.InvocationResult{}, fault.Wrap(fault.CodeSessionCorruption, "invalid tool compensation", err)
	}
	err = tg.appendFrozenResult(ctx, call.Origin.TurnID, &frozen)
	return frozen, err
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
		runtime.blockExecution()
		return fault.Wrap(fault.CodeSessionWrite, "build tool turn failure failed", err)
	}
	if _, err := runtime.journal.AppendBatch(ctx, []session.RecordDraft{draft}); err != nil {
		runtime.blockExecution()
		return fault.Wrap(fault.CodeSessionWrite, "persist tool turn failure failed", err)
	}
	return nil
}
