package tui

import (
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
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
	row := func() string {
		rows := m.history.transcript
		if len(rows) != 1 {
			t.Fatal("progress added rows")
		}
		lines := toolHeader(rows, 36, false, false)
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
	unknown := domain.UnknownUsageMetric()
	u, _ := domain.NewSampleUsage(unknown, unknown, unknown, unknown, unknown)
	fields := u.Fields()
	activity.AgentChild, activity.Status, activity.Code, activity.Truncated = "", "success", "ok", true
	activity.AgentStats = &domain.AgentStats{Samples: 1, Usage: &fields, Reads: domain.AgentReads{Grep: 2}}
	if _, msg := m.applyTool(bind(protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: activity, ResultPreview: "Private preview"}))); msg != "" {
		t.Fatal(msg)
	}
	m.applyAgentProgress(bind(protocol.NewAgentProgress(p)))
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
	detail := m.history.renderTranscriptBrowser(40, 13, false)
	if !strings.Contains(detail, "2 Grep") || !strings.Contains(detail, "tokens unknown") || !strings.Contains(detail, "Frozen preview") {
		t.Fatal(detail)
	}
}
