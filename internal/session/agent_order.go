package session

import (
	"easycode/internal/domain"
	"easycode/internal/tool"
)

// exclusiveStart 检查启动当时的屏障。末尾即使已有结果，也不能让上一对的后项变成下一对的首项。
func exclusiveStart(calls []ReplayedToolCall, index int, seq uint64) (paired bool, err error) {
	for i := 0; i < index; i++ {
		prior := &calls[i]
		done := callCompletionSequence(*prior)
		if done != 0 && done < seq {
			continue
		}
		current := &calls[index]
		if done == seq || i+1 != index || prior.Invocation.Capability() != tool.CapabilityAgent || current.Invocation.Capability() != tool.CapabilityAgent ||
			prior.StartedSequence == 0 || prior.StartedSequence >= seq ||
			prior.Agent.Allowance != domain.MaxAgentPreviewBytes || current.Agent.Allowance != domain.MaxAgentPreviewBytes {
			return false, replayCorrupt("exclusive execution crossed an unfinished call")
		}
		if i > 0 {
			if done := callCompletionSequence(calls[i-1]); done == 0 || done >= prior.StartedSequence {
				return false, replayCorrupt("overlapping subagent batches")
			}
		}
		return true, nil
	}
	return false, nil
}

func containsAgent(calls []ReplayedToolCall) bool {
	for i := range calls {
		if calls[i].Invocation.Capability() == tool.CapabilityAgent {
			return true
		}
	}
	return false
}

// agentClosure 按原结果顺序识别仅可收尾的组，供完整回放与活动尾部共用。
// 在线不确定允许原调度器取消后缀。出现恢复补偿后，只有在先准入的子凭据仍能按执行来源交付。
func agentClosure(calls []ReplayedToolCall) (bool, error) {
	var boundary uint64
	recovering := false
	for i := range calls {
		c := &calls[i]
		if boundary != 0 {
			if c.StartedSequence > boundary || c.ApprovalSequence > boundary || c.Hooks != nil && c.Hooks.PlanSequence > boundary || c.PostHooks != nil && c.PostHooks.PlanSequence > boundary {
				return false, replayCorrupt("tool started after settlement")
			}
			if c.ResultSequence != 0 && c.Result.Budget().Reason() != tool.BudgetRecovery {
				onlineCancel := !recovering && c.StartedSequence == 0 && c.Result.Status() == tool.ResultCancelled
				receipt := c.StartedSequence != 0 && c.Invocation.Capability() == tool.CapabilityAgent && c.Result.AgentResult().Receipt != nil
				if !onlineCancel && !receipt {
					return false, replayCorrupt("unexpected execution after settlement")
				}
			}
		}
		if c.ResultSequence != 0 {
			recovering = recovering || c.Result.Budget().Reason() == tool.BudgetRecovery
			if boundary == 0 && (recovering || c.OutcomeUncertain()) {
				boundary = c.ResultSequence
			}
		}
	}
	return boundary != 0, nil
}
