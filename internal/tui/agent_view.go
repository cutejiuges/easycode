package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// 未确认的操作不展示并行提示，但同伴仍可收到有效的等待快照。
func liveAgentPair(messages []transcriptMessage, index int) bool {
	return pendingAgentPair(messages, index) && messages[index].agentStop != agentUnconfirmed && messages[index+1].agentStop != agentUnconfirmed
}

func pendingAgentPair(messages []transcriptMessage, index int) bool {
	if index < 0 || index+1 >= len(messages) {
		return false
	}
	for i := index; i <= index+1; i++ {
		a := messages[i].activity
		if a == nil || a.Tool != protocol.ToolAgent || a.Status != "running" || a.AgentChild == "" {
			return false
		}
	}
	return true
}

// applyAgentProgress 按真实身份和序号过滤跨会话、迟到及重复的等待提示。
func (m *Model) applyAgentProgress(event protocol.Event) {
	p, err := protocol.DecodeAgentProgress(event)
	if err != nil || !m.matchesChatScope(event) || event.TurnID != m.activeTurnID {
		return
	}
	h := &m.history
	i, ok := h.toolItems[p.InvocationID]
	live := h.toolActivities[p.InvocationID]
	a := live.activity
	if !ok || i >= len(h.transcript) || h.toolClosed[p.InvocationID] || a.Tool != protocol.ToolAgent || a.Status != "running" ||
		a.AgentChild != p.Child || a.Target != string(p.Role) || p.Sequence <= live.agentSeq {
		return
	}
	row := &h.transcript[i]
	if row.agentStop == agentUnconfirmed || row.agentStop == agentAwaiting {
		return
	}
	if p.Phase == protocol.AgentAwaitingDelivery {
		if !pendingAgentPair(h.transcript, i-1) {
			return
		}
		row.agentStop = agentAwaiting
	}
	a.AgentStats = &p.Stats
	live.activity, live.agentSeq = a, p.Sequence
	h.toolActivities[p.InvocationID] = live
	h.transcript[i].activity = &a
	h.transcript[i].agentPhase = p.Phase
	if h.reading.detached {
		h.reading.activityChanged = true
	}
}

func agentOutcome(a protocol.ToolActivityPayload, phase protocol.AgentProgressPhase) string {
	switch a.Status {
	case "backgrounded":
		return "Handoff receipt"
	case "waiting":
		return "Waiting"
	case "running":
		if a.AgentStats == nil {
			return "Preparing"
		}
		if phase == protocol.AgentAwaitingDelivery {
			return "Waiting to deliver"
		}
		if phase == protocol.AgentReading {
			return "Reading"
		}
		return "Working"
	case "success":
		if a.Truncated {
			return "Done · result truncated"
		}
		return "Done"
	case "outcome_uncertain":
		return "Interrupted · outcome uncertain"
	case "cancelled":
		if a.AgentStats == nil {
			return "Cancelled before start"
		}
		return "Cancelled"
	case "denied":
		return "Not started · restricted"
	}
	switch a.Code {
	case "subagent_timeout":
		return "Timed out"
	case "subagent_budget_exceeded":
		return "Budget exhausted"
	case "subagent_no_final_answer":
		return "No final answer"
	}
	if a.AgentStats == nil {
		return "Not started"
	}
	return "Failed"
}

// 按整项排版，只有单项超过可用列数时才在项内换行。
func agentRows(parts []string, width int) []string {
	var rows []string
	for _, part := range parts {
		if n := len(rows); n > 0 {
			if line := rows[n-1] + statusSeparator + part; ansi.StringWidth(line) <= width {
				rows[n-1] = line
				continue
			}
		}
		rows = append(rows, strings.Split(ansi.Wrap(part, width, ""), "\n")...)
	}
	return rows
}

func agentDetails(a protocol.ToolActivityPayload) []string {
	s := a.AgentStats
	if s == nil {
		if hasToolResult(a) {
			return []string{"stats unavailable"}
		}
		return nil
	}
	var parts []string
	for _, v := range []struct {
		n    uint8
		name string
	}{{s.Reads.Read, "Read"}, {s.Reads.Glob, "Glob"}, {s.Reads.Grep, "Grep"}, {s.Reads.Artifact, "ReadArtifact"}} {
		if v.n != 0 {
			parts = append(parts, fmt.Sprintf("%d %s", v.n, v.name))
		}
	}
	if s.Reads.Total() == 0 && hasToolResult(a) {
		parts = append(parts, "0 tool calls")
	}
	tokens := "tokens unknown"
	if s.Usage != nil {
		if u, err := domain.NewSampleUsageFromFields(*s.Usage); err == nil {
			if n, ok := u.CountTokens(); ok {
				tokens = fmt.Sprintf("%d tokens", n)
			}
		}
	}
	return append(parts, fmt.Sprintf("%.1fs", float64(s.Millis)/1000), tokens)
}
