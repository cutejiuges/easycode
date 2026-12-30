package tui

import (
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

// projectControlItem 验证唯一输出流中的有序项。过期身份仍要续订，但不触发其他读取。
func (model Model) projectControlItem(item protocol.ControlItem) (tea.Model, tea.Cmd, bool) {
	if err := item.Validate(); err != nil {
		if event, ok := item.ContextEvent(); ok && event.Kind == protocol.EventStatusUpdated {
			if !model.statusLine.accepted || item.RequestID() != model.statusLine.id || !model.matchesChatScope(event) {
				return model, nil, false
			}
			model.statusLine.current, model.statusLine.failed = nil, true
		}
		model.errorSummary = "stream_protocol_error: invalid control item"
		return model, nil, false
	}
	if offer, ok := item.PlanReviewOffer(); ok {
		changed := model.projectPlanReviewOffer(offer)
		return model, nil, changed
	}
	if event, ok := item.ContextEvent(); ok {
		if !model.matchesChatScope(event) {
			return model, nil, false
		}
		return model.projectContextItem(item.RequestID(), event)
	}
	if event, ok := item.TurnEvent(); ok {
		if !model.acceptsTurn(item.RequestID(), event) {
			return model, nil, false
		}
		next, cmd := model.projectTurnItem(item.RequestID(), event)
		return next, cmd, event.Kind != protocol.EventPatchDraftUpdated
	}
	return model.projectCommandItem(item)
}

// acceptsTurn 使用有序输出的请求和回合身份。启动前失败没有已发布的活动回合。
func (m Model) acceptsTurn(id protocol.RequestID, e protocol.Event) bool {
	if !m.matchesChatScope(e) {
		return false
	}
	if m.activeTurnID.Valid() {
		if e.Kind == protocol.EventPatchDraftUpdated && m.activeRequest == "" {
			return false
		}
		return e.Kind != protocol.EventTurnStarted && e.TurnID == m.activeTurnID && (m.activeRequest == "" || id == m.activeRequest)
	}
	if e.Kind != protocol.EventTurnStarted && e.Kind != protocol.EventTurnFailed {
		return false
	}
	return (m.activeRequest == "" || m.activeRequest == id) && (m.planReview.starting == "" || m.planReview.starting == id)
}

func (model Model) projectContextItem(id protocol.RequestID, event protocol.Event) (tea.Model, tea.Cmd, bool) {
	if protocol.IsCompactionPresentation(event) {
		next, cmd := model.reduceRuntimeEvent(event)
		return next, cmd, true
	}
	switch event.Kind {
	case protocol.EventTaskProgressSnapshot:
		q := model.tasks.query
		if q == nil || q.requestID != id || q.generation != model.tasks.generation || !q.accepted {
			return model, nil, false
		}
		next, cmd := model.projectTaskSnapshot(event)
		return next, cmd, true
	case protocol.EventBackgroundAgentUpdate:
		changed := model.background.project(id, event)
		return model, nil, changed
	case protocol.EventCommandUpdate:
		changed := model.commands.project(id, event)
		return model, nil, changed
	case protocol.EventStatusUpdated:
		model.projectStatusUpdate(id, event)
		return model, nil, false
	case protocol.EventStatusSnapshot:
		if model.statusPanel.phase != statusAccepted || id != model.panelQuery.id {
			return model, nil, false
		}
		model.projectStatusSnapshot(event)
		return model, nil, true
	case protocol.EventEffortSnapshot:
		changed := model.projectEffortEvent(id, event)
		return model, nil, changed
	case protocol.EventWorkModeSnapshot:
		if request := model.planReview.confirmation; request != nil && request.id == id {
			return model.projectPlanReviewMode(event), nil, true
		}
		pending := model.workMode.pending
		next, cmd := model.projectWorkModeSnapshot(id, event)
		return next, cmd, pending != nil && pending.id == id
	case protocol.EventCacheSnapshot:
		if id != model.panelQuery.id || !model.panelQuery.accepted || model.panelQuery.kind != protocol.CommandQueryCache {
			return model, nil, false
		}
		model.panelQuery.clear()
		next, cmd := model.projectCacheEvent(event)
		return next, cmd, true
	case protocol.EventContextSnapshot:
		old := id != "" && id == model.inspection.retiredContext
		if old {
			model.inspection.retiredContext = ""
		} else {
			if id != model.panelQuery.id || !model.panelQuery.accepted || model.panelQuery.kind != protocol.CommandQueryContext {
				return model, nil, false
			}
			old = model.panelQuery.operationGeneration != model.effort.operationGeneration
			model.panelQuery.clear()
		}
		if old {
			if payload, err := protocol.DecodeContextSnapshot(event); err == nil {
				model.effort.recordSelection(payload.Effort)
			}
			return model, nil, false
		}
	}
	next, cmd := model.projectContextEvent(event)
	return next, cmd, true
}

func (model Model) projectTurnItem(id protocol.RequestID, event protocol.Event) (tea.Model, tea.Cmd) {
	if model.planReview.starting == id && (event.Kind == protocol.EventTurnStarted || event.Kind == protocol.EventTurnFailed) {
		model.planReview.starting = ""
	}
	next, cmd := model.reduceRuntimeEvent(event)
	updated := next.(Model)
	if event.Kind == protocol.EventTurnStarted && event.TurnID == updated.activeTurnID {
		updated.activeRequest = id
		if updated.turnStop != nil {
			return updated, tea.Batch(cmd, updated.interrupt(event.TurnID))
		}
	}
	return updated, cmd
}

func (model Model) projectCommandItem(item protocol.ControlItem) (tea.Model, tea.Cmd, bool) {
	changed := false
	if result, ok := item.CommandResult(); ok {
		switch result.CommandKind() {
		case protocol.CommandStopForegroundSubagent:
			changed = model.agentStopResult(result)
		case protocol.CommandWatchBackgroundAgent, protocol.CommandBackgroundAgent, protocol.CommandStopBackgroundAgent:
			model.background.resolve(result)
			changed = true
		case protocol.CommandWatchCommands, protocol.CommandBackgroundExec, protocol.CommandStopBackgroundExec:
			model.commands.resolve(result)
			changed = true
		case protocol.CommandWatchStatus:
			model.statusLine.settle(result.RequestID(), result.Status() == protocol.CommandStatusAccepted)
		case protocol.CommandQueryStatus:
			changed = model.projectStatusResult(result)
		case protocol.CommandQueryTasks:
			changed = model.tasks.projectTaskQueryResult(result)
		case protocol.CommandQueryEffort, protocol.CommandSetEffort:
			changed = model.projectEffortResult(result)
		case protocol.CommandSetWorkMode:
			changed = model.projectWorkModeResult(result)
		case protocol.CommandApprovePlan:
			changed = model.projectPlanReviewResult(result)
		case protocol.CommandRenameSession:
			return model.projectSessionTitleResult(result)
		case protocol.CommandQueryCache, protocol.CommandQueryContext, protocol.CommandCompactContext, protocol.CommandCancelCompaction:
			return model.projectContextResult(result)
		case protocol.CommandSubmitConversationalInput:
			if model.queue.pending == nil || model.queue.pendingContext != "" {
				model.errorSummary = "stream_protocol_error: unexpected admission"
				return model, nil, false
			}
			draft := model.queue.settleAdmission(result)
			if result.Status() == protocol.CommandStatusAccepted {
				if result.Disposition() == protocol.CommandDispositionStarting {
					// 接纳先于回合 ID 发布。这个窗口内的停止只能交给同一请求。
					model.activeRequest = result.RequestID()
					if model.interruptNext {
						model.turnStop = &operationHandle{}
					}
				}
				model.interruptNext = false
				model.planReview.clearOffer()
				model.editor.composer.history.admit(draft, result.EntryID())
				model.editor.composer.clear()
			} else {
				model.interruptNext = false
				model.restoreComposer(draft)
				summary, _ := result.Error()
				model.errorSummary = string(summary.Code()) + ": " + summary.Message()
			}

			model.refreshState()
			if result.Status() == protocol.CommandStatusAccepted && (result.Disposition() == protocol.CommandDispositionStarting || result.Disposition() == protocol.CommandDispositionQueued) && model.history.reading.detached {
				cmd := model.jumpHistory(latestPage, transcriptAnchor{})
				return model, cmd, true
			}
			changed = true
		case protocol.CommandRetractInputs:
			if model.queue.retracting == nil {
				return model, nil, false
			}
			if result.Status() == protocol.CommandStatusAccepted {
				model.restoreComposer(model.queue.retracting.draft)
			} else {
				summary, _ := result.Error()
				model.errorSummary = string(summary.Code()) + ": " + summary.Message()
			}
			model.queue.retracting = nil
			changed = true
		}
		return model, nil, changed
	}
	status, ok := item.InputStatus()
	if !ok || !model.queue.observe(status, model.activeTurnID) {
		return model, nil, false
	}
	if status.State() != protocol.InputClaimed {
		if status.RequestID() == model.activeRequest && !model.activeTurnID.Valid() {
			model.activeRequest = ""
			model.clearTurnStop()
		}
		if status.RequestID() == model.planReview.starting {
			model.planReview.starting = ""
		}
		model.clearPromptHookInput(status.TurnID(), status.EntryID())
	}
	return model, nil, true
}
