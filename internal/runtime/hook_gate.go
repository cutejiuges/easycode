package runtime

import (
	"context"
	"errors"
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (r *Runtime) hookToolName(capability tool.CapabilityID) string {
	view, err := r.toolCatalog.View(r.conversation.Family())
	if err != nil {
		return ""
	}
	for _, f := range view.Facades() {
		if f.Capability() == capability {
			return f.Name()
		}
	}
	return ""
}
func (r *Runtime) hookInput(turn domain.TurnID, inv tool.Invocation, workspace string) (domain.HookInput, error) {
	input, err := tool.HookInputForInvocation(inv)
	if err != nil {
		return domain.HookInput{}, err
	}
	name := r.hookToolName(inv.Capability())
	profile, err := tool.HookProfileForInvocation(inv)
	if err != nil {
		return domain.HookInput{}, err
	}
	return domain.NewHookInput(r.sessionID, r.threadID, turn, string(inv.ProviderCallID()), name, workspace, input, profile)
}

func (r *Runtime) commitHookFacts(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	records, err := r.writeHookFacts(ctx, drafts)
	if err == nil && !receiptsAfter(records, len(drafts), 0) {
		r.blockExecution()
		return nil, fault.New(fault.CodeSessionWrite, "hook commit has no durable sequence")
	}
	return records, err
}

// writeHookFacts 只处理接收与写入错误。工具组按本组上一序号验证回执，其他检查由 commitHookFacts 验证。
func (r *Runtime) writeHookFacts(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	records, err := r.journal.AppendBatch(ctx, drafts)
	if err != nil {
		if len(records) == 0 && !r.journal.Poisoned() && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil, err
		}
		r.blockExecution()
		return records, fault.Wrap(fault.CodeSessionWrite, "persist hook facts failed", err)
	}
	return records, nil
}
func (r *Runtime) emitHookActivity(emitter Emitter, turn domain.TurnID, p protocol.HookActivityPayload) {
	if !r.interactiveApprovals || emitter == nil {
		return
	}
	e, err := protocol.NewHookActivity(p)
	if err == nil {
		emitter(r.decorate(e, turn))
	}
}

// hookGatePreview 仅由已验证标识生成不含脚本正文的模型反馈。
func hookGatePreview(ref domain.HookReference, cap domain.HookCapability, code domain.HookCode) string {
	if ref.Validate() != nil || !cap.Valid() || !code.Valid() {
		return "Hook stopped: hook_config_invalid"
	}
	return fmt.Sprintf("Hook %s:%s stopped %s: %s. Detailed hook output was not recorded.", ref.SourceID(), ref.ID, cap, code)
}

func (tg *toolGroup) writeHookGateResult(ctx context.Context, turn domain.TurnID, inv tool.Invocation, p domain.HookPlan, status domain.HookOutcome, code domain.HookCode, completed, blocking int, prefix []session.RecordDraft) (tool.InvocationResult, error) {
	state, err := tg.executionCall(turn, inv)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	d, err := domain.NewHookGateDecision(p, status, code, completed, blocking)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	finished := append([]domain.HookFinished(nil), state.pre.Finished...)
	for _, draft := range prefix {
		if draft.EventKind() != session.EventHookExecutionFinished {
			return tool.InvocationResult{}, domain.HookConfigInvalid
		}
		f, decodeErr := domain.DecodeHookFinished(draft.PayloadBytes())
		if decodeErr != nil {
			return tool.InvocationResult{}, decodeErr
		}
		finished = append(finished, f.Clone())
	}
	selection, err := tool.NewRejectedInputSelection(state.origin, inv, p, finished, d)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	origin := tool.InputResultExecution
	if tg.recovery {
		origin = tool.InputResultRecovery
	}
	evidence, err := tool.NewInputResultEvidence(selection, tool.ExecutionAdmission{}, origin)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	gate, err := session.NewToolHookGateDecidedDraft(turn, d)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	prefix = append(prefix, gate)
	toolStatus := tool.ResultError
	switch status {
	case domain.HookBlock:
		toolStatus = tool.ResultDenied
	case domain.HookCancel, domain.HookUncertain:
		toolStatus = tool.ResultCancelled
	}
	result := tool.NewInvocationErrorResult(inv, toolStatus, string(code), hookGatePreview(p.Hooks[blocking], p.Capability, code))
	if tg.recovery {
		result, err = tool.FreezeInputRewriteResult(result, evidence, tool.SafetyResultBytes, tool.BudgetRecovery)
	} else {
		result, err = tg.freezeResultUsingEvidence(result, evidence)
	}
	if err != nil {
		return tool.InvocationResult{}, err
	}
	resultDraft, err := session.NewToolCallResultDraft(turn, result)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	prefix = append(prefix, resultDraft)
	resultSeq, err := tg.appendPreFacts(context.WithoutCancel(ctx), turn, state, prefix)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	if err = tg.installResult(turn, result, resultSeq); err != nil {
		return tool.InvocationResult{}, err
	}
	return result, nil
}

// confirmedGateFailure 只解释已经提交且完成投影的决定，不能用来判断提交是否成功。
func confirmedGateFailure(id tool.InvocationID, status domain.HookOutcome) error {
	switch status {
	case domain.HookUncertain:
		return confirmedToolUncertainty{id, fault.New(fault.CodeSessionWrite, "hook execution outcome is uncertain")}
	case domain.HookCancel:
		return fault.Wrap(fault.CodeUserCancelled, "hook cancelled", context.Canceled)
	}
	return nil
}

func (tg *toolGroup) checkToolHooks(ctx context.Context, emit Emitter, turn domain.TurnID, inv tool.Invocation) (tool.InvocationResult, bool, error) {
	r := tg.session
	state, err := tg.executionCall(turn, inv)
	if err != nil {
		return tool.InvocationResult{}, true, err
	}
	if err := r.requireExecution(); err != nil {
		return tool.InvocationResult{}, true, err
	}
	if state.resultSequence != 0 {
		result, _, err := state.cachedResult()
		return result, true, err
	}
	if state.pre != nil {
		if state.pre.Decision == nil || state.pre.Decision.Status != domain.HookContinue {
			return tool.InvocationResult{}, true, fault.New(fault.CodeStreamProtocol, "hook gate is already in flight")
		}
		return tool.InvocationResult{}, false, nil
	}
	cfg := r.captureHookExecution()
	state.hookConfig = cfg
	snapshot, workspace := cfg.snapshot, cfg.workspace
	if cfg.runner == nil {
		return tool.InvocationResult{}, false, nil
	}
	plainFailure := func(status tool.ResultStatus, code domain.HookCode) (tool.InvocationResult, bool, error) {
		result := tool.NewInvocationErrorResult(inv, status, string(code), "Hook stopped: "+string(code))
		err := tg.persistToolResult(context.WithoutCancel(ctx), turn, &result)
		return result, true, err
	}
	if ctx.Err() != nil {
		return plainFailure(tool.ResultCancelled, domain.HookCancelled)
	}
	capability := domain.HookCapability(inv.Capability())
	matched, err := snapshot.Match(domain.HookPreToolUse, capability)
	if err != nil {
		return plainFailure(tool.ResultError, hookFailureCode(err))
	}
	state.permission, err = snapshot.Match(domain.HookPermissionRequest, capability)
	if err != nil {
		return plainFailure(tool.ResultError, hookFailureCode(err))
	}
	for _, event := range []domain.HookEvent{domain.HookPostToolUse, domain.HookPostToolUseFailure} {
		post, err := snapshot.Match(event, capability)
		if err != nil {
			return plainFailure(tool.ResultError, hookFailureCode(err))
		}
		state.postChecks = append(state.postChecks, post...)
	}
	if !r.interactiveApprovals && len(matched) == 0 && len(state.postChecks) == 0 && snapshot.MatchesTool(capability) {
		return plainFailure(tool.ResultDenied, domain.HookTrustRequired)
	}
	async := r.interactiveApprovals && snapshot.HasAsync(domain.HookPreToolUse)
	if len(matched) == 0 && !async {
		return tool.InvocationResult{}, false, nil
	}
	input, err := r.hookInput(turn, inv, workspace)
	if async && err == nil {
		target, _ := domain.NewToolHookTarget(string(inv.InvocationID()), capability)
		if err := r.dispatchAsync(ctx, cfg, target, input, nil); err != nil {
			return tool.InvocationResult{}, true, err
		}
	}
	if len(matched) == 0 {
		return tool.InvocationResult{}, false, nil
	}
	if err != nil {
		code := domain.HookInputLimit
		if errors.Is(err, domain.HookConfigInvalid) || errors.Is(err, domain.HookOutputInvalid) {
			code = domain.HookConfigInvalid
		}
		return plainFailure(tool.ResultError, code)
	}
	if r.interactiveApprovals {
		if code := cfg.preflight(ctx); code != domain.HookOK {
			status := tool.ResultError
			if code == domain.HookCancelled {
				status = tool.ResultCancelled
			}
			return plainFailure(status, code)
		}
	}
	refs := make([]domain.HookReference, len(matched))
	for i, d := range matched {
		refs[i] = d.Reference
	}
	p, err := domain.NewHookPlan(string(inv.InvocationID()), domain.HookCapability(inv.Capability()), refs)
	if err != nil {
		return tool.InvocationResult{}, true, err
	}
	planned, err := session.NewToolHookGatePlannedDraft(turn, p)
	if err != nil {
		return tool.InvocationResult{}, true, err
	}
	if _, err = tg.appendPreFacts(ctx, turn, state, []session.RecordDraft{planned}); err != nil {
		if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && !r.executionBlocked.Load() {
			return plainFailure(tool.ResultCancelled, domain.HookCancelled)
		}
		return tool.InvocationResult{}, true, err
	}
	// 尚未启动本项检查，阻断位置等于已完成项数。
	stopBeforeCheck := func(status domain.HookOutcome, code domain.HookCode, ordinal int) (tool.InvocationResult, bool, error) {
		out, err := tg.writeHookGateResult(ctx, turn, inv, p, status, code, ordinal, ordinal, nil)
		if err != nil {
			return tool.InvocationResult{}, true, err
		}
		return out, true, confirmedGateFailure(inv.InvocationID(), status)
	}
	if !r.interactiveApprovals {
		return stopBeforeCheck(domain.HookBlock, domain.HookTrustRequired, 0)
	}
	remaining := state.hookRemaining
	for ordinal, d := range matched {
		if ctx.Err() != nil {
			return stopBeforeCheck(domain.HookCancel, domain.HookCancelled, ordinal)
		}
		code, trustErr := r.trustHook(ctx, emit, turn, p.Target(), p.Digest, d)
		if trustErr != nil {
			if r.executionUnavailable() {
				return tool.InvocationResult{}, true, trustErr
			}
			result, blocked, persistErr := stopBeforeCheck(domain.HookBlock, domain.HookTrustDenied, ordinal)
			if persistErr != nil {
				return result, blocked, persistErr
			}
			return result, blocked, fault.New(fault.CodeTurnFailed, "hook trust request failed")
		}
		if code != domain.HookOK {
			status := domain.HookBlock
			if code == domain.HookCancelled {
				status = domain.HookCancel
			}
			return stopBeforeCheck(status, code, ordinal)
		}
		if remaining <= 0 {
			return stopBeforeCheck(domain.HookError, domain.HookTimedOut, ordinal)
		}
		id, _ := domain.NewHookRunIdentity(p, ordinal)
		started, _ := session.NewHookExecutionStartedDraft(turn, id)
		if _, err = tg.appendPreFacts(ctx, turn, state, []session.RecordDraft{started}); err != nil {
			if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && !r.executionBlocked.Load() {
				return stopBeforeCheck(domain.HookCancel, domain.HookCancelled, ordinal)
			}
			return tool.InvocationResult{}, true, err
		}
		reportCheck, err := r.beginSynchronousCheck(id, d)
		if err != nil {
			return tool.InvocationResult{}, true, err
		}
		execution, left := cfg.runTimedHook(ctx, remaining, id, d, input)
		remaining = left
		result := execution.Result
		state.hookRemaining = remaining
		executionErr := execution.Replacement.ValidateAgainst(input.RewriteContext())
		if executionErr == nil && !execution.Replacement.Empty() {
			_, executionErr = tool.RewriteInvocation(inv, execution.Replacement.Input())
		}
		if executionErr != nil {
			result = domain.HookRunResult{Identity: id, Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain, Origin: "execution"}
			execution.Replacement = domain.HookInputReplacement{}
			execution.Feedback = domain.HookFeedbackCandidate{}
		}
		if result.Status == domain.HookUncertain {
			r.blockExecution()
		}
		effect, effectErr := domain.NewUnchangedHookInputEffect(input.Input)
		if effectErr == nil && !execution.Replacement.Empty() && !input.Input.Equal(execution.Replacement.Input()) {
			effect, effectErr = domain.NewReplacedHookInputEffect(input.Input, execution.Replacement.Input(), input.RewriteContext().Profile())
		}
		if effectErr != nil {
			r.blockExecution()
			return tool.InvocationResult{}, true, effectErr
		}
		frozen, err := domain.NewPreHookFinished(result, d.Reference, effect)
		if err == nil {
			frozen, err = frozen.WithPreDisclosure(execution.Feedback)
		}
		if err != nil {
			r.blockExecution()
			return tool.InvocationResult{}, true, err
		}
		finished, err := session.NewHookExecutionFinishedDraft(turn, frozen)
		if err != nil {
			return tool.InvocationResult{}, true, err
		}
		if result.Status != domain.HookContinue {
			out, err := tg.writeHookGateResult(ctx, turn, inv, p, result.Status, result.Code, ordinal+1, ordinal, []session.RecordDraft{finished})
			if err != nil {
				return tool.InvocationResult{}, true, err
			}
			reportCheck(result)
			return out, true, confirmedGateFailure(inv.InvocationID(), result.Status)
		}
		batch := []session.RecordDraft{finished}
		if ordinal == len(matched)-1 {
			decision, _ := domain.NewHookGateDecision(p, domain.HookContinue, domain.HookOK, len(matched), -1)
			gate, _ := session.NewToolHookGateDecidedDraft(turn, decision)
			batch = append(batch, gate)
		}
		if _, err = tg.appendPreFacts(context.WithoutCancel(ctx), turn, state, batch); err != nil {
			return tool.InvocationResult{}, true, err
		}
		reportCheck(result)
		state.preFeedback = append(state.preFeedback, execution.Feedback)
		if ordinal < len(matched)-1 {
			candidate, err := state.checkingInput()
			if err != nil {
				r.blockExecution()
				return tool.InvocationResult{}, true, err
			}
			current := inv
			original, _ := tool.HookInputForInvocation(inv)
			if !candidate.Equal(original) {
				current, err = tool.RewriteInvocation(inv, candidate)
			}
			if err == nil {
				input, err = r.hookInput(turn, current, workspace)
			}
			if err != nil {
				r.blockExecution()
				return tool.InvocationResult{}, true, err
			}
		}
	}
	return tool.InvocationResult{}, false, nil
}

// canHandoff 检查本次冻结的声明，异步后置检查也依赖真实执行结果。
func (call *toolExecutionCall) canHandoff() bool {
	if call.post != nil || len(call.postChecks) > 0 || call.pre != nil && domain.ModelFeedbackCount(call.pre.Plan.Hooks) > 0 {
		return false
	}
	for _, d := range call.hookConfig.snapshot.Declarations() {
		if d.Reference.Event.Post() && d.Scope.Matches(domain.HookCapability(tool.CapabilityExec)) {
			return false
		}
	}
	return true
}
