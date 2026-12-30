package session

import (
	"errors"
	"math"
	"time"

	"easycode/internal/domain"
)

// TurnInputsPayload 仅记录输入归属，正文保存在紧邻的原生 commit。
type TurnInputsPayload struct {
	Placement         domain.InputPlacement `json:"placement"`
	TargetSampleIndex uint32                `json:"target_sample_index"`
	InputIDs          []domain.InputID      `json:"input_ids"`
}

// NewTurnInputsCommittedDraft 创建独立输入提交的关联事实。
func NewTurnInputsCommittedDraft(a domain.InputAssociation) (RecordDraft, error) {
	if err := a.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventTurnInputsCommitted, "", a.TurnID(), TurnInputsPayload{Placement: a.Placement(), TargetSampleIndex: a.SampleIndex(), InputIDs: a.IDs()})
}

// DecodeTurnInputsPayload 严格解码当前输入关联，拒绝额外正文和重复身份。
func DecodeTurnInputsPayload(record Record) (TurnInputsPayload, error) {
	payload, err := decodeKnownPayload[TurnInputsPayload](record, EventTurnInputsCommitted)
	if err != nil {
		return TurnInputsPayload{}, err
	}
	a, err := domain.NewInputAssociation(record.TurnID, payload.Placement, payload.TargetSampleIndex, payload.InputIDs)
	if err != nil {
		return TurnInputsPayload{}, err
	}
	payload.InputIDs = a.IDs()
	return payload, nil
}

func acceptInputBatch(plan *replayAccumulator, active *activeReplayTurn, batch []Record, seen map[domain.InputID]struct{}) error {
	return acceptBoundInputBatch(plan, active, batch, seen, false)
}

func acceptBoundInputBatch(plan *replayAccumulator, active *activeReplayTurn, batch []Record, seen map[domain.InputID]struct{}, stopDelivery bool) error {
	if active == nil || len(batch) != 2 || !batchHasTurn(batch, active.turnID) || batch[1].EventKind != EventProviderNativeCommit || active.position.phase == awaitingToolOutputs {
		return replayCorrupt("input batch placement is invalid")
	}
	payload, err := DecodeTurnInputsPayload(batch[0])
	if err != nil {
		return replayCorrupt("input association is invalid")
	}
	if err := validateBoundInputAssociation(plan, active, payload, seen, stopDelivery); err != nil {
		return err
	}
	commit, err := DecodeNativeCommitPayload(batch[1])
	if err != nil || (commit.Async != nil || commit.Agent != nil) {
		return replayCorrupt("invalid native input delivery")
	}
	a, err := domain.NewInputAssociation(active.turnID, payload.Placement, payload.TargetSampleIndex, payload.InputIDs)
	if err != nil {
		return err
	}
	if active.promptSubmit != nil {
		a, err = a.WithPromptReceipts(active.promptSubmit.attachments)
		if err != nil {
			return replayCorrupt("invalid prompt attachment association")
		}
	}
	for _, id := range payload.InputIDs {
		target, _ := domain.NewUserPromptSubmitHookTarget(domain.PromptSubmitTarget{TurnID: active.turnID, InputID: id, SampleIndex: payload.TargetSampleIndex})
		plan.runs.targets[target] = active.turnID
		seen[id] = struct{}{}
	}
	if payload.Placement == domain.InputInitial {
		// 仅首次提交可触发激活检查。没有同步计划时，空会话也可能来自恢复。
		start, seen := plan.runs.starts[active.activationID]
		if !seen {
			start.TurnID = active.turnID
			if plan.hasCommittedInput || !plan.ThreadMetadata.Root {
				start.Source = domain.SessionStartResume
			}
			plan.runs.starts[active.activationID] = start
		}
		if start.TurnID == active.turnID {
			for _, source := range []domain.SessionStartSource{domain.SessionStartStartup, domain.SessionStartResume} {
				if start.Source == "" || start.Source == source {
					target, _ := domain.NewSessionStartHookTarget(domain.SessionStartTarget{Source: source, TurnID: active.turnID})
					plan.runs.targets[target] = active.turnID
				}
			}
		}
	}
	if plan.historical != nil && payload.Placement == domain.InputInitial {
		plan.historical.bindInput(payload.InputIDs, batch[1].Sequence)
	}
	plan.recordNative(NativeCommitRecord{Sequence: batch[1].Sequence, TurnID: active.turnID, Role: domain.NativeCommitUserInputs, Inputs: a, Commit: commit})
	if payload.Placement == domain.InputInitial {
		active.position = replayPosition{phase: awaitingSample}
	}
	active.inputAtSample = true
	active.lastSequence = batch[1].Sequence
	return nil
}

// validateBoundInputAssociation 支持完整提交及可见的撕裂尾批，不安装原生数据。
func validateBoundInputAssociation(plan *replayAccumulator, active *activeReplayTurn, payload TurnInputsPayload, seen map[domain.InputID]struct{}, stopDelivery bool) error {
	if payload.Placement == domain.InputInitial {
		if stopDelivery || active.position.phase != awaitingInitialInput {
			return replayCorrupt("initial inputs are duplicated")
		}
	} else if active.inputAtSample || payload.TargetSampleIndex != active.nextSampleIndex ||
		!active.allowsSteering() || stopDelivery != active.position.owesStopFeedback() {
		return replayCorrupt("steering input target is invalid")
	}
	if err := plan.acceptPromptSubmitInputs(active, payload.InputIDs); err != nil {
		return err
	}
	for _, id := range payload.InputIDs {
		if _, exists := seen[id]; exists {
			return replayCorrupt("input ID is duplicated")
		}
	}
	return nil
}

func encodeLargestDraftEnvelope(draft RecordDraft, batchIndex, batchSize uint32) ([]byte, error) {
	// 身份长度固定；使用最大数字宽度和纳秒时间，复用 writer 的唯一编码路径。
	const id = "00000000-0000-7000-8000-000000000001"
	identity := Identity{SessionID: domain.SessionID(id), ThreadID: domain.ThreadID(id)}
	timestamp := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	batchID := math.MaxUint64 - uint64(batchSize-1)
	record, err := BuildRecord(identity, draft, batchID+uint64(batchIndex), timestamp, batchID, batchIndex, batchSize)
	if err != nil {
		return nil, err
	}
	_, encoded, err := EncodeRecord(record)
	return encoded, err
}

// ValidateSingletonDraftSize 在 writer 接纳前按合法单记录批次的最大信封开销检查预算。
func ValidateSingletonDraftSize(draft RecordDraft) error {
	_, err := encodeLargestDraftEnvelope(draft, 0, 1)
	return err
}

var errBatchSizeLimit = errors.New("session batch exceeds size limit")

// IsBatchSizeLimit 区分整批大小超限与端点结构错误。
func IsBatchSizeLimit(err error) bool { return errors.Is(err, errBatchSizeLimit) }

// ValidateDraftBatchSize 在 writer 接收前按完整 envelope 最大开销验证编码预算。
func ValidateDraftBatchSize(drafts []RecordDraft) error {
	total := 0
	for index, draft := range drafts {
		encoded, err := encodeLargestDraftEnvelope(draft, uint32(index), uint32(len(drafts)))
		if err != nil {
			return err
		}
		total += len(encoded) + 1
		if total > MaxBatchBytes {
			return errBatchSizeLimit
		}
	}
	return nil
}
