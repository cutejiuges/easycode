package tui

import (
	"strconv"
	"sync/atomic"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/protocol"
)

// 屏幕坐标从零开始，行区间不含下界之后的首个不可见行。
type screenArea struct{ left, top, right, bottom int }

func (a screenArea) contains(x, y int) bool {
	return x >= a.left && x < a.right && y >= a.top && y < a.bottom
}

type terminalGeometry struct {
	agentOffer            protocol.BackgroundTarget
	agentNotice           *agentNotice
	command               commandFrame
	agent                 agentFrame
	scope                 chatScope
	width, height         int
	focus                 chatFocus
	body                  screenArea
	latest, question      screenArea
	prompt                protocol.TranscriptCursor
	detail                bool
	approvalPage          uint64
	searchRevision        uint64
	searchSelectable      bool
	foldRevision          uint64
	foldFirst, foldMarker int
	controls              bool
	blurred               bool
}

type terminalFrame struct {
	terminalGeometry
	epoch, serial, stableSince uint64
	x, y                       int
	caret                      bool
}

type terminalExchange struct {
	planned, shown atomic.Pointer[terminalFrame]
}

type terminalState struct {
	mouse             mouseMode
	exchange          *terminalExchange
	frame             terminalFrame
	measured, blurred bool
	leavingAgent      bool
	leavingSearch     bool
}

// WithTerminalFrames 只在交互终端装配。初始尺寸只供估排。
func (m StartupModel) WithTerminalFrames(mouse bool) StartupModel {
	m.terminal.mouse.supported = mouse
	m.terminal.exchange = &terminalExchange{}
	return m
}

const chatFramePrefix = "\x1b_easycode:chat:"

func (t terminalState) stamp() string {
	if t.exchange == nil || !t.measured || t.frame.serial == 0 {
		return ""
	}
	return chatFramePrefix + strconv.FormatUint(t.frame.serial, 10) + modelPageEnd
}

// 连续翻页可能合并到一次终端写入。只有写完的相邻页才扩展已阅范围。
func (m *Model) markApprovalPage(f approvalFrame) {
	if f.review != "" {
		b := &m.mcp
		if b.scroll <= b.seen {
			b.seen = max(b.seen, b.scroll+m.mcpReviewHeight())
		}
		return
	}
	o := f.owner
	if !f.full && o.request.MCP == nil {
		return
	}
	p := m.approvalPanel()
	if p.disabled {
		return
	}
	end := p.scroll + p.area.bottom - p.area.top
	if f.full && p.scroll <= o.exec.pathSeen {
		o.exec.pathSeen = max(o.exec.pathSeen, min(o.exec.pathLines, end))
	} else if o.request.MCP != nil && p.scroll <= o.seen {
		o.seen = max(o.seen, end)
	}
}

// Update 在所有局部按键、异步回执及换绑路径汇合后发布不可变布局。
func (m StartupModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.chat != nil {
		chat := *m.chat
		m.chat = &chat
	}
	if m.blockSearchKey(msg) {
		return m, nil
	}
	if m.terminal.leavingAgent {
		t := &m.terminal
		if shown := t.exchange.shown.Load(); shown != nil && shown.epoch == t.frame.epoch && !shown.blurred && !shown.agent.confirm {
			t.leavingAgent = false
		} else if k, ok := msg.(tea.KeyMsg); ok && obsoleteAgentKey(k) {
			return m, nil
		}
	}
	before := m.approvalFrame()
	if before.active() {
		shown := m.terminal.measured && !m.terminal.blurred && m.presentation.page != 0 && m.presentation.shown.Load() == m.presentation.page
		if shown {
			m.chat.markApprovalPage(before)
		}
		if key, ok := msg.(tea.KeyMsg); ok && key.Type == tea.KeyEnter && !key.Paste && !shown && !before.submitted {
			if before.review != "" {
				m.chat.mcp.notice = "Wait for selection · Enter"
			} else {
				before.owner.note = "Wait for selection · Enter"
			}
			m.presentation.page++
			if m.terminal.exchange != nil {
				m.planFrame(false)
			}
			return m, nil
		}
	}
	t := &m.terminal
	reset := false
	var extra tea.Cmd
	switch v := msg.(type) {
	case mouseSwitched:
		t.mouse.enabled = bool(v)
		t.mouse.switching = false
	case tea.MouseMsg:
		if t.exchange == nil || !m.acceptPointer(v) {
			return m, nil
		}
	case tea.KeyMsg:
		if !v.Paste && !v.Alt && v.Type == tea.KeyCtrlCloseBracket && t.mouse.supported {
			if !m.canToggleMouse() || !t.measured {
				return m, nil
			}
			t.mouse.paused = !t.mouse.paused
			t.mouse.press = nil
		}
	case tea.WindowSizeMsg:
		t.measured = v.Width > 0 && v.Height > 0
		reset = true
	case tea.FocusMsg:
		t.blurred = false
	case tea.BlurMsg:
		t.blurred = true
	case tea.ResumeMsg:
		t.measured = false
		t.blurred = false
		reset = true
		extra = tea.WindowSize()
	}
	if chat := m.chat; chat != nil {
		v := &chat.commands
		v.shown = commandFrame{}
		chat.agents.shown = agentFrame{}
		chat.background.shown = protocol.BackgroundTarget{}
		v.blurred = t.blurred || m.phase != shellChat
		if reset || v.blurred {
			v.confirm, v.stop = false, false
			chat.agents.dismiss()
			chat.mcp.yes = false
			if o := chat.approval; o != nil && o.request.MCP != nil {
				o.selected = 1
			}
		}
		if t.exchange != nil && t.measured && !t.blurred && !reset && m.phase == shellChat {
			if shown := t.exchange.shown.Load(); shown != nil && shown.epoch == t.frame.epoch && shown.scope == chat.scope {
				v.shown = shown.command
				chat.agents.shown = shown.agent
				chat.background.shown = shown.agentOffer
			}
		}
	}
	next, cmd := m.update(msg)
	updated := next.(StartupModel)
	after := updated.approvalFrame()
	if after.active() && (reset || before != after || updated.presentation.page == 0) {
		updated.presentation.page++
	}
	if updated.terminal.exchange == nil {
		return updated, cmd
	}
	if m.chat != nil && m.chat.focus() == focusPromptSearch && updated.chat != nil && updated.chat.focus() == focusComposer {
		updated.terminal.leavingSearch = true
	}
	updated.planFrame(reset)
	// 已经展示的通知被面板或裁剪取代后结束，不能在原倒计时内重新弹出。
	if chat := updated.chat; chat != nil && updated.terminal.frame.agentNotice == nil && chat.background.finishNotice() {
		cmd = tea.Batch(cmd, scopeChatCommand(updated.generation, chat.scheduleAgents()))
	}
	mode := updated.mouseCommand()
	return updated, tea.Batch(cmd, extra, mode)
}

func (m *StartupModel) planFrame(reset bool) {
	t := &m.terminal
	last := t.frame
	frame := terminalFrame{serial: last.serial + 1, epoch: last.epoch}
	if m.phase == shellChat && m.chat != nil && t.measured && !m.closing {
		chat := *m.chat
		chat.mouseSupported = t.mouse.supported && t.measured
		chat.mouseEnabled = chat.mouseSupported && !t.mouse.paused
		m.chat = &chat
		c := m.chat
		c.agents.enabled = !t.blurred
		if c.agents.confirm != (agentSelection{}) && c.agents.confirm != c.selectedAgent() {
			c.agents.dismiss()
		}
		frame.terminalGeometry = terminalGeometry{width: m.width, height: m.height, scope: c.scope, focus: c.focus(), blurred: t.blurred}
		if frame.focus == focusPromptSearch {
			p := c.promptLayout()
			frame.searchRevision = p.search.revision
			frame.searchSelectable = p.selectable
			frame.caret = p.editable && !t.blurred
			frame.x, frame.y = p.caretX, p.caretY
		}
		if frame.focus == focusComposer {
			layout := c.auxiliaryLayout(c.editor.candidateRows())
			frame.agentOffer, frame.agentNotice = layout.agentOffer, layout.agentNotice
			if layout.offer {
				frame.command = commandFrame{target: c.commands.update.Current.Target}
			}
			frame.body = layout.body
			start, end := c.history.reading.visibleRange(len(c.history.markdown.lines), layout.transcriptRows)
			frame.body.bottom = frame.body.top + end - start
			if len(c.visibleFolds(layout)) != 0 {
				frame.foldFirst, frame.foldMarker, frame.foldRevision = start, layout.marker, c.history.folds.revision
			}
			if layout.marker >= 0 {
				frame.body.bottom++
			}
			frame.latest, frame.question, frame.prompt = layout.latest, layout.question, layout.prompt
			frame.controls = c.editor.candidateRows() == 0 && c.help.surface != helpShortcuts && c.workMode.pending == nil
			frame.caret = c.chatComposerEditable() && !t.blurred && m.width >= 4 && m.height > 1
			frame.x, frame.y = layout.caretX, layout.caretY
			screen := screenArea{0, 0, m.width, m.height}
			frame.caret = frame.caret && screen.contains(frame.x, frame.y)
		}
		if frame.focus == focusCommands && c.commands.canStop(c.width, c.height) {
			frame.command = commandFrame{target: c.commands.update.Current.Target, panel: true, confirm: c.commands.confirm, stop: c.commands.stop}
		}
		if frame.focus == focusApproval {
			p := c.approvalPanel()
			frame.approvalPage = m.presentation.page
			frame.body = p.area
			frame.controls = !p.disabled && !c.approval.editing && !c.approval.submitted && p.count > p.area.bottom-p.area.top
		}
		if frame.focus == focusTranscript {
			frame.agent = c.agentFrame()
			frame.controls = !frame.agent.confirm
			frame.detail = c.history.browser.detail
			frame.body = c.history.detailArea(m.width, m.height, c.turnStop != nil)
		}
	}
	if last.agent.confirm && !frame.agent.confirm {
		t.leavingAgent = true
	}
	if reset || frame.terminalGeometry != last.terminalGeometry {
		frame.epoch++
		t.mouse.press = nil
	}
	// 渲染器可以合并连续的流式刷新。只在绘制位置与命中区域连续相同时复用描述。
	frame.stableSince = frame.serial
	if frame.epoch == last.epoch && frame.caret == last.caret && frame.x == last.x && frame.y == last.y && last.stableSince != 0 {
		frame.stableSince = last.stableSince
	}
	t.frame = frame
	if frame.width > 0 {
		t.exchange.planned.Store(&frame)
	} else {
		t.exchange.planned.Store(nil)
	}
}
