package session

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// ReplayedToolCallState 描述活动turn中一次调用已经durable到达的阶段。
type ReplayedToolCallState string

const (
	ReplayedToolCallReady   ReplayedToolCallState = "ready"
	ReplayedToolCallStarted ReplayedToolCallState = "started"
	ReplayedToolCallResult  ReplayedToolCallState = "result"
)

// ReplayedToolCall 保存恢复所需的typed调用、结果和事实顺序。
type ReplayedToolCall struct {
	settlement              *AgentSettlement
	Agent                   domain.AgentLink
	finished                *CommandOutcome
	Origin                  tool.ToolCallOrigin
	PostHooks               *ReplayedPostHooks
	Hooks                   *ReplayedHookGate
	ReadySequence           uint64
	StartedSequence         uint64
	ResultSequence          uint64
	SampleIndex             uint32
	CallIndex               uint32
	Invocation              tool.Invocation
	State                   ReplayedToolCallState
	Result                  tool.InvocationResult
	ApprovalSequence        uint64
	ApprovalOutcome         tool.ApprovalOutcome
	CandidateFingerprint    tool.CandidateFingerprint
	preDetailSequence       uint64
	postDetailSequence      uint64
	preStartBudgetExhausted bool
}

// ToolOutputState 只描述当前工具组的配对事实，不写入日志。
type ToolOutputState uint8

const (
	ToolOutputsPending ToolOutputState = iota
	ToolOutputsPaired
	ToolOutputsPairedUncertain
)

// Committed 表示该组原生输出已提交，恢复只能补回合终态。
func (state ToolOutputState) Committed() bool {
	return state == ToolOutputsPaired || state == ToolOutputsPairedUncertain
}

// OutcomeUncertain 只采纳当前调用已经确认的结果与同步检查证据。
func (call *ReplayedToolCall) OutcomeUncertain() bool {
	return call.Result.Status() == tool.ResultOutcomeUncertain ||
		call.Hooks != nil && call.Hooks.Decision != nil && call.Hooks.Decision.Status == domain.HookUncertain ||
		call.PostHooks != nil && call.PostHooks.Terminal != nil && call.PostHooks.Terminal.Disposition == domain.PostHookUncertain
}

// ToolRecoveryPlan 描述活动Tool Loop尾部唯一允许的恢复动作输入。
type ToolRecoveryPlan struct {
	agents [2]struct {
		id     tool.InvocationID
		result tool.InvocationResult
	}
	turnID          domain.TurnID
	nextSampleIndex uint32
	calls           []ReplayedToolCall
	outputs         ToolOutputState
}

// WithAgentEvidence 按父缺口顺序安装已核验的凭据，零结果仅表示这项已确认缺证。
func (p ToolRecoveryPlan) WithAgentEvidence(id tool.InvocationID, r tool.InvocationResult) (ToolRecoveryPlan, error) {
	n := 0
	for i := range p.calls {
		c := &p.calls[i]
		if c.State != ReplayedToolCallStarted || c.Invocation.Capability() != tool.CapabilityAgent {
			continue
		}
		slot := &p.agents[n]
		if slot.id != "" {
			n++
			continue
		}
		if c.Invocation.InvocationID() != id || r.InvocationID() != "" && (tool.ValidateResultInput(c.Invocation, r) != nil || r.AgentResult().Receipt == nil || !c.validAgentSettlement(r)) {
			break
		}
		slot.id, slot.result = id, r
		return p, nil
	}
	return ToolRecoveryPlan{}, replayCorrupt("unexpected subagent recovery")
}

// AgentEvidenceFor 区分未核验、确认缺失与已有冻结结果。
func (p ToolRecoveryPlan) AgentEvidenceFor(id tool.InvocationID) (tool.InvocationResult, error) {
	for i := range p.agents {
		if id != "" && p.agents[i].id == id {
			return p.agents[i].result, nil
		}
	}
	return tool.InvocationResult{}, replayCorrupt("unchecked subagent recovery")
}

// CheckAgentEvidence 在修复或写入前一次检查全部缺口。
func (p ToolRecoveryPlan) CheckAgentEvidence() error {
	for i := range p.calls {
		c := &p.calls[i]
		if c.State == ReplayedToolCallStarted && c.Invocation.Capability() == tool.CapabilityAgent {
			if _, err := p.AgentEvidenceFor(c.Invocation.InvocationID()); err != nil {
				return err
			}
		}
	}
	return nil
}

// NewToolRecoveryPlan 创建经过完整校验的活动工具turn恢复计划。
func NewToolRecoveryPlan(
	turnID domain.TurnID,
	nextSampleIndex uint32,
	calls []ReplayedToolCall,
	outputs ToolOutputState,
) (ToolRecoveryPlan, error) {
	plan := ToolRecoveryPlan{
		turnID: turnID, nextSampleIndex: nextSampleIndex,
		calls: cloneReplayedToolCalls(calls), outputs: outputs,
	}
	if err := plan.Validate(); err != nil {
		return ToolRecoveryPlan{}, err
	}
	return plan, nil
}

// TurnID 返回待补偿活动turn的稳定身份。
func (plan ToolRecoveryPlan) TurnID() domain.TurnID { return plan.turnID }

// NextSampleIndex 返回旧turn若未中断时的下一sample序号。
func (plan ToolRecoveryPlan) NextSampleIndex() uint32 { return plan.nextSampleIndex }

// Calls 返回按模型调用顺序排列的独立副本。
func (plan ToolRecoveryPlan) Calls() []ReplayedToolCall {
	return cloneReplayedToolCalls(plan.calls)
}

// Outputs 返回回放时确定的整组配对状态。
func (plan ToolRecoveryPlan) Outputs() ToolOutputState { return plan.outputs }

// Validate 校验恢复计划只能表达ReplayPlanner已经接受的活动尾部。
func (plan ToolRecoveryPlan) Validate() error {
	if !plan.turnID.Valid() || plan.nextSampleIndex == 0 {
		return fmt.Errorf("tool recovery identity is invalid")
	}
	if plan.outputs.Committed() {
		if len(plan.calls) != 0 {
			return fmt.Errorf("committed tool outputs cannot retain pending calls")
		}
		return nil
	}
	if plan.outputs != ToolOutputsPending {
		return fmt.Errorf("invalid tool recovery output state")
	}
	if len(plan.calls) == 0 {
		return fmt.Errorf("tool recovery calls are missing")
	}
	var lastReadySequence uint64
	for index, call := range plan.calls {
		if call.ReadySequence == 0 || call.SampleIndex+1 != plan.nextSampleIndex ||
			call.CallIndex != uint32(index) || call.Invocation.Validate() != nil {
			return fmt.Errorf("tool recovery call is invalid")
		}
		if call.Origin.Validate() != nil || call.Origin.TurnID != plan.turnID || call.Origin.SampleIndex != call.SampleIndex || call.Origin.CallIndex != call.CallIndex {
			return fmt.Errorf("tool recovery call origin is invalid")
		}
		if call.ReadySequence <= lastReadySequence {
			return fmt.Errorf("tool recovery ready sequence is invalid")
		}
		if call.PostHooks != nil {
			if err := call.PostHooks.Validate(call); err != nil {
				return err
			}
			for previous := 0; previous < index; previous++ {
				sequence := callCompletionSequence(plan.calls[previous])
				if sequence == 0 || sequence >= call.PostHooks.PlanSequence {
					return fmt.Errorf("post hook recovery plan crossed unfinished call")
				}
			}
		}
		if call.Hooks != nil {
			if err := call.Hooks.Validate(call.Invocation); err != nil {
				return err
			}
			g := call.Hooks
			if !call.Invocation.Capability().Exclusive() || g.PlanSequence <= plan.calls[len(plan.calls)-1].ReadySequence {
				return fmt.Errorf("hook plan preceded call group admission")
			}
			if g.Decision == nil && (call.ApprovalSequence != 0 || call.StartedSequence != 0 || call.ResultSequence != 0) {
				return fmt.Errorf("tool facts preceded hook decision")
			}
			if g.Decision != nil {
				if call.ApprovalSequence != 0 && (g.Decision.Status != domain.HookContinue || call.ApprovalSequence <= g.DecisionSequence) || call.ResultSequence != 0 && call.ResultSequence <= g.DecisionSequence {
					return fmt.Errorf("tool facts crossed hook decision")
				}
				if g.Decision.Status != domain.HookContinue && (call.State != ReplayedToolCallResult || !validHookDeniedResult(call, call.Result)) {
					return fmt.Errorf("hook denial has no matching tool result")
				}
			}
			for previous := 0; previous < index; previous++ {
				if prior := callCompletionSequence(plan.calls[previous]); prior == 0 || prior >= g.PlanSequence {
					return fmt.Errorf("hook gate crossed an unfinished call")
				}
			}
		}
		if (call.Invocation.Capability() == tool.CapabilityAgent && call.StartedSequence != 0) != (call.Agent != (domain.AgentLink{})) || call.Agent != (domain.AgentLink{}) && !call.matchesAgent() {
			return fmt.Errorf("invalid subagent recovery binding")
		}
		lastReadySequence = call.ReadySequence
		if !call.Invocation.Capability().RequiresApproval() {
			if call.ApprovalSequence != 0 || call.ApprovalOutcome != "" || call.CandidateFingerprint != "" {
				return fmt.Errorf("read-only tool recovery call has approval facts")
			}
			continue
		}
		if call.ApprovalSequence == 0 {
			if call.ApprovalOutcome != "" || call.CandidateFingerprint != "" || call.StartedSequence != 0 || call.State == ReplayedToolCallStarted {
				return fmt.Errorf("exclusive tool recovery approval facts are invalid")
			}
			continue
		}
		if call.ApprovalSequence <= call.ReadySequence ||
			(call.StartedSequence != 0 && call.ApprovalSequence >= call.StartedSequence) ||
			(call.ResultSequence != 0 && call.ApprovalSequence >= call.ResultSequence) {
			return fmt.Errorf("exclusive tool recovery approval sequence is invalid")
		}
		if !call.CandidateFingerprint.Valid() ||
			(call.ApprovalOutcome != tool.ApprovalOutcomeAllowOnce &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAllowSession &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAllowFromSession &&
				call.ApprovalOutcome != tool.ApprovalOutcomeDeny &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAbort) {
			return fmt.Errorf("exclusive tool recovery approval facts are invalid")
		}
		allowed := call.ApprovalOutcome == tool.ApprovalOutcomeAllowOnce || call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession
		if call.Invocation.Capability() == tool.CapabilityExec && (call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession) {
			return fmt.Errorf("exec recovery cannot use a session grant")
		}
		if allowed && call.State == ReplayedToolCallResult && call.StartedSequence == 0 {
			if !validAllowedBeforeStartResult(call.Result) {
				return fmt.Errorf("allowed tool result has no execution start")
			}
		}
		if (call.ApprovalOutcome == tool.ApprovalOutcomeDeny || call.ApprovalOutcome == tool.ApprovalOutcomeAbort) && call.State != ReplayedToolCallResult {
			return fmt.Errorf("closed exclusive approval is missing its result")
		}
	}
	lastStartedSequence := lastReadySequence
	for _, call := range plan.calls {
		if call.StartedSequence == 0 {
			continue
		}
		if call.StartedSequence <= lastStartedSequence {
			return fmt.Errorf("tool recovery started sequence is invalid")
		}
		lastStartedSequence = call.StartedSequence
	}
	lastResultSequence := lastReadySequence
	resultGapSeen := false
	for index, call := range plan.calls {
		if call.StartedSequence != 0 {
			if call.Invocation.Capability().Exclusive() {
				if _, err := exclusiveStart(plan.calls, index, call.StartedSequence); err != nil {
					return err
				}
			} else if err := validateReadStartOrder(plan.calls, index, call.StartedSequence); err != nil {
				return err
			}
		}
		// 独占调用之间的 result/started 可交错；只读组内部仍须先完成全部准入。
		for previous := 0; previous < index; previous++ {
			prior := plan.calls[previous]
			completedSequence := callCompletionSequence(prior)
			if call.ResultSequence != 0 && prior.PostHooks != nil && (completedSequence == 0 || completedSequence >= call.ResultSequence) {
				return fmt.Errorf("tool result crossed unfinished post hook barrier")
			}
			if call.ApprovalSequence != 0 && (completedSequence == 0 || completedSequence >= call.ApprovalSequence) {
				return fmt.Errorf("tool recovery approval crossed an unfinished call")
			}
			if call.Invocation.InvocationID() == prior.Invocation.InvocationID() || call.Invocation.ProviderCallID() == prior.Invocation.ProviderCallID() {
				return fmt.Errorf("repeated tool recovery identity")
			}
			if call.Agent.Child != "" && prior.Agent.Child == call.Agent.Child {
				return fmt.Errorf("repeated subagent identity")
			}
		}
		switch call.State {
		case ReplayedToolCallReady:
			if call.StartedSequence != 0 || call.ResultSequence != 0 {
				return fmt.Errorf("ready tool recovery call has later facts")
			}
			resultGapSeen = true
		case ReplayedToolCallStarted:
			if call.StartedSequence == 0 || call.ResultSequence != 0 {
				return fmt.Errorf("started tool recovery call sequence is invalid")
			}
			resultGapSeen = true
		case ReplayedToolCallResult:
			if _, err := call.InputResultEvidence(); err != nil {
				return fmt.Errorf("invalid tool recovery input evidence")
			}
			if resultGapSeen || call.ResultSequence <= lastResultSequence {
				return fmt.Errorf("result tool recovery call is invalid")
			}
			if call.Invocation.Capability() == tool.CapabilityAgent && !call.validAgentSettlement(call.Result) {
				return fmt.Errorf("invalid subagent recovery result")
			}
			if call.StartedSequence == 0 {
				closedExclusive := call.Invocation.Capability().RequiresApproval() &&
					((call.ApprovalOutcome == tool.ApprovalOutcomeDeny && call.Result.Status() == tool.ResultDenied) ||
						(call.ApprovalOutcome == tool.ApprovalOutcomeAbort && call.Result.Status() == tool.ResultCancelled))
				preparedFailure := call.Invocation.Capability().Exclusive() && call.ApprovalSequence == 0 && validExclusiveUnapprovedResult(call, call.Result)
				budgetDenied := !call.Invocation.Capability().Exclusive() && call.preStartBudgetExhausted && isBoundedBudgetRejection(call.Result)
				if call.Result.Status() != tool.ResultCancelled && !closedExclusive && !preparedFailure && !budgetDenied {
					return fmt.Errorf("tool result before execution start is invalid")
				}
			} else if call.ResultSequence <= call.StartedSequence {
				return fmt.Errorf("result tool recovery call sequence is invalid")
			}
			lastResultSequence = call.ResultSequence
		default:
			return fmt.Errorf("tool recovery call state is invalid")
		}
	}
	if containsAgent(plan.calls) {
		_, err := agentClosure(plan.calls)
		return err
	}
	return nil
}

func cloneReplayedToolCalls(calls []ReplayedToolCall) []ReplayedToolCall {
	if calls == nil {
		return nil
	}
	cloned := make([]ReplayedToolCall, len(calls))
	copy(cloned, calls)
	for i := range cloned {
		if cloned[i].PostHooks != nil {
			g := cloned[i].PostHooks.Clone()
			cloned[i].PostHooks = &g
		}
		if cloned[i].Hooks != nil {
			g := cloned[i].Hooks.Clone()
			cloned[i].Hooks = &g
		}
	}
	return cloned
}
