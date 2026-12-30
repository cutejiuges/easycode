package session

import (
	"easycode/internal/domain"
	"easycode/internal/tool"
)

// ApprovalHookEvidence 只绑定本次裁决及其冻结计划；不能恢复委托或创建授权。
type ApprovalHookEvidence struct {
	Plan    domain.HookPlan `json:"plan"`
	Ordinal int             `json:"ordinal"`
	Code    domain.HookCode `json:"code"`
}

func NewApprovalHookEvidence(plan domain.HookPlan, ordinal int, code domain.HookCode) (ApprovalHookEvidence, error) {
	proof := ApprovalHookEvidence{Plan: plan.Clone(), Ordinal: ordinal, Code: code}
	return proof, proof.Validate()
}
func (v ApprovalHookEvidence) Validate() error {
	if v.Plan.Validate() != nil || v.Plan.Event != domain.HookPermissionRequest || v.Ordinal < 0 || v.Ordinal >= len(v.Plan.Hooks) || !v.Code.Valid() {
		return domain.HookConfigInvalid
	}
	switch v.Code {
	case domain.HookOK:
		if v.Plan.Capability == domain.HookExec || v.Plan.Hooks[v.Ordinal].Source != domain.HookSourceUser {
			return domain.HookConfigInvalid
		}
	case domain.HookInputLimit, domain.HookUnsupported, domain.HookSandboxUnavailable, domain.HookTrustDenied, domain.HookExecutionBudgetExhausted, domain.HookTimedOut, domain.HookDenied, domain.HookExitFailed, domain.HookIOFailed, domain.HookOutputInvalid, domain.HookOutputLimit, domain.HookStartFailed, domain.HookConfigInvalid:
	default:
		return domain.HookConfigInvalid
	}
	return nil
}

func (p ToolApprovalDecidedPayload) validHookSource() bool {
	if p.Source != ApprovalSourceHook {
		return p.Hook == nil
	}
	if p.Hook == nil || p.Hook.Validate() != nil || p.Feedback != "" || p.Hook.Plan.InvocationID != string(p.InvocationID) || p.Hook.Plan.Capability != domain.HookCapability(p.Metadata.Capability) {
		return false
	}
	if p.Hook.Code == domain.HookOK {
		return p.Outcome == tool.ApprovalOutcomeAllowOnce
	}
	return p.Outcome == tool.ApprovalOutcomeDeny
}

// checkApprovalRuns 不信任审批自述。允许必须有完整成功链，拒绝只允许真实阻断前缀。
func checkApprovalRuns(call ReplayedToolCall, p ToolApprovalDecidedPayload, runs []*hookRun) error {
	write, _ := call.Invocation.Write()
	createOnly := write.Input().CreateOnly()
	if createOnly && p.Outcome == tool.ApprovalOutcomeAllowSession {
		return replayCorrupt("exclusive creation cannot grant session approval")
	}
	forced := createOnly || call.Hooks != nil && domain.HookRequiresReview(call.Hooks.Finished)
	if forced && (p.Outcome == tool.ApprovalOutcomeAllowFromSession || p.Outcome == tool.ApprovalOutcomeAllowOnce && p.Source != ApprovalSourceInteractive) {
		return replayCorrupt("tool approval bypassed mandatory human review")
	}
	if len(runs) > 0 && p.Source != ApprovalSourceInteractive && p.Source != ApprovalSourceHook && p.Source != ApprovalSourceInterruption {
		return replayCorrupt("approval source conflicts with permission checks")
	}
	refs := make([]domain.HookReference, 0, len(runs))
	delegated := -1
	var stop domain.HookCode
	for i, run := range runs {
		s := run.Start
		if run.Result == nil {
			return replayCorrupt("permission check is incomplete")
		}
		if run.Result.Permission == domain.HookPermissionAllow && s.Approval.Delegated && delegated < 0 {
			delegated = i
		}
		if run.Result.Status != domain.HookContinue {
			stop = run.Result.Code
		}
		refs = append(refs, s.Reference)
	}
	if p.Source == ApprovalSourceInterruption {
		if stop != "" && stop != domain.HookCancelled {
			return replayCorrupt("approval interruption conflicts with permission result")
		}
		return nil
	}
	if p.Hook == nil && len(runs) == 0 {
		return nil
	}
	var plan domain.HookPlan
	if p.Hook != nil {
		plan = p.Hook.Plan
	} else {
		var err error
		plan, err = domain.NewHookPlan(string(p.InvocationID), domain.HookCapability(p.Metadata.Capability), refs)
		if err != nil {
			return replayCorrupt("permission check plan is invalid")
		}
	}
	for ordinal, ref := range refs {
		id, err := domain.NewHookRunIdentity(plan, ordinal)
		if err != nil || runs[ordinal].Start.Identity != id || plan.Hooks[ordinal] != ref {
			return replayCorrupt("permission check plan differs from runs")
		}
	}
	if p.Outcome == tool.ApprovalOutcomeDeny && p.Hook != nil {
		if stop != "" && p.Hook.Ordinal == len(runs)-1 && p.Hook.Code == stop && stop != domain.HookCancelled && stop != domain.HookOutcomeUncertain {
			return nil
		}
		if stop == "" && p.Hook.Ordinal == len(runs) {
			switch p.Hook.Code {
			case domain.HookTrustDenied, domain.HookTimedOut, domain.HookExecutionBudgetExhausted:
				return nil
			case domain.HookInputLimit, domain.HookUnsupported, domain.HookSandboxUnavailable, domain.HookConfigInvalid:
				if len(runs) == 0 {
					return nil
				}
			}
		}
		return replayCorrupt("permission denial lacks blocking evidence")
	}
	if stop != "" || len(runs) != len(plan.Hooks) {
		return replayCorrupt("approval bypassed a blocking permission check")
	}
	if delegated >= 0 && !forced {
		if p.Hook == nil || p.Hook.Ordinal != delegated {
			return replayCorrupt("delegated approval source mismatch")
		}
	} else if p.Hook != nil {
		return replayCorrupt("approval has no supporting delegation")
	}
	return nil
}

// toolHookFacts 只保留核对迟到观察所需的标识与实际路由，不保留候选正文或可执行授权。
type toolHookFacts struct {
	request     string
	fingerprint string
	decided     bool
	route       domain.PostHookRoute
	checks      []*hookRun
	references  []domain.HookReference
}

// recordChecks 校验同一调用只有一个来源快照，且同步、异步合并后仍满足事件匹配上限。
func (f *toolHookFacts) recordChecks(checks ...domain.HookReference) error {
	for _, ref := range checks {
		count := 0
		for _, prior := range f.references {
			if prior.Event == ref.Event {
				count++
			}
			if prior.SourceID() == ref.SourceID() && (prior.Revision != ref.Revision || prior.ID == ref.ID) {
				return replayCorrupt("tool hook source revision or declaration changed")
			}
		}
		if count >= domain.MaxHookMatches {
			return replayCorrupt("too many tool hook checks")
		}
		f.references = append(f.references, ref)
	}
	return nil
}

func (f *toolHookFacts) bindCandidate(request, fingerprint string) bool {
	if f.request != "" {
		return f.request == request && f.fingerprint == fingerprint
	}
	if f.decided || f.route != "" {
		return false
	}
	f.request, f.fingerprint = request, fingerprint
	return true
}

func (l *hookRunLedger) acceptToolRun(run *hookRun, active *activeReplayTurn) error {
	start, id := run.Start, run.Start.Identity
	f := l.tools[id.InvocationID()]
	if f == nil {
		return replayCorrupt("hook run has no ready tool call")
	}
	if err := f.recordChecks(start.Reference); err != nil {
		return err
	}
	switch id.Event {
	case domain.HookPermissionRequest:
		a := start.Approval
		if !f.decided && (active == nil || active.turnID != run.Turn || !active.approvalRunAllowed(id)) || !f.bindCandidate(a.RequestID, a.Fingerprint) {
			return replayCorrupt("permission hook candidate mismatch")
		}
		if !id.Async {
			if f.decided || id.Ordinal != len(f.checks) {
				return replayCorrupt("permission checks are not contiguous")
			}
			refs := make([]domain.HookReference, 0, len(f.checks)+1)
			for _, prior := range f.checks {
				if prior.Result == nil || prior.Result.Status != domain.HookContinue || prior.Start.Identity.PlanDigest != id.PlanDigest {
					return replayCorrupt("permission hook crossed an incomplete or blocking check")
				}
				refs = append(refs, prior.Start.Reference)
			}
			if domain.ValidateHookReferences(id.Event, append(refs, start.Reference)) != nil {
				return replayCorrupt("permission declarations changed")
			}
			f.checks = append(f.checks, run)
			return nil
		}
	case domain.HookPostToolUse, domain.HookPostToolUseFailure:
		if event, ok := f.route.Event(); !ok || event != id.Event {
			return replayCorrupt("background post hook route does not match result")
		}
	case domain.HookPreToolUse:
		if !f.decided && f.route == "" && (active == nil || !active.currentTool(id.InvocationID())) {
			return replayCorrupt("background pre hook crossed an earlier call")
		}
	default:
		return replayCorrupt("invalid independent tool hook event")
	}
	return nil
}

// firstPendingTool 返回第一个未收口调用。同步检查和后台准入共用调用顺序。
func (a *activeReplayTurn) firstPendingTool() *ReplayedToolCall {
	for i := range a.position.calls {
		if !callComplete(a.position.calls[i]) {
			return &a.position.calls[i]
		}
	}
	return nil
}

func (a *activeReplayTurn) approvalRunAllowed(id domain.HookRunIdentity) bool {
	call := a.firstPendingTool()
	return !a.position.closeOnly && call != nil && !a.commandBlocks(call) && string(call.Invocation.InvocationID()) == id.InvocationID() &&
		call.ApprovalSequence == 0 && call.StartedSequence == 0 &&
		(call.Hooks == nil || call.Hooks.Decision != nil && call.Hooks.Decision.Status == domain.HookContinue)
}

// allowsRunAtTool 仅审批检查可以进入同一调用已经冻结的 Post 计划。
// 同步审批开始后，所有异步结果均须延至同步屏障之外再入账。
func (a *activeReplayTurn) allowsRunAtTool(id domain.HookRunIdentity) bool {
	call := a.firstPendingTool()
	if call == nil {
		return true
	}
	if call.Hooks != nil && call.Hooks.Decision == nil {
		return false
	}
	invocation := string(call.Invocation.InvocationID())
	f := a.runs.tools[invocation]
	reviewing := f != nil && len(f.checks) > 0 && !f.decided
	if !reviewing && call.PostHooks == nil {
		return true
	}
	return id.Event == domain.HookPermissionRequest && id.InvocationID() == invocation &&
		call.ApprovalSequence == 0 && call.ResultSequence == 0 && (!id.Async || !reviewing)
}

func (a *activeReplayTurn) reviewing(invocation string) bool {
	f := a.runs.tools[invocation]
	return f != nil && f.request != ""
}

func (a *activeReplayTurn) currentTool(invocation string) bool {
	call := a.firstPendingTool()
	return call != nil && string(call.Invocation.InvocationID()) == invocation
}

func (f *toolHookFacts) acceptDecision(call ReplayedToolCall, p ToolApprovalDecidedPayload) error {
	switch p.Source {
	case ApprovalSourceHook, ApprovalSourceInteractive, ApprovalSourceInterruption:
		if !f.bindCandidate(string(p.RequestID), string(p.Fingerprint)) {
			return replayCorrupt("approval candidate changed during review")
		}
	default:
		if f.request != "" {
			return replayCorrupt("permission hook was not requested for an ask")
		}
	}
	if p.Hook != nil && len(f.checks) < len(p.Hook.Plan.Hooks) {
		if err := f.recordChecks(p.Hook.Plan.Hooks[len(f.checks):]...); err != nil {
			return err
		}
	}
	f.decided = true
	return checkApprovalRuns(call, p, f.checks)
}
