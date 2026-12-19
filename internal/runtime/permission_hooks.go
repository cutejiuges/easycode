package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func hookFailureCode(err error) domain.HookCode {
	var code domain.HookCode
	if errors.As(err, &code) {
		return code
	}
	return domain.HookConfigInvalid
}

func (r *Runtime) permissionInput(inv tool.Invocation, request tool.ApprovalRequest, workspace string) (domain.HookInput, error) {
	base, err := r.hookInput(request.TurnID(), inv, workspace)
	if err != nil {
		return domain.HookInput{}, err
	}
	candidate := domain.PermissionCandidate{Diff: request.Diff()}
	switch inv.Capability() {
	case tool.CapabilityWrite:
		candidate.Operation = string(request.WriteMetadata().Operation())
		candidate.MissingDirectories = request.Directories()
	case tool.CapabilityExec:
		candidate.Summary = request.Reason()
	}
	return domain.NewPermissionHookInput(base, string(request.RequestID()), string(request.Fingerprint()), candidate)
}

// checkPermissionHooks 在真实候选需要询问时串行裁决。未决定表示可以继续普通人审。
func (r *Runtime) checkPermissionHooks(ctx context.Context, emit Emitter, request tool.ApprovalRequest, inv tool.Invocation, call *toolExecutionCall, forced bool) (approvalResolution, error) {
	cfg, checks := call.hookConfig, call.permission
	async := cfg.snapshot.HasAsync(domain.HookPermissionRequest)
	if len(checks) == 0 && !async {
		return approvalResolution{}, nil
	}
	if ctx.Err() != nil {
		return interruptedApproval(false), nil
	}
	turn := request.TurnID()
	capability := domain.HookCapability(inv.Capability())
	target, err := domain.NewToolHookTarget(string(inv.InvocationID()), capability)
	if err != nil {
		return approvalResolution{}, err
	}
	approval := session.HookApprovalTarget{RequestID: string(request.RequestID()), Fingerprint: string(request.Fingerprint())}
	input, inputErr := r.permissionInput(inv, request, cfg.workspace)
	if async && inputErr == nil {
		observation := approval
		if err := r.dispatchAsync(ctx, cfg, target, input, &observation); err != nil {
			return approvalResolution{}, err
		}
	}
	if len(checks) == 0 {
		return approvalResolution{}, nil
	}
	refs := make([]domain.HookReference, len(checks))
	for i, d := range checks {
		refs[i] = d.Reference
	}
	plan, err := domain.NewHookPlan(string(inv.InvocationID()), capability, refs)
	if err != nil {
		return approvalResolution{}, err
	}
	review := permissionReview{turn: turn, plan: plan, call: call, input: input, approval: approval}
	if inputErr != nil {
		return review.decide(0, hookFailureCode(inputErr))
	}
	if code := cfg.preflight(ctx); code != domain.HookOK {
		return review.decide(0, code)
	}
	delegated := -1
	for i, d := range checks {
		code, approved, err := r.runPermissionCheck(ctx, emit, review, d, i)
		if err != nil {
			return approvalResolution{}, err
		}
		if code != domain.HookOK {
			return review.decide(i, code)
		}
		if approved && delegated < 0 {
			delegated = i
		}
	}
	if ctx.Err() != nil {
		return interruptedApproval(false), nil
	}
	if delegated >= 0 && !forced {
		return review.decide(delegated, domain.HookOK)
	}
	return approvalResolution{}, nil
}

type permissionReview struct {
	turn     domain.TurnID
	plan     domain.HookPlan
	call     *toolExecutionCall
	input    domain.HookInput
	approval session.HookApprovalTarget
}

func (v permissionReview) decide(ordinal int, code domain.HookCode) (approvalResolution, error) {
	if code == domain.HookCancelled {
		return interruptedApproval(false), nil
	}
	proof, err := session.NewApprovalHookEvidence(v.plan, ordinal, code)
	if err != nil {
		return approvalResolution{}, err
	}
	verdict := tool.ApprovalOutcomeDeny
	if code == domain.HookOK {
		verdict = tool.ApprovalOutcomeAllowOnce
	}
	return approvalResolution{outcome: verdict, source: session.ApprovalSourceHook, hook: &proof}, nil
}

// runPermissionCheck 只接纳并闭合一项，返回的允许仍须经上层归并和审批事实提交。
func (r *Runtime) runPermissionCheck(ctx context.Context, emit Emitter, v permissionReview, d domain.HookDeclaration, ordinal int) (domain.HookCode, bool, error) {
	if ctx.Err() != nil {
		return domain.HookCancelled, false, nil
	}
	code, err := r.trustHook(ctx, emit, v.turn, v.plan.Target(), v.plan.Digest, d)
	if err != nil {
		if r.executionUnavailable() {
			return "", false, err
		}
		return domain.HookTrustDenied, false, nil
	}
	if code != domain.HookOK {
		return code, false, nil
	}
	call := v.call
	remaining := call.hookRemaining
	if remaining <= 0 {
		return domain.HookExecutionBudgetExhausted, false, nil
	}
	input, bound := v.input, v.approval
	bound.Delegated = d.Delegatable && r.hookDelegated(d.Reference)
	if bound.Delegated {
		input, err = input.WithDelegation()
		if err != nil {
			return "", false, err
		}
	}
	id, err := domain.NewHookRunIdentity(v.plan, ordinal)
	if err != nil {
		return "", false, err
	}
	if _, err = r.admitHookRun(ctx, v.turn, id, d.Reference, &bound); err != nil {
		if ctx.Err() != nil && !r.executionUnavailable() {
			return domain.HookCancelled, false, nil
		}
		return "", false, err
	}
	reportCheck, err := r.beginSynchronousCheck(id, d)
	if err != nil {
		return "", false, err
	}
	execution, left := call.hookConfig.runTimedHook(ctx, remaining, id, d, input)
	call.hookRemaining = left
	result := execution.Result
	if result.Status == domain.HookUncertain {
		r.blockExecution()
	}
	if err = r.finishHookRun(context.WithoutCancel(ctx), v.turn, result, domain.HookFeedbackCandidate{}); err != nil {
		r.background.syncStatus(&hookJob{id: id, declaration: d}, "failed", domain.HookOutcomeUncertain)
		return "", false, err
	}
	reportCheck(result)
	if result.Status != domain.HookContinue {
		if result.Status == domain.HookUncertain {
			return "", false, fault.New(fault.CodeSessionWrite, "permission hook outcome is uncertain")
		}
		return result.Code, false, nil
	}
	return domain.HookOK, bound.Delegated && result.Permission == domain.HookPermissionAllow, nil
}

// recordDelegatedApproval 只在最终批准事实已提交后将建议标为实际单次授权。
func (r *Runtime) recordDelegatedApproval(proof session.ApprovalHookEvidence) {
	key := proof.Plan.Hooks[proof.Ordinal].Key()
	b := &r.background
	b.mu.Lock()
	entry := b.status[key]
	entry.Detail = "Approved this file operation once."
	b.status[key] = entry
	b.mu.Unlock()
}
