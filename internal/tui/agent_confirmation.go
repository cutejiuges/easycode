package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// agentSelection 关联可见页和本次挂载。任务序号及摘要只用于显示。
type agentSelection struct {
	background  protocol.BackgroundTarget
	target      protocol.ForegroundTarget
	cursor      protocol.TranscriptCursor
	mount, page uint64
	source      protocol.TranscriptBodySource
	row         int
}

type agentFrame struct {
	selection     agentSelection
	confirm, stop bool
	scroll        int
}

type agentPanel struct {
	mount, sequence   uint64
	enabled, disabled bool
	shown             agentFrame
	confirm           agentSelection
	stop              bool
	scroll            int
}

func (v *agentPanel) dismiss() {
	v.confirm = agentSelection{}
	v.stop = false
	v.scroll = 0
}

// selectedAgent 在排版和按键两处核对同一个可见调用。仅持久化准入不能授予控制权。
func (m *Model) selectedAgent() agentSelection {
	h, v := &m.history, &m.agents
	b := &h.browser
	if !v.enabled || v.disabled || m.focus() != focusTranscript || m.width < 36 || m.height < 6 || m.turnStop != nil ||
		!m.scope.valid() || m.outputs == nil || m.operations == nil ||
		b.thread != m.scope.threadID || b.queries == nil || b.loading || b.errorText != "" || b.waitingForEntry ||
		b.selected < 0 || b.selected >= len(b.items) {
		return agentSelection{}
	}
	item := b.items[b.selected]
	call := item.Activity
	if item.Kind != domain.TranscriptCall || call.Tool != protocol.ToolAgent || !item.Cursor.Valid() {
		return agentSelection{}
	}
	selection := agentSelection{cursor: item.Cursor, mount: v.mount, page: b.generation, row: b.selected - b.listTop}
	panel := &m.background
	if a := panel.update.Current; a != nil && a.Target.Invocation == call.InvocationID && (a.Phase != protocol.BackgroundAgentOffered || panel.pending != "") {
		t, p := a.Target, item.Agent
		if !panel.accepted || panel.pending != "" || a.Phase != protocol.BackgroundAgentRunning || m.commands.blurred || t.Session != m.scope.sessionID || t.Thread != b.thread || t.Turn != item.TurnID || string(a.Role) != call.Target || p == nil || p.HistoryOnly || p.Started != t.Started || p.Receipt != t.Receipt || p.Finished != 0 || call.Status != "backgrounded" {
			return agentSelection{}
		}
		selection.background = t
	} else {
		if _, ok := m.session.(foregroundSession); !ok || m.scope != m.activeTurnScope || !m.activeTurnID.Valid() || item.TurnID != m.activeTurnID || hasToolResult(call) {
			return agentSelection{}
		}
		live := h.toolActivities[call.InvocationID]
		if live.agent == nil || live.activity.Status != "running" || live.activity.Target != call.Target || live.agent.request != "" {
			return agentSelection{}
		}
		target := live.agent.target
		if target.Session != m.scope.sessionID || target.Parent != b.thread || target.Turn != item.TurnID || target.Child != live.activity.AgentChild ||
			call.AgentChild != "" && call.AgentChild != target.Child {
			return agentSelection{}
		}
		line := h.transcript[h.toolItems[call.InvocationID]]
		if line.agentNumber == 0 || !line.agentStop.eligible() {
			return agentSelection{}
		}
		selection.target = target
	}
	if b.detail {
		if b.stream != "" || b.source != protocol.TranscriptInput && b.source != protocol.TranscriptResult {
			return agentSelection{}
		}
		if !b.pendingResult() && (b.page == nil || !b.matchesDetail(b.page.key) || b.page.stale || b.page.unavailable) {
			return agentSelection{}
		}
		selection.source = b.source
		selection.row = h.detailScroll
	} else if b.listDirty || selection.row < 0 || selection.row >= b.listHeight(m.height, false) {
		return agentSelection{}
	}
	return selection
}

func (m *Model) agentFrame() agentFrame {
	s := m.selectedAgent()
	if s == (agentSelection{}) {
		return agentFrame{}
	}
	v := m.agents
	return agentFrame{selection: s, confirm: v.confirm == s, stop: v.stop, scroll: v.scroll}
}

func (m *Model) confirmedAgent() (protocol.ToolActivityPayload, string) {
	s := m.agents.confirm
	if s.background.Child != "" {
		a := m.history.browser.items[m.history.browser.selected].Activity
		return a, domain.AgentReference(s.background.Started) + " " + a.Target
	}
	id := s.target.Invocation
	a := m.history.toolActivities[id].activity
	return a, agentLabel(a.Target, m.history.agentNumber(id))
}

func (m *Model) agentSummary() []string {
	a, _ := m.confirmedAgent()
	return wrapApprovalDiff(commandDisplayText(a.Summary), m.width-2)
}

func (m *Model) renderAgentConfirmation() string {
	v := m.agents
	_, label := m.confirmedAgent()
	lines := []string{"Stop " + label + "?"}
	summary := m.agentSummary()
	end := min(len(summary), v.scroll+m.height-4)
	lines = append(lines, summary[v.scroll:end]...)
	lines = append(lines, "Only this agent gets a stop request.", stopChoices("agent", v.stop), "←/→ choose · Enter · ↑/↓ read · Esc")
	return strings.Join(lines, "\n")
}

func agentStopKey(k tea.KeyMsg) bool {
	return k.Type == tea.KeyRunes && !k.Alt && !k.Paste && len(k.Runes) == 1 && k.Runes[0] == 'x'
}

func (m *Model) agentKey(key tea.KeyMsg) tea.Cmd {
	v := &m.agents
	frame := m.agentFrame()
	if key.Paste {
		v.stop = false
		return nil
	}
	if key.Alt {
		return nil
	}
	if v.confirm == (agentSelection{}) {
		if agentStopKey(key) && frame.selection != (agentSelection{}) && v.shown == frame {
			v.confirm = frame.selection
		}
		return nil
	}
	if key.Type == tea.KeyEsc {
		v.dismiss()
		return nil
	}
	// 两次按键之间可能尚未写屏，撤销停止意图仍应立即生效。
	if key.Type == tea.KeyLeft {
		v.stop = false
		return nil
	}
	if !frame.confirm || frame != v.shown {
		return nil
	}
	switch key.Type {
	case tea.KeyRight:
		v.stop = true
	case tea.KeyEnter:
		if v.stop {
			if frame.selection.background.Child != "" {
				return m.sendAgentControl(frame.selection.background, true)
			}
			return m.submitAgentStop(frame.selection.target)
		}
		v.dismiss()
	case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
		delta := 1
		if key.Type == tea.KeyPgUp || key.Type == tea.KeyPgDown {
			delta = m.height - 4
		}
		if key.Type == tea.KeyPgUp || key.Type == tea.KeyUp {
			delta = -delta
		}
		v.scroll = max(0, min(v.scroll+delta, len(m.agentSummary())-(m.height-4)))
	}
	return nil
}

// 切走确认后，写完新画面之前不将旧按键交给下层。
func obsoleteAgentKey(k tea.KeyMsg) bool {
	switch k.Type {
	case tea.KeyLeft, tea.KeyRight, tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown, tea.KeyEnter, tea.KeyEsc:
		return true
	}
	return agentStopKey(k)
}
