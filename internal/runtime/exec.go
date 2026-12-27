package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func (tg *toolGroup) executeExecCall(ctx context.Context, emit Emitter, turnID domain.TurnID, invocation tool.Invocation, allowance int) (tool.InvocationResult, bool, error) {
	runtime := tg.session
	execInvocation, ok := invocation.Exec()
	if !ok || runtime.tools.PrepareExec == nil || runtime.tools.Exec == nil {
		return tool.InvocationResult{}, false, fault.New(fault.CodeTurnFailed, "Exec runtime is not configured")
	}
	finish := func(result tool.InvocationResult, aborted bool) (tool.InvocationResult, bool, error) {
		if err := tg.persistToolResult(context.WithoutCancel(ctx), turnID, &result); err != nil {
			return tool.InvocationResult{}, false, err
		}
		return result, aborted, nil
	}
	if ctx.Err() != nil {
		return finish(tool.NewExecErrorResult(execInvocation, tool.ResultCancelled, "cancelled", "Exec cancelled"), false)
	}
	candidate, err := runtime.tools.PrepareExec.Prepare(execInvocation)
	if err != nil {
		return finish(tool.NewExecErrorResult(execInvocation, tool.ResultError, "exec_prepare_failed", "Exec failed: exec_prepare_failed"), false)
	}
	if candidate.Validate() != nil || candidate.Invocation() != execInvocation {
		return tool.InvocationResult{}, false, fault.New(fault.CodeTurnFailed, "Exec candidate does not match invocation")
	}
	candidate, err = candidate.WithPreviewAllowance(allowance)
	if err != nil {
		return tool.InvocationResult{}, false, err
	}
	requestID, err := runtime.newApprovalRequestID()
	if err != nil {
		return tool.InvocationResult{}, false, fault.New(fault.CodeTurnFailed, "approval identity generation failed")
	}
	request, err := tool.NewExecApprovalRequest(requestID, runtime.sessionID, runtime.threadID, turnID, candidate)
	if err != nil {
		return tool.InvocationResult{}, false, fault.New(fault.CodeTurnFailed, "Exec approval is invalid")
	}
	return tg.executeWithApproval(ctx, emit, request, invocation, tool.PolicyAsk, "Exec", exclusiveAction{
		execute: func(ctx context.Context) tool.InvocationResult {
			activity := activityForInvocation(invocation)
			activity.Status = "running"
			work := tg.commandWork(candidate, activity)
			return executeWithProgress(ctx, runtime.tools.Exec, candidate, work, func(progress tool.ExecProgress) {
				if runtime.executionBlocked.Load() {
					return
				}
				payload := execProgressActivity(activity, progress)
				if event, err := protocol.NewToolProgress(payload); err == nil {
					emit(runtime.decorate(event, turnID))
				}
			})
		},
	})
}

func execProgressActivity(a protocol.ToolActivityPayload, p tool.ExecProgress) protocol.ToolActivityPayload {
	a.ElapsedMillis = p.ElapsedMillis()
	a.StdoutBytes, a.StderrBytes = p.StdoutBytes(), p.StderrBytes()
	a.StdoutLines, a.StderrLines = p.StdoutLines(), p.StderrLines()
	a.Recent, a.Truncated = p.Recent(), p.Truncated()
	return a
}

func (tg *toolGroup) commandWork(candidate tool.ExecCandidate, activity protocol.ToolActivityPayload) *commandWork {
	r := tg.session
	inv := candidate.Invocation()
	call := tg.toolCalls[inv.InvocationID()]
	work := &commandWork{slot: &r.commands, activity: activity}
	if !r.interactiveApprovals || call != tg.ordered[len(tg.ordered)-1] || !call.canHandoff() || candidate.PreviewAllowance() < len(tool.BackgroundReceipt) {
		return work
	}
	evidence, err := call.evidence()
	if err != nil {
		return work
	}
	allowance, err := tg.resultAllowance(call.original)
	if err != nil {
		return work
	}
	preview, _ := tool.NewModelPreview(tool.BackgroundReceipt)
	meta, err := tool.NewExecResultMetadata(inv.Input().Workdir(), 0, false, 0, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
	if err != nil {
		return work
	}
	result, err := tool.NewExecInvocationResult(inv, tool.ResultBackgrounded, "user_backgrounded", preview, meta)
	if err != nil {
		return work
	}
	frozen, err := tool.FreezeInputRewriteResult(result, evidence, allowance, result.Budget().Reason())
	if err != nil || frozen.Status() != tool.ResultBackgrounded || evidence.ValidateResult(frozen) != nil {
		return work
	}
	work.receipt = result
	work.target = protocol.ShellTarget{Session: r.sessionID, Thread: r.threadID, Turn: call.origin.TurnID, Invocation: string(inv.InvocationID()), Started: call.admission.Sequence()}
	return work
}
