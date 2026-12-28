package tui

import (
	"sync/atomic"

	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

type pickerPhase uint8

const (
	shellChat pickerPhase = iota
	shellBrowsing
	shellOpening
	shellRecovering
	shellCancelling
	shellRetiring
)

// StartupModel 在唯一终端事件循环中组合当前聊天和选择器。
type StartupModel struct {
	host                      PickerHost
	config                    PickerConfig
	chat                      *Model
	picker                    pickerModel
	rewind                    rewindPicker
	models                    modelPicker
	presentation              modelPresentation
	terminal                  terminalState
	phase                     pickerPhase
	request                   PickerRequest
	awaiting                  bool
	generation                uint64
	draft                     composer
	width, height             int
	exitCode                  int
	finalNotice               string
	cancelNotice              string
	creationTarget            chatScope
	reportedCreationRequestID uint64
	closing                   bool
}

// NewStartupModel 只构造内存状态，启动选择器由 Init 发起。
func NewStartupModel(host PickerHost, config PickerConfig) StartupModel {
	return StartupModel{
		presentation: modelPresentation{shown: new(atomic.Uint64)},
		host:         host, config: config, phase: shellBrowsing, width: 80, height: 24,
		picker: pickerModel{config: config, all: config.All, width: 80, height: 24},
	}
}

// NewChatShell 用同一终端外层装配已经打开的初始聊天。
func NewChatShell(host InteractivePickerHost, config PickerConfig, initial Model) StartupModel {
	model := NewStartupModel(host, config)
	model.mount(initial, false)
	return model
}

// ExitCode 返回终端界面的退出结果。
func (m StartupModel) ExitCode() int { return m.exitCode }

// ReportedCreationRequestID 返回已安装到终端投影的最近一次会话创建结果请求号。
func (m StartupModel) ReportedCreationRequestID() uint64 { return m.reportedCreationRequestID }

// Init 启动初始投影和唯一的宿主结果等待。
func (m StartupModel) Init() tea.Cmd {
	if m.chat != nil {
		return tea.Batch(waitPicker(m.host), scopeChatCommand(m.generation, m.chat.Init()))
	}
	return func() tea.Msg { return pickerStart{} }
}

type pickerStart struct{}
type pickerClosed struct{}

func waitPicker(host PickerHost) tea.Cmd {
	return func() tea.Msg {
		result, ok := <-host.Results()
		if !ok {
			return pickerClosed{}
		}
		return result
	}
}

func (m *StartupModel) submitPicker(request PickerRequest) bool {
	request.ID = m.request.ID + 1
	m.awaiting = false
	if m.host.Submit(request) {
		m.request, m.awaiting = request, true
		m.picker.busy, m.picker.failure = true, ""
		return true
	}
	m.picker.busy = false
	m.picker.failure = "Session chooser is closing"
	return false
}

// Update 将键盘焦点交给且仅交给当前活动界面。
func (m StartupModel) update(message tea.Msg) (tea.Model, tea.Cmd) {
	if m.closing {
		return m, tea.Quit
	}
	switch v := message.(type) {
	case pickerStart:
		m.dispatchPicker(pickerAction{operation: PickerRefresh})
		return m, waitPicker(m.host)
	case pickerClosed:
		return m.stop(1, "Session host closed unexpectedly")
	case PickerResult:
		return m.receivePicker(v)
	case tea.WindowSizeMsg:
		if m.width != v.Width || m.height != v.Height {
			m.models.resetDecision()
			m.presentation.page++
		}
		m.width, m.height = max(1, v.Width), max(1, v.Height)
		m.layoutSummary()
		if m.picker.preview != nil && m.picker.width != m.width {
			m.picker.preview = wrapPicker(m.picker.previewText, m.width)
		}
		m.picker.width, m.picker.height = m.width, m.height
		if !m.picker.confirmFits() {
			m.picker.confirmProceed = false
		}
		w := &m.picker.window
		if m.phase == shellBrowsing && w.total > 0 {
			w.top, _ = w.visible(m.picker.layout().rows)
		}
		if m.rewind.choice == rewindProceed && !m.rewind.confirmFits(m.width, m.height) {
			m.rewind.choice = rewindBack
		}
		if m.chat != nil && m.phase != shellRetiring {
			return m.updateChat(v)
		}
	case tea.MouseMsg:
		if m.phase == shellChat && m.chat != nil {
			return m.updateChat(v)
		}
	case tea.KeyMsg:
		return m.handleKey(v)
	case scopedChatMessage:
		return m.receiveChat(v)
	}
	return m, nil
}

func (m StartupModel) handleKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.phase == shellChat {
		return m.updateChat(key)
	}
	if m.phase == shellBrowsing && m.models.page != modelClosed {
		cmd := m.handleModelKey(key)
		return m, cmd
	}
	if !key.Paste && key.Type == tea.KeyCtrlC {
		if m.chat == nil || m.phase == shellRetiring {
			return m.stop(130, "")
		}
		m.cancelResume()
		return m, nil
	}
	if m.phase != shellBrowsing {
		if !key.Paste && key.Type == tea.KeyEsc && m.phase == shellRetiring && m.chat == nil {
			return m.stop(130, "")
		}
		if !key.Paste && key.Type == tea.KeyEsc && (m.phase == shellOpening || m.phase == shellRecovering) {
			if m.chat == nil {
				return m.stop(130, "")
			}
			m.cancelResume()
			return m, nil
		}
		return m, nil
	}
	if m.rewind.browseID != 0 {
		m.handleRewindKey(key)
		return m, nil
	}
	action := m.picker.key(key)
	if action.close {
		if m.chat == nil {
			return m.stop(0, "")
		}
		m.cancelResume()
		return m, nil
	}
	m.dispatchPicker(action)
	return m, nil
}

func (m *StartupModel) cancelResume() {
	if m.phase != shellCancelling {
		m.phase = shellCancelling
		m.models.clearSummary()
		m.host.(InteractivePickerHost).CancelResume(m.request)
	}
}

func (m StartupModel) receivePicker(result PickerResult) (tea.Model, tea.Cmd) {
	stale := result.Request != m.request || m.phase == shellChat
	if result.Fatal {
		if stale && result.Request.Operation.PreparesJournal() {
			return m, waitPicker(m.host)
		}
		// 退出画面不能滚动，发布结论留给宿主在清理后完整报告。
		return m.stop(1, result.Error)
	}
	if stale {
		return m, waitPicker(m.host)
	}
	switch result.Stage {
	case PickerCancelled:
		m.awaiting = false
		if m.phase == shellRetiring {
			break
		}
		if m.chat == nil {
			m.phase = shellBrowsing
			m.picker.busy, m.picker.failure = false, result.Error
			return m, waitPicker(m.host)
		}
		notice := result.Error
		if m.cancelNotice != "" {
			if !result.Request.Operation.CreatesJournal() && notice != "" {
				// 宿主可能已确认修改目标或报告写入不明。优先保留这些事实，再说明本地拒绝原因。
				notice += " " + m.cancelNotice
			} else {
				notice = m.cancelNotice
			}
		}
		if m.models.page != modelClosed {
			notice = m.modelNotice(notice)
			if result.SummaryObserved {
				notice += " Summary usage is recorded in /usage."
			}
			if result.CreationPublication == CreationPublicationUncertain {
				notice = ""
			}
		}
		if result.DirectoryMismatch && result.Request.ThreadID.Valid() {
			notice += " " + m.config.mounted().profileRecovery(result.Request.ThreadID, false)
		}
		if result.Request.Operation.CreatesJournal() {
			m.returnFromCreation(result, notice)
		} else {
			m.returnToChat(notice, result.DirectoryMismatch)
		}
	case PickerPrepared:
		if m.phase != shellRecovering {
			break
		}
		if m.chat != nil && (result.Request.Operation == PickerFresh && m.chat.handoffBusy() || m.modelBlocked()) {
			m.cancelNotice = "Session busy. Handle pending inputs before switching."
			m.cancelResume()
			return m, waitPicker(m.host)
		}
		if !m.validPickerCandidate(result) {
			if m.chat != nil {
				m.cancelNotice = "Initial conversation history is invalid"
				m.cancelResume()
				return m, waitPicker(m.host)
			}
			return m.stop(1, "Session host offered an invalid conversation")
		}
		if m.host.Accept(result.Request.ID) {
			m.phase = shellRetiring
			m.creationTarget = result.createdScope()
		} else if result.Request.BrowseID != 0 || result.Request.Operation == PickerFresh || result.Request.ModelSelectionID != 0 {
			m.cancelResume()
		} else {
			m.phase = shellCancelling
		}
	case PickerActivated:
		if result.Request.Operation.CreatesJournal() && m.phase != shellRetiring {
			break
		}
		if m.phase != shellRetiring || !m.validPickerCandidate(result) {
			return m.stop(1, "Session host delivered an invalid conversation")
		}
		resumed := m.chat != nil && result.Request.Operation != PickerFresh
		candidate := *result.Chat
		if err := candidate.applyHandoff(result, m.config.mounted(), m.models.selection); err != nil {
			return m.stop(1, "The historical draft could not be opened")
		}
		if result.ActivatedConfig != nil {
			m.config = *result.ActivatedConfig
		}
		m.mount(candidate, resumed)
		if result.Request.Operation.CreatesJournal() {
			m.reportedCreationRequestID = result.Request.ID
		}
		activate := m.activateChat()
		return m, tea.Batch(waitPicker(m.host), activate)
	case PickerProgress:
		if m.awaiting && result.Progress.ID.Valid() {
			if m.phase == shellOpening && m.request.Operation == PickerGenerateSummary &&
				(!m.models.progress.ID.Valid() || m.models.progress.ID == result.Progress.ID && !m.models.progress.Generating) {
				m.models.progress = result.Progress
			}
			break
		}
	case PickerCompleted:
		if !m.awaiting || m.phase == shellCancelling || m.phase == shellRetiring {
			break
		}
		m.awaiting = false
		if result.Request.Operation.ModelStep() {
			if m.phase == shellOpening {
				m.acceptModelSelection(result)
			}
			break
		}
		if result.Request.Operation == PickerRewind {
			if m.phase == shellOpening {
				m.loadRewindPicker(result)
			}
			break
		}
		m.applyPickerResult(result)
	}
	return m, waitPicker(m.host)
}

func (r PickerResult) createdScope() chatScope {
	return chatScope{sessionID: r.CreatedSessionID, threadID: r.CreatedThreadID}
}

func (m StartupModel) validPickerCandidate(result PickerResult) bool {
	if result.Chat == nil || !m.models.targetMatches(result) {
		return false
	}
	if result.Request.Operation.CreatesJournal() && (result.CreationPublication != CreationPublished || !result.CreatedThreadID.Valid() || result.CreatedThreadID == result.Request.Source || m.phase == shellRetiring && result.createdScope() != m.creationTarget) {
		return false
	}
	var source domain.SessionID
	if m.chat != nil {
		source = m.chat.scope.sessionID
	}
	return result.Chat.readyForActivation(result.Request, result.createdScope(), source)

}

func (m *StartupModel) returnToChat(notice string, modal bool) {
	if notice == "" {
		if m.request.Operation == PickerRewind {
			notice = "Rewind cancelled"
		} else {
			notice = "Resume cancelled"
		}
	}
	// 回执抢占后先用 Esc 交还焦点，避免清理完成时尚在队列里的 Tab 或 Enter 回答审批。
	if m.modelBlocked() {
		modal = true
	} else if m.models.page != modelClosed && (m.phase == shellCancelling || m.models.page == modelList) {
		m.chat.selectionNotice, notice = pickerSafe(notice, 1024), ""
	}
	m.chat.returnFromHandoff(m.draft, notice, modal)
	m.finishHandoff()
}

func (m *StartupModel) returnFromCreation(result PickerResult, notice string) {
	saved := m.chat.returnFromCreation(result, m.draft, notice, m.models.selection.Target.Name)
	if saved {
		m.reportedCreationRequestID = result.Request.ID
	}
	if m.modelBlocked() {
		m.chat.handoffNotice, m.chat.errorSummary = m.chat.errorSummary, ""
		if saved {
			m.chat.handoffNotice = m.chat.creation.saved
		}
		m.chat.handoffNoticeScroll = 0
	}
	m.finishHandoff()
}

func (m *StartupModel) finishHandoff() {
	m.request, m.awaiting = PickerRequest{ID: m.request.ID}, false
	m.phase = shellChat
	m.cancelNotice = ""
	m.creationTarget = chatScope{}
	m.picker = pickerModel{}
	m.rewind = rewindPicker{}
	m.models = modelPicker{}
	m.draft = composer{}
}

func (m StartupModel) stop(code int, notice string) (tea.Model, tea.Cmd) {
	m.exitCode, m.finalNotice, m.closing = code, notice, true
	m.picker = pickerModel{}
	m.models = modelPicker{}
	m.request = PickerRequest{ID: m.request.ID, Operation: m.request.Operation}
	m.awaiting = false
	if code == 0 && m.chat != nil {
		m.chat.markNormalExit()
	}
	m.host.Stop()
	return m, tea.Quit
}

func (m *StartupModel) mount(chat Model, resumed bool) {
	if _, available := m.host.(InteractivePickerHost); available {
		chat.handoffEnabled = true
		chat.rebuildCompletion()
	}
	chat.profile = m.config.mounted()
	chat.resumed = resumed
	m.generation++
	m.chat, m.phase = &chat, shellChat
	m.request, m.awaiting = PickerRequest{ID: m.request.ID}, false
	m.picker, m.draft = pickerModel{}, composer{}
	m.rewind = rewindPicker{}
	m.models = modelPicker{}
	m.creationTarget = chatScope{}
}

func (m *StartupModel) activateChat() tea.Cmd {
	next, resize := m.chat.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	chat := next.(Model)
	m.chat = &chat
	return scopeChatCommand(m.generation, tea.Batch(m.chat.Init(), resize))
}

func (m StartupModel) updateChat(message tea.Msg) (tea.Model, tea.Cmd) {
	chat, intent, cmd := m.chat.updateMounted(message, m.phase == shellChat)
	m.chat = &chat
	if chat.quitRequested {
		return m.stop(0, "")
	}
	if m.phase != shellRetiring && m.phase != shellCancelling && m.modelBlocked() {
		m.cancelNotice = "Session needs attention. Reopen /model after handling pending work."
		m.cancelModel()
	}
	if intent != nil {
		m.draft = intent.draft
		m.picker = pickerModel{config: m.config, source: intent.source, width: m.width, height: m.height}
		if intent.operation == PickerSelectModel {
			m.openModelPicker(*intent)
			return m, scopeChatCommand(m.generation, cmd)
		}
		m.phase = shellOpening
		if intent.operation.CreatesJournal() || intent.target.Valid() {
			m.phase = shellRecovering
		}
		if !m.submitPicker(PickerRequest{Operation: intent.operation, Source: intent.source, ThreadID: intent.target, Title: intent.title}) {
			if intent.operation.CreatesJournal() {
				m.returnFromCreation(PickerResult{Request: m.request}, "Session host is closing")
			} else {
				m.returnToChat(m.picker.failure, false)
			}
		}
	}
	return m, scopeChatCommand(m.generation, cmd)
}

type scopedChatMessage struct {
	generation uint64
	value      tea.Msg
}

// scopeChatCommand 在 Bubble Tea 展开批次之前绑定消息到发起它的聊天代次。
func scopeChatCommand(generation uint64, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		if message := cmd(); message != nil {
			return scopedChatMessage{generation: generation, value: message}
		}
		return nil
	}
}

func (m StartupModel) receiveChat(message scopedChatMessage) (tea.Model, tea.Cmd) {
	if m.chat == nil || message.generation != m.generation || m.phase == shellRetiring {
		return m, nil
	}
	switch value := message.value.(type) {
	case tea.BatchMsg:
		commands := make([]tea.Cmd, len(value))
		for i, cmd := range value {
			commands[i] = scopeChatCommand(m.generation, cmd)
		}
		return m, tea.Batch(commands...)
	case tea.QuitMsg:
		if m.phase == shellChat {
			return m.stop(0, "")
		}
	case eventStreamClosedMsg:
		if m.phase == shellChat && m.chat.hasPendingConfirmation() {
			return m.updateChat(value)
		}
		chat, _, _ := m.chat.updateMounted(value, false)
		m.chat = &chat
		if chat.history.mcpUncertain {
			return m.stop(1, "MCP outcome is uncertain. Verify effects before retrying.")
		}
		return m.stop(1, "Conversation control closed unexpectedly")
	default:
		return m.updateChat(value)
	}
	return m, nil
}
