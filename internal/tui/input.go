package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// inputPreview 只保存本地可编辑副本，不能驱动运行时执行。
type inputPreview struct {
	id             domain.InputID
	text           string
	rewind         recalledDraft
	state          protocol.InputState
	reason         protocol.InputReason
	turnID         domain.TurnID
	hookRejection  string
	implementation bool
	starting       bool
}

type inputRetraction struct {
	generation uint64
	draft      composer
}

// 接纳失败或取回成功都可能恢复草稿。修改召回事实前先分离快照，保留各自的编辑状态。
func (q *inputQueue) updateDraftHistory(edit func(*composerHistory)) {
	if q.pending != nil {
		draft := *q.pending
		edit(&draft.history)
		q.pending = &draft
	}
	if q.retracting != nil {
		r := *q.retracting
		edit(&r.draft.history)
		q.retracting = &r
	}
}

type retractFailedMsg struct {
	generation uint64
	err        error
}

// hasActiveOperation 只统计已分配标识的回合或压缩，不把待提交输入当作中断目标。
func (model *Model) hasActiveOperation() bool {
	return model.activeTurnID.Valid() || model.activeCompactionID.Valid()
}

func (model *Model) refreshState() {
	model.state = stateIdle
	if model.hasActiveOperation() {
		model.state = stateStreaming
	}
	if model.queue.pending != nil {
		model.state = stateSubmitting
	}
}

func (model inputQueue) canRetainInput(text string) bool {
	total := len(text)
	for _, input := range model.inputs {
		total += len(input.text)
	}
	return len(model.inputs) < domain.MaxPendingInputs && total <= 16<<20
}

func (q *inputQueue) observe(status protocol.InputStatus, active domain.TurnID) bool {
	for index, input := range q.inputs {
		if input.id != status.EntryID() {
			continue
		}
		if code, source, id, rejected := status.HookRejection(); rejected {
			if status.TurnID() != active || input.state != protocol.InputClaimed || input.turnID != status.TurnID() {
				return false
			}
			input.hookRejection = string(code)
			if source != "" {
				input.hookRejection = string(source) + ":" + id + " · " + input.hookRejection
			}
		}
		if status.State() == protocol.InputCommitted || status.State() == protocol.InputReturned && status.Reason() == protocol.InputReasonRetracted {
			q.inputs = append(q.inputs[:index:index], q.inputs[index+1:]...)
		} else {
			input.state, input.reason = status.State(), status.Reason()
			if input.state == protocol.InputClaimed {
				input.turnID = status.TurnID()
			}
			q.inputs[index] = input
		}
		return true
	}
	return false
}

func (q *inputQueue) settleAdmission(result protocol.CommandResult) composer {
	draft := *q.pending
	q.pending, q.pendingCancel = nil, nil
	if result.Status() == protocol.CommandStatusAccepted {
		rewind := draft.rewind
		rewind.unedited = false
		q.inputs = append(q.inputs, inputPreview{id: result.EntryID(), text: draft.text, rewind: rewind, starting: result.Disposition() == protocol.CommandDispositionStarting})
	}
	return draft
}

func (q inputQueue) changing() bool {
	return q.pending != nil || q.retracting != nil
}

func (q inputQueue) blocksControl() bool {
	return q.changing() || q.pendingContext == protocol.CommandCompactContext
}

// blocksHookManagement 只排除待领取和已领取输入。退回项仍由来源聊天持有。
func (q inputQueue) blocksHookManagement() bool {
	return slices.ContainsFunc(q.inputs, func(input inputPreview) bool {
		return input.state == "" || input.state == protocol.InputClaimed
	})
}

func (q inputQueue) hasUnresolvedInputs() bool {
	return len(q.inputs) != 0
}

func (model inputQueue) firstInput(state protocol.InputState) int {
	return slices.IndexFunc(model.inputs, func(input inputPreview) bool { return input.state == state })
}

func (input inputPreview) queued() bool {
	return input.state == "" && !input.starting && !input.implementation
}

func (model inputQueue) hasQueuedInput() bool {
	return slices.ContainsFunc(model.inputs, inputPreview.queued)
}

func (model Model) retractQueuedInputs() (tea.Model, tea.Cmd) {
	ids, generation, err := model.queue.retract(model.editor.composer)
	if err != nil {
		model.errorSummary = "input_too_large: queued inputs do not fit the draft; stop and take returned inputs individually"
	}
	if len(ids) == 0 {
		return model, nil
	}
	target := model.session
	return model, model.operation(nil, func(ctx context.Context) tea.Msg {
		if _, err := target.Retract(ctx, ids); err != nil {
			return retractFailedMsg{generation, err}
		}
		return nil
	}, retractFailedMsg{generation, context.Canceled})
}

func (q *inputQueue) retract(current composer) ([]domain.InputID, uint64, error) {
	var ids []domain.InputID
	var texts []string
	var rewind recalledDraft
	for _, input := range q.inputs {
		if input.queued() {
			if len(ids) == 0 {
				rewind = input.rewind
			}
			ids = append(ids, input.id)
			texts = append(texts, input.text)
		}
	}
	if len(ids) == 0 {
		return nil, 0, nil
	}
	if current.text != "" {
		texts = append(texts, current.text)
	}
	draft := current
	if err := draft.replace(0, len(draft.text), strings.Join(texts, "\n")); err != nil {
		return nil, 0, err
	}
	draft.rewind = rewind
	q.submissionGeneration++
	generation := q.submissionGeneration
	q.retracting = &inputRetraction{draft: draft, generation: generation}
	return ids, generation, nil
}

func (m Model) handleReturned(take bool) Model {
	m.effort.clearFeedback()
	draft, err := m.queue.returned(take, m.editor.composer)
	if err != nil {
		m.errorSummary = "input_too_large: returned input does not fit the draft"
	} else {
		m.editor.composer = draft
	}
	return m
}

func (q *inputQueue) returned(take bool, current composer) (composer, error) {
	if index := q.firstInput(protocol.InputReturned); index >= 0 {
		input := q.inputs[index]
		if take {
			text := input.text
			if current.text != "" {
				text += "\n" + current.text
			}
			draft := current
			if err := draft.replace(0, len(draft.text), text); err != nil {
				return current, err
			}
			draft.rewind = input.rewind
			current = draft
		}
		q.inputs = append(q.inputs[:index:index], q.inputs[index+1:]...)
	}
	return current, nil
}

type inputLayout struct {
	visible                   int
	summary, queued, returned bool
}

// layoutInputs 至少给主线留一行。操作提示只为当前确实可取回的输入保留空间。
func (model inputQueue) layoutInputs(space int, editable bool) (inputLayout, int) {
	if len(model.inputs) == 0 || space < 2 {
		return inputLayout{}, space
	}
	var layout inputLayout
	available := space - 1
	if editable {
		layout.queued = model.hasQueuedInput()
		layout.returned = model.firstInput(protocol.InputReturned) >= 0
	}
	layout.visible = min(available, len(model.inputs))
	space -= layout.visible
	if layout.visible >= 2 && len(model.inputs) > layout.visible {
		layout.summary = true
		layout.visible--
	}
	return layout, space
}

// hint 与按键分派保持一致。补全和速查优先消费 Esc，非空草稿的 Up 用于导航。
func (layout inputLayout) hint(width int, shortcuts, selecting, empty bool) string {

	if layout.queued && selecting && !layout.returned {
		return "Close list to edit queue"
	}
	const returnedHint = "^R take ^D drop"

	var full, short []string
	if layout.queued && !selecting {
		key := "Esc"
		if shortcuts {
			key = "Up"
		} else if empty && (!layout.returned || width >= len("Up/Esc edit "+returnedHint)) {
			key = "Up/Esc"
		}
		full = append(full, key+": edit queued")
		short = append(short, key+" edit")
	}
	if layout.returned {
		full = append(full, "Ctrl+R: take returned", "Ctrl+D: discard returned")
		short = append(short, returnedHint)
	}
	if hint := strings.Join(full, " · "); ansi.StringWidth(hint) <= width {
		return hint
	}
	return strings.Join(short, " ")
}

func (model inputQueue) renderInputs(layout inputLayout, width int) string {
	var view strings.Builder
	line := func(text string) {
		view.WriteString(ansi.Truncate(text, max(1, width), "…"))
		view.WriteByte('\n')
	}
	for _, input := range model.inputs[:layout.visible] {
		state := string(input.state)
		if input.queued() {
			state = "queued"
		} else if state == "" {
			state = "starting"
		}
		preview := truncateRunes(strings.ReplaceAll(safeComposerText(input.text), "\n", " ↵ "), max(1, width-12))
		if input.hookRejection != "" {
			preview = input.hookRejection + " · " + preview
		}
		line(fmt.Sprintf("[%s] %s", state, strings.TrimRight(preview, " ")))
	}
	if layout.summary {
		line(fmt.Sprintf("%d more inputs", len(model.inputs)-layout.visible))
	}
	return view.String()
}

// inputQueue 按输入身份维护预览、接纳与取回，已提交正文独立由转录管理。
type inputQueue struct {
	pendingContext       protocol.CommandKind
	pendingCancel        context.CancelFunc
	submissionGeneration uint64
	pending              *composer
	inputs               []inputPreview
	retracting           *inputRetraction
}
