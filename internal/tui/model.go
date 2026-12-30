// Package tui 实现 Bubble Tea 文本 Chat 和 RuntimeEvent 投影。
package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// ChatSession 是 TUI 使用的最小会话接口。
type ChatSession interface {
	Outputs() <-chan protocol.ControlItem
	Append(context.Context, domain.InputDraft) (protocol.CommandResult, error)
	Retract(context.Context, []domain.InputID) (protocol.CommandResult, error)
	InterruptTurn(domain.TurnID)
}

type approvalSession interface {
	ResolveApproval(context.Context, domain.TurnID, protocol.ToolApprovalRequestedPayload, protocol.ApprovalDecision, string) error
}

// RuntimeEventMsg 将 RuntimeEvent 送入 Bubble Tea update loop。
type RuntimeEventMsg struct {
	Event protocol.Event
}

type submissionFailedMsg struct {
	kind       protocol.CommandKind
	err        error
	generation uint64
}

type eventStreamClosedMsg struct{}

type transcriptMessage struct {
	thinking                 *protocol.TranscriptThinking
	command                  string
	commandMore, previewMore bool
	presentation             domain.AssistantPresentation
	notes                    protocol.TranscriptResultNotes
	prompt                   protocol.TranscriptPrompt
	inputID                  domain.InputID
	textBytes                uint64
	rangeText, truncatedText bool
	admitted                 bool
	hook                     *protocol.HookActivityPayload
	postSequence             uint64
	unfinished               bool
	local                    uint64
	sourceStart              int
	cursor                   protocol.TranscriptCursor
	more                     bool
	excerpt                  bool
	activity                 *protocol.ToolActivityPayload
	background               *protocol.BackgroundAgentActivity
	agentPhase               protocol.AgentProgressPhase
	agentNumber              int
	agentStop                agentStopState
	approval                 protocol.ApprovalDecision
	preview                  string
	saving                   string
	role                     string
	text                     string
}

type turnState uint8

const (
	stateIdle turnState = iota
	stateSubmitting
	stateStreaming
)

// Model 保存纯 UI 投影状态，不依赖 Provider 或 transport。
type Model struct {
	version    string
	width      int
	height     int
	session    ChatSession
	operations OperationSource
	outputs    <-chan protocol.ControlItem
	scope      chatScope

	state                        turnState
	errorSummary                 string
	failureCode, failureMessage  string
	mouseEnabled, mouseSupported bool
	hardwareCaret, estimate      bool
	activeTurnID                 domain.TurnID
	activeTurnScope              chatScope
	activeRequest                protocol.RequestID
	idleTurn                     domain.TurnID
	reminder                     reminder
	turnStop                     *operationHandle
	interruptNext                bool
	quitRequested                bool

	handoffEnabled      bool
	handoffIntent       *chatHandoffIntent
	creation            creationFeedback
	resumed             bool
	handoffNotice       string
	handoffNoticeScroll int
	selectionNotice     string

	history          transcriptState
	editor           editorState
	queue            inputQueue
	approval         *approvalOverlay
	previousCommand  commandReceipt
	lastFileDecision protocol.ToolApprovalResolvedPayload
	approvalEnter    time.Time
	question         *questionOverlay
	hookTrust        *hookTrustOverlay

	help        helpState
	diff        workspaceDiff
	directory   directoryState
	mcp         mcpBrowser
	hooks       hookBrowser
	panelQuery  panelQuery
	statusPanel sessionStatusPanel
	profile     mountedProfile
	background  backgroundPanel
	commands    commandPanel
	agents      agentPanel
	statusLine  statusLineView
	inspection  inspectionView
	tasks       taskProgressView
	effort      effortView
	title       sessionTitleView
	workMode    workModeView
	planReview  planReviewView

	stopCommit                *protocol.StopHookCommittedPayload
	stopStatus                string
	correctingInput           bool
	promptHookActivity        *protocol.HookActivityPayload
	sessionStart              sessionStartView
	sessionStartStatus        string
	sessionStartControlClosed bool

	activeCompactionID      domain.CompactionID
	compaction              compactionView
	lastAutomaticCompaction domain.CompactionScope
	compactionStatus        string
}

// NewModel 创建纯内存模型；恢复正文由宿主查询显式加载。
func NewModel(
	operations OperationSource,
	version string,
	session ChatSession,
) Model {
	_, workModeEnabled := session.(workModeSession)
	catalog, _ := newCompletionCatalog(nil, false, workModeEnabled)
	model := Model{
		editor:   editorState{completion: completionState{catalog: catalog}, composer: newComposer()},
		history:  transcriptState{markdown: newMarkdownViewCache(), assistantItem: -1},
		workMode: workModeView{mode: domain.WorkModeDefault, enabled: workModeEnabled},
		version:  version, session: session, operations: operations,
	}
	if session != nil {
		model.outputs = session.Outputs()
		_, model.tasks.enabled = session.(taskProgressSession)
	}
	return model
}

// Init 返回初始命令。
func (model Model) Init() tea.Cmd {
	return tea.Batch(waitForControl(model.outputs), model.initialTranscriptQuery(), model.initialTaskQuery(), model.initialStatusWatch(), model.watchCommands(), model.watchAgents(), model.editor.initialFileWait())
}

// chatKey 只在本次分派中存活。纯本地浏览不能触发主线补读或提前结束转录交接。
type chatKey struct {
	msg   tea.KeyMsg
	local bool
}

// Update 更新纯 UI 状态，并把会话操作留给 tea.Cmd。
func (model Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	var next tea.Model
	var cmd tea.Cmd
	var key chatKey
	refresh := true
	switch value := message.(type) {
	case tea.MouseMsg:
		return model.readPointer(value)
	case tea.KeyMsg:
		model.selectionNotice = ""
		if model.repeatedApprovalEnter(value, time.Now()) {
			return model, nil
		}
		key.msg = value
		next, cmd = model.handleKey(&key)
	case agentResultReply:
		cmd = model.receiveAgentResult(value)
		next = model
	case backgroundFailure:
		model.background.failure(value)
		next = model
	case *agentNotice:
		v := &model.background
		if value == nil || value != v.notice || !v.timing {
			return model, nil
		}
		if !v.finishNotice() {
			v.timing = false
		}
		next = model
	case commandReply:
		cmd = model.receiveCommands(value)
		next = model
	case agentDeliveryFailure:
		state := agentNotSent
		if value.unknown {
			state = agentUnconfirmed
		}
		refresh = model.resolveAgentStop(value.id, state)
		next = model
	case commandFailed:
		model.commands.reject(value.id)
		next = model
	case commandNoticeExpired:
		v := &model.commands
		if v.showing == 0 || v.showing != value.sequence {
			return model, nil
		}
		if model.commandNoticeVisible() {
			v.notices = v.notices[1:]
			if v.update.Finished > v.cursor {
				v.dirty = true
			}
		}
		v.showing = 0
		next = model
	case commandTick:
		if model.commands.tick != value.target {
			return model, nil
		}
		model.commands.tick = protocol.ShellTarget{}
		if a := model.commands.update.Current; a != nil && a.Target == value.target && a.Phase != protocol.ShellSaving {
			v := &model.commands
			v.elapsed = max(v.elapsed, a.Progress.ElapsedMillis+value.at.Sub(v.observed).Milliseconds())
		}
		next = model
	case statusWatchFailed:
		model.statusLine.settle(value.id, false)
		return model, nil
	case protocol.ControlItem:
		next, cmd, refresh = model.projectControlItem(value)
		cmd = tea.Batch(cmd, waitForControl(model.outputs))
	case RuntimeEventMsg:
		next, cmd = model.reduceRuntimeEvent(value.Event)
		refresh = value.Event.Kind != protocol.EventPatchDraftUpdated
	case transcriptHydration:
		if !model.history.receiveHydration(value) {
			return model, nil
		}
		next = model
	case diffReply:
		return model.receiveWorkspaceDiff(value)
	case changeReply:
		if !model.acceptChanges(value) {
			return model, nil
		}
		read := model.history.refreshChangeDetail()
		cmd = model.readDetail(read)
		next = model
	case transcriptReply:
		read, accepted := model.history.receiveTranscriptPage(value)
		if !accepted {
			return model, nil
		}
		cmd = model.readDetail(read)
		next = model
	case navigationReply:
		if !model.history.acceptNavigation(value) {
			return model, nil
		}
		cmd = model.finishNavigation(value)
		next = model
	case mainTranscriptReply:
		if value.generation != model.history.main.generation || model.history.main.request == nil {
			return model, nil
		}
		next, cmd = model.receiveMainTranscript(value)
	default:
		next, cmd = model.update(message)
	}
	updated := next.(Model)
	updated.retireSupersededInspection()
	updated.invalidateStaleStatus()
	if extra := updated.scheduleAgents(); extra != nil {
		cmd = tea.Batch(cmd, extra)
	}
	if extra := updated.scheduleCommands(); extra != nil {
		cmd = tea.Batch(cmd, extra)
	}
	if !refresh {
		return updated, cmd
	}
	if updated.approval != nil || updated.hookTrust != nil || updated.question != nil {
		updated.history.review.pin()
	}
	if refresh := updated.scheduleChanges(); refresh != nil {
		cmd = tea.Batch(cmd, refresh)
	}
	var projection tea.Cmd
	if !key.local {
		projection = updated.refreshChatProjection(message)
	} else if model.history.review.open && !updated.history.review.open {
		// 缓存命中不会再有补读回执，归还主线时先恢复可见排版，不触发输入补全。
		updated.history.main.resumeHydration()
		updated.prepareChatRows()
		projection = updated.scheduleHydration()
	} else if model.focus() == focusComposer || updated.focus() == focusComposer {
		updated.history.syncVisibleBodies(model.transcriptHeight(), updated.transcriptHeight())
	}
	// 本地帮助按键也属于用户交互，必须撤销回合结束后的空闲提醒。
	notice := updated.updateReminder(message, time.Now())
	return updated, tea.Batch(cmd, projection, notice)
}

func (model *Model) refreshChatProjection(message tea.Msg) tea.Cmd {
	// 只有产生新输入或新正文的动作可以启动检索，尺寸与本地回执只重排。
	allowReads := false
	switch message.(type) {
	case tea.KeyMsg, navigationReply, protocol.ControlItem, RuntimeEventMsg, mainTranscriptReply, transcriptHydration, transcriptReply:
		allowReads = true
	}
	_, moving := message.(navigationReply)
	if k, ok := message.(tea.KeyMsg); ok {
		moving = navigationKey(k)
	}
	model.prepareCompletion(allowReads && !moving)
	height := model.transcriptHeight()
	k, key := message.(tea.KeyMsg)
	if key && (k.Type == tea.KeyPgUp || k.Type == tea.KeyPgDown) && model.focus() == focusComposer && model.history.canReuseRows(height) {
		model.history.protectVisibleBodies(height)
	} else {
		model.prepareChatRows()
	}
	model.history.prepareMarkdownDetail(model.widthOrDefault(), model.heightOrDefault())
	model.history.layoutDetail(model.widthOrDefault(), model.heightOrDefault(), model.turnStop != nil)
	model.preparePlanReview()
	if model.help.surface == helpShortcuts && !model.shortcutsAvailable() {
		model.help = helpState{}
	}
	if !allowReads {
		return nil
	}
	cmd := model.scheduleHydration()
	if model.history.main.awaitingProjection && !model.history.main.hydrating && model.history.main.move.handle == nil {
		model.history.main.awaitingProjection = false
		model.history.main.handoff = nil
		model.prepareChatRows()
		cmd = tea.Batch(cmd, model.scheduleHydration())
	}
	return cmd
}

func (model Model) update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch value := message.(type) {
	case fileResultMsg:
		cmd := model.editor.receiveFileResult(value)
		return model, cmd
	case initialTaskQueryMsg:
		if model.tasks.generation != value.generation || model.outputs == nil {
			return model, nil
		}
		return model.queryTasks(false)
	case taskQueryFailedMsg:
		model.tasks.failTaskQuery(value.generation, "task_query_unavailable: task progress query failed")
		return model, nil
	case hookTrustFailedMsg:
		if model.compaction.stop == nil && model.turnStop == nil && model.hookTrust.rejectDelivery(value) {
			model.errorSummary = safeErrorSummary(value.err)
		}
		return model, nil
	case interruptFailed:
		if model.activeTurnID == value.turn && model.turnStop != nil {
			model.clearTurnStop()
			model.errorSummary = "session_failed: interrupt unavailable"
			if o := model.approval; o != nil {
				o.submitted = true
				o.note = "Stop failed · Esc retry"
			}
		}
		return model, nil
	case compactionCancelFailedMsg:
		if model.activeCompactionID == value.id && model.compaction.stop != nil {
			model.compaction.stop = nil
			model.errorSummary = value.summary
		}
		return model, nil
	case mcpReply:
		return model.receiveMCP(value)
	case mcpTick:
		return model.pollMCP(value)
	case hookRefreshMsg:
		return model.refreshHooks(value)
	case hookResultMsg:
		return model.receiveHookResult(value)
	case tea.WindowSizeMsg:
		if model.mcp.page == mcpConfirm {
			model.mcp.seen, model.mcp.scroll, model.mcp.yes = 0, 0, false
		}
		if model.approval != nil {
			model.approval.prepare(value.Width)
			if model.approval.request.MCP != nil {
				model.approval.seen = 0
				model.approval.selected = 1
				model.approval.scroll = 0
				model.approval.atEnd = false
			}
		}
		if !model.planReviewFits() {
			model.planReview.implement = false
		}
		taskAnchor := model.tasks.taskPanelAnchor(model.widthOrDefault())
		model.history.browser.markdown.preserveAnchor = true
		model.width = value.Width
		model.height = value.Height
		if p := model.history.patch.preview; p != nil {
			p.fit(model.widthOrDefault())
		}
		model.history.review.fit(model.changeRows())
		model.creation.wrap(model.widthOrDefault())
		if model.editor.recalledSend == rewindProceed && !model.recalledSendFits() {
			model.editor.recalledSend = rewindBack
		}
		model.inspection.navigate(0, model.widthOrDefault(), model.heightOrDefault())
		model.statusPanel.resize(model.version, model.scope, model.widthOrDefault(), model.heightOrDefault())
		model.editor.composer.resize(value.Width, value.Height)
		model.prepareWorkspaceDiff()
		model.tasks.restoreTaskPanelAnchor(taskAnchor, model.widthOrDefault(), model.heightOrDefault())
		if model.question != nil {
			model.question.resize(value.Width, value.Height)
		}
		model.title.resize(model.widthOrDefault(), model.heightOrDefault())
		return model, nil
	case eventStreamClosedMsg:
		model.editor.closeFileQueries()
		model.revokeDecision()
		model.closeStatusPanel()
		model.closeChanges()
		model.clearPromptHookPresentation()
		model.sessionStartControlClosed = model.compaction.sessionStart.present() || model.sessionStart.pending()
		failure := "session_failed: session control stream closed"
		if model.planReview.waiting() {
			model.errorSummary = failure
		}
		model.closePlanReviewControl()
		if model.workMode.pending != nil {
			model.finishWorkModeRequest(failure)
		}
		if model.tasks.query != nil {
			model.tasks.failTaskQuery(model.tasks.query.generation, "task_query_unavailable: runtime event stream closed")
		}
		if model.activeCompactionID.Valid() {
			model.compactionStatus = ""
			if model.compaction.sessionStart.present() {
				model.compactionStatus = "Conversation compacted"
				if model.compaction.postResult != "" {
					model.compactionStatus += "\n" + model.compaction.postResult
				}
				if model.compaction.sessionStart.pending() {
					model.compactionStatus += "\nSessionStart (compact) context outcome uncertain"
				} else {
					model.compactionStatus += "\n" + model.compaction.sessionStart.status()
				}
				model.errorSummary = failure
			}
		}
		model.clearCompaction()
		if model.sessionStart.pending() {
			model.sessionStartStatus = "SessionStart (" + string(model.sessionStart.payload.Target.Source) + ") · Context outcome uncertain"
			if model.hookTrust != nil && model.hookTrust.request.Declaration.Reference.Event == domain.HookSessionStart {
				model.dismissTrust()
			}
		}
		if model.queue.changing() || model.activeRequest != "" {
			model.errorSummary = failure
		}
		model.retireOperations()
		if model.state == stateSubmitting {
			model.refreshState()
		}
		if model.state == stateStreaming {
			model.state = stateIdle
			model.history.assistantItem = -1
			model.interruptNext = false
			failure = "stream_protocol_error: runtime event stream closed before terminal"
			model.errorSummary = failure
		}
		if _, supportsTitle := model.session.(sessionTitleHost); supportsTitle || model.sessionStartControlClosed {
			return model.closeSessionTitleInput(failure)
		}
		return model, nil
	case sessionTitleDeliveryFailedMsg:
		if model.title.request == nil || model.title.request.id != value.id {
			return model, nil
		}
		return model.finishSessionTitleRequest(safeErrorSummary(value.err))
	case workModeDeliveryFailedMsg:
		if model.workMode.pending != nil && model.workMode.pending.id == value.id {
			model.finishWorkModeRequest(safeErrorSummary(value.err))
		}
		return model, nil
	case planReviewDeliveryFailedMsg:
		if request := model.planReview.confirmation; request != nil && request.id == value.id && !request.input.Valid() {
			model.finishPlanReviewConfirmation(safeErrorSummary(value.err))
		}
		return model, nil
	case submissionFailedMsg:
		return model.failSubmission(value)
	case retractFailedMsg:
		if model.queue.retracting == nil || model.queue.retracting.generation != value.generation {
			return model, nil
		}
		model.queue.retracting = nil
		model.errorSummary = safeErrorSummary(value.err)
		return model, nil
	case questionSubmitResult:
		if model.turnStop == nil {
			model.question.receive(value)
		}
		return model, nil
	case approvalDelivery:
		model.deliveredApproval(value)
		return model, nil
	case effortFailedMsg:
		if model.effort.deliveryFailed(value.requestID) {
			model.errorSummary = safeErrorSummary(value.err)
		}
		return model, nil
	case panelQueryFailedMsg:
		if value.id != model.panelQuery.id || model.panelQuery.accepted {
			return model, nil
		}
		if model.panelQuery.kind == protocol.CommandQueryStatus {
			model.failStatusQuery(value.id)
			return model, nil
		}
		kind := model.panelQuery.kind
		model.panelQuery.clear()
		return model.failSubmission(submissionFailedMsg{kind: kind, generation: model.queue.submissionGeneration, err: value.err})
	default:
		return model, nil
	}
}

func (model Model) failSubmission(message submissionFailedMsg) (tea.Model, tea.Cmd) {
	kind := model.queue.pendingContext
	if kind == "" {
		kind = protocol.CommandSubmitConversationalInput
	}
	if message.kind != kind || message.generation == 0 || message.generation != model.queue.submissionGeneration {
		return model, nil
	}
	model.queue.pendingCancel = nil
	if model.state != stateSubmitting || model.queue.pending == nil {
		return model, nil
	}
	model.restoreComposer(*model.queue.pending)
	model.queue.pending = nil
	model.queue.pendingContext = ""
	model.refreshState()
	model.interruptNext = false
	model.errorSummary = safeErrorSummary(message.err)
	return model, nil
}

func (model Model) widthOrDefault() int {
	if model.width <= 0 {
		return 80
	}
	return model.width
}

func (model Model) heightOrDefault() int {
	if model.height <= 0 {
		return 24
	}
	return model.height
}

func waitForControl(outputs <-chan protocol.ControlItem) tea.Cmd {
	if outputs == nil {
		return nil
	}
	return func() tea.Msg {
		item, open := <-outputs
		if !open {
			return eventStreamClosedMsg{}
		}
		return item
	}
}

type interruptFailed struct{ turn domain.TurnID }

func (model Model) interrupt(turn domain.TurnID) tea.Cmd {
	session := model.session
	return model.operation(model.turnStop, func(context.Context) tea.Msg { session.InterruptTurn(turn); return nil }, interruptFailed{turn})
}

func safeErrorSummary(err error) string {
	summary := fault.Project(err)
	return string(summary.Code) + ": " + summary.Message
}
