package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/fault"
	"easycode/internal/protocol"
)

type foregroundSession interface {
	StopForegroundSubagent(context.Context, protocol.RequestID, protocol.ForegroundTarget) (protocol.CommandResult, error)
}

// agentControl 只存在于已启动且尚未交付的实时调用。历史页没有控制权。
type agentControl struct {
	target   protocol.ForegroundTarget
	request  protocol.RequestID
	delivery *operationHandle
}

type agentStopState uint8

const (
	agentRunning agentStopState = iota
	agentSubmitting
	agentRequested
	agentAwaiting
	agentUnavailable
	agentUnconfirmed
	agentNotSent
	agentBusy
	agentDuplicate
)

func (s agentStopState) eligible() bool {
	return s == agentRunning || s == agentNotSent || s == agentBusy || s == agentDuplicate
}

func (h *transcriptState) agentNumber(id string) int {
	for i, call := range h.agentStarts {
		if call == id && id != "" {
			return i + 1
		}
	}
	return 0
}

func (h *transcriptState) startAgent(e protocol.Event, a protocol.ToolActivityPayload, row *transcriptMessage) *agentControl {
	for i, call := range h.agentStarts {
		if call == "" {
			h.agentStarts[i] = a.InvocationID
			row.agentNumber = i + 1
			break
		}
	}
	return &agentControl{target: protocol.ForegroundTarget{Session: e.SessionID, Parent: e.ThreadID, Turn: e.TurnID, Invocation: a.InvocationID, Child: a.AgentChild}}
}

// 终态查询可以先于可靠通知返回，只冻结已经核验的行，不代替有序通知。
func (h *transcriptState) observeAgentResult(item protocol.TranscriptListItem) {
	a := item.Activity
	if a.Tool != protocol.ToolAgent || !hasToolResult(a) {
		return
	}
	live := h.toolActivities[a.InvocationID]
	if live.agent == nil || live.agent.target.Turn != item.TurnID {
		return
	}
	index := h.toolItems[a.InvocationID]
	h.transcript[index].activity = &a
	h.settleAgentRow(index, live.agent)
	live.activity = a
	h.toolActivities[a.InvocationID] = live
}

// 前项的结果一经确认，立即撤下后项的等待原因，仍须等后项自身交付。
func (h *transcriptState) settleAgentRow(index int, control *agentControl) {
	control.clear()
	h.transcript[index].agentPhase = ""
	h.transcript[index].agentStop = agentRunning
	if index+1 < len(h.transcript) && h.transcript[index+1].agentPhase == protocol.AgentAwaitingDelivery {
		h.transcript[index+1].agentPhase = ""
	}
}

func (a *agentControl) clear() {
	if a.delivery != nil {
		a.delivery.revoke()
	}
	a.delivery = nil
	a.request = ""
}

func (row *transcriptMessage) markAgentUnconfirmed() {
	row.agentPhase = ""
	row.agentStop = agentUnconfirmed
}

func (m *Model) retireAgentControls() {
	m.agents.dismiss()
	for id, live := range m.history.toolActivities {
		if live.agent == nil || hasToolResult(live.activity) {
			continue
		}
		live.agent.clear()
		m.history.transcript[m.history.toolItems[id]].markAgentUnconfirmed()
	}
}

type agentDeliveryFailure struct {
	id      protocol.RequestID
	unknown bool
}

func (m *Model) submitAgentStop(target protocol.ForegroundTarget) tea.Cmd {
	panel := &m.agents
	panel.dismiss()
	panel.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-agent-stop-%d-%d", panel.mount, panel.sequence))
	a := m.history.toolActivities[target.Invocation].agent
	h := &operationHandle{}
	a.request, a.delivery = id, h
	m.history.transcript[m.history.toolItems[target.Invocation]].agentStop = agentSubmitting
	host := m.session.(foregroundSession)
	return m.operation(h, func(ctx context.Context) tea.Msg {
		_, err := host.StopForegroundSubagent(ctx, id, target)
		// 拒绝和接纳都会经有序流交付。提交撤销才可确认没有触及子操作。
		if err != nil {
			return agentDeliveryFailure{id: id, unknown: fault.Project(err).Code != fault.CodeUserCancelled}
		}
		return nil
	}, agentDeliveryFailure{id: id})
}

func (m *Model) resolveAgentStop(id protocol.RequestID, state agentStopState) bool {
	for call, live := range m.history.toolActivities {
		a := live.agent
		if a == nil || a.request != id || id == "" || a.target.Turn != m.activeTurnID || a.target.Parent != m.scope.threadID || a.target.Session != m.scope.sessionID {
			continue
		}
		a.clear()
		row := &m.history.transcript[m.history.toolItems[call]]
		// 等待交付优先于单项回执，但匹配的父回合失效仍须生效。
		if state == agentUnconfirmed {
			row.markAgentUnconfirmed()
		} else if row.agentStop == agentSubmitting {
			row.agentStop = state
		}
		return true
	}
	return false
}

func (m *Model) agentStopResult(result protocol.CommandResult) bool {
	state := agentRequested
	if e, rejected := result.Error(); rejected {
		switch e.Code() {
		case protocol.ControlErrorSubagentMismatch:
			state = agentUnavailable
		case protocol.ControlErrorSessionBusy:
			state = agentBusy
		case protocol.ControlErrorDuplicateRequest:
			state = agentDuplicate
		case protocol.ControlErrorSessionClosing, protocol.ControlErrorSessionFailed, protocol.ControlErrorNoActiveTurn, protocol.ControlErrorTurnMismatch:
			if !m.resolveAgentStop(result.RequestID(), agentUnavailable) {
				return false
			}
			m.agents.disabled = true
			return true
		default:
			state = agentNotSent
		}
	}
	return m.resolveAgentStop(result.RequestID(), state)
}

func agentLabel(role string, number int) string {
	if number == 0 {
		return role
	}
	return fmt.Sprintf("#%d %s", number, role)
}

func (row transcriptMessage) agentOutcome(a protocol.ToolActivityPayload) string {
	if !hasToolResult(a) {
		switch row.agentStop {
		case agentUnconfirmed:
			return "Result not confirmed"
		case agentAwaiting:
			if row.agentPhase != protocol.AgentAwaitingDelivery {
				return "Awaiting result"
			}
		case agentSubmitting:
			return "Requesting stop"
		case agentRequested:
			return "Stop requested"
		case agentUnavailable:
			return "Stop unavailable"
		case agentNotSent:
			return "Stop not sent"
		case agentBusy:
			return "Stop not sent · session busy"
		case agentDuplicate:
			return "Stop not sent · duplicate request"
		}
	}
	return agentOutcome(a, row.agentPhase)
}
