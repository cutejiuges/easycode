package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

const planCommandName = "plan"

type workModeSession interface {
	SetWorkMode(context.Context, protocol.RequestID, domain.WorkMode) (protocol.CommandResult, error)
}

type workModeView struct {
	mode     domain.WorkMode
	pending  *workModeRequest
	sequence uint64
	enabled  bool
}

type workModeRequest struct {
	id           protocol.RequestID
	cancel       context.CancelFunc
	consumeDraft bool
}

type workModeDeliveryFailedMsg struct {
	id  protocol.RequestID
	err error
}

func (model Model) submitPlanCommand(remainder string) (tea.Model, tea.Cmd) {
	target := domain.WorkModePlan
	argument := strings.TrimSpace(remainder)
	if strings.Contains(model.editor.composer.text, "\n") || (argument != "" && argument != "off") {
		if !strings.Contains(model.editor.composer.text, "\n") && argument == "review" {
			return model.openPlanReviewCommand(), nil
		}
		model.errorSummary = "invalid_command: use /plan, /plan off or /plan review on one line"
		return model, nil
	}
	if argument == "off" {
		target = domain.WorkModeDefault
	}
	return model.requestWorkMode(target, true)
}

func (model Model) switchWorkMode() (tea.Model, tea.Cmd) {
	target := domain.WorkModePlan
	if model.workMode.mode == domain.WorkModePlan {
		target = domain.WorkModeDefault
	}
	return model.requestWorkMode(target, false)
}

func (model Model) requestWorkMode(mode domain.WorkMode, consumeDraft bool) (tea.Model, tea.Cmd) {
	if model.hasActiveOperation() || model.queue.pendingContext != "" || model.queue.hasQueuedInput() {
		model.errorSummary = "session_busy: finish the current work or handle pending inputs, then retry"
		return model, nil
	}
	target, ok := model.session.(workModeSession)
	if !ok || model.outputs == nil {
		model.errorSummary = "invalid_command: work mode control is unavailable"
		return model, nil
	}
	model.workMode.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-work-mode-%d", model.workMode.sequence))
	handle := &operationHandle{}
	model.workMode.pending = &workModeRequest{id: id, cancel: handle.revoke, consumeDraft: consumeDraft}
	model.effort.clearFeedback()
	model.errorSummary = ""
	return model, model.operation(handle, func(ctx context.Context) tea.Msg {
		if _, err := target.SetWorkMode(ctx, id, mode); err != nil {
			return workModeDeliveryFailedMsg{id: id, err: err}
		}
		// 有序控制流承载唯一权威确认。
		return nil
	}, workModeDeliveryFailedMsg{id: id, err: context.Canceled})
}

func (model *Model) finishWorkModeRequest(failure string) {
	model.workMode.finish()
	model.errorSummary = failure
}
func (w *workModeView) finish() {
	w.pending.cancel()
	w.pending = nil
}

func (model *Model) projectWorkModeResult(result protocol.CommandResult) bool {
	if request := model.workMode.pending; request == nil || request.id != result.RequestID() {
		return false
	}
	if summary, rejected := result.Error(); rejected {
		model.finishWorkModeRequest(string(summary.Code()) + ": " + summary.Message())
	}
	return true
}

func (model Model) projectWorkModeSnapshot(id protocol.RequestID, event protocol.Event) (tea.Model, tea.Cmd) {
	if !model.matchesChatScope(event) {
		return model, nil
	}
	request := model.workMode.pending
	if request == nil || request.id != id {
		return model, nil
	}
	if !model.workMode.install(event) {
		model.errorSummary = "stream_protocol_error: invalid work mode snapshot"
		return model, nil
	}
	if model.workMode.mode == domain.WorkModeDefault {
		model.planReview.clearOffer()
	}
	if request.consumeDraft {
		model.editor.composer.clear()
	}
	model.errorSummary = ""
	return model, nil
}
func (w *workModeView) install(event protocol.Event) bool {
	snapshot, err := protocol.DecodeWorkModeSnapshot(event)
	w.finish()
	if err != nil {
		return false
	}
	w.mode = snapshot.Mode
	return true
}

func (model Model) workModeLine(hint bool) string {
	if !model.workMode.enabled {
		return ""
	}
	width := model.widthOrDefault()
	label := "Default"
	if model.workMode.mode == domain.WorkModePlan {
		label = "Plan"
		if width >= ansi.StringWidth("Plan mode · read-only") {
			label = "Plan mode · read-only"
		}
	}
	if width < ansi.StringWidth(label) {
		return ""
	}
	if hint {
		instruction := " · Shift+Tab: switch mode"
		if model.workMode.pending != nil {
			instruction = " · Esc: cancel mode change"
		}
		if model.planReviewReady() && width >= ansi.StringWidth(label+" · /plan review") {
			instruction = " · /plan review"
		}
		if width >= ansi.StringWidth(label+instruction) {
			label += instruction
		}
	}
	return label
}

func (model Model) composerWorkModeView(view string) string {
	if renderedChatRows(view) < model.heightOrDefault() {
		if status := model.workModeLine(true); status != "" {
			return view + status + "\n"
		}
	}
	return view
}

func (model Model) modalWorkModeView(view string) string {
	if status := model.workModeLine(false); status != "" && renderedChatRows(view) < model.heightOrDefault() {
		return strings.TrimSuffix(view, "\n") + "\n" + status
	}
	return view
}
