package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
	tea "github.com/charmbracelet/bubbletea"
)

func (model Model) reduceRuntimeEvent(event protocol.Event) (tea.Model, tea.Cmd) {
	if event.SessionID.Valid() && event.ThreadID.Valid() && !model.matchesChatScope(event) {
		return model, nil
	}
	if protocol.IsCompactionPresentation(event) {
		return model.projectCompactionPresentation(event)
	}
	switch event.Kind {
	case protocol.EventSessionStart:
		return model.projectSessionStart(event)
	case protocol.EventTaskProgressUpdated:
		return model.projectTaskUpdate(event)
	}
	if model.activeTurnID.Valid() && event.TurnID.Valid() && event.TurnID != model.activeTurnID {
		return model, nil
	}
	return model.projectRuntimeEvent(event)
}

func (model Model) projectRuntimeEvent(event protocol.Event) (tea.Model, tea.Cmd) {
	if event.Kind == protocol.EventHookTrustRequested || event.Kind == protocol.EventHookTrustResolved || event.Kind == protocol.EventHookActivity || event.Kind == protocol.EventPostHookCommitted || event.Kind == protocol.EventStopHookCommitted {
		return model.projectHookEvent(event)
	}

	terminal := false
	switch event.Kind {
	case protocol.EventFileCorrectionStarted:
		p, err := protocol.DecodeFileCorrectionStarted(event)
		if err == nil && event.TurnID == model.activeTurnID && p.SampleIndex == model.history.sampleIndex {
			model.correctingInput = true
		}
		return model, nil
	case protocol.EventTurnStarted, protocol.EventTurnCompleted, protocol.EventTurnFailed, protocol.EventTranscriptCommitted, protocol.EventAssistantTextDelta, protocol.EventAssistantReasoning, protocol.EventPatchDraftUpdated:
		model.correctingInput = false
	}
	switch event.Kind {
	case protocol.EventPatchDraftUpdated:
		model.projectPatchDraft(event)
		return model, nil
	case protocol.EventTranscriptCommitted:
		payload, err := protocol.DecodeTranscriptCommitted(event)
		if err != nil || event.TurnID != model.activeTurnID {
			model.errorSummary = "stream_protocol_error: invalid transcript commit"
			return model, nil
		}
		if main := &model.history.main; payload.Sequence <= max(main.sequence, main.checkpoint) {
			model.errorSummary = "stream_protocol_error: non-monotonic transcript commit"
			return model, nil
		}
		read, commitErr := model.history.commitSample(payload)
		if commitErr != nil {
			model.errorSummary = "stream_protocol_error: invalid sample commit"
			return model, nil
		}
		detailCmd := model.readDetail(read)
		if model.history.browser.queries == nil {
			return model, detailCmd
		}
		next, mainCmd := model.replaceMain(payload.Sequence)
		return next, tea.Batch(detailCmd, mainCmd)
	case protocol.EventAgentProgress:
		model.applyAgentProgress(event)
		return model, nil
	case protocol.EventMCPCallProgress:
		model.applyMCPProgress(event)
		return model, nil
	case protocol.EventToolReady, protocol.EventToolStarted, protocol.EventToolProgress, protocol.EventToolTerminal:
		read, problem := model.applyTool(event)
		if problem != "" {
			model.errorSummary = problem
		}
		return model, model.readDetail(read)
	case protocol.EventUserInputCommitted:
		payload, err := protocol.DecodeUserInputCommitted(event)
		if err != nil || event.TurnID != model.activeTurnID {
			model.errorSummary = "stream_protocol_error: invalid committed input"
			return model, nil
		}
		model.rememberCommittedPlanInput(payload)
		model.confirmPromptIntent(payload)
		model.history.appendInput(payload)
		model.history.livePrompt = protocol.TranscriptPrompt{InputID: payload.InputID, TurnID: event.TurnID, Text: tool.ActivityText(payload.Text, 256)}
		if r := &model.history.review; r.turn == event.TurnID && !r.readable {
			r.readable = true
			r.dirty = r.open
		}
	case protocol.EventTurnStarted:
		if !event.TurnID.Valid() || protocol.ValidateTurnStarted(event) != nil {
			model.errorSummary = "stream_protocol_error: invalid turn start"
			return model, nil
		}
		model.activeTurnID = event.TurnID
		model.activeTurnScope = chatScope{sessionID: event.SessionID, threadID: event.ThreadID}
		model.effort.operationGeneration++
		model.planReview.terminal = ""
		model.clearPromptHookPresentation()
		model.stopCommit = nil
		model.stopStatus = ""
		model.sessionStart = sessionStartView{}
		model.sessionStartStatus = ""
		model.history.beginReviewTurn(event.TurnID)
		model.history.startTurn()
		model.agents.disabled = false
	case protocol.EventAssistantReasoning:
		if err := model.history.acceptReasoning(event, model.activeTurnID); err != nil {
			model.errorSummary = "stream_protocol_error: invalid reasoning event"
		}
	case protocol.EventAssistantTextDelta:
		payload, err := protocol.DecodeAssistantTextDelta(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid assistant text event"
			return model, nil
		}
		model.history.appendDelta(payload)
	case protocol.EventTurnCompleted:
		if _, err := protocol.DecodeTurnCompleted(event); err != nil {
			model.errorSummary = "stream_protocol_error: invalid turn completion event"
			return model, nil
		}
		if model.history.patch.stream.Pending() {
			model.errorSummary = "stream_protocol_error: unresolved patch sample"
			terminal = true
			break
		}
		if model.history.reasoning.stream.Pending() {
			model.errorSummary = "stream_protocol_error: unresolved reasoning sample"
			return model, nil
		}
		model.planReview.terminal = ""
		if model.workMode.mode == domain.WorkModePlan && event.TurnID == model.activeTurnID {
			model.planReview.terminal = event.TurnID
		}
		terminal = true
	case protocol.EventTurnFailed:
		payload, err := protocol.DecodeTurnFailed(event)
		if err != nil {
			model.errorSummary = "turn_failed: invalid failure event"
			return model, nil
		}
		model.planReview.terminal = ""
		model.failureCode, model.failureMessage = payload.Code, payload.Message
		model.errorSummary = payload.Code + ": " + payload.Message
		if payload.Code == "turn_failed" && payload.Message == "file_correction_exhausted" {
			model.failureMessage = "File input correction limit reached. No tools ran in this batch."
			model.errorSummary = model.failureMessage
		}
		if err := model.history.resolveSample(payload); err != nil {
			model.errorSummary = "stream_protocol_error: invalid sample resolution"
		}
		if model.history.assistantItem >= 0 {
			model.history.transcript[model.history.assistantItem].unfinished = true
		}
		terminal = true
	case protocol.EventUserQuestionRequested:
		p, err := protocol.DecodeUserQuestionRequested(event)
		if err != nil || !event.TurnID.Valid() || model.question != nil || model.approval != nil || model.hookTrust != nil || (model.activeTurnID != "" && model.activeTurnID != event.TurnID) {
			model.errorSummary = "stream_protocol_error: invalid question request"
			return model.requestTurnCancellation(model.activeTurnID)
		}
		model.effort.clearFeedback()
		model.question = newQuestionOverlay(p, event.TurnID, model.widthOrDefault(), model.heightOrDefault())
	case protocol.EventUserQuestionResolved:
		p, err := protocol.DecodeUserQuestionResolved(event)
		if err != nil {
			model.errorSummary = "stream_protocol_error: invalid question resolution"
			return model, nil
		}
		if model.question != nil && model.question.request.RequestID == p.RequestID {
			if !model.question.matches(event.TurnID, p) {
				model.errorSummary = "stream_protocol_error: question resolution mismatch"
				return model, nil
			}
			model.revokeDecision()
			model.question = nil
		}
	case protocol.EventToolApprovalRequested:
		return model.openApproval(event)
	case protocol.EventToolApprovalResolved:
		return model.resolveApproval(event)
	}
	if terminal {
		model.retireAgentControls()
		model.history.patch = patchDraft{}
		if r := &model.history.review; r.turn == event.TurnID && r.readable && r.open {
			r.dirty = true
		}
		model.history.assistantItem = -1
		model.stopStatus = ""
		model.interruptNext = false
		model.effort.operationGeneration++
		model.activeRequest = ""
		model.revokeDecision()
		model.idleTurn = event.TurnID
		model.question = nil
		model.dismissTrust()
		model.promptHookActivity = nil
		model.approval = nil
		model.previousCommand = commandReceipt{}
		model.lastFileDecision = protocol.ToolApprovalResolvedPayload{}
		model.activeTurnID = ""
		model.activeTurnScope = chatScope{}
		model.clearTurnStop()
	}
	model.refreshState()
	return model, nil
}
