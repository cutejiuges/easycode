package tool

import (
	"errors"
	"strings"

	"easycode/internal/domain"
)

// AgentReceipt 只包含父重放需要的完成证明，不保留任务和私有历史。
type AgentReceipt struct {
	Child         domain.ThreadID   `json:"child_thread_id"`
	Sequence      uint64            `json:"sequence"`
	Digest        string            `json:"digest"`
	Stats         domain.AgentStats `json:"stats"`
	OriginalBytes int               `json:"original_bytes"`
}

type AgentResult struct {
	InputDigest string           `json:"input_digest"`
	Role        domain.AgentRole `json:"subagent_type"`
	Receipt     *AgentReceipt    `json:"receipt,omitempty"`
}

func (a AgentResult) clone() AgentResult {
	if a.Receipt != nil {
		r := *a.Receipt
		r.Stats = r.Stats.Clone()
		a.Receipt = &r
	}
	return a
}

func (r InvocationResult) AgentResult() AgentResult { return r.agent.clone() }

// NewAgentHandoff 使用父准入序号与原结果额度，子完成凭据另行结算。
func NewAgentHandoff(inv Invocation, started uint64, allowance int) (InvocationResult, error) {
	text := domain.AgentHandoffText(started)
	return NewAgentResult(inv, "subagent_backgrounded", text, nil, ResultBudgetMetadata{allowance, len(text), BudgetPreserved})
}

const agentMarker = "\n[truncated]"

// AgentPreview 冻结子终答的字节边界，父侧与离线验证使用同一结果。
func AgentPreview(answer string, allowance int) (string, BudgetReason) {
	if len(answer) <= allowance {
		return answer, BudgetPreserved
	}
	return ActivityText(answer, allowance-len(agentMarker)) + agentMarker, BudgetShortened
}

func (a AgentResult) Validate(status ResultStatus, code string, p ModelPreview, b ResultBudgetMetadata) error {
	bad := errors.New("invalid subagent result")
	if !domain.ValidFingerprint(a.InputDigest) || !a.Role.Valid() || status != AgentStatus(code) {
		return bad
	}
	if r := a.Receipt; r != nil {
		if !r.Child.Valid() || r.Sequence < 2 || !domain.ValidFingerprint(r.Digest) {
			return bad
		}
		return ValidateAgentOutcome(code, p, r.OriginalBytes, r.Stats, b)
	}
	switch code {
	case "subagent_backgrounded":
		if b.reason == BudgetPreserved && domain.ValidAgentHandoff(p.text) {
			return nil
		}
		return bad
	case "session_interrupted_before_execution", "outcome_uncertain":
		// 补偿结果先按普通预览构造，冻结时才标记恢复来源。
		if b.reason != BudgetRecovery && b.reason != BudgetPreserved {
			return bad
		}
	case "subagent_start_failed", "subagent_cancelled", "result_budget_exceeded", "cancelled", "user_aborted", "subagent_limit_exceeded", "subagent_inference_unsupported", "permission_denied":
		if b.reason != BudgetPreserved {
			return bad
		}
	default:
		return bad
	}
	if p.text != AgentFailure(code) {
		return bad
	}
	return nil
}

// ValidateAgentOutcome 统一校验私有完成凭据和父结果中的正文、统计与结算原因。
// 调用方分别核验所在日志的位置、预算及摘要。
func ValidateAgentOutcome(code string, p ModelPreview, original int, stats domain.AgentStats, b ResultBudgetMetadata) error {
	bad := errors.New("invalid subagent outcome")
	if stats.Validate() != nil {
		return bad
	}
	switch code {
	case "ok":
		if stats.Samples == 0 || strings.TrimSpace(p.text) == "" {
			return bad
		}
		if b.reason == BudgetPreserved && original == len(p.text) ||
			b.reason == BudgetShortened && original > b.allowance && len(p.text) >= b.allowance-3 && strings.HasSuffix(p.text, agentMarker) {
			return nil
		}
		return bad
	case "subagent_no_final_answer":
		if stats.Samples == 0 {
			return bad
		}
	case "subagent_run_failed", "subagent_budget_exceeded", "subagent_timeout", "subagent_cancelled":
	default:
		return bad
	}
	if original != 0 || b.reason != BudgetPreserved || p.text != AgentFailure(code) {
		return bad
	}
	return nil
}

func AgentStatus(code string) ResultStatus {
	switch code {
	case "subagent_backgrounded":
		return ResultBackgrounded
	case "ok":
		return ResultSuccess
	case "subagent_limit_exceeded", "subagent_inference_unsupported", "permission_denied":
		return ResultDenied
	case "subagent_cancelled", "cancelled", "user_aborted", "session_interrupted_before_execution":
		return ResultCancelled
	case "outcome_uncertain":
		return ResultOutcomeUncertain
	default:
		return ResultError
	}
}

func AgentFailure(code string) string { return "Subagent did not complete (" + code + ")" }

func RestoreAgentResult(inv Invocation, a AgentResult, status ResultStatus, code string, p ModelPreview, b ResultBudgetMetadata) (InvocationResult, error) {
	input, ok := inv.Agent()
	if !ok || a.InputDigest != input.Digest() || a.Role != input.Role {
		return InvocationResult{}, errors.New("agent input mismatch")
	}
	r := InvocationResult{capability: CapabilityAgent, wireKind: WireStructured, invocationID: inv.InvocationID(), providerCallID: inv.ProviderCallID(), agent: a.clone(), status: status, code: code, preview: p, budget: b}
	return r, r.Validate()
}

func NewAgentResult(inv Invocation, code, text string, receipt *AgentReceipt, b ResultBudgetMetadata) (InvocationResult, error) {
	input, _ := inv.Agent()
	a := AgentResult{InputDigest: input.Digest(), Role: input.Role, Receipt: receipt}
	return RestoreAgentResult(inv, a, AgentStatus(code), code, ModelPreview{text: text}, b)
}

func agentError(inv Invocation, status ResultStatus, code string) InvocationResult {
	msg := AgentFailure(code)
	r, _ := NewAgentResult(inv, code, msg, nil, ResultBudgetMetadata{domain.MaxAgentPreviewBytes, len(msg), BudgetPreserved})
	if r.status != status {
		return InvocationResult{}
	}
	return r
}
