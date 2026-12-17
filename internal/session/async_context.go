package session

import (
	"easycode/internal/domain"
	"easycode/internal/tool"
)

// validAsyncRecord 在判定半行和残批之前验证已读取行能否出现在该位置。
func validAsyncRecord(record Record, d domain.AsyncHookDelivery) bool {
	if record.TurnID != d.TurnID {
		return false
	}
	if record.BatchSize == 0 {
		return true
	}
	switch d.Placement {
	case domain.AsyncInitial:
		return record.BatchIndex == 0 && (record.BatchSize == 3 || record.BatchSize == 4)
	case domain.AsyncAfterTools:
		return record.BatchIndex == 0 && (record.BatchSize == 1 || record.BatchSize == 3)
	case domain.AsyncContinuation:
		return record.BatchIndex == 2 && record.BatchSize == 3
	}
	return false
}

func validateAsyncPrefix(active *activeReplayTurn, record Record, d domain.AsyncHookDelivery, activation bool) error {
	if active == nil || record.TurnID != active.turnID || d.SampleIndex != active.nextSampleIndex || active.inputAtSample ||
		active.pendingCalls != nil || active.stop != nil || active.promptSubmit.open() {
		return replayCorrupt("async context has no open sample boundary")
	}
	switch d.Placement {
	case domain.AsyncInitial:
		if active.initialInputs || activation != (record.BatchSize == 4) {
			return replayCorrupt("invalid async initial input prefix")
		}
	case domain.AsyncAfterTools:
		if activation || !active.initialInputs || !active.outputs.Committed() || !active.nextSampleReady || active.providerCallIDs.Count() >= tool.MaxBudgetCalls {
			return replayCorrupt("async context precedes tool delivery")
		}
	default:
		return replayCorrupt("invalid async context prefix")
	}
	return nil
}

func acceptAsyncCommit(plan *replayAccumulator, active *activeReplayTurn, record Record, commit NativeCommitPayload) error {
	if commit.Provider != plan.SessionMetadata.Provider || commit.Wire != plan.SessionMetadata.ProviderWire {
		return replayCorrupt("async context provider mismatch")
	}
	if err := active.consumeHookFeedback(commit.Async.Receipts, true); err != nil {
		return err
	}
	plan.recordNative(NativeCommitRecord{Sequence: record.Sequence, TurnID: active.turnID, Role: domain.NativeCommitAsyncHookContext, Commit: commit})
	active.lastSequence = record.Sequence
	return nil
}

// validateTornAsync 核对完整行的归属和可见前缀，不安装增量、不消费来源。
func (plan *replayAccumulator) validateTornAsync(active *activeReplayTurn, batch []Record, activation *sessionStartReplay, compacting bool, seen map[domain.InputID]struct{}) error {
	first := batch[0]
	commit, err := DecodeNativeCommitPayload(first)
	if err != nil || commit.Async == nil || compacting || !batchHasTurn(batch, first.TurnID) ||
		commit.Provider != plan.SessionMetadata.Provider || commit.Wire != plan.SessionMetadata.ProviderWire || validateAsyncPrefix(active, first, *commit.Async, activation != nil) != nil ||
		!active.promptSubmit.allowsFollowing(active, batch) {
		return replayCorrupt("invalid torn async delivery")
	}
	if err := active.consumeHookFeedback(commit.Async.Receipts, false); err != nil {
		return err
	}
	batch = batch[1:]
	if activation != nil && len(batch) > 0 {
		close, err := DecodeSessionStartHookClosed(batch[0])
		if err != nil || close.State != SessionStartApplied || !activation.acceptsClosure(close) {
			return replayCorrupt("invalid torn async session start")
		}
		batch = batch[1:]
	}
	if len(batch) > 0 {
		payload, err := DecodeTurnInputsPayload(batch[0])
		if err != nil || len(batch) != 1 {
			return replayCorrupt("invalid torn async input")
		}
		return validateBoundInputAssociation(plan, active, payload, seen, false)
	}
	return nil
}
