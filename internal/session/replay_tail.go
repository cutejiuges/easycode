package session

import "slices"

// collectTornInputAssociations 保留输入关联及同批前导行，避免只检查输入而遗漏反馈和激活的真实归属。
// 未写完的采样与用量不代表已交付异步上下文，不保留整组调用。
func collectTornInputAssociations(batch []Record) []Record {
	for _, record := range batch {
		if record.EventKind == EventTurnInputsCommitted || record.EventKind == EventSessionStartHookClosed {
			return slices.Clone(batch)
		}
	}
	if len(batch) != 0 && batch[0].EventKind == EventProviderNativeCommit {
		commit, err := DecodeNativeCommitPayload(batch[0])
		if err != nil || commit.Async != nil || commit.Agent != nil {
			return slices.Clone(batch)
		}
	}
	return nil
}

// validateTornInputs 只沿完整行核对可见前缀，不关闭检查、不消费凭据、不安装原生增量。
func (c *replayCursor) validateTornInputs(batch []Record) error {
	if len(batch) == 0 {
		return nil
	}
	if err := validateSegment(c.plan.Identity, batch); err != nil {
		return err
	}
	active, activation := c.active, c.sessionStart.open
	if active == nil || !batchHasTurn(batch, active.turnID) || c.compaction.active != nil || c.compaction.postCompact != nil ||
		active.promptSubmit.open() || !active.promptSubmit.allowsFollowing(active, batch) {
		return replayCorrupt("torn delivery crossed its safe point")
	}

	stopDelivery := false
	if first := batch[0]; first.EventKind == EventProviderNativeCommit {
		commit, err := DecodeNativeCommitPayload(first)
		if err != nil || commit.Agent != nil {
			return replayCorrupt("invalid torn native delivery")
		}
		if commit.Async != nil {
			if err := c.validateTornAsync(first, commit); err != nil {
				return err
			}
		} else {
			if !active.position.owesStopFeedback() || activation != nil || first.BatchSize != 3 {
				return replayCorrupt("invalid torn stop delivery")
			}
			stopDelivery = true
		}
		batch = batch[1:]
	}
	if activation != nil {
		if len(batch) == 0 {
			// 四行激活批次只写入异步首行时，下一行必须已经有可交付的候选。
			return activation.validatePendingDelivery()
		}
		close, err := activation.validateClosure(batch[0], c.plan.SessionMetadata)
		if err != nil {
			return err
		}
		if close.State != SessionStartApplied {
			return replayCorrupt("invalid torn session start delivery")
		}
		batch = batch[1:]
	}
	if len(batch) == 0 {
		return nil
	}
	// 关联之后只允许紧邻的一条原生输入，已读到它就不再是残批。
	if len(batch) != 1 || batch[0].BatchIndex+2 != batch[0].BatchSize {
		return replayCorrupt("invalid torn input batch shape")
	}
	payload, err := DecodeTurnInputsPayload(batch[0])
	if err != nil {
		return replayCorrupt("invalid torn input association")
	}
	return validateBoundInputAssociation(&c.plan, active, payload, c.seenInputs, stopDelivery)
}
