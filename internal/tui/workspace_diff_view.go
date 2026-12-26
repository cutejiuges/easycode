package tui

import (
	"fmt"
	"strconv"
	"strings"

	"easycode/internal/domain"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// 来源、范围、基线、状态、按键各有固定位置。窗口不可辨时不移动隐藏选择。
func (m Model) diffRows() int {
	// 编辑器在初始化时使用默认尺寸，收到真实的零尺寸后按一格处理。
	if m.editor.composer.width < 24 || m.editor.composer.height < 6 {
		return 0
	}
	rows := m.editor.composer.height - 5
	if rows > 1 && m.workMode.enabled {
		rows--
	}
	if m.diff.detail {
		return min(diffHalfWindow, rows)
	}
	return min(domain.GitDiffPageSize, rows)
}

func (m *Model) prepareWorkspaceDiff() {
	d := &m.diff
	if !d.open || d.list == nil {
		return
	}
	if rows := m.diffRows(); rows > 0 {
		d.fit(rows, m.widthOrDefault())
		if d.detail {
			d.preview.resize(m.widthOrDefault(), rows)
		}
	}
}

// 在选择或宽度变化时准备路径。流式重绘不重复解析 Git 记录或转义路径。
func (d *workspaceDiff) fit(rows, width int) {
	p := d.position()
	count := d.list.Count(d.source)
	p.selected = max(0, min(p.selected, count-1))
	from := p.selected
	if d.detail {
		rows = 1
	} else {
		p.top = max(0, p.selected-rows+1, min(p.top, p.selected, count-rows))
		from = p.top
	}
	page := d.list.Page(d.source, from)
	d.page = make([]string, min(rows, len(page)))
	for i, entry := range page[:len(d.page)] {
		d.page[i] = fmt.Sprintf("%-2s %s", entry.Status, diffPath(entry.Path, width-5))
	}
}

// diffPath 保留能放下的完整后缀，不能把字面反斜线裁成控制字节的转义前缀。
func diffPath(raw string, width int) string {
	path := domain.GitDiffEscape(raw)
	cells := ansi.StringWidth(path)
	if cells <= width {
		return path
	}
	for state := -1; cells >= width && path != ""; {
		if path[0] == '\\' {
			// GitDiffEscape 只产生合法的 Go 转义，原始反斜线也已成对转义。
			_, _, tail, _ := strconv.UnquoteChar(path, '"')
			cells -= len(path) - len(tail)
			path, state = tail, -1
		} else {
			_, tail, n, next := uniseg.FirstGraphemeClusterInString(path, state)
			cells -= n
			path, state = tail, next
		}
	}
	return "…" + path
}

func diffSourceName(source domain.GitDiffSource) string {
	switch source {
	case domain.GitUnstaged:
		return "Unstaged"
	case domain.GitStaged:
		return "Staged"
	case domain.GitUntracked:
		return "Untracked"
	default:
		return "Conflicts"
	}
}

func (d workspaceDiff) count(source domain.GitDiffSource) string {
	n := d.list.Count(source)
	if d.list.Partial() {
		if n == 0 {
			return "?"
		}
		return strconv.Itoa(n) + "+"
	}
	return strconv.Itoa(n)
}

func (d workspaceDiff) tabs(width int) string {
	var names []string
	for s := domain.GitUnstaged; s <= d.lastSource(); s++ {
		label := diffSourceName(s) + " " + d.count(s)
		if s == d.source {
			label = "[" + label + "]"
		}
		names = append(names, label)
	}
	all := strings.Join(names, "   ")
	if len(all) <= width {
		return all
	}
	return names[d.source] + "  ←→"
}

func (m Model) diffFooter() string {
	d, w := &m.diff, m.widthOrDefault()
	keys, short, exit := "←→ source · ↑↓ select · Enter view", "←→ ↑↓ Enter", "Esc close"
	if d.detail {
		keys, short, exit = "↑↓ scroll · PgUp/PgDn · Home/End", "↑↓ PgUp/Dn", "Esc back"
		if d.request != nil || d.preview.total == 0 {
			keys, short = "", ""
		}
	} else if d.list == nil || d.request != nil {
		keys, short = "", ""
	} else if d.stale || d.list.Count(d.source) == 0 {
		keys, short = "←→ source · ↑↓ select", "←→ ↑↓"
	}
	if m.statusCanCancel() {
		exit += " · Ctrl+C stop"
	}
	for _, hint := range []string{keys + " · r refresh · " + exit, short + " · r · " + exit, "r refresh · " + exit, "r · " + exit, exit} {
		if ansi.StringWidth(hint) <= w {
			return strings.TrimPrefix(hint, " · ")
		}
	}
	return "Esc"
}

func (m Model) renderWorkspaceDiff() string {
	d, w, rows := &m.diff, m.widthOrDefault(), m.diffRows()
	if rows == 0 {
		return truncateRunes("Esc · Resize for diff", m.editor.composer.width)
	}
	var lines []string
	if d.detail {
		lines = d.detailLines(w, rows, m.history.markdown.color)
	} else {
		lines = d.listLines(w, rows)
	}
	return m.modalWorkModeView(fitPickerLines(append(lines, m.diffFooter()), w))
}

func (d workspaceDiff) listLines(width, rows int) []string {
	lines := []string{"Workspace diff · Local scope · Global rules off", "Filters disabled · Renames as delete/add · No submodule contents"}
	if width < 64 {
		lines = []string{"Local · Global rules off", "No filters/renames/subrepos"}
	}
	if d.list == nil {
		message := d.message
		if d.request != nil {
			message = "Loading Git changes…"
		}
		return append(lines, diffMessage(message, width, rows+2)...)
	}
	lines = append(lines, d.tabs(width))
	p := d.position()
	count := d.list.Count(d.source)
	if count == 0 {
		switch {
		case d.list.Partial():
			lines = append(lines, "No confirmed entries")
		case d.list.Count(domain.GitUnstaged)+d.list.Count(domain.GitStaged)+d.list.Count(domain.GitUntracked)+d.list.Count(domain.GitConflicts) == 0:
			lines = append(lines, "No changes in this workspace.")
		default:
			lines = append(lines, "No changes in this source.")
		}
	} else {
		for i, path := range d.page {
			marker := "  "
			if i+p.top == p.selected {
				marker = "> "
			}
			lines = append(lines, marker+path)
		}
	}
	position := ""
	if count > 0 {
		position = fmt.Sprintf("%d/%s", p.selected+1, d.count(d.source))
	}
	return append(lines, d.statusLine(width, position))
}

func (d workspaceDiff) statusLine(width int, position string) string {
	var status []string
	if d.request != nil {
		if !d.request.refresh {
			status = append(status, "Loading detail")
		} else {
			status = append(status, "Refreshing")
		}
	} else if d.stale {
		status = append(status, "Stale")
	}
	if d.list.Partial() {
		status = append(status, "Partial")
	}
	if d.detail && d.preview.data != nil && d.preview.data.Truncated {
		status = append(status, "Truncated")
	}
	// 最窄的 24 列也保留刷新、部分列表与正文截断三项事实，再为辅助信息分配余量。
	if ansi.StringWidth(strings.Join(status, " · ")) > width {
		if d.request != nil && d.request.refresh {
			status[0] = "Reload"
		}
		return strings.Join(status, " ")
	}
	if d.request == nil && d.message != "" {
		status = append(status, d.message)
	}
	if position != "" {
		status = append(status, position)
	}
	return strings.Join(status, " · ")
}

func diffMessage(message string, width, rows int) []string {
	lines := strings.Split(ansi.Wordwrap(message, width, ""), "\n")
	return lines[:min(len(lines), rows)]
}

func (d workspaceDiff) detailLines(width, rows int, color bool) []string {
	heading := diffSourceName(d.source)
	switch d.source {
	case domain.GitStaged:
		heading += " · HEAD → Index"
	case domain.GitUnstaged:
		heading += " · Index → Disk"
	case domain.GitUntracked:
		heading += " · New on disk"
	case domain.GitConflicts:
		heading += " · Unmerged"
	}
	p := &d.preview
	lines := []string{heading, d.page[0]}
	if p.data == nil {
		return append(append(lines, diffMessage(p.failure, width, rows+1)...), d.statusLine(width, ""))
	}
	data := p.data
	mode := ""
	if data.OldMode != "" && data.NewMode != "" {
		mode = data.OldMode + " → " + data.NewMode
	} else {
		mode = data.OldMode + data.NewMode
	}
	if data.Notice != "" {
		lines = append(lines, mode)
		lines = append(lines, diffMessage(data.Notice, width, rows)...)
		if data.Truncated {
			return append(lines, d.statusLine(width, "256 KiB limit"))
		}
		return append(lines, d.statusLine(width, "Metadata only"))
	}
	stats := fmt.Sprintf("Raw +%d -%d", data.Added, data.Removed)
	if ansi.StringWidth(mode+"   "+stats) > width {
		stats = fmt.Sprintf("+%d -%d", data.Added, data.Removed)
	}
	if ansi.StringWidth(mode+" "+stats) > width {
		stats = ""
	}
	lines = append(lines, strings.TrimSpace(mode+" "+stats))
	var info []string
	if p.updated {
		info = append(info, "Content updated")
	}
	if p.total > 0 {
		start := p.top - p.base
		for i, text := range visibleLines(p.rows, start, rows) {
			if color {
				text = diffColor(p.data.Lines[p.origins[start+i].line].Kind, text)
			}
			lines = append(lines, text)
		}
		info = append(info, fmt.Sprintf("%d/%d", min(p.top+rows, p.total), p.total))
	} else if !data.Truncated {
		lines = append(lines, "No text changes")
	}
	return append(lines, d.statusLine(width, strings.Join(info, " · ")))
}

func diffColor(kind byte, text string) string {
	switch kind {
	case '+':
		return "\x1b[32m" + text + "\x1b[0m"
	case '-':
		return "\x1b[31m" + text + "\x1b[0m"
	case '@':
		return "\x1b[36m" + text + "\x1b[0m"
	default:
		return text
	}
}
