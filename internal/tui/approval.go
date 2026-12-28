package tui

import (
	"context"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type approvalOverlay struct {
	exec       *commandReview
	delivery   *operationHandle
	request    protocol.ToolApprovalRequestedPayload
	turnID     domain.TurnID
	selected   int
	scroll     int
	atEnd      bool
	feedback   composer
	note       string
	fileRows   []string
	fileHeader []string
	fileWidth  int
	seen       int
	editing    bool
	submitted  bool
}

func (overlay *approvalOverlay) confirm() (protocol.ApprovalDecision, string) {
	decision := overlay.request.Decisions[overlay.selected]
	feedback := ""
	if decision == protocol.ApprovalDeny {
		feedback = strings.TrimSpace(overlay.feedback.text)
	}
	overlay.submitted = true
	overlay.delivery = &operationHandle{}
	return decision, feedback
}

func (o *approvalOverlay) matches(turn domain.TurnID, p protocol.ToolApprovalResolvedPayload) bool {
	return turn == o.turnID && p.InvocationID == o.request.InvocationID && p.Fingerprint == o.request.Fingerprint && p.RequestID == o.request.RequestID
}

func (o *approvalOverlay) prepare(width int) {
	if o.command() {
		o.prepareCommand(width)
	} else {
		o.prepareFile(width)
	}
	o.feedback.resize(min(120, width), 5)
}

func (m *Model) submitApproval() tea.Cmd {
	o := m.approval
	target, ok := m.session.(approvalSession)
	if !ok {
		m.errorSummary = "approval_unavailable: interactive approval is unavailable"
		o.submitted = true
		o.note = "Approval unavailable · Esc stop"
		return nil
	}
	decision, feedback := o.confirm()
	o.editing = false
	o.note = "Submitting decision…"
	if o.command() {
		o.note = "Submitting · " + commandChoice(o.selected)
	}
	attempt, turn, request := o.delivery, o.turnID, o.request
	return m.operation(attempt, func(ctx context.Context) tea.Msg {
		err := target.ResolveApproval(ctx, turn, request, decision, feedback)
		return approvalDelivery{attempt: attempt, sent: true, received: err == nil}
	}, approvalDelivery{attempt: attempt})
}
