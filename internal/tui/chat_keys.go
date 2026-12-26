package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func (model Model) handleKey(press *chatKey) (tea.Model, tea.Cmd) {
	if press.msg.Paste {
		press.msg.Type, press.msg.Alt = tea.KeyRunes, false
	}
	key := press.msg
	focus := model.focus()
	if focus == focusWorkspaceDiff {
		press.local = true
		return model.handleWorkspaceDiffKey(key)
	}
	if model.consumeHelpKey(focus, key) {
		press.local = true
		return model, nil
	}
	if key.Paste && len(key.Runes) == 0 {
		return model, nil
	}
	model.title.saved = false
	switch focus {
	case focusClosed:
		if key.Type == tea.KeyCtrlC {
			return model.quitTranscript()
		}
		return model, nil
	case focusHandoffNotice:
		model.handleHandoffNoticeKey(key)
		return model, nil
	}
	if key.Type == tea.KeyCtrlC {
		model.editor.completion.suppress(completionCancelled)
		model.editor.suppressFiles(completionCancelled)
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		model.effort.clearFeedback()
	}
	// 停止可能先于已发布的阻塞请求到达，决定是否可交付由所属回合统一判定。
	if model.turnStop != nil && (focus == focusQuestion || focus == focusApproval || focus == focusHookTrust) {
		return model, nil
	}
	switch focus {
	case focusQuestion:
		switch model.question.edit(key, model.widthOrDefault(), model.heightOrDefault()) {
		case decisionStop:
			return model.requestTurnCancellation(model.question.turnID)
		case decisionSubmit:
			return model, model.submitQuestion()
		}
		return model, nil
	case focusHookTrust:
		return model.handleHookTrustKey(key)
	case focusApproval:
		switch model.approval.edit(key, model.approval.rewriteTooSmall(model.widthOrDefault(), model.heightOrDefault())) {
		case decisionStop:
			return model.requestTurnCancellation(model.approval.turnID)
		case decisionSubmit:
			return model, model.submitApproval()
		}
		return model, nil
	case focusChanges:
		press.local = true
		return model.handleChangeKey(key)
	case focusStatus:
		return model.handleStatusKey(key)
	case focusHooks:
		return model.handleHooksKey(key)
	case focusSkills:
		if key.Type == tea.KeyCtrlC && model.hasActiveOperation() {
			return model.handleCancelKey()
		}
		if name := model.directory.selectSkill(key); name != "" {
			model.insertSkill(name)
		}
		return model, nil
	}
	if focus == focusComposer && (key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC) && (model.panelQuery.kind == protocol.CommandQueryCache || model.panelQuery.kind == protocol.CommandQueryContext) {
		if !model.panelQuery.accepted && model.queue.pending != nil && model.queue.pendingContext == model.panelQuery.kind {
			model.restoreComposer(*model.queue.pending)
			model.queue.pending = nil
			model.queue.pendingContext = ""
			model.refreshState()
		}
		model.panelQuery.clear()
		return model, nil
	}
	switch focus {
	case focusCache, focusContext:
		return model.handleContextPanelKey(key)
	case focusPlugins:
		return model.handlePluginsKey(key)
	case focusTasks:
		return model.handleTasksKey(key)
	case focusTitle:
		return model.handleSessionTitleKey(key)
	case focusPlanReview:
		return model.handlePlanReviewKey(key)
	case focusRecalledSend:
		if model.editor.confirmRecalled(key, model.recalledSendFits()) {
			return model.submitComposer("", "")
		}
		return model, nil
	}
	if model.planReview.starting != "" && (key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC) {
		return model, nil
	}
	if focus == focusComposer && model.workMode.pending != nil {
		if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
			if model.hasActiveOperation() {
				return model.handleCancelKey()
			}
			model.workMode.pending.cancel()
		}
		return model, nil
	}
	if key.Type == tea.KeyCtrlO {
		model.effort.clearFeedback()
		read := model.history.openTranscriptBrowser()
		return model, model.readDetail(read)
	}
	if focus == focusTranscript {
		if key.Paste {
			return model, nil
		}
		if key.Type == tea.KeyCtrlC {
			return model.handleCancelKey()
		}
		read := model.history.handleTranscriptBrowserKey(key)
		return model, model.readDetail(read)
	}
	if key.Type == tea.KeyPgUp || key.Type == tea.KeyPgDown {
		model.effort.clearFeedback()
		model.history.navigateTranscript(key, model.transcriptHeight())
		return model, nil
	}
	if key.Type == tea.KeyCtrlC {
		return model.handleCancelKey()
	}
	return model.handleComposerKey(press)
}

func (model Model) handleCancelKey() (tea.Model, tea.Cmd) {
	if model.activeCompactionID.Valid() {
		return model.requestCompactionCancellation()
	}
	if model.activeTurnID.Valid() {
		return model.requestTurnCancellation(model.activeTurnID)
	}
	if model.turnStop != nil {
		return model, nil
	}
	if model.activeRequest != "" {
		if model.queue.pendingCancel != nil {
			model.queue.pendingCancel()
		}
		model.turnStop = &operationHandle{}
		return model, nil
	}
	if model.queue.pending != nil {
		if model.queue.pendingCancel != nil {
			model.queue.pendingCancel()
		}
		model.interruptNext = true
		return model, nil
	}
	if model.queue.retracting == nil && model.editor.composer.text == "" {
		return model.quitTranscript()
	}
	return model, nil
}

func (model Model) requestTurnCancellation(turnID domain.TurnID) (tea.Model, tea.Cmd) {
	if model.turnStop != nil || !turnID.Valid() {
		return model, nil
	}
	if model.queue.pendingCancel != nil {
		model.queue.pendingCancel()
	}
	model.turnStop = &operationHandle{}
	model.revokeDecision()
	model.clearPromptHookPresentation()
	return model, model.interrupt(turnID)
}
