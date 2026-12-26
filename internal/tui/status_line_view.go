package tui

import (
	"strconv"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

// statusLabel 的两种文案各自表达完整含义，列宽不足时整段隐藏。
type statusLabel struct {
	text, full string
}

func lineEffort(effort protocol.EffortSnapshotPayload) statusLabel {
	next := shortEffort(effort.Selected)
	if effort.Active == nil {
		return statusLabel{text: "next " + next}
	}
	current := shortEffort(effort.Active.Effort())
	if effort.Pending {
		return statusLabel{text: current + " → " + next, full: current + " · next " + next}
	}
	return statusLabel{text: current}
}

// lineTokens 仅缩写整千数，避免把略低于上限的估算与上限显示成相同值。
func lineTokens(value uint64) string {
	if value >= 1000 && value%1000 == 0 {
		return strconv.FormatUint(value/1000, 10) + "k"
	}
	return strconv.FormatUint(value, 10)
}

func lineWindow(window *protocol.StatusWindowPayload) (statusLabel, bool) {
	if window == nil {
		return statusLabel{text: "Ctx unavailable"}, false
	}
	estimate := "unknown"
	if tokens := window.Total.Tokens; tokens != nil {
		estimate = lineTokens(*tokens)
		if *tokens != 0 {
			estimate = "~" + estimate
		}
	}
	if !window.WindowConfigured {
		return statusLabel{text: "Ctx " + estimate + " · limit unset"}, false
	}
	limit, usage := inputPressure(*window)
	if window.Total.Tokens == nil {
		return statusLabel{text: "Ctx unknown · limit " + lineTokens(limit)}, false
	}
	return statusLabel{
		text: "Ctx " + usage,
		full: "Ctx " + estimate + "/" + lineTokens(limit) + " · " + usage,
	}, *window.Total.Tokens >= limit
}

// statusRow 只存放本次绘制需要的文案和优先级，列宽分配不反向改变任务高度。
type statusRow struct {
	mode, action, identity, effort, tasks, pressure statusLabel
	required, pending, urgent                       bool
}

func (model Model) composerStatusView(view string, tasksVisible bool) string {
	var row statusRow
	row.mode.text = model.workModeLabel()
	if row.mode.text == "" || renderedChatRows(view) >= model.heightOrDefault() {
		return view
	}
	if model.workMode.mode == domain.WorkModePlan {
		row.mode.full = planModeLabel
	}
	row.action.text, row.required = model.modeAction()
	if model.statusLine.enabled {
		value, loading, available := model.lineStatus()
		switch {
		case loading:
			row.pressure.text = "Ctx …"
		case available:
			row.pressure, row.urgent = lineWindow(value.Window)
			row.effort, row.pending = lineEffort(value.Effort), value.Effort.Pending
			row.identity = statusLabel{text: value.Model, full: statusProvider(value.Effort.Family) + " / " + value.Model}
			if !row.required && value.Effort.Active != nil {
				row.action.text = ""
			}
		default:
			row.pressure.text = "Ctx unavailable"
		}
		if !tasksVisible && model.focus() == focusComposer {
			row.tasks.text = model.tasks.taskSummary()
		}
	}
	return view + row.render(model.widthOrDefault()) + "\n"
}

const statusSeparator = " · "

// fit 先按当前交互和压力预留各段短文案，再用余量扩展。返回两侧可用的额外间距。
func (row *statusRow) fit(width int) int {
	space := width - ansi.StringWidth(row.mode.text)
	reserve := func(label *statusLabel, gap int) {
		if label.text == "" {
			return
		}
		cost := gap + ansi.StringWidth(label.text)
		if cost > space {
			label.text = ""
			return
		}
		space -= cost
	}
	expand := func(label *statusLabel) {
		if label.text == "" || label.full == "" {
			return
		}
		if cost := ansi.StringWidth(label.full) - ansi.StringWidth(label.text); cost <= space {
			label.text = label.full
			space -= cost
		}
	}
	gap := ansi.StringWidth(statusSeparator)
	if row.required {
		reserve(&row.action, gap)
	}
	if row.urgent {
		reserve(&row.pressure, 2)
	}
	if !row.required {
		reserve(&row.action, gap)
	}
	if row.pending {
		reserve(&row.effort, gap)
	}
	if !row.urgent {
		reserve(&row.pressure, 2)
	}
	expand(&row.mode)
	if !row.pending {
		reserve(&row.effort, gap)
	}
	reserve(&row.tasks, gap)
	reserve(&row.identity, gap)
	expand(&row.effort)
	expand(&row.pressure)
	expand(&row.identity)
	return space
}

func (row statusRow) render(width int) string {
	space := row.fit(width)
	var line strings.Builder
	line.WriteString(row.mode.text)
	for _, label := range []statusLabel{row.action, row.identity, row.effort, row.tasks} {
		if label.text != "" {
			line.WriteString(statusSeparator)
			line.WriteString(label.text)
		}
	}
	if row.pressure.text != "" {
		line.WriteString(strings.Repeat(" ", min(space, 80)+2))
		line.WriteString(row.pressure.text)
	}
	return line.String()
}
