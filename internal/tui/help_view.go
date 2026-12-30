package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type helpShortcut struct {
	group, key, action, brief string
}

// 聊天键义按固定顺序分组，流式事件只更新说明，不改变浏览位置。
func (m Model) chatShortcuts() []helpShortcut {
	interrupt := "Quit"
	if m.hasActiveOperation() {
		interrupt = "Stop work"
	}
	var history, discard string
	switch m.promptShortcut() {
	case promptFind:
		history = "Search inputs"
	case promptTake:
		history, discard = "Take returned", "Drop returned"
	}
	keys := []helpShortcut{
		{"Chat keys", "/", "Find commands and skills at the start of input", "Commands"},
		{"", "Ctrl+R", "Take returned first", history},
		{"", "Ctrl+R", "Else search inputs in this session", ""},
		{"", "Ctrl+C", "Stop work or quit when idle with empty input", interrupt},
		{"", "PgUp/PgDn", "Older/newer messages", "Scroll chat"},
		{"", "Ctrl+L", "Return to latest and follow new output", "Latest"},
		{"", "@", "Mention a workspace file", "Mention files"},
		{"", "$", "Find skills, even with the same command name", "Skills"},
		{"", "?", "Toggle if hinted on empty input. Paste for ?", ""},
		{"Editing", "Enter", "Send a message or queue input while working", "Send or queue"},
		{"", "Ctrl+J", "Insert a new line, also with Alt+Enter", "New line"},
		{"", `\ then Enter`, "Replace the backslash with a newline in prose", ""},
		{"", "Home/End", "Move to the start or end of the line", "Line edges"},
		{"", "Up / Down", "Move between lines, then browse input history", ""},
		{"Completion", "Tab", "Fill the selection or reopen suggestions", "Complete"},
		{"", "Enter", "Run selected command or fill skill/file path", ""},
		{"Search", "Ctrl+R / Up", "Older match", ""},
		{"", "Down", "Newer match", ""},
		{"", "Enter / Tab", "Edit only", ""},
		{"", "Esc", "Cancel search", ""},
		{"", "Ctrl+C", "Cancel search and stop active work", ""},
		{"Queue", "Esc", "Close suggestions > edit queued input > stop", ""},
		{"", "Up", "Edit queued input when the draft is empty", ""},
		{"", "Ctrl+D", "Discard the first returned input", discard},
		{"Reading", "Ctrl+O", "Browse transcript details", "Transcript"},
		{"", "Ctrl+B", "Empty input and hint shown: move one Explore or Review to background", ""},
		{"", "Ctrl+O", "A handoff receipt lets work continue. Find the result here when ready", ""},
		{"", "x", "In Ctrl+O, stop one agent. Ctrl+C stops the turn", ""},
		{"", "Ctrl+Y", "Expand or collapse a tool or thinking in chat", "Fold"},
		{"", "Alt+Up/Down", "Select a visible group. Click its heading to toggle", ""},
		{"", "Ctrl+Home", "First message", "First"},
		{"", "Ctrl+End", "Latest, like Ctrl+L", ""},
		{"", "Ctrl+Up", "Shown question only. PgUp also works", "Question"},
		{"", "Esc", "Detail to list to chat. Ctrl+O closes both", ""},
		{"", "Down", "Older in list, later in text. Enter opens", ""},
		{"", "PgUp/PgDn", "In details, scroll here before changing pages", ""},
		{"", "New below", "First unread text marked when in view", ""},
		{"", "Enter", "Accepted send or queue returns to latest", ""},
		{"", "Ctrl+T", "Expand or collapse the task list when present", ""},
	}
	if m.mouseSupported {
		keys = append(keys, helpShortcut{"", "Wheel", "One line over text. Click question or latest", ""}, helpShortcut{"", "Ctrl+]", "Pause to select in terminal. Keys still work", "Select text"}, helpShortcut{"", "Ctrl+]", "Resume mouse. Ctrl+L catches up on unread", ""})
	}
	if m.workMode.enabled {
		keys = append(keys, helpShortcut{"Mode", "Shift+Tab", "Switch Plan mode when idle without suggestions", ""})
	}
	return keys
}

// 速查只使用已分配的行，关闭提示由输入区统一显示。
func (m Model) shortcutLines(rows int) []string {
	columns := m.widthOrDefault() / shortcutColumnWidth
	lines := make([]string, rows)
	i := 0
	for _, key := range m.chatShortcuts() {
		if key.brief == "" {
			continue
		}
		if i >= rows*columns {
			break
		}
		row, col := i%rows, i/rows
		lines[row] = fmt.Sprintf("%-*s%-9s %s", col*shortcutColumnWidth, lines[row], key.key, key.brief)
		i++
	}
	return lines
}

// 目录按类型分段且已完成来源筛选，只为当前页可见条目构造展示文本。
func (m Model) helpEntries() ([]helpShortcut, []completionCandidate) {
	if m.help.page == helpGeneral {
		return m.chatShortcuts(), nil
	}
	catalog := m.editor.completion.catalog
	if catalog == nil {
		return nil, nil
	}
	if m.help.page == helpSkills {
		return nil, catalog.entries[catalog.builtinCount:]
	}
	return nil, catalog.entries[:catalog.builtinCount]
}

func (m Model) helpPageSize() int {
	height := m.heightOrDefault()
	if m.widthOrDefault() < 18 || height < 3 {
		return 0
	}
	if height >= 8 {
		return height - 4
	}
	return height - 2
}

func (m Model) helpEntryLine(item completionCandidate, width int) string {
	name := "/" + item.id.name
	if item.id.kind == completionSkill {
		name = m.skillInvocationName(item.id.name)
	}
	// 调用名优先，先为来源及其括号留出位置，再分配参数提示的列宽。
	origin := ""
	if available := min(28, width/3, width-len(name)-4); item.origin != "" && available >= 3 {
		origin = "  [" + truncateRunes(safeCompletionText(item.origin), available) + "]"
	}
	label := name
	if available := width - len(name) - ansi.StringWidth(origin) - 1; item.hint != "" && available >= 4 {
		label += " " + truncateRunes(safeCompletionText(item.hint), available)
	}
	label += origin
	used := ansi.StringWidth(label)
	padding := max(2, min(28, width/2)-used)
	if used+padding >= width {
		return label
	}
	return label + strings.Repeat(" ", padding) + safeCompletionText(item.description)
}

func (m Model) renderHelp() string {
	width, height := m.widthOrDefault(), m.heightOrDefault()
	size := m.helpPageSize()
	if size == 0 {
		return truncateRunes("Esc · enlarge window", width)
	}
	tabs := [helpPageCount]string{"General", "Commands", "Skills"}
	page := m.help.page
	tabs[page] = "[" + tabs[page] + "]"
	header := "EasyCode Help    " + strings.Join(tabs[:], "   ")
	if len(header) > width {
		header = "Help  " + tabs[page]
	}
	keys, items := m.helpEntries()
	count := len(keys) + len(items)
	index := m.help.positions[page]
	if position := fmt.Sprintf("  %d/%d", index+1, count); count > size && len(header)+len(position) <= width {
		header += position
	}
	lines := []string{header}
	if height >= 8 {
		lines = append(lines, "")
	}
	if m.help.page != helpGeneral && m.editor.completion.catalog == nil {
		lines = append(lines, "List unavailable")
	} else if count == 0 {
		lines = append(lines, "No callable skills")
	}
	start := max(0, index-size+1)
	for i := start; i < min(count, start+size); i++ {
		marker := "  "
		if i == index {
			marker = "> "
		}
		var line string
		if keys != nil {
			key := keys[i]
			line = key.key + "  " + key.action
			if width >= 74 {
				line = fmt.Sprintf("%-12s%-14s%s", key.group, key.key, key.action)
			}
		} else {
			line = m.helpEntryLine(items[i], width-2)
		}
		lines = append(lines, marker+truncateRunes(line, width-2))
	}
	if height >= 8 {
		lines = append(lines, "")
	}
	footer := "Tab/Shift+Tab switch   Up/Down browse   Esc close"
	if len(footer) > width || count == 0 {
		footer = "Tab page Esc close"
	}
	return fitPickerLines(append(lines, footer), width)
}
