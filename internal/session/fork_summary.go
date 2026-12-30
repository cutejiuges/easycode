package session

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

// ForkSummaryOutcome 区分源摘要已生成、确定失败、取消和本地恢复中断。
type ForkSummaryOutcome string

const (
	ForkSummaryGenerated   ForkSummaryOutcome = "generated"
	ForkSummaryFailed      ForkSummaryOutcome = "failed"
	ForkSummaryCancelled   ForkSummaryOutcome = "cancelled"
	ForkSummaryInterrupted ForkSummaryOutcome = "interrupted"
)

// ForkSummaryFinishedPayload 只持久化源端结论和计量，正文留在本次交接中。
type ForkSummaryFinishedPayload struct {
	Scope         domain.CompactionScope         `json:"scope"`
	ID            domain.CompactionID            `json:"compaction_id"`
	Outcome       ForkSummaryOutcome             `json:"outcome"`
	Code          protocol.CompactionFailureCode `json:"code,omitempty"`
	SummarySHA256 string                         `json:"summary_sha256,omitempty"`
	UsageState    string                         `json:"usage_state"`
	Usage         *SampleUsagePayload            `json:"usage,omitempty"`
	Provenance    *NativeCommitPayload           `json:"provenance,omitempty"`
}

// ReplayedForkSummary 保留源操作的真实开始、终态及紧邻的异步结算位置。
type ReplayedForkSummary struct {
	StartedSequence  uint64
	TerminalSequence uint64
	Started          CompactionStartedPayload
	Finished         ForkSummaryFinishedPayload
	settledSequence  uint64
}

// NewForkSummaryStartedDraft 冻结本次手动范围、无自定义重点的源摘要检查。
func NewForkSummaryStartedDraft(id domain.CompactionID, source provider.CompactionSource, plan PreCompactPlan) (RecordDraft, error) {
	p := CompactionStartedPayload{ID: id, Scope: domain.ManualCompactionScope(), Source: source, PreCompact: plan}
	if err := validateForkSummaryStart(p); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventForkSummaryStarted, "", "", p)
}

func validateForkSummaryStart(p CompactionStartedPayload) error {
	if p.Scope != domain.ManualCompactionScope() || p.PreCompact.original.Bytes != 0 {
		return fmt.Errorf("invalid fork summary scope or focus")
	}
	return p.Validate()
}

// DecodeForkSummaryStartedPayload 复用压缩来源和前置计划的严格校验，不允许自动范围。
func DecodeForkSummaryStartedPayload(record Record) (CompactionStartedPayload, error) {
	if record.TurnID != "" || record.ParentThreadID != "" {
		return CompactionStartedPayload{}, fmt.Errorf("fork summary contains unexpected identity")
	}
	p, err := decodeKnownPayload[CompactionStartedPayload](record, EventForkSummaryStarted)
	if err != nil {
		return CompactionStartedPayload{}, err
	}
	return p, validateForkSummaryStart(p)
}

// NewForkSummaryFinishedDraft 创建不安装窗口的唯一源端终态。
func NewForkSummaryFinishedDraft(p ForkSummaryFinishedPayload) (RecordDraft, error) {
	if err := p.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventForkSummaryFinished, "", "", p)
}

// NewInterruptedForkSummaryDraft 只为合法悬空前缀补记一次无可核验计量的中断。
func NewInterruptedForkSummaryDraft(id domain.CompactionID) (RecordDraft, error) {
	return NewForkSummaryFinishedDraft(ForkSummaryFinishedPayload{
		ID: id, Scope: domain.ManualCompactionScope(), Outcome: ForkSummaryInterrupted,
		Code: protocol.CompactionFailureInterrupted, UsageState: "unavailable",
	})
}

// Validate 核对封闭结论、错误码与计量组合。具体检查决定由回放前缀验证。
func (p ForkSummaryFinishedPayload) Validate() error {
	if !p.ID.Valid() || p.Scope != domain.ManualCompactionScope() || !p.validOutcome() {
		return fmt.Errorf("invalid fork summary terminal")
	}
	if err := validateSummaryUsage(p.UsageState, p.Usage, p.Provenance); err != nil {
		return err
	}
	if v := p.Provenance; v != nil {
		fields, err := codec.ObjectMembers(v.Payload)
		if err != nil || len(fields) == 0 || (v.Async != nil || v.Agent != nil) || v.Wire != v.Provider.Wire() {
			return fmt.Errorf("invalid fork summary provenance")
		}
	}
	return nil
}

func (p ForkSummaryFinishedPayload) validOutcome() bool {
	if p.Outcome == ForkSummaryGenerated {
		return p.Code == "" && p.UsageState == "observed" && domain.ValidFingerprint(p.SummarySHA256)
	}
	if p.SummarySHA256 != "" {
		return false
	}
	switch p.Outcome {
	case ForkSummaryInterrupted:
		return p.Code == protocol.CompactionFailureInterrupted && p.UsageState == "unavailable"
	case ForkSummaryCancelled:
		return p.Code == protocol.CompactionFailureCancelled
	case ForkSummaryFailed:
		switch p.Code {
		case protocol.CompactionFailureResponse, protocol.CompactionFailureSession:
			return true
		case protocol.CompactionFailureTimeout, protocol.CompactionFailureRequest, protocol.CompactionFailureBudget, protocol.CompactionFailureUnknownBudget:
			return p.UsageState == "unavailable"
		default:
			return p.Code.IsHookFailure() && p.UsageState == "unavailable"
		}
	default:
		return false
	}
}

// DecodeForkSummaryFinishedPayload 拒绝跨结论字段，包括显式空字符串。
func DecodeForkSummaryFinishedPayload(record Record) (ForkSummaryFinishedPayload, error) {
	if record.TurnID != "" || record.ParentThreadID != "" {
		return ForkSummaryFinishedPayload{}, fmt.Errorf("fork summary contains unexpected identity")
	}
	p, err := decodeKnownPayload[ForkSummaryFinishedPayload](record, EventForkSummaryFinished)
	if err != nil {
		return ForkSummaryFinishedPayload{}, err
	}
	fields, err := codec.ObjectMembers(record.Payload)
	if err != nil || (fields["code"] != nil) != (p.Code != "") || (fields["summary_sha256"] != nil) != (p.SummarySHA256 != "") {
		return ForkSummaryFinishedPayload{}, fmt.Errorf("unexpected fork summary terminal fields")
	}
	if p.Provenance != nil {
		provenance, err := codec.ObjectMembers(fields["provenance"])
		if err != nil || len(provenance) != 3 {
			return ForkSummaryFinishedPayload{}, fmt.Errorf("unexpected fork summary provenance fields")
		}
	}
	return p, p.Validate()
}

func (state *preCompactReplay) acceptsForkSummary(plan PreCompactPlan, p ForkSummaryFinishedPayload) bool {
	if p.Outcome == ForkSummaryInterrupted {
		return true
	}
	if state.allowsSummary(plan) {
		return !p.Code.IsHookFailure() && p.Code != protocol.CompactionFailureBudget && p.Code != protocol.CompactionFailureUnknownBudget
	}
	if p.UsageState != "unavailable" {
		return false
	}
	if plan.kind == preCompactInvalid {
		return p.Code == protocol.CompactionFailureHookConfigInvalid
	}
	return state.decision != nil && p.Code == state.decision.Code
}

func (state *compactionReplay) finishForkSummary(plan *replayAccumulator, record Record) error {
	p, err := DecodeForkSummaryFinishedPayload(record)
	if err != nil {
		return err
	}
	if !state.generatingFork || state.active.Started.ID != p.ID || state.active.Started.Scope != p.Scope {
		return replayCorrupt("fork summary terminal does not match start")
	}
	start := state.active.Started
	if p.Provenance != nil && (p.Provenance.Provider != start.Source.Family() || p.Provenance.Wire != start.Source.Wire()) {
		return replayCorrupt("fork summary usage provider mismatch")
	}
	if !state.preCompact.acceptsForkSummary(start.PreCompact, p) {
		return replayCorrupt("fork summary terminal does not match pre-compact evidence")
	}
	if plan.projectHistory {
		plan.ForkSummaries = append(plan.ForkSummaries, ReplayedForkSummary{
			StartedSequence: state.active.StartedSequence, Started: start, Finished: p,
			TerminalSequence: record.Sequence, settledSequence: record.Sequence,
		})
	}
	state.settlingFork = len(plan.runs.pending) > 0
	state.generatingFork = false
	state.active = nil
	state.preCompact = preCompactReplay{}
	return nil
}

// ReusableCheckpoint 返回覆盖全部对话的最近成功检查点，另报是否有该次切窗的原生补充。
func (plan ReplayPlan) ReusableCheckpoint() (checkpoint provider.CheckpointEnvelope, supplement, ok bool) {
	if !plan.checkpointCovered {
		return checkpoint, false, false
	}
	for i := len(plan.Compactions) - 1; i >= 0; i-- {
		op := plan.Compactions[i]
		if op.Completed == nil {
			continue
		}
		last := plan.NativeCommits[len(plan.NativeCommits)-1]
		return op.Completed.Checkpoint, last.Sequence > op.TerminalSequence, true
	}
	return checkpoint, false, false
}
