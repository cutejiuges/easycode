package session

import (
	"easycode/internal/domain"
)

// 线程段先于回合语法校验。只有独立的分支标记可以切换线程，整个会话身份始终不变。
func validateSegment(identity Identity, batch []Record) error {
	for _, record := range batch {
		if record.EventKind == EventThreadForked {
			if len(batch) != 1 || record.SessionID != identity.SessionID {
				return replayCorrupt("thread fork batch identity is invalid")
			}
			continue
		}
		if record.SessionID != identity.SessionID || record.ThreadID != identity.ThreadID {
			return replayCorrupt("record is outside its thread segment")
		}
		if record.ParentThreadID != "" {
			return replayCorrupt("root thread record contains a parent thread")
		}
		if record.EventKind == EventSessionMeta || record.EventKind == EventThreadMeta || record.EventKind == EventThreadSummaryForked {
			return replayCorrupt("session metadata is duplicated")
		}
	}
	return nil
}

func (c *replayCursor) acceptBatch(batch []Record) error {
	if err := validateSegment(c.plan.Identity, batch); err != nil {
		return err
	}
	active, first := c.active, batch[0]
	if c.compaction.settlingFork && first.EventKind != EventHookRunFinished {
		return replayCorrupt("record interrupts fork summary hook settlement")
	}
	switch first.EventKind {
	case EventBackgroundAgentFinished:
		return c.acceptAgentSettlement(batch)
	case EventBackgroundExecFinished:
		return c.acceptBackgroundFinished(batch)
	case EventHookRunStarted, EventHookRunFinished:
		if len(batch) != 1 || c.sessionStart.open != nil || c.compaction.postCompact != nil || active != nil && active.promptSubmit.open() {
			return replayCorrupt("hook run in protected prefix")
		}
		if err := c.plan.runs.accept(first, active, &c.compaction); err != nil {
			return err
		}
		if b := &c.plan.agent; b.pending() && c.plan.runs.activations[b.source.Parent.TurnID] != c.plan.runs.current {
			return replayCorrupt("background agent crossed activation")
		}
		if b := &c.plan.command; b.call != nil && c.plan.runs.activations[b.command.TurnID] != c.plan.runs.current {
			return replayCorrupt("background command crossed activation")
		}
		if active != nil {
			active.lastSequence = first.Sequence
		}
		if c.compaction.settlingFork && len(c.plan.runs.pending) == 0 {
			c.compaction.settlingFork = false
			if c.plan.projectHistory {
				c.plan.ForkSummaries[len(c.plan.ForkSummaries)-1].settledSequence = first.Sequence
			}
		}
		c.compaction.sessionStartTarget = domain.SessionStartTarget{}
		return nil
	case EventForkSummaryStarted:
		if c.plan.agent.pending() {
			return replayCorrupt("branch cuts an open background agent")
		}
		if c.plan.command.call != nil {
			return replayCorrupt("summary cuts an open background command")
		}
	case EventThreadForked:
		if c.plan.agent.pending() {
			return replayCorrupt("branch cuts an open background agent")
		}
		if c.plan.command.call != nil {
			return replayCorrupt("branch cuts an open background command")
		}
		if err := c.plan.runs.fork(); err != nil {
			return err
		}
	}
	if active != nil && active.promptSubmit.open() {
		if err := active.promptSubmit.accept(batch); err != nil {
			return err
		}
		active.lastSequence = first.Sequence
		return nil
	}
	if active != nil && !active.promptSubmit.allowsFollowing(active, batch) {
		return replayCorrupt("turn progressed after an aborted prompt submit check")
	}
	switch first.EventKind {
	case EventForkSummaryStarted, EventForkSummaryFinished, EventCompactionStarted, EventPreCompactHookStarted, EventPreCompactHookFinished, EventPreCompactHookDecided,
		EventCompactionCompleted, EventCompactionFailed, EventPostCompactHookStarted, EventPostCompactHookFinished, EventPostCompactHookClosed:
		return c.acceptCompaction(batch)
	}
	if c.compaction.active != nil {
		return replayCorrupt("turn record overlaps compaction")
	}
	if c.compaction.postCompact != nil {
		return replayCorrupt("turn record overlaps post-compact observation")
	}
	rest, err := c.acceptAsyncPrefix(batch)
	if err != nil || len(rest) == 0 {
		return err
	}
	return c.acceptAfterPrefix(rest)
}

func (c *replayCursor) acceptCompaction(batch []Record) error {
	plan, active, compaction := &c.plan, c.active, &c.compaction
	if c.sessionStart.open != nil {
		return replayCorrupt("compaction overlaps an open session start plan")
	}
	if err := compaction.accept(plan, batch, active); err != nil {
		return err
	}
	if compaction.postCompact == nil && compaction.sessionStartTarget.Source == domain.SessionStartCompact {
		t := compaction.sessionStartTarget
		op, _ := domain.NewCompactionHookTarget(t.CompactionID, t.Scope)
		start, _ := domain.NewSessionStartHookTarget(t)
		plan.runs.targets[op] = t.Scope.TurnID
		plan.runs.targets[start] = t.Scope.TurnID
	}
	if active != nil {
		active.lastSequence = batch[0].Sequence
	}
	return nil
}

func (c *replayCursor) acceptAfterPrefix(batch []Record) error {
	active, first := c.active, batch[0]
	if c.sessionStart.open != nil {
		closed, err := c.sessionStart.open.accept(&c.plan, active, batch, c.seenInputs)
		if err != nil {
			return err
		}
		if active != nil {
			active.lastSequence = batch[len(batch)-1].Sequence
		}
		if closed {
			c.sessionStart.open = nil
		}
		return nil
	}
	target := c.compaction.sessionStartTarget
	c.compaction.sessionStartTarget = domain.SessionStartTarget{}
	switch first.EventKind {
	case EventSessionStartHookPlanned:
		if err := c.sessionStart.begin(first, active, target, c.plan.hasCommittedInput || !c.plan.ThreadMetadata.Root); err != nil {
			return err
		}
		if active != nil {
			active.lastSequence = first.Sequence
		}
		return nil
	case EventPromptSubmitHookPlanned:
		return c.plan.beginPromptSubmit(active, first, c.seenInputs)
	}
	if active != nil && active.position.phase == checkingStop {
		handled, terminal, err := acceptStopBatch(&c.plan, active, batch, c.seenInputs)
		if err != nil {
			return err
		}
		if terminal != "" {
			c.closeTurn(terminal)
		}
		if handled {
			return nil
		}
	}
	return c.acceptFact(batch)
}

func (c *replayCursor) closeTurn(state ReplayedTurnState) {
	c.plan.recordClosedTurn(c.active.turnID, state)
	c.active = nil
}

func (c *replayCursor) acceptFact(batch []Record) error {
	first := batch[0]
	switch first.EventKind {
	case EventThreadForked:
		return c.acceptFork(first)
	case EventSessionTitleUpdated:
		if c.active != nil {
			return replayCorrupt("session title update overlaps an active turn")
		}
		title, err := DecodeSessionTitleUpdated(first)
		if err != nil {
			return replayCorrupt("session title update payload is invalid")
		}
		c.plan.Title = title
	case EventTurnStarted:
		return c.beginTurn(batch)
	case EventTurnInputsCommitted:
		return acceptInputBatch(&c.plan, c.active, batch, c.seenInputs)
	case EventProviderNativeCommit:
		return c.acceptNative(batch)
	case EventTurnFailed:
		if c.active == nil || len(batch) != 1 || first.TurnID != c.active.turnID || c.active.position.phase == awaitingToolOutputs {
			return replayCorrupt("turn_failed placement is invalid")
		}
		failed, err := DecodeTurnFailedPayload(first)
		if err != nil {
			return replayCorrupt("turn_failed payload is invalid")
		}
		if c.active.position.closeOnly {
			code := "session_interrupted"
			if c.active.position.outputs == ToolOutputsPairedUncertain {
				code = "outcome_uncertain"
			}
			if failed.Code != code {
				return replayCorrupt("tool settlement failure reason mismatch")
			}
		}
		c.closeTurn(ReplayedTurnFailed)
	default:
		if err := c.acceptToolFact(batch); err != nil {
			return err
		}
		if c.active.position.hasAgent {
			closing, err := agentClosure(c.active.position.calls)
			if err != nil {
				return err
			}
			c.active.position.closeOnly = closing
		}
	}
	return nil
}

func (c *replayCursor) acceptFork(record Record) error {
	plan := &c.plan
	payload, err := DecodeThreadForkedPayload(record)
	if err != nil || c.active != nil || !plan.hasCommittedInput || record.ParentThreadID != plan.Identity.ThreadID {
		return replayCorrupt("thread fork is outside a closed conversation boundary")
	}
	if (payload.ServiceTransition == SameService) != (payload.ServiceID == plan.ServiceID) {
		return replayCorrupt("thread fork service transition does not match its parent")
	}
	if !c.claimThread(record.ThreadID) {
		return replayCorrupt("repeated thread identity")
	}
	plan.agent = agentLedger{}
	plan.ServiceID = payload.ServiceID
	plan.LatestLocalTurn = ""
	plan.Identity.ThreadID = record.ThreadID
	plan.ThreadMetadata = ThreadMetaPayload{ParentThreadID: record.ParentThreadID}
	plan.Branch = &BranchMetadata{ParentThreadID: record.ParentThreadID, CreatedAt: record.Timestamp, SourceSequence: payload.SourceSequence}
	plan.Title = payload.Title
	if c.artifacts.err == nil {
		c.artifacts = newArtifactReplay(record.ThreadID)
	}
	return nil
}

func (c *replayCursor) beginTurn(batch []Record) error {
	record, plan := batch[0], &c.plan
	if c.active != nil || len(batch) != 1 || record.TurnID == "" {
		return replayCorrupt("turn_started placement is invalid")
	}
	started, err := DecodeTurnStartedPayload(record)
	if err != nil || plan.runs.activations[record.TurnID] != "" {
		return replayCorrupt("turn_started payload is invalid")
	}
	if b := &plan.agent; b.pending() && plan.runs.activations[b.source.Parent.TurnID] != started.ActivationID {
		return replayCorrupt("background agent crossed activation")
	}
	if b := &plan.command; b.call != nil && plan.runs.activations[b.command.TurnID] != started.ActivationID {
		return replayCorrupt("background command crossed activation")
	}
	if err := plan.runs.activate(started.ActivationID); err != nil {
		return err
	}
	if plan.historical != nil {
		plan.historical.begin(record, plan.hasCommittedInput, len(plan.runs.pending) != 0, plan.command.call != nil, plan.agent.pending())
	}
	plan.runs.activations[record.TurnID] = started.ActivationID
	plan.LatestLocalTurn = record.TurnID
	c.active = &activeReplayTurn{
		command: &plan.command, agent: &plan.agent,
		position: replayPosition{phase: awaitingInitialInput},
		runs:     &plan.runs, activationID: started.ActivationID, artifacts: &c.artifacts,
		turnID: record.TurnID, startSequence: record.Sequence, lastSequence: record.Sequence,
	}
	if plan.projectHistory {
		c.active.taskProgress = &plan.taskProgress
	}
	return nil
}

func (c *replayCursor) acceptNative(batch []Record) error {
	active := c.active
	if active == nil || !batchHasTurn(batch, active.turnID) {
		return replayCorrupt("provider native commit placement is invalid")
	}
	if len(batch) == 1 {
		if active.position.phase != awaitingToolOutputs {
			return c.acceptAgentReport(batch[0])
		}
		return acceptToolOutputs(&c.plan, active, batch[0])
	}
	completed, err := acceptSampleBatch(&c.plan, active, batch, c.seenInvocations)
	if err != nil {
		return err
	}
	if completed {
		c.closeTurn(ReplayedTurnCompleted)
	}
	return nil
}
