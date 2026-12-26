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

func (model Model) workModeBusy() bool {
	return model.controlBusy() || model.queue.pendingContext != "" || model.queue.hasQueuedInput()
}

func (model Model) requestWorkMode(mode domain.WorkMode, consumeDraft bool) (tea.Model, tea.Cmd) {
	if model.workModeBusy() {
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

func modeName(mode domain.WorkMode) string {
	if mode == domain.WorkModePlan {
		return "Plan"
	}
	return "Default"
}

func (model Model) workModeLabel() string {
	label := modeName(model.workMode.mode)
	if !model.workMode.enabled || model.widthOrDefault() < ansi.StringWidth(label) {
		return ""
	}
	return label
}

const planModeLabel = "Plan mode · read-only"

// modeAction 仅提示当前焦点能执行的操作，普通切换可让位给窗口警告。
func (model Model) modeAction() (label string, required bool) {
	switch {
	case model.workMode.pending != nil:
		return "Esc: cancel mode change", true
	case model.editor.candidateRows() > 0 || model.help.surface == helpShortcuts || !model.chatComposerEditable() || model.handoffIntent != nil:
		return "", false
	case model.planReviewReady():
		return "/plan review", true
	case model.outputs != nil && !model.workModeBusy():
		return "Shift+Tab: switch mode", false
	}
	return "", false
}

func (model Model) modalWorkModeView(view string) string {
	if status := model.workModeLabel(); status != "" && renderedChatRows(view) < model.heightOrDefault() {
		if model.workMode.mode == domain.WorkModePlan && model.widthOrDefault() >= ansi.StringWidth(planModeLabel) {
			status = planModeLabel
		}
		return strings.TrimSuffix(view, "\n") + "\n" + status
	}
	return view
}
