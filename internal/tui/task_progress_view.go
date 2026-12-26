package tui

import (
	"fmt"
	"strings"

	"easycode/internal/domain"
	"github.com/charmbracelet/x/ansi"
)

func taskStatusMark(status domain.TaskStatus) string {
	switch status {
	case domain.TaskCompleted:
		return "[x]"
	case domain.TaskInProgress:
		return "[>]"
	default:
		return "[ ]"
	}
}

// taskSummary 在清单和常驻行间共享同一份模型报告及刷新失败标记。
func (view taskProgressView) taskSummary() string {
	if !view.enabled {
		return ""
	}
	p := view.snapshot
	if p == nil || p.Counts.Total == 0 {
		if view.hydration == taskHydrationFailed {
			return "Tasks: unavailable · /tasks to retry"
		}
		if p == nil {
			return "Tasks: loading"
		}
		return ""
	}
	title := fmt.Sprintf("Tasks: %d/%d done · model report", p.Counts.Completed, p.Counts.Total)
	if view.hydration == taskHydrationFailed {
		title += " · unavailable"
	}
	return title
}

func (view taskProgressView) taskInlineLines(space, completionRows, screenWidth, screenHeight int) []string {
	if space < 1 || screenHeight <= maxCompactChatHeight {
		return nil
	}
	title := view.taskSummary()
	if title == "" {
		return nil
	}
	width := max(1, screenWidth)
	line := func(text string) string { return ansi.Truncate(text, width, "…") }
	// 不能把刷新失败标记裁掉后继续展示旧计数和清单。
	if view.hydration == taskHydrationFailed && ansi.StringWidth(title) > width {
		for _, hint := range []string{"Tasks: unavailable", "Tasks: N/A"} {
			if len(hint) <= width {
				return []string{hint}
			}
		}
		return nil
	}
	p := view.snapshot
	if p == nil || p.Counts.Total == 0 {
		return []string{line(title)}
	}
	if width >= 64 {
		title += " · Ctrl+T"
	}
	lines := []string{line(title)}
	if !view.expanded || completionRows > 0 || space < 3 || width < 32 {
		return lines
	}
	update, _ := p.Progress.Update()
	items := update.Items()
	count := min(6, len(items), space-1)
	if count < len(items) {
		count = min(count, space-2)
	}
	if count < 1 {
		return lines
	}
	start := 0
	for i, item := range items {
		if item.Status() == domain.TaskInProgress {
			start = max(0, min(i-count/2, len(items)-count))
			break
		}
	}
	for _, item := range items[start : start+count] {
		text := item.Content()
		if item.Status() == domain.TaskInProgress && item.ActiveForm() != "" {
			text = item.ActiveForm()
		}
		lines = append(lines, line("  "+taskStatusMark(item.Status())+" "+safeComposerText(text)))
	}
	if count < len(items) {
		lines = append(lines, line(fmt.Sprintf("  %d more · /tasks for full list", len(items)-count)))
	}
	return lines
}

type taskPanelRow struct {
	text  string
	label string
}

// taskPanelRows 仅从当前有界值派生安全阅读行，不读取历史或外部资源。
func (model taskProgressView) taskPanelRows(screenWidth int) []taskPanelRow {
	width := max(1, screenWidth)
	var rows []taskPanelRow
	appendText := func(text, label string) {
		for _, line := range strings.Split(safeComposerText(text), "\n") {
			for _, wrapped := range strings.Split(ansi.Hardwrap(line, width, true), "\n") {
				rows = append(rows, taskPanelRow{ansi.Truncate(wrapped, width, ""), label})
			}
		}
	}
	if model.errorText != "" {
		appendText("Unavailable: "+model.errorText, "")
	}
	if model.snapshot == nil {
		if model.hydration != taskHydrationFailed {
			appendText("Loading current task progress…", "")
		}
		return rows
	}
	p := model.snapshot
	switch p.Progress.Kind() {
	case domain.TaskProgressNone:
		appendText("No task update has been saved.", "")
	case domain.TaskProgressClear:
		appendText("The task list was explicitly cleared.", "")
	case domain.TaskProgressSnapshot:
		appendText(fmt.Sprintf("%d/%d completed · %d in progress · %d pending", p.Counts.Completed, p.Counts.Total, p.Counts.InProgress, p.Counts.Pending), "")
	}
	if update, ok := p.Progress.Update(); ok {
		for i, item := range update.Items() {
			appendText(fmt.Sprintf("%d. %s [%s] %s", i+1, taskStatusMark(item.Status()), item.Status(), item.Content()), item.Content())
			if item.ActiveForm() != "" {
				appendText("   Active: "+item.ActiveForm(), item.Content())
			}
		}
		if update.Explanation() != "" {
			appendText("Update note:\n"+update.Explanation(), "")
		}
	}
	return rows
}

func (model taskProgressView) taskPanelScrollLimit(screenWidth, screenHeight int) int {
	return max(0, len(model.taskPanelRows(screenWidth))-max(1, screenHeight-2))
}

func (model taskProgressView) taskPanelAnchor(screenWidth int) string {
	if !model.open {
		return ""
	}
	rows := model.taskPanelRows(screenWidth)
	if model.scroll < len(rows) {
		return rows[model.scroll].label
	}
	return ""
}

func (model *taskProgressView) restoreTaskPanelAnchor(label string, screenWidth, screenHeight int) {
	if label != "" {
		for i, row := range model.taskPanelRows(screenWidth) {
			if row.label == label {
				model.scroll = min(i, model.taskPanelScrollLimit(screenWidth, screenHeight))
				return
			}
		}
	}
	model.scroll = min(model.scroll, model.taskPanelScrollLimit(screenWidth, screenHeight))
}

func (model taskProgressView) renderTasksPanel(screenWidth, screenHeight int) string {
	width, height := max(1, screenWidth), max(1, screenHeight)
	lines := []string{ansi.Truncate("Tasks · model-reported progress", width, "…")}
	rows := model.taskPanelRows(screenWidth)
	space := max(0, height-2)
	start := min(model.scroll, max(0, len(rows)-space))
	for _, row := range rows[start:min(len(rows), start+space)] {
		lines = append(lines, row.text)
	}
	if height > 1 {
		lines = append(lines, ansi.Truncate("Up/Down: scroll · r: refresh · Esc: back", width, "…"))
	}
	return strings.Join(lines, "\n")
}
