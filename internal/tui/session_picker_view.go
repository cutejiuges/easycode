package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// pickerSafe 将不可信控制符转义为可见文本，先限制原文码点数。
func pickerSafe(text string, limit int) string {
	return pickerEscaped(text, limit, false)
}

func pickerEscaped(text string, limit int, layout bool) string {
	var b strings.Builder
	count := 0
	for _, r := range text {
		if count == limit {
			b.WriteString("…")
			break
		}
		count++
		if layout && (r == '\n' || r == '\t') {
			b.WriteRune(r)
		} else if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			fmt.Fprintf(&b, "\\u%04x", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
func previewBody(preview SessionPreview) string {
	const budget = 196608
	const marker = "\n[Preview truncated]"
	var b strings.Builder
	for _, entry := range preview.Messages {
		header := fmt.Sprintf("%s · %s · %s\n", entry.Message.Role, entry.TurnID, entry.Message.InputID)
		part := header + pickerEscaped(entry.Message.Text+fileSummaryText(entry.Files), 32768+8192, true)
		if entry.Truncated {
			part += "\n[Message truncated]"
		}
		part += "\n\n"
		if b.Len()+len(part) > budget {
			// 即使前一条恰好填满预算，也回收尾部空间以保留省略标记。
			prefix := b.String() + part
			end := budget - len(marker)
			for end > 0 && !utf8.RuneStart(prefix[end]) {
				end--
			}
			return prefix[:end] + marker
		}
		b.WriteString(part)
	}
	return b.String()
}

// View 只渲染当前拥有终端焦点的投影。
func (m StartupModel) View() string {
	if m.closing && m.finalNotice != "" {
		if m.request.Operation.CreatesJournal() {
			return pickerWrapped(pickerEscaped(m.finalNotice, 2048, true), m.width, m.height, 0)
		}
		return pickerWrapped(pickerSafe(m.finalNotice, 1024), m.width, m.height, 0)
	}
	switch m.phase {
	case shellChat:
		// 聊天内部按行拼接。Bubble Tea 将末尾换行算作空行，满屏时会挤掉首行光标。
		chat := *m.chat
		chat.hardwareCaret = m.terminal.frame.caret || m.terminal.blurred
		chat.estimate = m.terminal.exchange != nil && !m.terminal.measured
		view := strings.TrimSuffix(chat.View(), "\n")
		if m.terminal.measured && chat.focus() == focusTranscript {
			view += strings.Repeat("\n", max(0, m.height-1-strings.Count(view, "\n")))
		}
		if chat.focus() == focusApproval && m.presentation.page != 0 {
			view = m.presentation.stamp() + view
		}
		return m.terminal.stamp() + view
	case shellOpening:
		if m.request.Operation == PickerSelectModel {
			return pickerWrapped("Preparing model…\nEsc: cancel", m.width, m.height, 0)
		}
		if m.request.Operation == PickerGenerateSummary {
			text := "Checking summary request…"
			if m.models.progress.Generating {
				text = "Generating summary on " + m.config.Profile + "…"
			}
			return pickerWrapped(text+"\nEsc: cancel", m.width, m.height, 0)
		}
		if m.request.Operation == PickerReviewTransfer || m.request.Operation == PickerReviewSummary {
			return pickerWrapped("Checking committed history…\nEsc: cancel", m.width, m.height, 0)
		}
		if m.request.Operation == PickerRewind {
			return pickerWrapped("Loading rewind points…\nEsc: cancel", m.width, m.height, 0)
		}
		return pickerWrapped("Opening session chooser…\nEsc: cancel", m.width, m.height, 0)
	case shellRecovering:
		if m.request.Operation == PickerFresh {
			return pickerWrapped("Creating new session…\nEsc: cancel", m.width, m.height, 0)
		}
		if m.request.Operation == PickerBranch {
			return pickerWrapped("Creating branch…\nEsc: cancel", m.width, m.height, 0)
		}
		return pickerWrapped("Resuming session…\nEsc: cancel", m.width, m.height, 0)
	case shellCancelling:
		if m.models.page != modelClosed {
			return pickerWrapped("Cancelling model selection — waiting for cleanup", m.width, m.height, 0)
		}
		if m.request.Operation == PickerFresh {
			return pickerWrapped("Cancelling new session — waiting for cleanup", m.width, m.height, 0)
		}
		if m.request.Operation == PickerBranch {
			return pickerWrapped("Cancelling branch — waiting for cleanup", m.width, m.height, 0)
		}
		if m.request.Operation == PickerRewind {
			return pickerWrapped("Cancelling rewind — waiting for cleanup", m.width, m.height, 0)
		}
		return pickerWrapped("Cancelling resume — waiting for cleanup", m.width, m.height, 0)
	case shellRetiring:
		return pickerWrapped("Switching sessions — closing previous session", m.width, m.height, 0)
	default:
		if m.models.page != modelClosed {
			return m.modelView()
		}
		if m.rewind.browseID != 0 {
			return m.rewind.view(m.width, m.height)
		}
		return m.picker.view()
	}
}

func wrapPicker(text string, width int) []string {
	return strings.Split(ansi.Hardwrap(text, max(1, width), true), "\n")
}

func pickerWrapped(text string, width, height, scroll int) string {
	return fitPickerLines(visibleLines(wrapPicker(text, width), scroll, height), width)
}

const previewHeading = "Resume a session\nRead-only preview · Esc back"

// 预览只在收到结果时转义一次，宽度变化时再折行，滚动不重建正文。
func previewText(preview SessionPreview) string {
	lines := []string{previewHeading}
	if preview.Title != "" {
		lines = append(lines, "Title: "+string(preview.Title))
	}
	if parent := preview.ParentThreadID; parent.Valid() {
		lines = append(lines, "Branch of: "+string(parent))
	}
	if len(preview.Messages) == 0 {
		lines = append(lines, "No visible text in this session")
	}
	if preview.Incomplete {
		lines = append(lines, "Incomplete journal · committed prefix only")
	}
	if preview.Truncated {
		lines = append(lines, "Preview truncated")
	}
	return strings.Join(append(lines, previewBody(preview)), "\n")
}

func (m pickerModel) panelLines() ([]string, int) {
	if m.previewOpen {
		if m.preview != nil {
			return m.preview, m.height
		}
		status := m.failure
		if m.busy {
			status = "Loading preview…"
		}
		return wrapPicker(previewHeading+"\n"+status, m.width), m.height
	}
	entry, _ := m.selection()
	if m.details {
		return wrapPicker(m.detailsText(entry), m.width), m.height
	}
	text := "Session was created in another directory.\n" + pickerSafe(entry.CWD, 512) + "\nContinue using the current directory and its instructions?\n" + pickerSafe(m.config.CWD, 512) + "\n↑↓ scroll · Tab switch · Enter confirm · Esc back"
	return wrapPicker(text, m.width), m.height - 1
}

func (m pickerModel) view() string {
	if !m.previewOpen && !m.details && !m.confirm {
		return m.listView()
	}
	if m.confirm && !m.confirmFits() {
		return pickerWrapped("Enlarge terminal · Esc back", m.width, m.height, 0)
	}
	lines, height := m.panelLines()
	body := fitPickerLines(visibleLines(lines, m.scroll, height), m.width)
	if !m.confirm {
		return body
	}
	// 列表错误只能出现在列表中，不能覆盖可提交的确认选项。
	if m.confirmProceed {
		return body + "\n" + confirmContinue
	}
	return body + "\n" + confirmReturn
}

func fitPickerLines(lines []string, width int) string {
	var out strings.Builder
	for i, line := range lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(ansi.Truncate(line, max(1, width), ""))
	}
	return out.String()
}

func (m pickerModel) pickerTime(timestamp time.Time) string {
	location := m.config.Location
	if location == nil {
		location = time.UTC
	}
	return timestamp.In(location).Format("2006-01-02 15:04:05 -0700")
}

func (m pickerModel) detailsText(entry SessionEntry) string {
	text := string(entry.ThreadID) + "\n" + pickerSafe(string(entry.Family), 256) + " / " + pickerSafe(entry.Wire, 256) + "\n" + pickerSafe(entry.Model, 256) + "\nCreated in: " + pickerSafe(entry.CWD, 512)
	if entry.Title != "" {
		text = "Title: " + string(entry.Title) + "\nUpdated: " + m.pickerTime(entry.UpdatedAt) + "\n" + text
	}
	if parent := entry.ParentThreadID; parent.Valid() {
		text += "\nBranch of: " + string(parent)
	}
	if m.source.Valid() && entry.CWD != m.config.CWD {
		text += "\nUse a compatible configuration in the original directory.\n" + m.config.mounted().profileRecovery(entry.ThreadID, false)
	} else {
		text += "\nResume in: " + pickerSafe(m.config.CWD, 512)
	}
	if !m.compatible(entry) {
		text += "\n" + m.compatibilityDifference(entry)
	}
	return text + "\nEsc back · ↑↓ scroll"
}

func (m pickerModel) compatibilityDifference(e SessionEntry) string {
	var fields []string
	if e.Family != m.config.Family {
		fields = append(fields, "provider "+pickerSafe(string(e.Family), 256)+" != "+pickerSafe(string(m.config.Family), 256))
	}
	if e.Wire != m.config.Wire {
		fields = append(fields, "wire "+pickerSafe(e.Wire, 256)+" != "+pickerSafe(m.config.Wire, 256))
	}
	if e.Model != m.config.Model {
		fields = append(fields, "model "+pickerSafe(e.Model, 256)+" != "+pickerSafe(m.config.Model, 256))
	}
	if !e.ServiceMatched {
		fields = append(fields, "service differs")
	}
	return "Incompatible: " + strings.Join(fields, "; ")
}

func pickerScope(all bool) string {
	if all {
		return "All directories"
	}
	return "Current directory"
}

func briefScope(all bool) string {
	if all {
		return "All"
	}
	return "Here"
}

const (
	confirmContinue = "> Continue   Return"
	confirmReturn   = "> Return     Continue"
)

func (m pickerModel) confirmFits() bool {
	return m.height >= 2 && m.width >= max(len(confirmContinue), len(confirmReturn))
}

func queryEscape(r rune) bool {
	return r != '\u200d' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp))
}

// queryTail 按原文字素切分后再转义，左侧省略时保留完整转义单元和组合表情。
func queryTail(query string, width int) string {
	if width <= 0 {
		return ""
	}
	if !strings.ContainsFunc(query, queryEscape) && ansi.StringWidth(query) <= width {
		return query
	}
	var units []string
	size := 0
	g := uniseg.NewGraphemes(query)
	for g.Next() {
		unit := g.Str()
		if strings.ContainsFunc(unit, queryEscape) {
			unit = pickerSafe(unit, 256)
		}
		units = append(units, unit)
		size += ansi.StringWidth(unit)
	}
	if size <= width {
		return strings.Join(units, "")
	}
	width--
	start := len(units)
	for start > 0 {
		width -= ansi.StringWidth(units[start-1])
		if width < 0 {
			break
		}
		start--
	}
	return "…" + strings.Join(units[start:], "")
}

type pickerLayout struct {
	before, after []string
	rows          int
}

func (m pickerModel) listHeader() string {
	const heading = "Resume a session"
	w := m.window
	if w.total == 0 {
		return heading
	}
	position := fmt.Sprintf("%d of %d", w.index+1, w.total)
	switch {
	case m.width >= len(heading)+len(position)+3:
		return heading + " · " + position
	case m.width >= len(position):
		return position
	default:
		return fmt.Sprintf("%d/%d", w.index+1, w.total)
	}
}

func (m pickerModel) searchLines(header string) []string {
	w := m.window
	prefix := "> "
	switch {
	case m.refreshing:
		prefix = "Refreshing… "
	case !m.current && (m.busy || m.failure == ""):
		prefix = "Searching… "
	case !m.current:
		prefix = "Search: "
	case w.locating:
		prefix = "Locating… "
	}
	if m.width < ansi.StringWidth(prefix)+4 && prefix != "> " {
		prefix = "… "
	}
	scope := pickerScope(m.all) + " · metadata search"
	if m.width < len(pickerScope(m.all)) {
		scope = briefScope(m.all) + " · metadata"
	}
	lines := []string{header, scope, prefix + queryTail(m.query, m.width-ansi.StringWidth(prefix))}
	if !m.current && w.total > 0 {
		previous := "Previous results: " + pickerScope(w.all)
		if len(previous) > m.width {
			previous = "Old: " + briefScope(w.all)
		}
		lines = append(lines, previous)
	}
	for _, status := range []string{m.refreshFailure, m.inputFailure} {
		if status != "" {
			lines = append(lines, status)
		}
	}
	if m.warning != "" {
		warning := "All storage: results may be stale or missing"
		if m.width >= 55 && m.height-len(lines) >= 5 {
			warning = strings.TrimSpace(m.warning)
		}
		lines = append(lines, wrapPicker(warning, m.width)...)
	}
	return lines
}

// layout 是导航和渲染共同使用的可见行预算，不依赖已加载页的长度。
func (m pickerModel) layout() pickerLayout {
	w := m.window
	header := m.listHeader()
	lines := m.searchLines(header)
	available := m.height - len(lines)
	tooNarrow := m.width < 10 || w.total > 0 && ansi.StringWidth(header) > m.width
	if tooNarrow || available < 1 || available == 1 && m.failure != "" {
		return pickerLayout{before: []string{"Enlarge terminal", lines[2], header, m.failure}}
	}
	// 短窗口优先为选中项和相邻行留出位置，再补辅助提示和完整身份。
	reserved := min(3, max(1, w.total), available)
	hints := m.listHints()
	if m.failure != "" {
		hints[0] = m.failure
		reserved = min(reserved, available-1)
	}
	hints = hints[:min(len(hints), available-reserved)]
	if entry, ok := w.at(w.index); ok {
		status := "compatible"
		if !m.compatible(entry) {
			status = "incompatible"
			if !entry.ServiceMatched {
				status = "service differs"
			}
		}
		meta := wrapPicker("ID: "+string(entry.ThreadID), m.width)
		meta = append(meta, pickerSafe(string(entry.Family)+" / "+entry.Wire, 256)+" · "+pickerSafe(entry.Model, 256)+" · "+status, pickerSafe(entry.CWD, 512))
		budget := available - len(hints) - reserved
		lines = append(lines, meta[:min(len(meta), budget)]...)
	}
	return pickerLayout{lines, hints, min(SessionPageSize, m.height-len(lines)-len(hints))}
}

func (m pickerModel) listHints() []string {
	exit := "Esc exit"
	if m.query != "" {
		exit = "Esc clear"
	} else if m.source.Valid() {
		exit = "Esc back"
	}
	actions := "Ctrl+A scope · Ctrl+R refresh"
	if !m.current || m.window.total == 0 {
		return []string{"Ctrl+A scope", "Ctrl+R refresh · " + exit}
	}
	// 定位期间仍接收连续翻屏，切换提示不能改变本次翻屏的行数。
	navigation := "↑↓ select · PgUp/PgDn scroll"
	if m.window.locating {
		return []string{navigation, actions + " · " + exit}
	}
	return []string{navigation + " · Tab details · Enter resume", actions + " · Ctrl+V preview · " + exit}
}

func (m pickerModel) listView() string {
	layout := m.layout()
	lines := layout.before
	w := m.window
	start, end := w.visible(layout.rows)
	for i := start; i < end; i++ {
		e, _ := w.at(i)
		prefix := "  "
		if i == w.index {
			prefix = "> "
			if !m.current || w.locating {
				prefix = "· "
			}
		}
		if e.ParentThreadID.Valid() {
			if m.width < 20 {
				prefix += "↳ "
			} else {
				prefix += "Branch · "
			}
		}
		updated := m.pickerTime(e.UpdatedAt)
		var text string
		if e.Title != "" {
			text = string(e.Title) + " · " + updated + " " + pickerSafe(string(e.Family)+" / "+e.Model, 256)
		} else {
			text = updated + " " + pickerSafe(e.Model, 256) + " " + pickerSafe(e.CWD, 512)
		}
		lines = append(lines, prefix+ansi.Truncate(text, max(0, m.width-ansi.StringWidth(prefix)), "…"))
	}
	if layout.rows > 0 && w.total == 0 && m.current {
		switch {
		case w.scopeCount > 0:
			lines = append(lines, "No matching sessions · Esc clear · Ctrl+A scope")
		case m.source.Valid():
			lines = append(lines, "No other sessions in this scope")
		default:
			lines = append(lines, "No sessions in this scope")
		}
	}
	lines = append(lines, layout.after...)
	return fitPickerLines(lines[:min(len(lines), m.height)], m.width)
}
