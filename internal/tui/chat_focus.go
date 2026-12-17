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
	case model.skillsOpen:
		return focusSkills
	case model.cachePanel != nil:
		return focusCache
	case model.contextPanel != nil:
		return focusContext
	case model.plugins.open:
		return focusPlugins
	case model.tasks.open:
		return focusTasks
	case model.detailOpen:
		return focusTranscript
	case model.title.editor != nil || model.title.request != nil:
		return focusTitle
	case model.planReview.open:
		return focusPlanReview
	case model.recalledSend != rewindBrowsing:
		return focusRecalledSend
	default:
		return focusComposer
	}
}

func (model Model) chatComposerEditable() bool {
	return model.focus() == focusComposer && model.pending == nil && model.workMode.pending == nil && model.retracting == nil && !model.cancelling
}

func (m Model) controlBusy() bool {
	return m.hooks.busy || m.hasActiveOperation() || m.pending != nil ||
		m.retracting != nil || m.cancelling || m.pendingContext == protocol.CommandCompactContext ||
		m.handoffIntent != nil || m.workMode.pending != nil || m.planReview.waiting()
}
