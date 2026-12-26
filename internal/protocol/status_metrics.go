package protocol

import (
	"fmt"

	"easycode/internal/domain"
)

// StatusWindowPayload 只公开普通请求窗口的估算和预算，省略来源明细及原模型名。
type StatusWindowPayload struct {
	Total            ContextEstimatePayload `json:"total"`
	WindowConfigured bool                   `json:"window_configured"`
	Window           uint64                 `json:"window"`
	ReservedOutput   uint64                 `json:"reserved_output"`
	SafetyMargin     uint64                 `json:"safety_margin"`
	BudgetState      string                 `json:"budget_state"`
}

// NewStatusWindowPayload 从已发布的窗口投影选取面板字段。
func NewStatusWindowPayload(metrics ContextMetricsPayload) StatusWindowPayload {
	return StatusWindowPayload{
		Total: metrics.Total, WindowConfigured: metrics.WindowConfigured, Window: metrics.Window,
		ReservedOutput: metrics.ReservedOutput, SafetyMargin: metrics.SafetyMargin, BudgetState: metrics.BudgetState,
	}
}

func (window StatusWindowPayload) validate() error {
	if !validStatusIdentifier(window.Total.Method) {
		return fmt.Errorf("status estimate method is invalid")
	}
	total, err := window.Total.Domain()
	if err != nil {
		return err
	}
	if err := validateContextBudget(window.WindowConfigured, window.Window, window.ReservedOutput, window.SafetyMargin, window.BudgetState); err != nil {
		return err
	}
	if !window.WindowConfigured {
		return nil
	}
	expected := "indeterminate"
	if tokens, known := total.Tokens(); known {
		expected = "within_limit"
		if tokens > window.Window-window.SafetyMargin-window.ReservedOutput {
			expected = "over_limit"
		}
	}
	if window.BudgetState != expected {
		return fmt.Errorf("status budget differs from estimate")
	}
	return nil
}

const (
	StatusUsageEmpty    = "empty"
	StatusUsageObserved = "observed"
	StatusUsageOverflow = "overflow"
)

// StatusUsageGroup 保留观测次数，只有可聚合的非空组携带指标。
type StatusUsageGroup struct {
	Count uint64        `json:"count"`
	State string        `json:"state"`
	Usage *UsagePayload `json:"usage,omitempty"`
}

func newStatusUsageGroup(acc domain.UsageAccumulator) StatusUsageGroup {
	if acc.Count() == 0 {
		return StatusUsageGroup{State: StatusUsageEmpty}
	}
	total, err := acc.Total()
	if err != nil {
		return StatusUsageGroup{Count: acc.Count(), State: StatusUsageOverflow}
	}
	usage := validatedUsagePayload(total)
	return StatusUsageGroup{Count: acc.Count(), State: StatusUsageObserved, Usage: &usage}
}

// ThreadUsagePayload 分组列出已观测用量及未取得可信观测的次数。
type ThreadUsagePayload struct {
	Samples                  StatusUsageGroup `json:"samples"`
	Compactions              StatusUsageGroup `json:"compactions"`
	FailedCompactions        StatusUsageGroup `json:"failed_compactions"`
	UnavailableCompactions   uint64           `json:"unavailable_compactions"`
	ForkSummaries            StatusUsageGroup `json:"fork_summaries"`
	UnavailableForkSummaries uint64           `json:"unavailable_fork_summaries"`
}

// NewThreadUsagePayload 将本线程的计量分组转换为查询时刻的独立观测。
func NewThreadUsagePayload(usage domain.ThreadUsage) ThreadUsagePayload {
	return ThreadUsagePayload{
		Samples:                  newStatusUsageGroup(usage.Samples),
		Compactions:              newStatusUsageGroup(usage.Compactions),
		FailedCompactions:        newStatusUsageGroup(usage.FailedCompactions),
		UnavailableCompactions:   usage.UnavailableCompactions,
		ForkSummaries:            newStatusUsageGroup(usage.ForkSummaries),
		UnavailableForkSummaries: usage.UnavailableForkSummaries,
	}
}

func (p ThreadUsagePayload) validate() error {
	for _, group := range [...]StatusUsageGroup{p.Samples, p.Compactions, p.FailedCompactions, p.ForkSummaries} {
		switch {
		case group.State == StatusUsageEmpty && group.Count == 0 && group.Usage == nil,
			group.State == StatusUsageOverflow && group.Count > 0 && group.Usage == nil:
			continue
		case group.State == StatusUsageObserved && group.Count > 0 && group.Usage != nil:
			usage, err := group.Usage.Domain()
			if err != nil {
				return err
			}
			output, outputKnown := usage.Output().Value()
			reasoning, reasoningKnown := usage.ReasoningOutput().Value()
			if outputKnown && reasoningKnown && reasoning > output {
				return fmt.Errorf("status reasoning output exceeds total output")
			}
		default:
			return fmt.Errorf("status usage group is invalid")
		}
	}
	return nil
}
