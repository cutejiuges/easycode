package session

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

// CompactionStartedPayload 冻结压缩开始时的已提交来源。
type CompactionStartedPayload struct {
	Scope      domain.CompactionScope    `json:"scope"`
	ID         domain.CompactionID       `json:"compaction_id"`
	Source     provider.CompactionSource `json:"source"`
	PreCompact PreCompactPlan            `json:"pre_compact"`
}

// CompactionCompletedPayload 原子保存独立 checkpoint、摘要计量和窗口估算。
type CompactionCompletedPayload struct {
	Scope       domain.CompactionScope          `json:"scope"`
	Checkpoint  provider.CheckpointEnvelope     `json:"checkpoint"`
	Usage       SampleUsagePayload              `json:"usage"`
	Before      protocol.ContextEstimatePayload `json:"before"`
	After       protocol.ContextEstimatePayload `json:"after"`
	PostCompact PostCompactPlan                 `json:"post_compact"`
}

// CompactionFailedPayload 保存唯一失败及有明确可用性的独立计量。
type CompactionFailedPayload struct {
	Scope      domain.CompactionScope         `json:"scope"`
	ID         domain.CompactionID            `json:"compaction_id"`
	Code       protocol.CompactionFailureCode `json:"code"`
	UsageState string                         `json:"usage_state"`
	Usage      *SampleUsagePayload            `json:"usage,omitempty"`
	Provenance *NativeCommitPayload           `json:"provenance,omitempty"`
}

// NewCompactionStartedDraft 在审查、执行及网络前冻结压缩开始事实。
func NewCompactionStartedDraft(scope domain.CompactionScope, id domain.CompactionID, source provider.CompactionSource, plan PreCompactPlan) (RecordDraft, error) {
	payload := CompactionStartedPayload{Scope: scope, ID: id, Source: source, PreCompact: plan}
	if err := payload.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventCompactionStarted, "", "", payload)
}

// NewCompactionCompletedDraft 冻结成功候选，编码不安装内存窗口。
func NewCompactionCompletedDraft(scope domain.CompactionScope, checkpoint provider.CheckpointEnvelope, usage domain.SampleUsage, before, after domain.TokenEstimate, postCompact PostCompactPlan) (RecordDraft, error) {
	usagePayload, err := NewSampleUsagePayload(usage)
	if err != nil {
		return RecordDraft{}, err
	}
	beforePayload, err := protocol.NewContextEstimatePayload(before)
	if err != nil {
		return RecordDraft{}, err
	}
	afterPayload, err := protocol.NewContextEstimatePayload(after)
	if err != nil {
		return RecordDraft{}, err
	}
	payload := CompactionCompletedPayload{Scope: scope, Checkpoint: checkpoint, Usage: usagePayload, Before: beforePayload, After: afterPayload, PostCompact: postCompact}
	if err := payload.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventCompactionCompleted, "", "", payload)
}

// NewCompactionFailedDraft 创建不可安装窗口的失败事实。
func NewCompactionFailedDraft(payload CompactionFailedPayload) (RecordDraft, error) {
	if err := payload.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventCompactionFailed, "", "", payload)
}

// Validate 校验操作身份和来源，拒绝把前驱重用为新操作。
func (payload CompactionStartedPayload) Validate() error {
	if payload.ID == payload.Source.Previous().ID() {
		return fmt.Errorf("compaction identity is invalid")
	}
	return payload.PreCompact.validate(payload.ID, payload.Scope, payload.Source)
}

// Validate 校验原生 envelope、usage 及严格缩减条件。
func (payload CompactionCompletedPayload) Validate() error {
	if payload.Scope != payload.Checkpoint.Scope() {
		return fmt.Errorf("checkpoint scope mismatch")
	}
	if err := payload.Scope.Validate(); err != nil {
		return err
	}
	if _, err := payload.Checkpoint.Clone(); err != nil {
		return err
	}
	if err := payload.PostCompact.validate(payload.Checkpoint); err != nil {
		return err
	}
	if _, err := payload.Usage.Domain(); err != nil {
		return err
	}
	before, err := payload.Before.Domain()
	if err != nil {
		return err
	}
	after, err := payload.After.Domain()
	if err != nil {
		return err
	}
	old, oldKnown := before.Tokens()
	next, nextKnown := after.Tokens()
	if !oldKnown || !nextKnown || next >= old || before.Method() != after.Method() {
		return fmt.Errorf("compaction estimates are invalid")
	}
	return nil
}

// Validate 拒绝缺失或伪造的 unavailable/observed 字段组合。
func (payload CompactionFailedPayload) Validate() error {
	if err := payload.Scope.Validate(); err != nil {
		return err
	}
	if !payload.ID.Valid() || !payload.Code.Valid() {
		return fmt.Errorf("compaction failure identity or code is invalid")
	}
	if (payload.Code.IsHookFailure() || payload.Code == protocol.CompactionFailureInterrupted) && payload.UsageState != "unavailable" {
		return fmt.Errorf("compaction failure cannot have observed usage")
	}
	return validateSummaryUsage(payload.UsageState, payload.Usage, payload.Provenance)
}

func validateSummaryUsage(state string, usage *SampleUsagePayload, provenance *NativeCommitPayload) error {
	switch state {
	case "unavailable":
		if usage != nil || provenance != nil {
			return fmt.Errorf("unavailable compaction usage contains facts")
		}
	case "observed":
		if usage == nil || provenance == nil {
			return fmt.Errorf("observed compaction usage is incomplete")
		}
		if _, err := usage.Domain(); err != nil {
			return err
		}
		if err := validateNativeCommitPayload(*provenance); err != nil {
			return err
		}
		if len(provenance.Payload) > domain.MaxCompactionUsageProvenanceBytes {
			return fmt.Errorf("compaction usage provenance exceeds size limit")
		}
	default:
		return fmt.Errorf("compaction usage state is invalid")
	}
	return nil
}

// DecodeCompactionStartedPayload 严格解码无 TurnID 的开始事实。
func DecodeCompactionStartedPayload(record Record) (CompactionStartedPayload, error) {
	payload, err := decodeKnownPayload[CompactionStartedPayload](record, EventCompactionStarted)
	if err != nil {
		return payload, err
	}
	if record.TurnID != "" || record.ParentThreadID != "" {
		return payload, fmt.Errorf("compaction record contains turn identity")
	}
	return payload, payload.Validate()
}

// DecodeCompactionCompletedPayload 严格解码成功事实。
func DecodeCompactionCompletedPayload(record Record) (CompactionCompletedPayload, error) {
	payload, err := decodeKnownPayload[CompactionCompletedPayload](record, EventCompactionCompleted)
	if err != nil {
		return payload, err
	}
	if record.TurnID != "" {
		return payload, fmt.Errorf("compaction record contains turn identity")
	}
	return payload, payload.Validate()
}

// DecodeCompactionFailedPayload 严格解码失败事实。
func DecodeCompactionFailedPayload(record Record) (CompactionFailedPayload, error) {
	payload, err := decodeKnownPayload[CompactionFailedPayload](record, EventCompactionFailed)
	if err != nil {
		return payload, err
	}
	if record.TurnID != "" {
		return payload, fmt.Errorf("compaction record contains turn identity")
	}
	return payload, payload.Validate()
}

// ReplayedCompaction 保存独立边界的 Session 顺序及确定终态。
type ReplayedCompaction struct {
	StartedSequence  uint64
	TerminalSequence uint64
	Started          CompactionStartedPayload
	Completed        *CompactionCompletedPayload
	Failed           *CompactionFailedPayload
	taskProgress     replayedTaskProgress
}

// TaskProgressAtStart 返回压缩开始时的独立任务证据。
func (operation ReplayedCompaction) TaskProgressAtStart() (domain.TaskProgressState, error) {
	return operation.taskProgress.snapshot()
}

// compactionReplay 独占压缩语法，不扩大普通 turn 状态机。
type compactionReplay struct {
	active             *ReplayedCompaction
	generatingFork     bool
	settlingFork       bool
	preCompact         preCompactReplay
	postCompact        *postCompactReplay
	seen               map[domain.CompactionID]struct{}
	previous           domain.CompactionID
	completed          uint64
	sessionStartTarget domain.SessionStartTarget
}

func (state *compactionReplay) accept(plan *replayAccumulator, batch []Record, turn *activeReplayTurn) error {
	if len(batch) != 1 {
		return replayCorrupt("compaction placement is invalid")
	}
	record := batch[0]
	if state.postCompact != nil {
		if err := state.postCompact.accept(record); err != nil {
			return err
		}
		if record.EventKind == EventPostCompactHookClosed {
			closed, err := DecodePostCompactHookClosedPayload(record)
			if err != nil {
				return err
			}
			if closed.Origin == postCompactRecovery || closed.State == protocol.PostCompactCancelled || closed.State == protocol.PostCompactUncertain {
				state.sessionStartTarget = domain.SessionStartTarget{}
			}
			state.postCompact = nil
		}
		return nil
	}
	switch record.EventKind {
	case EventCompactionStarted, EventForkSummaryStarted:
		state.sessionStartTarget = domain.SessionStartTarget{}
		decode := DecodeCompactionStartedPayload
		fork := record.EventKind == EventForkSummaryStarted
		if fork {
			if !plan.hasCommittedInput || plan.checkpointCovered || len(plan.runs.pending) != 0 {
				return replayCorrupt("fork summary requires a settled source without a current checkpoint")
			}
			decode = DecodeForkSummaryStartedPayload
		}
		payload, err := decode(record)
		if err != nil {
			return err
		}
		if state.active != nil {
			return replayCorrupt("compaction overlaps an active operation")
		}
		if _, exists := state.seen[payload.ID]; exists {
			return replayCorrupt("compaction identity is duplicated")
		}
		if payload.Scope.Trigger == domain.CompactionManual {
			if turn != nil {
				return replayCorrupt("manual compaction overlaps turn")
			}
		} else {
			if turn == nil || payload.Scope.TurnID != turn.turnID || payload.Scope.SampleIndex != turn.nextSampleIndex ||
				!turn.allowsAutoCompaction() {
				return replayCorrupt("automatic compaction boundary is invalid")
			}
			turn.autoCompactedSample = true
		}
		if !state.window(plan).matches(payload.Source) {
			return replayCorrupt("compaction source metadata does not match journal")
		}
		state.generatingFork = fork
		state.seen[payload.ID] = struct{}{}
		state.active = &ReplayedCompaction{StartedSequence: record.Sequence, Started: payload, taskProgress: plan.taskProgress}
		state.preCompact = preCompactReplay{}
		return nil
	case EventPreCompactHookStarted, EventPreCompactHookFinished, EventPreCompactHookDecided:
		if state.active == nil || state.active.Started.PreCompact.kind != preCompactPlanned {
			return replayCorrupt("pre-compact hook has no active plan")
		}
		return state.preCompact.accept(state.active.Started, record)
	case EventForkSummaryFinished:
		return state.finishForkSummary(plan, record)
	case EventCompactionCompleted:
		payload, err := DecodeCompactionCompletedPayload(record)
		if err != nil {
			return err
		}
		if state.generatingFork || state.active == nil || payload.Checkpoint.ID() != state.active.Started.ID || payload.Checkpoint.Source() != state.active.Started.Source || payload.Scope != state.active.Started.Scope {
			return replayCorrupt("compaction completion does not match start")
		}
		if !state.preCompact.allowsSummary(state.active.Started.PreCompact) {
			return replayCorrupt("compaction completion has no matching hook permission")
		}
		state.active.Completed = &payload
		state.previous = payload.Checkpoint.ID()
		state.completed++
		plan.checkpointCovered = true
		state.sessionStartTarget = domain.SessionStartTarget{
			Source: domain.SessionStartCompact, CompactionID: payload.Checkpoint.ID(), Scope: payload.Scope,
			CheckpointSequence: record.Sequence, CheckpointRevision: payload.Checkpoint.Source().ContextRevision() + 1,
			CheckpointDigest: payload.Checkpoint.Source().Digest(),
		}
		if payload.PostCompact.kind == PostCompactPlanPlanned {
			target, err := domain.NewCompactionHookTarget(payload.Checkpoint.ID(), payload.Scope)
			if err != nil {
				return replayCorrupt("post-compact target is invalid")
			}
			state.postCompact = &postCompactReplay{target: target, plan: payload.PostCompact}
		}
	case EventCompactionFailed:
		payload, err := DecodeCompactionFailedPayload(record)
		if err != nil {
			return err
		}
		if state.generatingFork || state.active == nil || payload.ID != state.active.Started.ID || payload.Scope != state.active.Started.Scope {
			return replayCorrupt("compaction failure does not match start")
		}
		if payload.Provenance != nil && (payload.Provenance.Provider != state.active.Started.Source.Family() || payload.Provenance.Wire != state.active.Started.Source.Wire()) {
			return replayCorrupt("compaction usage provider mismatch")
		}
		if !state.preCompact.acceptsFailure(state.active.Started.PreCompact, payload) {
			return replayCorrupt("compaction failure does not match pre-compact evidence")
		}
		state.active.Failed = &payload
	default:
		return replayCorrupt("invalid compaction record")
	}
	state.active.TerminalSequence = record.Sequence
	if plan.projectHistory {
		plan.Compactions = append(plan.Compactions, *state.active)
	}
	state.active = nil
	state.preCompact = preCompactReplay{}
	return nil
}

// sourceWindow 记录 Session 能核验的原生位置与前驱，内容摘要由协议恢复器复核。
type sourceWindow struct {
	family              domain.ProviderFamily
	wire, model         string
	committed, revision uint64
	previous            domain.CompactionID
	imported            string
}

func (state *compactionReplay) window(plan *replayAccumulator) sourceWindow {
	meta := plan.SessionMetadata
	window := sourceWindow{family: meta.Provider, wire: meta.ProviderWire, model: meta.Model,
		committed: plan.nativeRevision, revision: plan.nativeRevision + state.completed, previous: state.previous}
	if plan.ImportedSummary != nil {
		window.revision++
		if state.previous == "" {
			window.imported = plan.ImportedSummary.SummarySHA256
		}
	}
	return window
}

func (w sourceWindow) matches(source provider.CompactionSource) bool {
	previous := source.Previous()
	return source.Family() == w.family && source.Wire() == w.wire && source.Model() == w.model &&
		source.CommittedRevision() == w.committed && source.ContextRevision() == w.revision &&
		previous.ID() == w.previous && previous.ImportedSHA256() == w.imported &&
		previous.IsRoot() == (w.previous == "" && w.imported == "")
}
