package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// 只保留同轮最近一次命令决定，序号不参与授权。
type commandReceipt struct {
	turn                             domain.TurnID
	number                           int
	request, invocation, fingerprint string
	summary, outcome                 string
	decision                         protocol.ApprovalDecision
}

func (r commandReceipt) label() string {
	switch r.decision {
	case protocol.ApprovalAllowOnce:
		return "Allowed once"
	case protocol.ApprovalDeny:
		return "Declined"
	case protocol.ApprovalAbort:
		return "Aborted"
	}
	return ""
}

func (r commandReceipt) status() string {
	label := r.label()
	if r.outcome != "" && r.decision == protocol.ApprovalAllowOnce {
		label += " · " + r.outcome
	}
	return label
}

// 命令回执、活动和详情只解释已记录的结果，不根据当前平台重新推测。
func commandFailure(a protocol.ToolActivityPayload) (label, guidance string) {
	if a.Tool != protocol.ToolShell {
		return "", ""
	}
	if a.Status == "outcome_uncertain" {
		return "Outcome uncertain", "Command outcome unknown. Inspect the workspace before continuing."
	}
	if a.Status != "error" || a.ExitKnown {
		return "", ""
	}
	switch a.Code {
	case "unsupported_platform":
		return "Unsupported build", "The build used for this request did not support shell commands."
	case "sandbox_unavailable":
		return "Sandbox unavailable", "Command did not start. No verification was performed.\nOn Linux, run 'easycode sandbox check' using the full path to the same verified installation."
	case "unsafe_storage_layout":
		return "Unsafe storage layout", "Keep private storage and configuration outside command-visible paths."
	case "process_start_failed":
		return "Start failed", "The command could not start. Check the working directory and shell availability."
	}
	return "", ""
}

// 进程正常收尾不保证退出码为零。
func activityOutcome(a protocol.ToolActivityPayload) string {
	if label, _ := commandFailure(a); label != "" {
		return label
	}
	switch a.Status {
	case "backgrounded":
		return "Backgrounded · /ps"
	case "outcome_uncertain":
		return "Outcome uncertain"
	case "cancelled":
		if a.Code == "user_aborted" {
			return "Aborted"
		}
		return "Cancelled"
	case "denied":
		return "Declined"
	case "conflict":
		return "Conflict"
	case "error":
		if a.Code == "timed_out" {
			return "Timed out"
		}
		return "Failed"
	case "waiting":
		return "Waiting"
	case "running":
		return "Running"
	case "success":
		if a.ExitKnown {
			return fmt.Sprintf("exit %d", a.ExitCode)
		}
		return "Done"
	}
	return ""
}

func (o *approvalOverlay) command() bool { return o != nil && o.exec != nil }

func (o *approvalOverlay) sameRequest(turn domain.TurnID, p protocol.ToolApprovalRequestedPayload) bool {
	return o != nil && turn == o.turnID && reflect.DeepEqual(o.request, p)
}

func (m Model) invalidApproval(message string) (tea.Model, tea.Cmd) {
	m.errorSummary = "stream_protocol_error: " + message
	if o := m.approval; o != nil {
		o.submitted = true
		o.note = "Approval mismatch · Esc stop"
		return m.requestTurnCancellation(o.turnID)
	}
	return m.requestTurnCancellation(m.activeTurnID)
}

func (m Model) openApproval(event protocol.Event) (tea.Model, tea.Cmd) {
	p, err := protocol.DecodeToolApprovalRequested(event)
	turn := event.TurnID
	if err != nil || !turn.Valid() || m.question != nil || m.hookTrust != nil || m.activeTurnID != "" && turn != m.activeTurnID {
		return m.invalidApproval("invalid approval request event")
	}
	if turn == m.idleTurn && m.activeTurnID == "" || m.approval.sameRequest(turn, p) {
		return m, nil
	}
	if last := m.lastFileDecision; last.RequestID == p.RequestID {
		if last.InvocationID == p.InvocationID && last.Fingerprint == p.Fingerprint {
			return m, nil
		}
		return m.invalidApproval("approval request identity mismatch")
	}
	prev := m.previousCommand
	if prev.turn == turn && p.RequestID == prev.request {
		if p.InvocationID == prev.invocation && p.Fingerprint == prev.fingerprint {
			return m, nil
		}
		return m.invalidApproval("approval request identity mismatch")
	}
	if m.approval != nil || m.history.toolClosed[p.InvocationID] {
		return m.invalidApproval("overlapping or finished approval request")
	}
	o := &approvalOverlay{request: p, turnID: turn, feedback: newComposer(), selected: slices.Index(p.Decisions, protocol.ApprovalDeny)}
	if p.MCP != nil {
		live, exists := m.history.toolActivities[p.InvocationID]
		if turn != m.activeTurnID || !exists || live.activity.Tool != protocol.ToolMCP || live.activity.Status != "waiting" {
			return m.invalidApproval("invalid MCP approval target")
		}
	}
	if p.Capability == "process.exec" {
		if prev.turn != turn {
			prev = commandReceipt{}
		}
		live, exists := m.history.toolActivities[p.InvocationID]
		if turn != m.activeTurnID || !exists || p.InvocationID == prev.invocation || live.activity.Tool != protocol.ToolShell || live.activity.Status != "waiting" {
			return m.invalidApproval("invalid command approval target")
		}
		o.exec = &commandReview{previous: prev}
	}
	o.prepare(m.widthOrDefault())
	m.effort.clearFeedback()
	m.approval = o
	return m, nil
}

func (m Model) resolveApproval(event protocol.Event) (tea.Model, tea.Cmd) {
	p, err := protocol.DecodeToolApprovalResolved(event)
	o := m.approval
	if err != nil {
		return m.invalidApproval("invalid approval resolution event")
	}
	if o == nil || o.request.RequestID != p.RequestID {
		return m, nil
	}
	if !o.matches(event.TurnID, p) || !slices.Contains(o.request.Decisions, p.Decision) {
		return m.invalidApproval("approval resolution identity mismatch")
	}
	if !o.command() {
		m.lastFileDecision = p
	} else {
		summary := commandSummary(o.request.Command)
		r := commandReceipt{turn: o.turnID, request: p.RequestID, invocation: p.InvocationID, fingerprint: p.Fingerprint, decision: p.Decision,
			number: o.exec.previous.number + 1, summary: summary, outcome: o.exec.outcome}
		m.previousCommand = r
		if i, ok := m.history.toolItems[p.InvocationID]; ok && i < len(m.history.transcript) {
			m.history.transcript[i].approval = r.decision
		}
	}
	m.revokeDecision()
	m.approval = nil
	return m, nil
}

// 只保留短摘要，截断时不拆开组合字素，也不让短切片继续占用完整命令。
func commandSummary(text string) string {
	text = strings.Join(strings.Fields(commandDisplayText(text)), " ")
	if utf8.RuneCountInString(text) <= 160 {
		return text
	}
	rest, state, left := text, -1, 159
	for rest != "" {
		cluster, next, s := nextComposerCluster(rest, state)
		left -= utf8.RuneCountInString(cluster)
		if left < 0 {
			break
		}
		rest, state = next, s
	}
	return text[:len(text)-len(rest)] + "…"
}

// 拒绝先发布工具终态再解决审批。允许时顺序相反。
func (m *Model) observeCommand(a protocol.ToolActivityPayload) {
	if a.Tool != protocol.ToolShell {
		return
	}
	if o := m.approval; o.command() && o.request.InvocationID == a.InvocationID && hasToolResult(a) {
		o.exec.outcome = activityOutcome(a)
		o.submitted = true
		o.note = "Awaiting confirmation"
	} else if prev := &m.previousCommand; prev.turn == m.activeTurnID && prev.invocation == a.InvocationID {
		prev.outcome = activityOutcome(a)
	}
}

type approvalDelivery struct {
	attempt        *operationHandle
	sent, received bool
}

func (m *Model) deliveredApproval(msg approvalDelivery) {
	o := m.approval
	if o == nil || m.turnStop != nil || o.delivery == nil || o.delivery != msg.attempt || o.command() && o.exec.outcome != "" {
		return
	}
	o.delivery = nil
	switch {
	case msg.received:
		o.note = "Received · Awaiting confirmation"
	case msg.sent:
		o.note = "Decision unconfirmed · Esc stop"
	default:
		o.submitted, o.editing, o.selected = false, false, slices.Index(o.request.Decisions, protocol.ApprovalDeny)
		o.note = "Not sent · Choose again"
	}
}
