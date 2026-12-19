package tui

import "easycode/internal/protocol"

type chatFocus uint8

const (
	focusComposer chatFocus = iota
	focusClosed
	focusHandoffNotice
	focusQuestion
	focusHookTrust
	focusApproval
	focusHelp
	focusStatus
	focusHooks
	focusSkills
	focusCache
	focusContext
	focusPlugins
	focusTasks
	focusTranscript
	focusTitle
	focusPlanReview
	focusRecalledSend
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
	case model.help.surface == helpPanel:
		return focusHelp
	case model.statusPanel.phase != statusClosed:
		return focusStatus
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
	case model.title.editor != nil || model.title.request != nil:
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
	return model.focus() == focusComposer && model.queue.pending == nil && model.workMode.pending == nil && model.queue.retracting == nil && model.turnStop == nil
}

func (m Model) controlBusy() bool {
	return m.hooks.busy || m.activeRequest != "" || m.hasActiveOperation() || m.queue.pending != nil ||
		m.queue.retracting != nil || m.turnStop != nil || m.queue.pendingContext == protocol.CommandCompactContext ||
		m.handoffIntent != nil || m.workMode.pending != nil || m.planReview.waiting()
}

// decisionAction 只传递按键是否需要根发起提交或停止，不承载审批或问卷协议。
type decisionAction uint8

const (
	decisionEdited decisionAction = iota
	decisionSubmit
	decisionStop
)
