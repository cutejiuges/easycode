package tui

import (
	"strings"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	resumeCommandName = "resume"
	clearCommandName  = "clear"
	newCommandName    = "new"
	branchCommandName = "branch"
	forkCommandName   = "fork"
	rewindCommandName = "rewind"
)

type chatHandoffIntent struct {
	source    domain.ThreadID
	operation PickerOperation
	profile   string
	target    domain.ThreadID
	title     domain.SessionTitle
	draft     composer
}

func isBranchCommandName(name string) bool {
	return name == branchCommandName || name == forkCommandName
}

func isFreshCommandName(name string) bool {
	return name == clearCommandName || name == newCommandName
}

func isFreshSlash(head string) bool {
	return strings.HasPrefix(head, "/") && isFreshCommandName(head[1:])
}

func isCreationSlash(head string) bool {
	return strings.HasPrefix(head, "/") && (isBranchCommandName(head[1:]) || isFreshCommandName(head[1:]))
}

func isHandoffSlash(head string) bool {
	return strings.HasPrefix(head, "/") && isHandoffCommandName(head[1:])
}

func isHandoffCommandName(name string) bool {
	return name == resumeCommandName || name == rewindCommandName || isBranchCommandName(name) || isFreshCommandName(name)
}

func (model Model) submitHandoff(head, argument string) (tea.Model, tea.Cmd) {
	model.editor.completion.suppress(completionCancelled)
	model.editor.suppressFiles(completionCancelled)
	intent := chatHandoffIntent{source: model.history.browser.thread, operation: PickerOpen, draft: model.editor.composer}
	switch {
	case head == "/"+rewindCommandName:
		if strings.TrimSpace(argument) != "" {
			model.errorSummary = "invalid_command: /rewind does not accept arguments"
			return model, nil
		}
		intent.operation = PickerRewind
	case isCreationSlash(head):
		intent.operation = PickerBranch
		if isFreshCommandName(head[1:]) {
			intent.operation = PickerFresh
		}
		title, err := creationTitleArgument(argument)
		if err != nil {
			model.errorSummary = "invalid_input: " + err.Error()
			return model, nil
		}
		intent.title = title
	default:
		argument = strings.TrimSpace(argument)
		if argument == "" {
			break
		}
		target, err := domain.ParseThreadID(argument)
		if err != nil {
			model.errorSummary = "invalid_command: use /resume or /resume <full thread ID>"
			return model, nil
		}
		if target == model.history.browser.thread {
			model.errorSummary = "This conversation is already open"
			return model, nil
		}
		intent.target = target
	}
	if model.handoffBusy() {
		model.errorSummary = "session_busy: finish the current work or handle pending inputs, then retry"
		return model, nil
	}
	model.handoffIntent = &intent
	return model, nil
}

func (model Model) handoffBusy() bool {
	return model.controlBusy() || model.queue.hasUnresolvedInputs() ||
		model.title.saving() || model.effort.settingPending()
}

func creationTitleArgument(argument string) (domain.SessionTitle, error) {
	if !hasSessionTitleArgument(argument) {
		return "", nil
	}
	return domain.ParseSessionTitle(argument)
}

func (model *Model) returnFromHandoff(draft composer, notice string, modal bool) {
	model.restoreComposer(draft)
	model.editor.completion.refreshTarget(model.editor.composer)
	model.editor.completion.suppress(completionCancelled)
	model.errorSummary = pickerSafe(notice, 1024)
	if modal {
		model.handoffNotice, model.handoffNoticeScroll = model.errorSummary, 0
		model.errorSummary = ""
	}
	model.prepareCompletion(true)
	model.history.prepareMarkdownView(model.widthOrDefault(), model.transcriptHeight(), model.planReview.open, model.state == stateStreaming)
}

func (model Model) handoffNoticeText() string {
	return model.handoffNotice + "\nEsc: back · ↑↓ scroll"
}

func (model *Model) handleHandoffNoticeKey(key tea.KeyMsg) {
	if key.Paste {
		return
	}
	switch key.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		model.handoffNotice = ""
		model.handoffNoticeScroll = 0
		return
	case tea.KeyUp:
		model.handoffNoticeScroll--
	case tea.KeyDown:
		model.handoffNoticeScroll++
	case tea.KeyPgUp:
		model.handoffNoticeScroll -= model.heightOrDefault()
	case tea.KeyPgDown:
		model.handoffNoticeScroll += model.heightOrDefault()
	default:
		return
	}
	rows := renderedChatRows(ansi.Hardwrap(model.handoffNoticeText(), model.widthOrDefault(), true))
	model.handoffNoticeScroll = min(max(0, model.handoffNoticeScroll), max(0, rows-model.heightOrDefault()))
}

// creationFeedback 分开保留当前会话的返回路径和最近一次未进入的目标。
// 只有提示变化或窗口缩放时需要重新换行，普通渲染直接复用。
type creationFeedback struct {
	returnPath, sourceDirectory string
	saved, wrapped              string
	fresh                       bool
}

func (n creationFeedback) summary() string {
	if n.returnPath == "" {
		return n.saved
	}
	if n.saved == "" {
		return n.returnPath
	}
	return n.returnPath + "\n" + n.saved
}

func (n *creationFeedback) wrap(width int) {
	if text := n.summary(); text != "" {
		n.wrapped = ansi.Hardwrap(text, width, true) + "\n"
	}
}

func (model *Model) showReturnPath(result PickerResult, source mountedProfile, selection ModelSelection) {
	target := selection.Target
	id := result.Request.Source
	kind, action := "Branched session ", "Return to source: "
	if result.Request.Operation == PickerFresh {
		model.creation.fresh = true
		kind, action = "New session ", "Return to previous session with "
	}
	text := kind + string(result.CreatedThreadID)
	if result.Request.Operation == PickerBranch && selection.MaySummarize {
		text += "\nSummary imported · Ctrl+O to view"
	}
	if target.Name != "" {
		text += "\nUsing " + target.Name + " · " + target.Model + " · Effort: " + target.Effort
	}
	if result.SourceCWD == "" && target.Name == "" {
		text += "\n" + action + "/resume " + string(id)
	} else {
		model.creation.sourceDirectory = pickerSafe(result.SourceCWD, 512)
		text += "\nReturn in the original directory with the original configuration"
		if model.creation.sourceDirectory != "" {
			text += " (Ctrl+G for details)"
		}
		text += ".\n" + source.profileRecovery(id, true)
	}
	model.creation.returnPath = text
}

// creationStatus 仅在结果能定位到本次目标时允许持久展示并确认交付。
func (r PickerResult) creationStatus(target mountedProfile) (string, bool) {
	kind := "Branch"
	if r.Request.Operation == PickerFresh {
		kind = "New session"
	}
	if r.CreationPublication == CreationNotPublished {
		return kind + " was not created", false
	}
	if r.CreatedThreadID.Valid() && r.CreatedThreadID != r.Request.Source {
		switch r.CreationPublication {
		case CreationPublished:
			if target.name != "" {
				return kind + " saved. Open in its creation directory with the original configuration.\n" + target.profileRecovery(r.CreatedThreadID, true), true
			}
			return kind + " created. Open it with /resume " + string(r.CreatedThreadID), true
		case CreationPublicationUncertain:
			return kind + " publication is uncertain. Target thread: " + string(r.CreatedThreadID), true
		}
	}
	return kind + " publication could not be confirmed", false
}

func (model Model) handoffStatus() string {
	if wrapped := model.creation.wrapped; wrapped != "" {
		if renderedChatRows(wrapped) > max(1, model.heightOrDefault()-model.composerChatRows()-4) {
			if model.creation.fresh {
				return "Ctrl+G: session details\n"
			}
			return "Ctrl+G: branch details\n"
		}
		return wrapped
	}
	if !model.resumed {
		return ""
	}
	status := "Resumed session " + string(model.history.browser.thread)
	if len(model.history.main.items) == 0 && len(model.history.transcript) == 0 {
		status += "\nNo visible history"
	}
	return ansi.Hardwrap(status, model.widthOrDefault(), true) + "\n"
}

// readyForActivation 一并核对预载、会话与查询绑定。新会话必须来自独立且空白的根。
func (m Model) readyForActivation(request PickerRequest, created chatScope, source domain.SessionID) bool {
	target := request.ThreadID
	if request.Operation.CreatesJournal() {
		target = created.threadID
		// 未命名新根不写标题。分支即使省略参数，宿主也应已生成合法标题。
		untitled := request.Operation == PickerFresh && request.Title == "" && m.title.value == ""
		if !untitled && m.title.value.Validate() != nil || created.sessionID.Valid() && m.scope != created {
			return false
		}
	}
	if !m.history.main.initialReady || m.outputs == nil || !m.scope.valid() || m.scope.threadID != target || m.history.browser.thread != target || m.history.browser.queries == nil {
		return false
	}
	if request.Operation != PickerFresh {
		return true
	}
	return source.Valid() && m.scope == created && source != m.scope.sessionID && m.title.value == request.Title && len(m.history.main.items) == 0 && len(m.history.transcript) == 0
}

func (m *Model) applyHandoff(result PickerResult, source mountedProfile, selection ModelSelection) error {
	if result.Request.BrowseID != 0 {
		if err := m.editor.installRewindDraft(result.RewindDraft); err != nil {
			return err
		}
	}
	if result.Request.Operation.CreatesJournal() {
		m.showReturnPath(result, source, selection)
	}
	return nil
}

// updateMounted 在选择器可见时继续结算来源回执，禁止自动展示新计划或重复交出同一请求。
func (m Model) updateMounted(message tea.Msg, active bool) (Model, *chatHandoffIntent, tea.Cmd) {
	m.planReview.suspendAutomatic = !active
	next, cmd := m.Update(message)
	chat := next.(Model)
	intent := chat.handoffIntent
	chat.handoffIntent = nil
	return chat, intent, cmd
}

func (model *Model) returnFromCreation(result PickerResult, draft composer, notice string, profile string) bool {
	summary, located := result.creationStatus(mountedProfile{name: profile, explicit: model.profile.explicit})
	if located {
		if notice != "" {
			summary += "\n" + pickerSafe(notice, 1024)
		}
		model.creation.saved = summary
		model.creation.fresh = result.Request.Operation == PickerFresh || model.creation.fresh
		model.creation.wrap(model.widthOrDefault())

		summary = ""
	} else if notice != "" {
		summary += ". " + notice
	}
	model.returnFromHandoff(draft, summary, false)
	return located
}

func (m Model) hasPendingConfirmation() bool {
	return m.title.saving() || m.title.closed || m.workMode.pending != nil || m.planReview.waiting()
}

func (m Model) markNormalExit() {
	if host, ok := m.session.(interface{ MarkHookExit() }); ok {
		host.MarkHookExit()
	}
}
