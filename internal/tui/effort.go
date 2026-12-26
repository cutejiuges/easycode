package tui

import (
	"context"
	"fmt"
	"maps"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type effortSession interface {
	QueryEffort(context.Context, protocol.RequestID) (protocol.CommandResult, error)
	SetEffort(context.Context, protocol.RequestID, domain.EffortChoice) (protocol.CommandResult, error)
}

type localEffortCommand struct {
	choice domain.EffortChoice
	help   bool
	query  bool
}

// effortSelectionObservation 只保留权威选择水位，不缓存活动身份或窗口数值。
type effortSelectionObservation struct {
	selected protocol.EffortValuePayload
	source   string
	revision uint64
}

// effortRequest 只保留命令结算所需的身份和接纳状态，不延长旧草稿的寿命。
type effortRequest struct {
	kind     protocol.CommandKind
	accepted bool
}

type effortFeedback struct {
	requestID           protocol.RequestID
	draft               composer
	operationGeneration uint64
}
type effortFailedMsg struct {
	requestID protocol.RequestID
	err       error
}

// 仅在识别出 /effort 后解析至多一个参数。
func parseEffortArgument(remainder string) (localEffortCommand, error) {
	argument, extra := domain.SplitInputHead(remainder)
	if strings.TrimSpace(extra) != "" {
		return localEffortCommand{}, fmt.Errorf("/effort accepts one argument")
	}
	for _, character := range argument {
		if character > 127 {
			return localEffortCommand{}, fmt.Errorf("unknown effort argument")
		}
	}
	command := localEffortCommand{}
	switch argument = strings.ToLower(argument); argument {
	case "", "current", "status":
		command.query = true
	case "help", "-h", "--help":
		command.help = true
	case "auto", "unset":
		command.choice = domain.NewAutomaticEffortChoice()
	case "reset":
		command.choice = domain.NewResetEffortChoice()
	default:
		choice, err := domain.NewExplicitEffortChoice(domain.EffortLevel(argument))
		if err != nil {
			return command, fmt.Errorf("unknown effort argument")
		}
		command.choice = choice
	}
	return command, nil
}

// settingPending 包含已接纳、仍待权威投影的写入。编辑和更新提示不代表写入完成。
func (v effortView) settingPending() bool {
	for _, request := range v.pending {
		if request.kind == protocol.CommandSetEffort {
			return true
		}
	}
	return false
}

func (v *effortView) clearFeedback() {
	v.notice = nil
	// 查询不影响交接。丢弃局部显示后，迟到快照只更新权威选择。
	if f := v.feedback; f != nil && v.pending[f.requestID].kind == protocol.CommandQueryEffort {
		v.finish(f.requestID)
	}
	v.feedback = nil
}

func (v *effortView) retire() {
	v.pending = nil
	v.clearFeedback()
}

func (v *effortView) begin(kind protocol.CommandKind, draft composer) protocol.RequestID {
	v.generation++
	id := protocol.RequestID(fmt.Sprintf("tui-effort-%d", v.generation))
	if v.pending == nil {
		v.pending = make(map[protocol.RequestID]effortRequest)
	} else {
		v.pending = maps.Clone(v.pending)
	}
	v.pending[id] = effortRequest{kind: kind}
	v.feedback = &effortFeedback{requestID: id, draft: draft, operationGeneration: v.operationGeneration}
	return id
}

// finish 总是结算对应请求，只有仍属于当前交互的反馈才可以改写界面。
func (v *effortView) finish(id protocol.RequestID) *effortFeedback {
	if len(v.pending) == 1 {
		v.pending = nil
	} else {
		v.pending = maps.Clone(v.pending)
		delete(v.pending, id)
	}
	f := v.feedback
	if f == nil || f.requestID != id {
		return nil
	}
	v.feedback = nil
	if f.operationGeneration != v.operationGeneration {
		return nil
	}
	return f
}

func (v *effortView) deliveryFailed(id protocol.RequestID) bool {
	request, ok := v.pending[id]
	if !ok || request.accepted {
		return false
	}
	return v.finish(id) != nil
}

func (model Model) submitEffortCommand(command localEffortCommand) (tea.Model, tea.Cmd) {
	if command.help {
		model.errorSummary = ""
		model.effort.notice = []string{"/effort [current|status] · inspect captured and next effort", "/effort <level> · select for the next operation", "OpenAI: none minimal low medium high xhigh max", "Anthropic: low medium high xhigh max", "auto / unset: omit effort; reset: startup configuration", "Process only · thinking, output cap and model stay fixed"}
		model.editor.composer.history.add(model.editor.composer.text)
		model.editor.composer.clear()
		return model, nil
	}
	target, ok := model.session.(effortSession)
	if !ok {
		model.errorSummary = "invalid_command: effort control is unavailable"
		return model, nil
	}
	kind := protocol.CommandSetEffort
	if command.query {
		kind = protocol.CommandQueryEffort
	}
	requestID := model.effort.begin(kind, model.editor.composer)
	model.errorSummary = ""
	return model, model.operation(nil, func(ctx context.Context) tea.Msg {
		var err error
		if command.query {
			_, err = target.QueryEffort(ctx, requestID)
		} else {
			_, err = target.SetEffort(ctx, requestID, command.choice)
		}
		if err != nil {
			return effortFailedMsg{requestID: requestID, err: err}
		}
		// 成功只消费 owner 发布的 ControlItem，方法返回不生成第二份回执。
		return nil
	}, effortFailedMsg{requestID: requestID, err: context.Canceled})
}

func (model *Model) projectEffortResult(result protocol.CommandResult) bool {
	v, id := &model.effort, result.RequestID()
	request, ok := v.pending[id]
	if !ok || request.kind != result.CommandKind() || request.accepted {
		return false
	}
	if summary, rejected := result.Error(); rejected {
		if v.finish(id) == nil {
			return false
		}
		model.errorSummary = string(summary.Code()) + ": " + summary.Message()
		return true
	}
	request.accepted = true
	v.pending = maps.Clone(v.pending)
	v.pending[id] = request
	return v.feedback != nil && v.feedback.requestID == id
}

func shortEffort(value protocol.EffortValuePayload) string {
	if value.State == "omitted" {
		return "omitted"
	}
	return string(value.Value)
}

func effortValueText(value protocol.EffortValuePayload) string {
	if value.State == "omitted" {
		return "omitted (server default unknown)"
	}
	return string(value.Value)
}

// effortNotice 只描述命令生效时的捕获和选择，实时状态由常驻行负责。
func effortNotice(kind protocol.CommandKind, p protocol.EffortSnapshotPayload) []string {
	when := "At query"
	if kind == protocol.CommandSetEffort {
		when = "At selection"
	}
	// 紧凑布局可能只给一行，选择值和来源须与时点一起保留。
	first := when + " · next " + shortEffort(p.Selected) + " · " + p.Source
	second := "Next operation · process only"
	if p.Active != nil {
		second = "Captured: " + shortEffort(p.Active.Effort()) + " · process only"
	}
	if p.Pending {
		second += " · pending"
	}
	return []string{first, second}
}

func effortSummary(payload protocol.EffortSnapshotPayload) []string {
	first := fmt.Sprintf("Effort: %s · %s · revision %d", effortValueText(payload.Selected), payload.Source, payload.SelectionRevision)
	if payload.Active == nil {
		return []string{first, "Next operation · process only"}
	}
	active := payload.Active
	second := fmt.Sprintf("Captured: %s · %s/%s", effortValueText(active.Effort()), active.Kind(), active.Phase())
	if active.CancelRequested() {
		second += " · cancellation requested"
	}
	if payload.Pending {
		first = "Next effort: " + effortValueText(payload.Selected) + " · " + payload.Source + " · pending"
	}
	return []string{first, second}
}

func (v effortView) acceptsSelection(payload protocol.EffortSnapshotPayload) bool {
	previous := v.selection
	return previous == nil || payload.SelectionRevision > previous.revision ||
		payload.SelectionRevision == previous.revision && payload.Selected == previous.selected && payload.Source == previous.source
}

// recordSelection 只推进选择水位，不恢复局部反馈或焦点。
func (model *effortView) recordSelection(payload protocol.EffortSnapshotPayload) bool {
	if !model.acceptsSelection(payload) {
		return false
	}
	if model.selection == nil || payload.SelectionRevision > model.selection.revision {
		model.selection = &effortSelectionObservation{selected: payload.Selected, source: payload.Source, revision: payload.SelectionRevision}
	}
	return true
}

func (model *Model) projectEffortEvent(requestID protocol.RequestID, event protocol.Event) bool {
	payload, err := protocol.DecodeEffortSnapshot(event)
	if err != nil {
		model.errorSummary = "stream_protocol_error: invalid effort snapshot"
		return false
	}
	var feedback *effortFeedback
	request := model.effort.pending[requestID]
	if request.accepted {
		feedback = model.effort.finish(requestID)
	}
	if model.effort.recordSelection(payload) && feedback != nil {
		model.editor.composer.history.add(feedback.draft.text)
		model.editor.composer.clear()
		model.effort.notice = effortNotice(request.kind, payload)
	}
	return feedback != nil
}

// effortView 将命令反馈与当前操作的选择观测分开结算。
type effortView struct {
	operationGeneration uint64
	generation          uint64
	pending             map[protocol.RequestID]effortRequest
	feedback            *effortFeedback
	selection           *effortSelectionObservation
	notice              []string
}
