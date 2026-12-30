package tui

import (
	"context"
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func TestForegroundAgentRow(t *testing.T) {
	var m Model
	turn, _ := domain.GenerateTurnID()
	parent, _ := domain.GenerateThreadID()
	child, _ := domain.GenerateThreadID()
	session, _ := domain.GenerateSessionID()
	id := string(turn)
	m.activeTurnID = turn
	m.scope = chatScope{sessionID: session, threadID: parent}
	bind := func(e protocol.Event, err error) protocol.Event {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		e.SessionID, e.ThreadID, e.TurnID = session, parent, turn
		return e
	}
	activity := protocol.ToolActivityPayload{Tool: protocol.ToolAgent, Target: "Review", Summary: strings.Repeat("审阅", 72), InvocationID: id, Status: "running", AgentChild: child}
	if _, msg := m.applyTool(bind(protocol.NewToolStarted(activity))); msg != "" {
		t.Fatal(msg)
	}
	p := protocol.AgentProgress{InvocationID: id, Child: child, Role: domain.Review, Sequence: 6, Phase: "sampling", Stats: domain.AgentStats{Millis: 1400}}
	m.applyAgentProgress(bind(protocol.NewAgentProgress(p)))
	p.Sequence, p.Stats.Millis = 5, 100
	m.applyAgentProgress(bind(protocol.NewAgentProgress(p)))
	p.Sequence = 7
	old := bind(protocol.NewAgentProgress(p))
	old.TurnID, _ = domain.GenerateTurnID()
	m.applyAgentProgress(old)
	expectedRows := 1
	row := func() string {
		rows := m.history.transcript
		if len(rows) != expectedRows {
			t.Fatal("progress added rows")
		}
		lines := toolHeader(rows[:1], 36, false, false)
		for _, line := range lines {
			if ansi.StringWidth(line) > 36 {
				t.Fatal("row overflow")
			}
		}
		return strings.Join(lines, " ")
	}
	if s := row(); !strings.Contains(s, "Review(") || !strings.Contains(s, "1.4s") {
		t.Fatal(s)
	}
	peer := activity
	other, _ := domain.GenerateTurnID()
	peer.InvocationID = string(other)
	peer.AgentChild, _ = domain.GenerateThreadID()
	if _, msg := m.applyTool(bind(protocol.NewToolStarted(peer))); msg != "" {
		t.Fatal(msg)
	}
	wait := protocol.AgentProgress{InvocationID: peer.InvocationID, Child: peer.AgentChild, Role: domain.Review, Sequence: 7, Phase: "awaiting_delivery", Stats: domain.AgentStats{Millis: 2300}}
	target := m.history.toolActivities[peer.InvocationID].agent
	target.request = "stop"
	m.history.transcript[1].agentStop = agentSubmitting
	m.applyAgentProgress(bind(protocol.NewAgentProgress(wait)))
	command, _ := protocol.NewStopForegroundSubagentCommand(target.request, target.target)
	rejected, _ := protocol.NewRejectedCommandResult(command, protocol.ControlErrorSessionFailed)
	if !m.agentStopResult(rejected) || !m.agents.disabled {
		t.Error("early wait hid parent failure")
	}
	wait.Stats.Millis = 8000
	m.applyAgentProgress(bind(protocol.NewAgentProgress(wait)))
	peerItem := transcriptDetailItem{}
	peerItem.Activity = peer
	if title := m.history.transcriptToolTitle(peerItem); !strings.Contains(title, "Waiting to deliver · 2 agents") || m.history.transcript[1].activity.AgentStats.Millis != 2300 {
		t.Fatal(title)
	}
	unknown := domain.UnknownUsageMetric()
	u, _ := domain.NewSampleUsage(unknown, unknown, unknown, unknown, unknown)
	fields := u.Fields()
	activity.AgentChild, activity.Status, activity.Code, activity.Truncated = "", "success", "ok", true
	activity.AgentStats = &domain.AgentStats{Samples: 1, Usage: &fields, Reads: domain.AgentReads{Grep: 2}}
	m.history.observeAgentResult(protocol.TranscriptListItem{Activity: activity, TurnID: turn})
	if !strings.Contains(m.history.transcriptToolTitle(peerItem), "Awaiting result") {
		t.Fatal("waiting reason survived confirmed result page")
	}
	if _, msg := m.applyTool(bind(protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: activity, ResultPreview: "Private preview"}))); msg != "" {
		t.Fatal(msg)
	}
	m.applyAgentProgress(bind(protocol.NewAgentProgress(p)))
	expectedRows = 2
	wait.Sequence++
	m.applyAgentProgress(bind(protocol.NewAgentProgress(wait)))
	if m.history.transcript[1].agentPhase != "" || strings.Contains(m.history.transcriptToolTitle(peerItem), "2 agents") || !strings.Contains(m.history.transcriptToolTitle(peerItem), "Awaiting result") {
		t.Fatal("expired wait")
	}
	if s := row(); !strings.Contains(s, "truncated") || !strings.Contains(s, "2 Grep") || !strings.Contains(s, "tokens unknown") {
		t.Fatal(s)
	}
	narrow := strings.Join(toolHeader(m.history.transcript, 34, true, false), "\n")
	if !strings.Contains(narrow, "Ctrl+O") || !strings.Contains(narrow, "tokens unknown") {
		t.Fatal(narrow)
	}
	m.history.browser = transcriptBrowser{detail: true, source: protocol.TranscriptResult, items: []transcriptDetailItem{{}}}
	item := &m.history.browser.items[0]
	item.Kind, item.Activity, item.Preview = domain.TranscriptCall, activity, "Frozen preview"
	detail := m.history.renderTranscriptBrowser(40, 13, false, false)
	if !strings.Contains(detail, "2 Grep") || !strings.Contains(detail, "tokens unknown") || !strings.Contains(detail, "Frozen preview") {
		t.Fatal(detail)
	}
}

type stopAgentFixture struct {
	*fakeChatSession
	sent []protocol.Command
}

func (s *stopAgentFixture) ControlCommand(_ context.Context, c protocol.Command) (protocol.CommandResult, error) {
	s.sent = append(s.sent, c)
	return protocol.NewAcceptedCommandResult(c, protocol.CommandDispositionStopping)
}

func (s *stopAgentFixture) StopForegroundSubagent(_ context.Context, id protocol.RequestID, target protocol.ForegroundTarget) (protocol.CommandResult, error) {
	command, err := protocol.NewStopForegroundSubagentCommand(id, target)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	s.sent = append(s.sent, command)
	if len(s.sent) == 1 {
		return protocol.NewRejectedCommandResult(command, protocol.ControlErrorSubagentMismatch)
	}
	return protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionStopping)
}

func TestForegroundStopPaintAndDelivery(t *testing.T) {
	host := &stopAgentFixture{fakeChatSession: &fakeChatSession{}}
	s, _ := domain.GenerateSessionID()
	parent, _ := domain.GenerateThreadID()
	turn, _ := domain.GenerateTurnID()
	chat := NewModel(testOperations{t.Context()}, "test", host).WithTaskProgressScope(s, parent).WithTranscriptQueries(parent, snapshotTranscriptQueries{})
	chat.activeTurnID, chat.activeTurnScope, chat.state = turn, chat.scope, stateStreaming
	chat.editor.composer = composerWithText(t, "stay")
	chat.history.detailOpen = true
	var targets []protocol.ForegroundTarget
	start := func(suffix string) {
		t.Helper()
		call, err := tool.NewAgentReadyCall("call", tool.AgentInput{Role: domain.Explore, Prompt: suffix, Description: strings.Repeat("a", 255) + suffix})
		if err != nil {
			t.Fatal(err)
		}
		id, _ := tool.GenerateInvocationID()
		inv, _ := tool.NewInvocation(id, call)
		a := tool.ProjectActivity(inv)
		if len([]rune(a.Summary)) != 160 || !strings.HasSuffix(a.Summary, "…") {
			t.Fatal(a.Summary)
		}
		a.Status = "running"
		a.AgentChild, _ = domain.GenerateThreadID()
		e, err := protocol.NewToolStarted(a)
		if err != nil {
			t.Fatal(err)
		}
		e.TurnID, e.ThreadID, e.SessionID = turn, parent, s
		if _, msg := chat.applyTool(e); msg != "" {
			t.Fatal(msg)
		}
		targets = append(targets, chat.history.toolActivities[string(id)].agent.target)
		a.Status, a.AgentChild = "waiting", ""
		item := protocol.TranscriptListItem{Kind: domain.TranscriptCall, Cursor: protocol.TranscriptCursor{Sequence: uint64(len(targets))}, Activity: a, ExecutionAdmitted: true, TurnID: turn}
		b := &chat.history.browser
		b.items = append(detailItems([]protocol.TranscriptListItem{item}), b.items...)
	}
	start("A")
	// 同一任务先检查可见交接，再从父空闲、无实时行的独立挂载核对后台单停。
	t.Run("background", func(t *testing.T) {
		view := chat
		sink := &stopAgentFixture{fakeChatSession: &fakeChatSession{}}
		view.session = sink
		view.editor.composer = composerWithText(t, "")
		view.history.detailOpen = false
		target := protocol.BackgroundTarget{Activation: "watching", Session: s, Thread: parent, Turn: turn, Child: targets[0].Child, Invocation: targets[0].Invocation, Started: 3}
		current := &protocol.BackgroundAgentActivity{Target: target, Phase: protocol.BackgroundAgentOffered, Role: domain.Explore}
		view.background = backgroundPanel{accepted: true, watch: "watch", update: protocol.BackgroundAgentUpdatePayload{Activation: target.Activation, Revision: 1, Current: current}}
		shell, _ := resumeTestShell(view)
		shell = shell.WithTerminalFrames(true)
		size := tea.WindowSizeMsg{Width: 72, Height: 14}
		shell = pickerUpdate(shell, size)
		paint := func() string {
			v := shell.View()
			if _, err := shell.ModelPageOutput(io.Discard).Write([]byte(v)); err != nil {
				t.Fatal(err)
			}
			return v
		}
		if v := paint(); !strings.Contains(v, "Ctrl+B to run") {
			t.Fatal(v)
		}
		shell = resumeType(shell, " ")
		if strings.Contains(paint(), "Ctrl+B to run") {
			t.Fatal("offered with draft")
		}
		shell = pickerKey(shell, tea.KeyBackspace)
		shell = pickerKey(shell, tea.KeyCtrlB)
		if shell.chat.background.pending != "" {
			t.Fatal("accepted unpainted handoff")
		}
		paint()
		shell = pickerKey(shell, tea.KeyCtrlB)
		if shell.chat.background.pending == "" {
			t.Fatal("lost handoff")
		}
		// 只留下列表回执与本次挂载的已配对目标。之前的前台控制无权参与。
		target.Receipt = 4
		item := chat.history.browser.items[0].TranscriptListItem
		item.Activity.Status, item.Activity.Code = "backgrounded", "subagent_backgrounded"
		item.Agent = &protocol.AgentHistory{Started: 3, Receipt: 4}
		// 两份结算被同一更新合并，已交付项和未交付项都须等真实显示。
		t.Run("notices", func(t *testing.T) {
			ui := *shell.chat
			ui.background = backgroundPanel{accepted: true, watch: "notices", update: protocol.BackgroundAgentUpdatePayload{Finished: 12}}
			ui.history = transcriptState{}
			for _, seq := range []uint64{5, 12} {
				row := item
				row.Agent = &protocol.AgentHistory{Started: seq - 2, Receipt: seq - 1, Finished: seq, Status: "cancelled", Code: "subagent_cancelled", Stats: &domain.AgentStats{}}
				if seq == 5 {
					row.Agent.Delivered = 6
				}
				if err := row.Validate(); err != nil {
					t.Fatal(err)
				}
				ui.background.request = &operationHandle{}
				ui = updateModel(t, ui, agentResultReply{handle: ui.background.request, item: row})
				tick := ui.background.notice
				if !ui.background.timing || tick.sequence != seq {
					t.Fatal("notice missing", ui.View())
				}
				ui = updateModel(t, ui, tick)
				if ui.background.cursor >= seq || ui.background.notice == nil {
					t.Fatal("unpainted notice consumed")
				}
				// 同一次遮挡在首帧写完前后含义不同。仅已写出的通知不能在倒计时内再次出现。
				window := shell
				window.chat = &ui
				narrow := tea.WindowSizeMsg{Width: 16, Height: 8}
				window = pickerUpdate(pickerUpdate(window, narrow), size)
				if window.terminal.frame.agentNotice != tick {
					t.Fatal("lost obscured notice before first paint")
				}
				if _, err := window.ModelPageOutput(io.Discard).Write([]byte(window.View())); err != nil {
					t.Fatal(err)
				}
				window = pickerUpdate(pickerUpdate(window, narrow), size)
				if window.terminal.frame.agentNotice == tick || strings.Contains(window.View(), tick.line) {
					t.Fatal("painted notice reappeared before expiry")
				}
				ui = updateModel(t, *window.chat, tick)
				if ui.background.cursor != seq || ui.background.notice != nil {
					t.Fatal("notice replayed")
				}
			}
		})
		shell.chat.history.browser.items = detailItems([]protocol.TranscriptListItem{item})
		shell.chat.history.detailOpen = true
		shell.chat.history.toolActivities = nil
		shell.chat.history.toolItems = nil
		shell.chat.activeTurnID = ""
		shell.chat.background.pending = ""
		shell.chat.background.update.Current = &protocol.BackgroundAgentActivity{Target: target, Role: domain.Explore, Phase: protocol.BackgroundAgentRunning}
		shell = pickerUpdate(shell, size)
		if v := paint(); !strings.Contains(v, "A3 Explore") || !strings.Contains(v, "x stop agent") {
			t.Fatal(v)
		}
		shell = resumeType(shell, "x")
		if !strings.Contains(paint(), "Keep running") {
			t.Fatal("unsafe default")
		}
		shell = pickerKey(shell, tea.KeyRight)
		shell = pickerKey(shell, tea.KeyEnter)
		if shell.chat.background.pending != "" {
			t.Fatal("unpainted choice")
		}
		paint()
		next, cmd := shell.Update(tea.KeyMsg{Type: tea.KeyEnter})
		shell = next.(StartupModel)
		if cmd == nil || cmd() != nil || len(sink.sent) != 1 || sink.sent[0].Kind() != protocol.CommandStopBackgroundAgent || sink.sent[0].BackgroundTarget() != target || shell.chat.background.pending == "" {
			t.Fatal("invalid background stop")
		}
	})
	start("B")
	m, _ := resumeTestShell(chat)
	m = m.WithTerminalFrames(true)
	size := tea.WindowSizeMsg{Width: 40, Height: 12}
	m = pickerUpdate(m, size)
	paint := func() string {
		t.Helper()
		v := m.View()
		if _, err := m.ModelPageOutput(io.Discard).Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
		return v
	}
	key := func(k tea.KeyType) { m = pickerKey(m, k) }
	x := func() { m = resumeType(m, "x") }
	if v := paint(); !strings.Contains(v, "x stop agent") || !strings.Contains(v, "> #2 Explore") {
		t.Fatal(v)
	}
	key(tea.KeyDown)
	key(tea.KeyUp)
	x()
	if m.terminal.frame.agent.confirm {
		t.Fatal("accepted an older identical row")
	}
	paint()
	x()
	if v := paint(); !strings.Contains(v, "Stop #2 Explore?") || !strings.Contains(v, "› Keep running") {
		t.Fatal(v)
	}
	key(tea.KeyEnter)
	if m.terminal.frame.agent.confirm || m.chat.agents.sequence != 0 {
		t.Fatal("unsafe default")
	}
	paint()
	x()
	paint()
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlO, Alt: true})
	if !m.terminal.frame.agent.confirm {
		t.Fatal("modified shortcut dismissed confirmation")
	}
	key(tea.KeyRight)
	stale := m.View()
	key(tea.KeyEnter)
	if _, err := m.ModelPageOutput(shortTerminal{}).Write([]byte(stale)); err != io.ErrShortWrite {
		t.Fatal(err)
	}
	key(tea.KeyEnter)
	if m.chat.agents.sequence != 0 {
		t.Fatal("unpainted stop")
	}
	key(tea.KeyLeft)
	paint()
	if m.chat.agents.stop {
		t.Fatal("lost reversal during coalesced render")
	}
	key(tea.KeyRight)
	paint()
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Paste: true})
	if m.chat.agents.stop {
		t.Fatal("empty paste kept stop")
	}
	paint()
	key(tea.KeyRight)
	paint()
	m = pickerUpdate(m, tea.BlurMsg{})
	paint()
	m = pickerUpdate(m, tea.FocusMsg{})
	key(tea.KeyEnter)
	if m.chat.history.browser.detail || m.chat.agents.sequence != 0 {
		t.Fatal("stale enter reached list")
	}
	paint()
	x()
	paint()
	key(tea.KeyRight)
	paint()
	m = pickerUpdate(m, size)
	if _, err := m.ModelPageOutput(io.Discard).Write([]byte(stale)); err != nil {
		t.Fatal(err)
	}
	key(tea.KeyEnter)
	if m.chat.history.browser.detail || m.chat.agents.sequence != 0 {
		t.Fatal("resize restored intent")
	}
	paint()
	x()
	paint()
	key(tea.KeyRight)
	paint()
	progress, _ := protocol.NewAgentProgress(protocol.AgentProgress{InvocationID: targets[1].Invocation, Child: targets[1].Child, Role: domain.Explore, Sequence: 3, Phase: protocol.AgentReading})
	progress.SessionID, progress.ThreadID, progress.TurnID = s, parent, turn
	m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: RuntimeEventMsg{Event: progress}})
	if !m.chat.agents.stop || m.terminal.frame.controls {
		t.Fatal("progress or pointer changed confirmation")
	}
	q := questionUIModel(t, 1, &questionChatFixture{}).question
	m.chat.question = q
	m = pickerUpdate(m, tea.FocusMsg{})
	key(tea.KeyEnter)
	if q.reviewing || q.submitted || m.chat.agents.stop {
		t.Fatal("obsolete confirmation reached question")
	}
	m.chat.question = nil
	m = pickerUpdate(m, size)
	paint()
	x()
	paint()
	key(tea.KeyRight)
	paint()
	m.mount(*m.chat, false)
	m.planFrame(false)
	key(tea.KeyEnter)
	if m.chat.history.browser.detail || m.chat.agents.sequence != 0 {
		t.Fatal("accepted a previous mount")
	}
	submit := func() {
		t.Helper()
		paint()
		x()
		paint()
		key(tea.KeyRight)
		paint()
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(StartupModel)
		if cmd == nil || cmd() != nil {
			t.Fatal("missing submission or duplicate result")
		}
	}
	submit()
	key(tea.KeyDown)
	if m.chat.history.browser.selected != 0 {
		t.Fatal("moved before returning to list")
	}
	paint()
	key(tea.KeyDown)
	submit()
	if len(host.sent) != 2 {
		t.Fatal("lost independent stop", len(host.sent))
	}
	for i, c := range host.sent {
		if got, _ := c.ForegroundTarget(); got != targets[1-i] {
			t.Fatal("wrong stop")
		}
	}
	a, _ := protocol.NewRejectedCommandResult(host.sent[0], protocol.ControlErrorSubagentMismatch)
	b, _ := protocol.NewAcceptedCommandResult(host.sent[1], protocol.CommandDispositionStopping)
	for _, result := range []protocol.CommandResult{b, a} {
		item, _ := protocol.NewCommandResultItem(result)
		m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: item})
	}
	duplicate, _ := protocol.NewRejectedCommandResult(host.sent[1], protocol.ControlErrorDuplicateRequest)
	if m.chat.agentStopResult(duplicate) {
		t.Fatal("duplicate rejection replaced accepted request")
	}
	m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: agentDeliveryFailure{id: a.RequestID()}})
	if v := paint(); !strings.Contains(v, "#1 Explore · Stop requested") || !strings.Contains(v, "#2 Explore · Stop unavailable") || strings.Contains(v, "x stop agent") || m.chat.editor.composer.text != "stay" {
		t.Fatal(v)
	}
	chat = *m.chat
	item := chat.history.browser.items[0].TranscriptListItem
	item.Activity.Status, item.Activity.Code = "cancelled", "subagent_cancelled"
	chat.history.observeAgentResult(item)
	chat.retireAgentControls()
	chat.width = 88
	if !strings.Contains(chat.View(), "Result not confirmed") || !strings.Contains(chat.View(), "Cancelled before start") {
		t.Fatal(chat.View())
	}
	chat.history.toolActivities = nil
	chat.history.toolItems = nil
	chat.history.transcript = nil
	start("C")
	if chat.history.transcript[0].agentNumber != 3 {
		t.Fatal("renumbered across samples")
	}
	chat.history.browser.selected = 0
	if !strings.Contains(chat.View(), "x stop agent") {
		t.Fatal("no control before progress")
	}
	_ = chat.submitAgentStop(targets[2])
	control := chat.history.toolActivities[targets[2].Invocation].agent
	chat = updateModel(t, chat, agentDeliveryFailure{id: control.request})
	if !strings.Contains(chat.View(), "x stop agent") || control.request != "" {
		t.Fatal("undelivered request remained pending")
	}
	_ = chat.submitAgentStop(targets[2])
	busy, _ := protocol.NewStopForegroundSubagentCommand(control.request, control.target)
	rejected, _ := protocol.NewRejectedCommandResult(busy, protocol.ControlErrorSessionBusy)
	if !chat.agentStopResult(rejected) || !strings.Contains(chat.View(), "session busy") || !strings.Contains(chat.View(), "x stop agent") {
		t.Fatal("busy rejection lost retry or reason", chat.View())
	}
	_ = chat.submitAgentStop(targets[2])
	chat = updateModel(t, chat, agentDeliveryFailure{id: control.request, unknown: true})
	if strings.Contains(chat.View(), "x stop agent") {
		t.Fatal("ambiguous delivery offered retry")
	}
	start("D")
	m, _ = resumeTestShell(chat)
	m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: eventStreamClosedMsg{}})
	if m.exitCode != 1 || strings.Count(m.View(), "Result not confirmed") != 2 || liveAgentPair(m.chat.history.transcript, 0) {
		t.Fatal("missing closure warning or stale activity", m.View())
	}
}
