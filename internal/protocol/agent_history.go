package protocol

import "easycode/internal/domain"

// AgentHistory 在原调用上保留回执和独立结算。历史来源不提供控制凭据。
type AgentHistory struct {
	Started     uint64             `json:"started"`
	Receipt     uint64             `json:"receipt"`
	Finished    uint64             `json:"finished"`
	Delivered   uint64             `json:"delivered"`
	HistoryOnly bool               `json:"history_only"`
	Status      string             `json:"status"`
	Code        string             `json:"code"`
	Truncated   bool               `json:"truncated"`
	Stats       *domain.AgentStats `json:"stats,omitempty"`
}

func (a AgentHistory) valid() bool {
	if a.Started == 0 || a.Receipt <= a.Started {
		return false
	}
	if a.Finished == 0 {
		return a == (AgentHistory{Started: a.Started, Receipt: a.Receipt})
	}
	if a.Finished <= a.Receipt || a.Delivered != 0 && a.Delivered <= a.Finished {
		return false
	}
	if a.Stats == nil {
		return a.Status == "outcome_uncertain" && a.Code == "background_subagent_interrupted" && !a.Truncated
	}
	if a.Stats.Validate() != nil {
		return false
	}
	switch a.Status {
	case "success":
		return a.Stats.Samples != 0 && a.Code == "ok"
	case "cancelled":
		return a.Code == "subagent_cancelled" && !a.Truncated
	case "error":
		switch a.Code {
		case "subagent_run_failed", "subagent_budget_exceeded", "subagent_timeout", "subagent_no_final_answer":
			return !a.Truncated
		}
	}
	return false
}

// ResultSequence 标识结果正文实际采用的最后一次提交。
func (n TranscriptResultNotes) ResultSequence() uint64 {
	if a := n.Agent; a != nil {
		return max(a.Receipt, a.Finished, a.Delivered)
	}
	return n.CommandSequence
}
