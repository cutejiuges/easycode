package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type commandReview struct {
	previous                    commandReceipt
	outcome                     string
	full                        bool
	width, scroll, reviewScroll int
	directory                   string
	pathLines, pathSeen         int
	command, review             []commandLine
}

type commandLine struct {
	text   string
	offset int
}

const linuxCLIFileScope = "CLI file may be read and run"

// 按源字节重定位。实际换行和终端折行使用不同的栏标。
func reviewLines(text string, width int, command bool) []commandLine {
	layout := buildComposerLayout(text, width-2)
	lines := make([]commandLine, 0, len(layout.rows))
	for _, r := range layout.rows {
		pos := int(layout.points[r.first].offset)
		prefix := "  "
		if command {
			switch {
			case pos == 0:
				prefix = "$ "
			case text[pos-1] == '\n':
				prefix = "| "
			default:
				prefix = ": "
			}
		}
		lines = append(lines, commandLine{prefix + r.display, pos})
	}
	return lines
}

func (o *approvalOverlay) prepareCommand(width int) {
	e := o.exec
	w := max(12, min(120, width))
	if e.width == w {
		return
	}
	e.width = w
	dir := o.request.RelativePath
	if dir == "" {
		dir = "."
	}
	e.directory = protocol.VisibleApprovalText(dir)
	command := strings.NewReplacer("\t", "\\t", "\r", "\\r").Replace(o.request.Command)
	cmd := reviewLines(command, w, true)
	directory := "In " + e.directory
	full := reviewLines(directory, w, false)
	e.pathLines = len(full)
	e.pathSeen = 0
	// 每段偏移按原文长度累加，不能把随宽度变化的屏幕前缀计入。
	appendRows := func(rows, section []commandLine, base int) []commandLine {
		for _, row := range section {
			row.offset += base
			rows = append(rows, row)
		}
		return rows
	}
	timeout := fmt.Sprintf("Timeout %d ms", o.request.TimeoutMillis)
	full = appendRows(full, reviewLines(timeout, w, false), len(directory)+1)
	start := len(directory) + len(timeout) + 2
	full = appendRows(full, cmd, start)
	detail := o.request.Reason
	if linuxCommandsSupported() {
		detail += "\n" + linuxCLIFileScope + ".\nNo extra access to the\ninstallation directory."
	}
	reason := reviewLines(detail, w, false)
	full = appendRows(full, reason, start+len(command)+1)
	if o.request.InputRewrite.Kind() == protocol.PreInputSelected {
		cmd = appendRows(cmd, reason, len(command)+1)
	}
	if len(e.command) > 0 {
		at := func(old, next []commandLine, scroll int) int {
			pos := old[min(scroll, len(old)-1)].offset
			return sort.Search(len(next), func(i int) bool { return next[i].offset > pos }) - 1
		}
		e.scroll = at(e.command, cmd, e.scroll)
		e.reviewScroll = at(e.review, full, e.reviewScroll)
	}
	e.command, e.review = cmd, full

}

func (e *commandReview) directorySeen() bool { return e.pathSeen >= e.pathLines }

func commandChoice(i int) string {
	return [...]string{"Allow once", "Decline", "Abort turn"}[i]
}

// 目录省略时，核对过全览里连续显示的完整路径才能允许执行。
func (o *approvalOverlay) commandScope(small, color bool) ([]string, bool) {
	e := o.exec
	w := e.width
	timeout := fmt.Sprintf(" · %d ms", o.request.TimeoutMillis)
	dir := "In " + e.directory
	hidden := ansi.StringWidth(dir+timeout) > w && !e.directorySeen()
	meta := truncateRunes(dir, w-ansi.StringWidth(timeout)) + timeout
	policy := "Foreground · Workspace writes · No network"
	if commandsSupported() {
		policy = "Starts in foreground · Workspace writes · No network"
	}
	var lines []string
	switch {
	case small:
		lines = []string{meta, "Foreground · Workspace RW", "No network · Detached", "processes may survive"}
	case ansi.StringWidth(meta+" · "+policy) <= w:
		lines = []string{meta + " · " + policy, "Detached processes may survive"}
	default:
		lines = wrapApprovalDiff(meta+" · Foreground", w)
		lines = append(lines, "Workspace writes · No network", "Detached processes may survive")
	}
	if commandsSupported() {
		lines = append(lines, wrapApprovalDiff("You can background eligible commands later", w)...)
	}
	if linuxCommandsSupported() {
		lines = append(lines, wrapApprovalDiff(linuxCLIFileScope, w)...)
	}
	if hidden {
		lines = append(lines, styled(color, "1;33", "Ctrl+G review path"))
	}
	return lines, hidden
}

func (o *approvalOverlay) commandControls(small, color, stopping bool) []string {
	e := o.exec
	if o.editing && !stopping && !o.submitted {
		label := fmt.Sprintf("Send with No · %d/16384 B", len(o.feedback.text))
		return append(append([]string{label}, o.feedbackRows()...), "Enter deny · Esc back")
	}
	options := []string{"Yes, allow once", "No", "Abort turn"}
	if small {
		options[0] = "Yes once"
		if o.feedback.text != "" || e.width < 28 {
			options[2] = "Abort"
		}
	}
	if o.feedback.text != "" {
		options[1] = "No + feedback"
		if small {
			options[1] = "No+"
		}
	}
	for i, s := range options {
		if i == o.selected {
			options[i] = styled(color, "1;36", roleMarker(color, ">", "›")+s)
		} else {
			options[i] = "  " + s
		}
	}
	if small {
		options = []string{strings.Join(options, " ")}
	}
	if o.submitted || stopping {
		return options
	}
	hint := "↑↓ choose · Enter decide"
	if o.selected == 1 {
		hint += " · Tab feedback"
	}
	if small {
		hint = "↑↓ Enter · ^G info · Esc"
		if o.selected == 1 {
			hint = "↑↓ Enter · Tab · ^G · Esc"
		}
	} else {
		keys := "Ctrl+G review · Esc/Ctrl+C stop"
		if ansi.StringWidth(hint+" · "+keys) <= e.width {
			hint += " · " + keys
		} else {
			options = append(options, styled(color, "2", hint))
			hint = keys
		}
	}
	return append(options, styled(color, "2", hint))
}

func (m Model) commandPanel() approvalPanel {
	o := m.approval
	e := o.exec
	w, h := e.width, m.heightOrDefault()
	color := m.history.markdown.color
	tiny := func() approvalPanel {
		text := "Resize to review · Esc stop"
		if o.rewriteTooSmall(m.widthOrDefault(), h) {
			text = "Approval disabled: resize terminal to at least 32×18. Esc: cancel."
		}
		if m.turnStop != nil {
			text = "Stopping…"
		} else if o.submitted && o.note != "" {
			text = o.note + " · Esc stop"
		}
		return approvalPanel{disabled: true, lines: []string{truncateRunes(text, m.widthOrDefault())}}
	}
	if m.widthOrDefault() < 27 || h < 4 || o.rewriteTooSmall(m.widthOrDefault(), h) {
		return tiny()
	}
	small := w < 40 || h <= 10 || linuxCommandsSupported() && h <= 13
	title := fmt.Sprintf("Shell #%d", e.previous.number+1)
	if !small {
		title = fmt.Sprintf("Shell approval #%d", e.previous.number+1)
	}
	var head, foot []string
	p := approvalPanel{}
	body := e.command
	p.scroll = e.scroll
	if e.full {
		title += " · Review"
		body = e.review
		p.scroll = e.reviewScroll
		foot = []string{"^G back · PgUp/Dn · Esc stop"}
		if w < 32 {
			foot[0] = "^G back · PgUp/Dn · Esc"
		}
	} else {
		if !o.submitted && m.turnStop == nil {
			title += " · Waiting"
		}
		if r := e.previous; r.number != 0 {
			prev := fmt.Sprintf("Prev #%d %s", r.number, r.status())
			if w >= 60 {
				left := fmt.Sprintf("Previous #%d  ", r.number)
				right := "  " + r.status()
				prev = left + truncateRunes(r.summary, w-ansi.StringWidth(left+right)) + right
			}
			for _, line := range wrapApprovalDiff(prev, w) {
				head = append(head, styled(color, "2", line))
			}
		}
		if o.request.InputRewrite.Kind() == protocol.PreInputSelected {
			head = append(head, styled(color, "1;33", "Input changed · PreToolUse"))
		}
		foot, p.pathHidden = o.commandScope(small, color)
		controls := o.commandControls(small, color, m.turnStop != nil)
		foot = append(foot, controls...)
	}
	if m.turnStop != nil {
		foot = append(foot, "Stopping…")
	} else if o.note != "" {
		if (small || h-len(foot)-len(head) < 3) && !o.submitted && len(foot) > 0 {
			foot = foot[:len(foot)-1]
		}
		foot = append(foot, styled(color, "1;33", o.note))
	}
	if m.workMode.mode == domain.WorkModePlan {
		foot = append(foot, planModeLabel)
	}
	height := h - 1 - len(head) - len(foot)
	if height < 1 {
		return tiny()
	}
	height = reviewHeight(height, h)
	p.count = len(body)
	if p.count > height {
		title = fmt.Sprintf("Shell #%d", e.previous.number+1)
		if e.full {
			title += " Review"
		}
		pos := fmt.Sprintf(" · Lines %d–%d/%d", min(p.scroll, p.count-height)+1, min(p.scroll+height, p.count), p.count)
		if ansi.StringWidth(title+pos) > w {
			title = fmt.Sprintf("#%d", e.previous.number+1)
		}
		title += pos
	}
	height = min(height, p.count)
	p.scroll = max(0, min(p.scroll, p.count-height))
	spare := h - height - 1 - len(head) - len(foot)

	if p.count > height && !e.full && ansi.StringWidth(title)+10 <= w {
		title += " · PgUp/Dn"
	}
	if spare > 0 && w > 40 {
		title += " " + strings.Repeat("─", max(0, w-ansi.StringWidth(title)-1))
	}
	p.lines = append(p.lines, styled(color, "1;33", title))
	p.lines = append(p.lines, head...)
	p.area = screenArea{0, len(p.lines), w, len(p.lines) + height}
	for _, row := range body[p.scroll : p.scroll+height] {
		p.lines = append(p.lines, styled(color, "1;36", row.text[:2])+row.text[2:])
	}
	p.lines = append(p.lines, foot...)
	for i, s := range p.lines {
		p.lines[i] = truncateRunes(s, w)
	}
	return p
}
