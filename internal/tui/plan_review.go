package tui

import (
	"context"
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type planReviewSession interface {
	ApprovePlan(context.Context, protocol.RequestID, protocol.PlanReviewRef) (protocol.CommandResult, error)
}

type planReviewView struct {
	offer            protocol.PlanReviewOffer
	terminal         domain.TurnID
	confirmation     *planReviewConfirmation
	starting         protocol.RequestID
	suspendAutomatic bool
	open             bool
	implement        bool
	viewport         planReviewViewport
}

type planReviewConfirmation struct {
	id     protocol.RequestID
	cancel context.CancelFunc
	input  domain.InputID
}

type planReviewDeliveryFailedMsg struct {
	id  protocol.RequestID
	err error
}

func (view planReviewView) waiting() bool { return view.confirmation != nil || view.starting != "" }

func (model Model) planReviewReady() bool {
	_, supported := model.session.(planReviewSession)
	return supported && model.outputs != nil && model.planReview.offer.Ref.Sample.TurnID.Valid() &&
		model.workMode.mode == domain.WorkModePlan && model.chatComposerEditable() &&
		!model.hasActiveOperation() && model.queue.pendingContext == "" &&
		!model.planReview.waiting() && !model.queue.hasUnresolvedInputs()
}

func (model *Model) projectPlanReviewOffer(offer protocol.PlanReviewOffer) bool {
	if model.workMode.mode != domain.WorkModePlan || offer.Ref.SessionID != model.scope.sessionID ||
		offer.Ref.ThreadID != model.scope.threadID || offer.Ref.Sample.TurnID != model.planReview.terminal ||
		offer.Ref.Sample.TurnID == model.planReview.offer.Ref.Sample.TurnID || model.planReview.waiting() {
		return false
	}
	model.planReview.offer = offer
	if model.planReviewReady() && model.editor.composer.text == "" && model.editor.candidateRows() == 0 &&
		!model.history.reading.detached && model.help.surface != helpShortcuts && !model.planReview.suspendAutomatic {
		model.openPlanReview()
	}
	return true
}

func (model Model) openPlanReviewCommand() Model {
	if !model.planReviewReady() {
		model.errorSummary = "plan_review_unavailable: there is no current plan ready for review"
		return model
	}
	model.editor.composer.clear()
	model.openPlanReview()
	return model
}

func (model *Model) openPlanReview() {
	model.planReview.open = true
	model.planReview.implement = false
	model.planReview.viewport = newPlanReviewViewport(model.planReview.offer.Markdown)
	model.errorSummary = ""
	model.effort.clearFeedback()
}

func (view *planReviewView) close() {
	view.open = false
	view.implement = false
	view.viewport = planReviewViewport{}
}

func (view *planReviewView) clearOffer() {
	view.close()
	view.offer = protocol.PlanReviewOffer{}
	view.terminal = ""
}

func (model *Model) closePlanReviewControl() {
	if request := model.planReview.confirmation; request != nil {
		if request.input.Valid() {
			// 已接纳的确认本身足以证明模式已切换，即使流在快照前关闭。
			model.workMode.mode = domain.WorkModeDefault
		}
		model.finishPlanReviewConfirmation(model.errorSummary)
	}
	model.planReview.starting = ""
	model.planReview.clearOffer()
}

func (model Model) handlePlanReviewKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Paste || key.Alt {
		return model, nil
	}
	if request := model.planReview.confirmation; request != nil {
		if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
			request.cancel()
		}
		return model, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		model.planReview.close()
		return model, nil
	}
	if !model.planReviewFits() {
		return model, nil
	}
	if model.planReview.navigate(key, model.planReviewBodyRows()) {
		return model.submitPlanReview()
	}
	return model, nil
}

func (view *planReviewView) navigate(key tea.KeyMsg, rows int) bool {
	viewport := &view.viewport
	switch key.Type {
	case tea.KeyUp, tea.KeyDown, tea.KeyTab:
		view.implement = !view.implement
	case tea.KeyPgUp:
		viewport.first = max(0, viewport.first-rows)
	case tea.KeyPgDown:
		viewport.first += rows
	case tea.KeyHome:
		viewport.first = 0
	case tea.KeyEnd:
		viewport.first = int(^uint(0) >> 1)
	case tea.KeyRunes:
		if string(key.Runes) == "r" && !viewport.forceRaw {
			viewport.raw = !viewport.raw
			viewport.first = 0
		}
	case tea.KeyEnter:
		if view.implement {
			return true
		}
		view.close()
	}
	return false
}

func (model Model) submitPlanReview() (tea.Model, tea.Cmd) {
	target, ok := model.session.(planReviewSession)
	if !ok || !model.queue.canRetainInput(domain.PlanImplementationInput(model.planReview.offer.Markdown)) {
		model.errorSummary = "plan_review_unavailable: the implementation input cannot be retained"
		return model, nil
	}
	model.workMode.sequence++
	id := protocol.RequestID(fmt.Sprintf("tui-plan-approval-%d", model.workMode.sequence))
	handle := &operationHandle{}
	model.planReview.confirmation = &planReviewConfirmation{id: id, cancel: handle.revoke}
	model.errorSummary = ""
	ref := model.planReview.offer.Ref
	return model, model.operation(handle, func(ctx context.Context) tea.Msg {
		if _, err := target.ApprovePlan(ctx, id, ref); err != nil {
			return planReviewDeliveryFailedMsg{id: id, err: err}
		}
		return nil
	}, planReviewDeliveryFailedMsg{id: id, err: context.Canceled})
}

func (model *Model) finishPlanReviewConfirmation(failure string) {
	model.planReview.confirmation.cancel()
	model.planReview.confirmation = nil
	model.planReview.implement = false
	model.errorSummary = failure
}

func (model *Model) projectPlanReviewResult(result protocol.CommandResult) bool {
	request := model.planReview.confirmation
	if request == nil || request.id != result.RequestID() || request.input.Valid() {
		return false
	}
	if failure, rejected := result.Error(); rejected {
		model.finishPlanReviewConfirmation(string(failure.Code()) + ": " + failure.Message())
		return true
	}
	text := domain.PlanImplementationInput(model.planReview.offer.Markdown)
	model.queue.inputs = append(model.queue.inputs, inputPreview{id: result.EntryID(), text: text, implementation: true})
	accepted := *request
	accepted.input = result.EntryID()
	model.planReview.confirmation = &accepted
	return true
}

func (model Model) projectPlanReviewMode(event protocol.Event) Model {
	request := model.planReview.confirmation
	ref := model.planReview.offer.Ref
	if event.SessionID != ref.SessionID || event.ThreadID != ref.ThreadID || !request.input.Valid() {
		return model
	}
	snapshot, err := protocol.DecodeWorkModeSnapshot(event)
	if err != nil || snapshot.Mode != domain.WorkModeDefault {
		model.errorSummary = "stream_protocol_error: invalid plan implementation mode"
		return model
	}
	model.workMode.mode = snapshot.Mode
	model.planReview.starting = request.id
	model.finishPlanReviewConfirmation("")
	model.planReview.clearOffer()
	return model
}

func (model *Model) rememberCommittedPlanInput(payload protocol.UserInputCommittedPayload) {
	for _, input := range model.queue.inputs {
		if input.implementation && input.id == payload.InputID {
			entry := historyEntry{text: payload.Text}
			model.editor.composer.history.appendEntry(entry, model.editor.search.revision != 0)
			// 实施正文可能在另一份输入等待接纳或取回时提交，恢复草稿不能撤销这次追加。
			model.queue.updateDraftHistory(func(h *composerHistory) { h.appendEntry(entry, true) })
			return
		}
	}
}
