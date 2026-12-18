package session

import "easycode/internal/domain"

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
		active.promptSubmit.open() {
		return replayCorrupt("async context has no open sample boundary")
	}
	switch d.Placement {
	case domain.AsyncInitial:
		if active.position.phase != awaitingInitialInput || activation != (record.BatchSize == 4) {
			return replayCorrupt("invalid async initial input prefix")
		}
	case domain.AsyncAfterTools:
		if activation || !active.allowsAfterTools() {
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

// validateTornAsync 只核对已读的异步行及来源，残批不会消费投递凭据。
func (c *replayCursor) validateTornAsync(record Record, commit NativeCommitPayload) error {
	if commit.Provider != c.plan.SessionMetadata.Provider || commit.Wire != c.plan.SessionMetadata.ProviderWire {
		return replayCorrupt("invalid torn async delivery")
	}
	if err := validateAsyncPrefix(c.active, record, *commit.Async, c.sessionStart.open != nil); err != nil {
		return err
	}
	return c.active.consumeHookFeedback(commit.Async.Receipts, false)
}

// acceptAsyncPrefix 仅接纳独立或前导投递，保留余段的原始批次位置。采样中的续轮由采样分支处理。
func (c *replayCursor) acceptAsyncPrefix(batch []Record) ([]Record, error) {
	if batch[0].EventKind != EventProviderNativeCommit || len(batch) > 1 && batch[1].EventKind == EventSampleUsage {
		return batch, nil
	}
	// 工具配对与 Stop 交付各自验证原生角色，避免为识别前缀重复解析整份输出。
	if c.active == nil || c.active.position.phase != awaitingInitialInput && c.active.position.phase != pairedToolOutputs {
		return batch, nil
	}
	commit, err := DecodeNativeCommitPayload(batch[0])
	if err != nil {
		return nil, err
	}
	if commit.Async == nil {
		return batch, nil
	}
	if err := validateAsyncPrefix(c.active, batch[0], *commit.Async, c.sessionStart.open != nil); err != nil {
		return nil, err
	}
	if err := acceptAsyncCommit(&c.plan, c.active, batch[0], commit); err != nil {
		return nil, err
	}
	rest := batch[1:]
	if len(rest) == 0 {
		c.active.inputAtSample = true
		c.compaction.sessionStartTarget = domain.SessionStartTarget{}
		return nil, nil
	}
	next := EventTurnInputsCommitted
	if c.sessionStart.open != nil {
		next = EventSessionStartHookClosed
	}
	if rest[0].EventKind != next {
		return nil, replayCorrupt("async delivery is not followed by its input")
	}
	return rest, nil
}
