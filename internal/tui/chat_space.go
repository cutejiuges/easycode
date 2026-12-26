package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const (
	maxCompactChatHeight = 5
	shortcutColumnWidth  = 24
)

func renderedChatRows(value string) int {
	if value == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(value, "\n"), "\n") + 1
}

// nonEffortStatusRows 为主线、通知和补全共用现有状态的真实行预算。
func (model Model) nonEffortStatusRows() int {
	rows := renderedChatRows(model.handoffStatus())
	if model.promptHookActivity != nil {
		rows++
	}
	for _, present := range []bool{model.turnStop != nil, model.planReview.starting != "", model.stopStatus != "", model.sessionStartStatus != "", model.history.reasoning.notice != "", model.reasoningStatus() != "", model.history.reading.detached || model.history.reading.notice != "" || model.history.reading.newContent, model.errorSummary != "", model.title.value != "", model.title.status() != ""} {
		if present {
			rows++
		}
	}
	if model.errorSummary == "" {
		rows += renderedChatRows(model.selectionStatus())
	}
	if status := model.compactionMessage(); status != "" {
		rows += renderedChatRows(ansi.Hardwrap(status, model.widthOrDefault(), true))
	}
	return rows
}

func (model Model) composerChatRows() int {
	rows := model.editor.composer.inputRows()
	if model.editor.composer.showsHint() {
		rows++
	}
	if rows < model.heightOrDefault() && model.workModeLabel() != "" {
		rows++
	}
	return rows
}

// chatSpace 先保留输入和一行标题，再分配队列、固定状态、分隔与正文。
func (model Model) chatSpace() (inputLayout, int) {
	available := model.heightOrDefault() - model.composerChatRows() - 1
	inputs, space := model.queue.layoutInputs(max(0, available-model.nonEffortStatusRows()-2), model.chatComposerEditable())
	// 长草稿或恢复提示占满余量时保留队首，fitChatView 优先裁去空行和超高的前缀。
	if available > 0 && inputs.visible == 0 && len(model.queue.inputs) > 0 {
		inputs.visible = 1
	}
	return inputs, space
}

// candidateRows 统一计入互斥的命令与文件候选，避免任务区重复占用其行。
func (model editorState) candidateRows() int { return model.completion.rows + model.files.rows }

type chatAuxiliaryLayout struct {
	space, transcriptRows, effortRows, shortcutRows int
	patchRows                                       int
	borrowThinking                                  bool
	shortcutHint                                    bool
	inputs                                          inputLayout
	taskLines                                       []string
}

func (model Model) shortcutsAvailable() bool {
	_, space := model.chatSpace()
	return model.canShowShortcuts(space)
}

func (model Model) canShowShortcuts(space int) bool {
	return space >= 2 && model.widthOrDefault() >= shortcutColumnWidth && model.editor.composer.text == "" && model.helpEligible()
}

// auxiliaryLayout 先分配补全或速查，通知与任务共用余量。速查能放下时尽量留一行主线。
func (model Model) auxiliaryLayout(completionRows int) chatAuxiliaryLayout {
	inputs, space := model.chatSpace()
	remaining := max(0, space-completionRows)
	layout := chatAuxiliaryLayout{inputs: inputs, space: space, shortcutHint: model.canShowShortcuts(remaining)}
	if model.help.surface == helpShortcuts && layout.shortcutHint {
		layout.shortcutRows = min(6, max(2, remaining-1))
		remaining -= layout.shortcutRows
	}
	layout.effortRows = min(len(model.effort.notice), 6, max(0, remaining-1))
	remaining -= layout.effortRows
	taskSpace := remaining
	if layout.shortcutRows > 0 {
		taskSpace = max(0, remaining-1)
	}
	layout.taskLines = model.tasks.taskInlineLines(taskSpace, completionRows, model.widthOrDefault(), model.heightOrDefault())
	remaining -= len(layout.taskLines)
	// 余量足够时沿用主线两行留白，紧凑窗口优先保留一行正文。
	layout.transcriptRows = min(remaining, max(1, remaining-2))
	model.allocatePatchRows(&layout)
	return layout
}

func (model Model) chatFooter(layout chatAuxiliaryLayout) string {
	var footer strings.Builder
	for _, line := range layout.taskLines {
		footer.WriteString(line + "\n")
	}
	footer.WriteString(model.queue.renderInputs(layout.inputs, model.widthOrDefault(), layout.shortcutRows > 0, model.editor.candidateRows() > 0, model.editor.composer.text == ""))
	footer.WriteString(model.editor.completion.view)
	footer.WriteString(model.editor.files.view)
	if !layout.shortcutHint {
		return footer.String() + model.composerStatusView(model.editor.composer.view(model.chatComposerEditable()), len(layout.taskLines) > 0)
	}
	hint := "? for shortcuts"
	if layout.shortcutRows > 0 {
		for _, line := range model.shortcutLines(layout.shortcutRows) {
			footer.WriteString(line + "\n")
		}
		hint = "Esc close | /help"
	}
	if len(composerHint+" | "+hint) <= model.widthOrDefault() {
		hint = composerHint + " | " + hint
	} else if layout.shortcutRows == 0 {
		hint = "? help | Ctrl+J newline"
	}
	return footer.String() + model.composerStatusView(model.editor.composer.inputView(true)+hint+"\n", len(layout.taskLines) > 0)
}

// fitChatView 在极端状态组合下裁去空行和较后的主线内容，始终保留已预算的输入区。
func (model Model) fitChatView(prefix, footer string) string {
	height, width := max(1, model.heightOrDefault()), max(1, model.widthOrDefault())
	footerRows := renderedChatRows(footer)
	if footerRows > height {
		return model.composerStatusView(model.editor.composer.view(model.chatComposerEditable()), false)
	}
	lines := strings.Split(strings.TrimSuffix(prefix, "\n"), "\n")
	capacity := height - footerRows
	if len(lines) > capacity {
		compact := make([]string, 0, len(lines))
		remove := len(lines) - capacity
		for _, line := range lines {
			if line == "" && remove > 0 {
				remove--
				continue
			}
			compact = append(compact, line)
		}
		lines = compact[:min(len(compact), capacity)]
	}
	if footer != "" {
		lines = append(lines, strings.Split(strings.TrimSuffix(footer, "\n"), "\n")...)
	}
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "")
	}
	return strings.Join(lines, "\n") + "\n"
}
