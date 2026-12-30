package tui

type chatFocus uint8

const (
	focusComposer chatFocus = iota
	focusClosed
	focusHandoffNotice
	focusQuestion
	focusHookTrust
	focusApproval
	focusHelp
	focusChanges
	focusCommands
	focusWorkspaceDiff
	focusStatus
	focusHooks
	focusMCP
	focusSkills
	focusCache
	focusContext
	focusPlugins
	focusTasks
	focusTranscript
	focusTitle
	focusPlanReview
	focusRecalledSend
	focusPromptSearch
)

func (model Model) focus() chatFocus {
	switch {
	case model.title.closed:
		return focusClosed
	case model.handoffNotice != "":
		return focusHandoffNotice
	case model.question != nil:
		return focusQuestion
	case model.hookTrust != nil:
		return focusHookTrust
	case model.approval != nil:
		return focusApproval
	case model.editor.search.revision != 0:
		return focusPromptSearch
	case model.help.surface == helpPanel:
		return focusHelp
	case model.commands.open:
		return focusCommands
	case model.history.review.open:
		return focusChanges
	case model.diff.open:
		return focusWorkspaceDiff
	case model.statusPanel.phase != statusClosed:
		return focusStatus
	case model.mcp.open:
		return focusMCP
	case model.hooks.open:
		return focusHooks
	case model.directory.skillsOpen:
		return focusSkills
	case model.inspection.cachePanel != nil:
		return focusCache
	case model.inspection.contextPanel != nil:
		return focusContext
	case model.directory.plugins.open:
		return focusPlugins
	case model.tasks.open:
		return focusTasks
	case model.history.detailOpen:
		return focusTranscript
	case model.title.editor != nil || model.title.saving():
		return focusTitle
	case model.planReview.open:
		return focusPlanReview
	case model.editor.recalledSend != rewindBrowsing:
		return focusRecalledSend
	default:
		return focusComposer
	}
}

func (model Model) chatComposerEditable() bool {
	return model.focus() == focusComposer && !model.queue.changing() && model.workMode.pending == nil && model.turnStop == nil
}

func (m Model) controlBusy() bool {
	return m.activeRequest != "" || m.hasActiveOperation() || m.queue.blocksControl() ||
		m.turnStop != nil || m.handoffIntent != nil || m.workMode.pending != nil ||
		m.planReview.waiting() || m.hooks.managing() || m.mcp.pending != nil
}

// decisionAction 只传递按键是否需要根发起提交或停止，不承载审批或问卷协议。
type decisionAction uint8

const (
	decisionEdited decisionAction = iota
	decisionSubmit
	decisionStop
)
