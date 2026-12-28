package tui

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"easycode/internal/protocol"

	tea "github.com/charmbracelet/bubbletea"
)

type mcpPanelSession struct {
	fakeChatSession
	control protocol.MCPControl
}

func (s *mcpPanelSession) LoadMCPView(context.Context) (protocol.MCPView, error) {
	return protocol.MCPView{}, nil
}
func (s *mcpPanelSession) ManageMCP(_ context.Context, c protocol.Command) (protocol.MCPReceipt, error) {
	s.control = c.MCPControl()
	return protocol.MCPReceipt{RequestID: c.RequestID(), Action: s.control.Action, Generation: s.control.Expected + 1}, nil
}

func TestMCPToolSelection(t *testing.T) {
	host := &mcpPanelSession{}
	m := NewModel(testOperations{t.Context()}, "test", host)
	m.editor.composer = composerWithText(t, "draft")
	server := protocol.MCPServer{Name: "notes", Ref: strings.Repeat("a", 64), Connected: true}
	for i := range 90 {
		server.Tools = append(server.Tools, protocol.MCPTool{Name: fmt.Sprintf("read%02d", i), MessagesBytes: 400, ResponsesBytes: 500})
	}
	m.mcp = mcpBrowser{open: true, page: mcpDetails, view: protocol.MCPView{Supported: true, Generation: 3, Activation: strings.Repeat("a", 32), Shared: 62, MessagesBytes: 12000, ResponsesBytes: 16000, Servers: []protocol.MCPServer{server}}}
	key := func(k tea.KeyType, text string) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: k, Runes: []rune(text)})
		return cmd
	}
	m.mcp.view.Servers[0] = protocol.MCPServer{
		Name: "math", Ref: server.Ref, Package: true, Command: "uvx",
		Programs: []protocol.MCPProgram{{Ref: strings.Repeat("b", 64), Path: "/usr/bin/python3"}},
	}
	lines, hint := m.mcp.details()
	if strings.Contains(hint, "Download") || !strings.Contains(strings.Join(lines, " "), "uv on PATH") || key(tea.KeyEnter, "") != nil {
		t.Fatal("offered download without uv")
	}
	m.mcp.view.Servers[0].Selected = strings.Repeat("d", 64)
	m.mcp.view.Servers[0].CurrentCopy = protocol.MCPPackage{Release: "math@1.0", Entry: "math_tool:main", Count: 1}
	lines, hint = m.mcp.details()
	if !strings.Contains(hint, "Prepare snapshot") || strings.Contains(strings.Join(lines, " "), "Review dependency update") || key(tea.KeyRunes, "u") != nil {
		t.Fatal("offline copy did not separate reuse from dependency updates")
	}
	m.mcp.view.Servers[0].CurrentCopy.Invalid = true
	if strings.Contains(m.renderMCP(), "Available offline") || key(tea.KeyEnter, "") != nil {
		t.Fatal("damaged copy offered for offline reuse")
	}
	m.mcp.view.Servers[0] = server
	key(tea.KeyPgDown, "")
	key(tea.KeyUp, "")
	if m.mcp.scroll != 0 {
		t.Fatal("scrolled beyond a short server description")
	}
	key(tea.KeyEnter, "")
	key(tea.KeyRunes, "a")
	if key(tea.KeyRunes, "s") != nil || !strings.Contains(m.mcp.notice, "64") {
		t.Fatal("silent clipping")
	}
	key(tea.KeyEsc, "")
	key(tea.KeyEnter, "")
	key(tea.KeySpace, " ")
	key(tea.KeyRunes, "/")
	key(tea.KeyRunes, "89")
	key(tea.KeyEnter, "")
	key(tea.KeySpace, " ")
	if n, a, b := m.mcp.usage(); n != 2 || a != 12800 || b != 17000 || m.editor.composer.text != "draft" {
		t.Fatal("lost selection or draft", n, a, b)
	}
	m.mcp.view.Busy = true
	tick := mcpTick(m.mcp.serial)
	if key(tea.KeyRunes, "s") != nil || m.mcp.pending != nil || !strings.Contains(m.mcp.notice, "Read only") {
		t.Fatal("busy chat submitted a share review")
	}
	m = updateModel(t, m, tick)
	if m.mcp.pending == nil {
		t.Fatal("blocked share stopped polling after background settlement")
	}
	view := m.mcp.view
	view.Busy = false
	m = updateModel(t, m, mcpReply{handle: m.mcp.pending, view: view})
	cmd := key(tea.KeyRunes, "s")
	if cmd == nil {
		t.Fatal("missing review", m.mcp.notice)
	}
	cmd()
	if host.control.Action != protocol.MCPReviewShare || !slices.Equal(host.control.Items, []uint16{0, 89}) {
		t.Fatal("filter changed disclosure")
	}
	view.Review = protocol.MCPReview{Action: protocol.MCPShare, Server: server.Ref, Ref: strings.Repeat("d", 32)}
	// 宿主已发布审阅，回执到达前取消。即使后台命令占用许可，空闲后也要丢弃原确认。
	cancelled := updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	busy := view
	busy.Busy = true
	cancelled = updateModel(t, cancelled, mcpReply{handle: cancelled.mcp.pending, view: busy})
	if cancelled.mcp.page == mcpConfirm {
		t.Fatal("late review reclaimed focus after cancellation")
	}
	cancelled = updateModel(t, cancelled, mcpTick(cancelled.mcp.serial))
	if cancelled.mcp.pending == nil || cancelled.mcp.action != "" {
		t.Fatal("busy review stopped polling")
	}
	cancelled = updateModel(t, cancelled, mcpReply{handle: cancelled.mcp.pending, view: view})
	if cancelled.mcp.action != protocol.MCPDiscard {
		t.Fatal("cancelled confirmation survived background settlement")
	}
	m = updateModel(t, m, mcpReply{handle: m.mcp.pending, view: view})
	shell, _ := resumeTestShell(m)
	shell = pickerUpdate(shell, tea.WindowSizeMsg{Width: 80, Height: 18})
	shell = pickerKey(pickerKey(shell, tea.KeyTab), tea.KeyEnter)
	if shell.chat.mcp.pending != nil {
		t.Fatal("shared before terminal displayed the selection")
	}
	if _, err := shell.ModelPageOutput(io.Discard).Write([]byte(shell.View())); err != nil {
		t.Fatal(err)
	}
	if shell = pickerKey(shell, tea.KeyEnter); shell.chat.mcp.action != protocol.MCPShare {
		t.Fatal("visible choice did not submit")
	}
}

func TestMCPApprovalReading(t *testing.T) {
	m := NewModel(testOperations{t.Context()}, "test", &fakeChatSession{})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 38, Height: 18})
	e := mustExecApproval(t)
	p, _ := protocol.DecodeToolApprovalRequested(e)
	p.Capability, p.TimeoutMillis, p.Command, p.RelativePath = "mcp.call", 30000, "", ""
	p.MCP = &protocol.MCPApproval{Source: "user", Server: "notes", Tool: "read", ModelName: "mcp__notes__read", Arguments: `{"q":"` + strings.Repeat("长", 340) + `"}`, Allowance: 65536}
	event, err := protocol.NewToolApprovalRequested(p)
	if err != nil {
		t.Fatal(err)
	}
	event.TurnID = e.TurnID
	m.activeTurnID = e.TurnID
	ready, err := protocol.NewToolReady(protocol.ToolActivityPayload{Tool: protocol.ToolMCP, Status: "waiting", Summary: "ready", InvocationID: p.InvocationID, Target: "notes · read"})
	if err != nil {
		t.Fatal(err)
	}
	ready.TurnID = e.TurnID
	m = updateModel(t, m, RuntimeEventMsg{Event: ready})
	m = updateModel(t, m, RuntimeEventMsg{Event: event})
	key := func(k tea.KeyType) { m = updateModel(t, m, tea.KeyMsg{Type: k}) }
	if m.approval == nil || m.approval.selected != 1 || m.approvalPanel().disabled {
		t.Fatal("default deny")
	}
	key(tea.KeyTab)
	if !m.approval.editing {
		t.Fatal("missing feedback")
	}
	key(tea.KeyEsc)
	shell, _ := resumeTestShell(m)
	shell = pickerUpdate(shell, tea.WindowSizeMsg{Width: 38, Height: 18})
	writer := shell.ModelPageOutput(io.Discard)
	shell = pickerKey(shell, tea.KeyUp)
	writer.Write([]byte(shell.View()))
	for range 10 {
		shell = pickerKey(shell, tea.KeyPgDown)
	}
	writer.Write([]byte(shell.View()))
	m = *pickerKey(shell, tea.KeyEnter).chat
	if m.approval.submitted || m.approval.seen == 0 || m.approval.note == "" {
		t.Fatal("unread arguments approved")
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 42, Height: 18})
	if m.approval.selected != 1 || m.approval.seen != 0 {
		t.Fatal("resize retained permission")
	}
	key(tea.KeyEsc)
	if m.turnStop == nil || m.approval.submitted {
		t.Fatal("escape did not interrupt")
	}
}

func TestMCPUncertainExit(t *testing.T) {
	m := NewModel(testOperations{t.Context()}, "test", &fakeChatSession{})
	e := mustExecApproval(t)
	p, _ := protocol.DecodeToolApprovalRequested(e)
	m.activeTurnID, m.state = e.TurnID, stateStreaming
	a := protocol.ToolActivityPayload{Tool: protocol.ToolMCP, InvocationID: p.InvocationID, Summary: "notes", Status: "running"}
	started, err := protocol.NewToolStarted(a)
	if err != nil {
		t.Fatal(err)
	}
	a.Status, a.Code = "outcome_uncertain", "outcome_uncertain"
	terminal, err := protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: a, MCP: protocol.ToolOutputInfo{Summary: protocol.ToolOutputSummary{Status: "not_needed"}}})
	if err != nil {
		t.Fatal(err)
	}
	failed, err := protocol.NewTurnFailed("session_write_failed", "tool execution outcome is uncertain", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []protocol.Event{started, terminal, failed} {
		event.TurnID = e.TurnID
		m = updateModel(t, m, RuntimeEventMsg{Event: event})
	}
	shell, _ := resumeTestShell(m)
	shell = pickerUpdate(shell, scopedChatMessage{shell.generation, eventStreamClosedMsg{}})
	if shell.ExitCode() != 1 || !strings.Contains(shell.View(), "Verify effects before retrying") {
		t.Fatalf("lost uncertain result on shutdown: %s", shell.View())
	}
}
