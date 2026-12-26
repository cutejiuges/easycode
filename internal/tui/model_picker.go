package tui

import (
	"easycode/internal/domain"
	tea "github.com/charmbracelet/bubbletea"
)

type modelPage uint8

const (
	modelClosed modelPage = iota
	modelList
	modelTarget
	modelAuthorization
	modelSummaryCost
	modelSummaryReview
)

// modelPicker 只持有本次选择的展示值。授权依据与分支许可由宿主独占。
type modelPicker struct {
	page      modelPage
	index     int
	selection ModelSelection
	review    SummaryReview
	progress  SummaryProgress
	// 正文布局只在收到新候选或终端宽度变化时重建。
	summaryLines   []string
	lineWidth      int
	choice, scroll int
}

func (m *StartupModel) openModelPicker(intent chatHandoffIntent) {
	name := intent.profile
	if name == "" {
		name = m.config.Profile
	}
	for i, entry := range m.config.Profiles {
		if entry.Name != name {
			continue
		}
		m.models = modelPicker{page: modelList, index: i}
		m.phase = shellBrowsing
		if intent.profile != "" {
			m.prepareModel(entry.Name)
		}
		return
	}
	m.returnToChat("invalid_command: select an exact profile name from /model", false)
}

func (m *StartupModel) prepareModel(name string) {
	if !m.submitPicker(PickerRequest{Operation: PickerSelectModel, Source: m.picker.source, Profile: name}) {
		m.returnToChat(m.picker.failure, false)
		return
	}
	m.phase = shellOpening
	m.models.page = modelTarget
}

func (m *StartupModel) handleModelKey(key tea.KeyMsg) tea.Cmd {
	if key.Paste || key.Alt {
		return nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		m.cancelModel()
		return nil
	}
	p := &m.models
	if p.page == modelList {
		count, _ := m.modelListLayout()
		if count == 0 {
			return nil
		}
		if key.Type == tea.KeyEnter {
			name := m.config.Profiles[p.index].Name
			if name == m.config.Profile {
				m.finishHandoff()
				next, cmd := m.chat.openStatusPanel("/" + modelCommandName)
				chat := next.(Model)
				m.chat = &chat
				return scopeChatCommand(m.generation, cmd)
			}
			m.prepareModel(name)
			return nil
		}
		switch key.Type {
		case tea.KeyUp:
			p.index--
		case tea.KeyDown:
			p.index++
		case tea.KeyPgUp:
			p.index -= count
		case tea.KeyPgDown:
			p.index += count
		}
		p.index = max(0, min(p.index, len(m.config.Profiles)-1))
		return nil
	}
	if key.Type == tea.KeyEnter && p.choice == 0 {
		m.cancelModel()
		return nil
	}
	if m.presentation.shown.Load() != m.presentation.page {
		return nil
	}
	scroll, choice := p.scroll, p.choice
	op := p.decisionKey(key.Type, m.modelDialog())
	if p.scroll != scroll || choice != p.choice && p.summaryPage() {
		m.presentation.page++
	}
	if op == 0 {
		return nil
	}
	if !m.submitPicker(PickerRequest{Operation: op, Source: m.request.Source, ModelSelectionID: m.request.ID}) {
		m.cancelNotice = "Model selection expired. Reopen /model."
		m.cancelModel()
		return nil
	}
	if op.ModelStep() {
		m.phase = shellOpening
		switch op {
		case PickerReviewTransfer:
			p.page = modelAuthorization
		case PickerReviewSummary, PickerGenerateSummary:
			p.page = modelSummaryCost
			p.clearSummary()
		}
	} else {
		m.phase = shellRecovering
		p.clearSummary()
	}
	return nil
}

// cancelModel 在只读列表直接返回，已开始准备时必须等待宿主释放候选和许可。
func (m *StartupModel) cancelModel() {
	m.models.choice = 0
	if m.models.page == modelList {
		m.returnToChat(m.modelNotice(m.cancelNotice), false)
		return
	}
	m.cancelResume()
}

func (m StartupModel) modelNotice(reason string) string {
	kept := "Kept " + m.config.Profile + "."
	if reason == "" {
		reason = kept
	} else if m.phase == shellCancelling {
		reason = kept + " " + reason
	} else {
		reason += " · " + kept
	}
	if m.models.page == modelAuthorization || m.models.summaryPage() || m.request.Operation.CreatesJournal() {
		reason += " Stopped background work will not restart."
	}
	return reason
}

// acceptModelSelection 只在对应的准备页展示本次结果。进入审阅不能替换目标。
func (m *StartupModel) acceptModelSelection(result PickerResult) {
	s := result.Selection
	if m.models.summaryPage() {
		if !m.acceptSummaryPage(result) {
			m.cancelNotice = "Summary selection expired. Reopen /model."
			m.cancelModel()
			return
		}
	} else if m.models.page == modelAuthorization {
		original := s
		original.SourceSeq, original.TargetThread = 0, ""
		if original != m.models.selection || !s.MayTransfer || !s.TargetThread.Valid() || s.TargetThread == m.request.Source || s.SourceSeq == 0 {
			m.cancelNotice = "History transfer expired. Reopen /model."
			m.cancelModel()
			return
		}
	} else if s.MaySummarize && s.MayTransfer || s.Target.Name != m.request.Profile || s.Origin == "" || s.SourceOrigin == "" {
		m.cancelNotice = "Model selection is no longer available"
		m.cancelModel()
		return
	}
	m.models.selection = s
	m.layoutSummary()
	m.models.resetDecision()
	m.presentation.page++
	m.phase = shellBrowsing
}

func (p *modelPicker) resetDecision() {
	p.choice, p.scroll = 0, 0
}

func (p modelPicker) targetMatches(result PickerResult) bool {
	if result.Request.ModelSelectionID == 0 {
		return true
	}
	if result.Request.Operation == PickerBranch && result.CreatedThreadID != p.selection.TargetThread {
		return false
	}
	if result.Stage != PickerActivated {
		return true
	}
	cfg := result.ActivatedConfig
	return cfg != nil && cfg.Profile == p.selection.Target.Name
}

func (m StartupModel) modelDialog() modelDialog {
	if m.models.summaryPage() {
		return m.summaryDialog()
	}
	return m.models.dialog(m.config, m.request.Source, m.width, m.height)
}

// modelDialog 的内容与按键共用一个行预算。仅允许逐行或逐页滚动，不提供跳至末尾。
type modelDialog struct {
	body, actions []string
	hint          string
	rows          int
}

func (d modelDialog) complete(scroll int) bool {
	return d.rows > 0 && scroll+d.rows >= len(d.body)
}

func (p *modelPicker) decisionKey(key tea.KeyType, d modelDialog) PickerOperation {
	if d.rows <= 0 {
		return 0
	}
	if key == tea.KeyPgUp || key == tea.KeyPgDown || key == tea.KeyUp || key == tea.KeyDown {
		if p.summaryPage() || p.page == modelAuthorization || key == tea.KeyPgUp || key == tea.KeyPgDown || len(d.body) > d.rows {
			p.scroll = scrollLines(key, p.scroll, len(d.body), d.rows)
			p.choice = 0
			return 0
		}
	}
	if !d.complete(p.scroll) {
		return 0
	}
	next := key == tea.KeyTab || p.page == modelTarget && key == tea.KeyDown
	previous := p.page == modelTarget && (key == tea.KeyShiftTab || key == tea.KeyUp)
	switch {
	case next:
		p.choice = (p.choice + 1) % len(d.actions)
	case previous:
		p.choice = (p.choice + len(d.actions) - 1) % len(d.actions)
	case key == tea.KeyEnter && p.choice != 0:
		switch p.page {
		case modelAuthorization, modelSummaryReview:
			return PickerBranch
		case modelSummaryCost:
			return PickerGenerateSummary
		}
		if p.choice == 1 {
			return PickerFresh
		}
		if p.selection.MaySummarize {
			return PickerReviewSummary
		}
		return PickerReviewTransfer
	}
	return 0
}

// profileRecovery 区分同一进程内恢复和独立启动。未知来源不代入任何推测的配置名。
func (p mountedProfile) profileRecovery(id domain.ThreadID, exact bool) string {
	command := "easycode"
	if p.explicit {
		command += " --config <PATH>"
	}
	if p.name != "" {
		if exact {
			command += " --profile " + p.name
		} else {
			command += " --profile <profile>"
		}
	}
	command += " --resume " + string(id)
	if p.explicit || !exact && p.name != "" {
		command += " (replace placeholders with the original configuration)"
	}
	if p.name == "" {
		command += " (use the original environment)"
	}
	return command
}

// modelBlocked 在聊天失去键盘焦点期间也观察源实例。先清理候选，再让源处理回执。
func (m StartupModel) modelBlocked() bool {
	if m.models.page == modelClosed {
		return false
	}
	// 来源会话可以在后台接收已接纳的只读快照，只有需要用户处理的交互才能抢占选择器。
	switch m.chat.focus() {
	case focusComposer, focusContext, focusCache:
		return m.chat.handoffBusy()
	default:
		return true
	}
}
