package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
)

func (model Model) handleKey(press *chatKey) (tea.Model, tea.Cmd) {
	if press.msg.Paste {
		press.msg.Type, press.msg.Alt = tea.KeyRunes, false
	}
	key := press.msg
	focus := model.focus()
	if focus == focusTranscript && (model.agents.confirm != (agentSelection{}) || agentStopKey(key)) {
		if !key.Alt && (key.Type == tea.KeyCtrlO || key.Type == tea.KeyCtrlC) {
			model.agents.dismiss()
		} else {
			cmd := model.agentKey(key)
			press.local = true
			if cmd != nil {
				model.prepareChatRows()
			}
			return model, cmd
		}
	}
	if focus == focusCommands {
		press.local = true
		return model.commandKey(key)
	}
	if focus == focusComposer && key.Type == tea.KeyCtrlB && !key.Alt && !key.Paste && model.background.shown.Child != "" {
		press.local = true
		if target := model.auxiliaryLayout(model.editor.candidateRows()).agentOffer; target == model.background.shown {
			cmd := model.sendAgentControl(target, false)
			model.prepareChatRows()
			return model, cmd
		}
		return model, nil
	}
	if focus == focusComposer && key.Type == tea.KeyCtrlB && !key.Alt && !key.Paste && model.canOfferCommand() {
		press.local = true
		return model.sendShellControl(false)
	}
	if focus == focusWorkspaceDiff {
		press.local = true
		return model.handleWorkspaceDiffKey(key)
	}
	if model.consumeHelpKey(focus, key) {
		press.local = true
		return model, nil
	}
	if focus == focusPromptSearch {
		press.local = true
		return model.promptSearchKey(key)
	}
	if focus == focusComposer && key.Type == tea.KeyCtrlR {
		if !key.Alt {
			switch model.promptShortcut() {
			case promptTake:
				return model.handleReturned(true), nil
			case promptFind:
				model.effort.clearFeedback()
				model.editor.openPromptSearch()
			}
		}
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
		press.local = true
		return model.approvalKey(key)
	case focusChanges:
		press.local = true
		return model.handleChangeKey(key)
	case focusStatus:
		return model.handleStatusKey(key)
	case focusMCP:
		return model.handleMCPKey(key)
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
	if focus == focusComposer && (key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC) && model.panelQuery.isInspection() {
		model.cancelInspectionQuery()
		if key.Type == tea.KeyEsc && model.editor.candidateRows() > 0 {
			// 连续 Esc 可能合并成 Alt+Esc，只收起候选，不能再分派到回合取消。
			model.editor.chooseCandidate(tea.KeyMsg{Type: tea.KeyEsc})
		}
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
	if focus == focusComposer && model.foldKeypress(key) {
		press.local = true
		return model, nil
	}
	if key.Type == tea.KeyCtrlO {
		model.effort.clearFeedback()
		target := model.selectedFoldCursor()
		id := ""
		if !target.Valid() && !model.history.detailOpen {
			id = model.background.activeID()
		}
		read := model.history.openAtCall(target, id)
		return model, model.readDetail(read)
	}
	if focus == focusTranscript {
		if key.Paste {
			return model, nil
		}
		if key.Type == tea.KeyCtrlC {
			return model.handleCancelKey()
		}
		if model.heightOrDefault() <= 3 && key.Type != tea.KeyEsc {
			return model, nil
		}
		read := model.history.handleTranscriptBrowserKey(key)
		return model, model.readDetail(read)
	}
	if focus == focusComposer && model.mouseSupported && !key.Paste && !key.Alt && key.Type == tea.KeyCtrlCloseBracket && model.editor.candidateRows() == 0 {
		model.toggleSelection()
		return model, nil
	}
	if focus == focusComposer && navigationKey(key) {
		if model.editor.candidateRows() > 0 {
			return model, nil
		}
		model.effort.clearFeedback()
		cmd := model.navigateTranscript(key)
		return model, cmd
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
	model.history.patch.preview = nil
	model.revokeDecision()
	model.clearPromptHookPresentation()
	return model, model.interrupt(turnID)
}
