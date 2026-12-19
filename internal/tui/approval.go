package tui

import (
	"context"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type approvalOverlay struct {
	delivery  *operationHandle
	request   protocol.ToolApprovalRequestedPayload
	turnID    domain.TurnID
	selected  int
	scroll    int
	feedback  []rune
	editing   bool
	submitted bool
}

func (overlay *approvalOverlay) confirm() (protocol.ApprovalDecision, string) {
	decision := overlay.request.Decisions[overlay.selected]
	feedback := ""
	if decision == protocol.ApprovalDeny {
		feedback = strings.TrimSpace(string(overlay.feedback))
	}
	overlay.submitted = true
	overlay.delivery = &operationHandle{}
	return decision, feedback
}

func (o *approvalOverlay) matches(turn domain.TurnID, p protocol.ToolApprovalResolvedPayload) bool {
	return turn == o.turnID && p.InvocationID == o.request.InvocationID && p.Fingerprint == o.request.Fingerprint && p.RequestID == o.request.RequestID
}
func (o *approvalOverlay) rejectDelivery(v approvalSubmitErrorMsg) bool {
	if o == nil || o.request.RequestID != v.requestID || o.turnID != v.turn {
		return false
	}
	o.submitted = false
	return true
}
func (overlay *approvalOverlay) edit(key tea.KeyMsg, small bool) decisionAction {
	if key.Paste && (!overlay.editing || overlay.submitted) {
		return decisionEdited
	}
	if !key.Paste && (key.Type == tea.KeyCtrlC || (key.Type == tea.KeyEsc && (!overlay.editing || overlay.submitted))) {
		return decisionStop
	}
	if overlay.submitted || small && key.Type != tea.KeyEsc {
		return decisionEdited
	}
	if overlay.editing {
		switch key.Type {
		case tea.KeyEsc:
			overlay.editing = false
			return decisionEdited
		case tea.KeyBackspace, tea.KeyDelete:
			if len(overlay.feedback) > 0 {
				overlay.feedback = overlay.feedback[:len(overlay.feedback)-1]
			}
		case tea.KeyEnter:
			return decisionSubmit
		case tea.KeySpace:
			if len(string(overlay.feedback))+1 <= 16<<10 {
				overlay.feedback = append(overlay.feedback, ' ')
			}
		case tea.KeyRunes:
			for _, character := range key.Runes {
				if len(string(overlay.feedback))+utf8.RuneLen(character) <= 16<<10 {
					overlay.feedback = append(overlay.feedback, character)
				}
			}
		}
		return decisionEdited
	}
	switch key.Type {
	case tea.KeyLeft, tea.KeyUp:
		if overlay.request.Capability == "process.exec" {
			overlay.selected = (overlay.selected + 2) % 3
		} else if overlay.selected > 0 {
			overlay.selected--
		}
	case tea.KeyRight, tea.KeyDown:
		if overlay.request.Capability == "process.exec" {
			overlay.selected = (overlay.selected + 1) % 3
		} else if overlay.selected < 2 {
			overlay.selected++
		}
	case tea.KeyPgUp:
		overlay.scroll--
	case tea.KeyPgDown:
		overlay.scroll++
	case tea.KeyTab:
		if overlay.request.Decisions[overlay.selected] == protocol.ApprovalDeny {
			overlay.editing = true
		}
	case tea.KeyEnter:
		return decisionSubmit
	}
	return decisionEdited
}

func (model *Model) submitApproval() tea.Cmd {
	overlay := model.approval
	if overlay == nil {
		return nil
	}
	target, ok := model.session.(approvalSession)
	if !ok {
		model.errorSummary = "approval_unavailable: interactive approval is unavailable"
		return nil
	}
	decision, feedback := overlay.confirm()
	request, turn := overlay.request, overlay.turnID
	failed := approvalSubmitErrorMsg{requestID: request.RequestID, turn: turn, err: context.Canceled}

	return model.operation(overlay.delivery, func(ctx context.Context) tea.Msg {
		if err := target.ResolveApproval(ctx, turn, request, decision, feedback); err != nil {
			failed.err = err
			return failed
		}
		return nil
	}, failed)
}
