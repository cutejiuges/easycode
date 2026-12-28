package tui

import (
	"context"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func (model Model) handleComposerKey(press *chatKey) (tea.Model, tea.Cmd) {
	key := press.msg
	newlineStart, newline := model.editor.composer.newlineStart(key)
	submit := !key.Paste && key.Type == tea.KeyEnter && !newline
	editable := model.chatComposerEditable()
	// 优先使用上一帧可见的候选。只在切换草稿或目录后补齐尚未解析的目标。
	if !newline && editable && !model.editor.completion.current(model.editor.composer) {
		model.prepareCompletion(true)
	}
	var head, remainder, selectedHead string
	if !key.Paste && key.Type == tea.KeyEnter && !key.Alt && model.editor.composer.rewind.intent == domain.InputSkillDefault {
		head, remainder = domain.SplitInputHead(model.editor.composer.text)
		selectedHead = model.editor.completion.submissionHead(head)
		if submit && selectedHead == "/"+modelCommandName {
			press.local = true
			return model.submitModel(remainder)
		}
		if submit && isCommandsSlash(selectedHead) {
			press.local = true
			model.openCommands(head, remainder)
			return model, nil
		}
		if submit && selectedHead == "/"+diffCommandName {
			press.local = true
			return model.openWorkspaceDiff(head, remainder)
		}
		if submit && selectedHead == "/"+changesCommandName {
			press.local = true
			model.openChanges(head, remainder)
			return model, nil
		}
		if submit && editable && selectedHead == "/"+helpCommandName {
			model.submitHelp(key, remainder)
			press.local = true
			return model, nil
		}
		if model.handoffEnabled && isHandoffSlash(head) && selectedHead == head &&
			(!newline || isCreationSlash(head) && model.editor.composer.cursor == len(model.editor.composer.text)) {
			return model.submitHandoff(head, remainder)
		}
	}
	if model.turnStop != nil {
		return model, nil
	}
	if model.queue.changing() {
		if model.queue.pending != nil && key.Type == tea.KeyEsc {
			return model.handleCancelKey()
		}
		return model, nil
	}
	if newline {
		if err := model.editor.composer.replace(newlineStart, model.editor.composer.cursor, "\n"); err != nil {
			model.errorSummary = "invalid_input: " + err.Error()
		} else {
			model.effort.clearFeedback()
		}
		return model, nil
	}
	if !key.Paste && key.Type == tea.KeyCtrlG && model.creation.wrapped != "" && !model.controlBusy() {
		model.handoffNotice, model.handoffNoticeScroll = model.creation.summary(), 0
		if model.creation.sourceDirectory != "" {
			model.handoffNotice += "\nOriginal directory: " + model.creation.sourceDirectory
		}
		if title := model.title.line(); title != "" {
			model.handoffNotice += "\n" + title
		}
		return model, nil
	}
	if key.Type == tea.KeyShiftTab && model.workMode.enabled && model.editor.completion.rows == 0 && model.editor.files.rows == 0 {
		return model.switchWorkMode()
	}
	if key.Type == tea.KeyCtrlT {
		if snapshot := model.tasks.snapshot; snapshot != nil && snapshot.Counts.Total > 0 {
			model.tasks.expanded = !model.tasks.expanded
		}
		return model, nil
	}
	if submit && selectedHead == head {
		if head == "/"+planCommandName && model.workMode.enabled {
			model.editor.completion.suppress(completionCancelled)
			return model.submitPlanCommand(remainder)
		}
		switch head {
		case "/rename", "/effort", "/tasks":
			model.editor.completion.suppress(completionCancelled)
			return model.submitComposer(head, remainder)
		}
	}
	originalDraft := model.editor.composer
	handled, submitCandidate, err := model.editor.chooseCandidate(key)
	if err != nil {
		model.errorSummary = "invalid_input: " + err.Error()
		return model, nil
	}
	if handled {
		if model.editor.composer.text != originalDraft.text || model.editor.composer.cursor != originalDraft.cursor {
			model.effort.clearFeedback()
		}
		if submitCandidate {
			head, remainder = domain.SplitInputHead(model.editor.composer.text)
			return model.submitCandidate(head, remainder, originalDraft)
		}
		return model, nil
	}
	if key.Type == tea.KeyCtrlR || key.Type == tea.KeyCtrlD {
		model.effort.clearFeedback()
		draft, err := model.queue.returned(key.Type == tea.KeyCtrlR, model.editor.composer)
		if err != nil {
			model.errorSummary = "input_too_large: returned input does not fit the draft"
		} else {
			model.editor.composer = draft
		}
		return model, nil
	}
	if key.Type == tea.KeyEsc || (key.Type == tea.KeyUp && model.editor.composer.text == "" && model.editor.composer.rowIndex() == 0) {
		if model.queue.hasQueuedInput() {
			model.effort.clearFeedback()
			return model.retractQueuedInputs()
		}
		if key.Type == tea.KeyEsc && (model.hasActiveOperation() || model.activeRequest != "") {
			return model.handleCancelKey()
		}
	}

	beforeText, beforeCursor := model.editor.composer.text, model.editor.composer.cursor
	intent, err := model.editor.composer.input(key)
	if model.editor.composer.text != beforeText || model.editor.composer.cursor != beforeCursor {
		model.effort.clearFeedback()
	}
	if err != nil {
		model.errorSummary = "invalid_input: " + err.Error()
		return model, nil
	}
	if key.Paste {
		model.editor.completion.suppressPastedInput(model.editor.composer)
		model.editor.suppressPastedFiles()
	}
	if intent == composerSubmit {
		if model.editor.composer.rewind.unedited {
			model.editor.recalledSend = rewindBack
			return model, nil
		}
		return model.submitComposer(head, remainder)
	}
	return model, nil
}

// submitCandidate 在分派前确定原稿归属，面板与异步确认都只看自己的输入。
func (model Model) submitCandidate(head, remainder string, original composer) (tea.Model, tea.Cmd) {
	switch {
	case head == "/"+planCommandName && model.workMode.enabled:
		model.restoreComposer(original)
		return model.submitPlanCommand(remainder)
	case model.handoffEnabled && isHandoffSlash(head):
		model.restoreComposer(original)
		return model.submitHandoff(head, remainder)
	case head == "/"+contextCommandName:
		// 撤销时返回的是原首词，不能让 /co 自动重开并选中 /compact。
		model.editor.completion.suppress(completionModal)
		return model.submitContextCommand(head, remainder, original)
	case isStatusSlash(head), head == "/tasks", head == "/skills", head == "/plugins", head == "/hooks", head == "/mcp", head == "/rename" && !hasSessionTitleArgument(remainder):
		model.restoreComposer(original)
	}
	return model.submitComposer(head, remainder)
}

func (model Model) submitComposer(head, remainder string) (tea.Model, tea.Cmd) {
	if head == "/rename" {
		return model.beginSessionTitle(remainder)
	}
	model.effort.clearFeedback()
	switch head {
	case "/effort":
		command, err := parseEffortArgument(remainder)
		if err != nil {
			model.errorSummary = "invalid_command: " + err.Error()
			return model, nil
		}
		return model.submitEffortCommand(command)
	case "/tasks", "/plugins", "/hooks", "/mcp", "/skills", "/" + statusCommandName, "/" + usageCommandName:
		if strings.TrimSpace(remainder) != "" {
			model.errorSummary = "invalid_command: " + head + " does not accept arguments"
			return model, nil
		}
		switch head {
		case "/" + statusCommandName, "/" + usageCommandName:
			return model.openStatusPanel(head)
		case "/tasks":
			return model.queryTasks(true)
		case "/plugins":
			model.directory.plugins.open, model.directory.plugins.detail = true, false
			model.directory.plugins.selected, model.directory.plugins.skill = 0, 0
		case "/mcp":
			return model.openMCP()
		case "/hooks":
			return model.openHooks("")
		case "/skills":
			model.directory.skillsOpen = true
			model.directory.skillSelection = 0
		}
		return model, nil
	}
	if model.session == nil {
		return model, nil
	}
	switch head {
	case "/cache", "/" + contextCommandName, "/compact":
		return model.submitContextCommand(head, remainder, model.editor.composer)
	}
	if !model.queue.canRetainInput(model.editor.composer.text) {
		model.errorSummary = "input_queue_full: take or discard returned inputs first"
		return model, nil
	}
	draft, err := domain.NewInteractiveInputDraftWithSkillIntent(model.editor.composer.text, model.editor.composer.rewind.intent)
	if err != nil {
		model.errorSummary = "invalid_input: " + err.Error()
		return model, nil
	}
	model.editor.cancelFileSession()
	snapshot := model.editor.composer
	model.queue.pending = &snapshot
	model.state = stateSubmitting
	model.errorSummary = ""
	handle := &operationHandle{}
	model.queue.pendingCancel = handle.revoke
	model.queue.submissionGeneration++
	generation := model.queue.submissionGeneration
	target := model.session
	return model, model.operation(handle, func(ctx context.Context) tea.Msg {
		if _, err := target.Append(ctx, draft); err != nil {
			return submissionFailedMsg{err: err, generation: generation, kind: protocol.CommandSubmitConversationalInput}
		}
		return nil
	}, submissionFailedMsg{err: context.Canceled, generation: generation, kind: protocol.CommandSubmitConversationalInput})
}
