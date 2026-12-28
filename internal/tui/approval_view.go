package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type approvalPanel struct {
	lines                []string
	area                 screenArea
	scroll, count        int
	disabled, pathHidden bool
}

// 长内容保留几行上文。决定、范围和至少一行审阅正文优先。
func reviewHeight(space, screen int) int {
	if screen < 14 {
		return space
	}
	return max(1, space-min(6, screen/4))
}

// 与输入框共用聊天主线。审核期间仅底部接管按键，原阅读锚点和草稿保持不变。
func (m Model) approvalPanel() approvalPanel {
	var p approvalPanel
	if m.approval.command() {
		p = m.commandPanel()
	} else {
		p = m.filePanel()
	}
	n := m.heightOrDefault() - len(p.lines)
	if n > 0 {
		p.lines = append(m.approvalContext(n), p.lines...)
		p.area.top += n
		p.area.bottom += n
	}
	return p
}

func (m Model) approvalContext(n int) []string {
	rows := make([]string, n)
	w := m.widthOrDefault()
	h, o := &m.history, m.approval
	i := 0
	if n >= 3 {
		i = 1
		rows[0] = truncateRunes("EasyCode "+m.version, w)
	}

	if h.main.newer || h.reading.detached || h.detailOpen || h.review.open || h.main.handoff != nil || len(h.markdown.lines) != len(h.reading.anchors) {
		if h.livePrompt.TurnID == o.turnID && h.livePrompt.Text != "" {
			rows[i] = truncateRunes(roleMarker(h.markdown.color, ">", "›")+strings.Join(strings.Fields(commandDisplayText(h.livePrompt.Text)), " "), w)
		}
		return rows
	}
	// 历史页已完成的工具保留。隐藏当前审批和同批尚未获准的调用。
	j := n
	for idx := len(h.markdown.lines) - 1; idx >= 0 && j > i; idx-- {
		a := h.reading.anchors[idx]
		if id := a.invocation; id != "" {
			if _, pending := h.toolActivities[id]; pending || id == o.request.InvocationID || o.command() && id == o.exec.previous.invocation {
				continue
			}
			if item, ok := h.mainItem(a.key.cursor); ok && item.activity != nil && !hasToolResult(*item.activity) && !h.toolClosed[id] {
				continue
			}
		}
		j--
		rows[j] = truncateRunes(h.markdown.lines[idx], w)
	}
	if j > i {
		copy(rows[i:], rows[j:])
		clear(rows[i+n-j:])
	}
	return rows
}

func (o *approvalOverlay) feedbackRows() []string {
	return strings.Split(strings.TrimSuffix(o.feedback.inputView(true), "\n"), "\n")
}

func (o *approvalOverlay) prepareFile(width int) {
	w := min(120, max(28, width))
	if o.fileWidth == w {
		return
	}
	o.fileWidth = w
	if v := o.request.MCP; v != nil {
		o.seen, o.scroll, o.atEnd, o.selected = 0, 0, false, 1
		o.fileHeader = []string{truncateRunes(v.Server+" · "+v.Tool, w)}
		body := fmt.Sprintf("%s · %s · %s\n%s\n30s · result preview %d B\nArguments\n%s", v.Source, v.Server, v.Tool, v.ModelName, v.Allowance, protocol.VisibleApprovalText(v.Arguments))
		o.fileRows = wrapApprovalDiff(body+"\n"+o.request.Reason, w)
		return
	}
	path := "Path: " + protocol.VisibleApprovalText(o.request.RelativePath)
	o.fileHeader = wrapApprovalDiff(path, w)
	var rows []string
	if len(o.fileHeader) > 2 {
		rows = o.fileHeader
		o.fileHeader = []string{truncateRunes(path, w)}
	}

	if o.request.InputRewrite.Kind() == protocol.PreInputSelected {
		o.fileHeader = append(o.fileHeader, "Input changed · PreToolUse")
	}
	reason := protocol.VisibleApprovalText(o.request.Reason)
	if o.createOnly() && o.request.InputRewrite.Kind() != protocol.PreInputSelected {
		o.fileHeader = append(o.fileHeader, wrapApprovalDiff(reason, w)...)
	} else {
		if o.createOnly() {
			o.fileHeader = append(o.fileHeader, "Never overwrite")
		}
		rows = append(rows, wrapApprovalDiff("Risk: "+reason, w)...)
	}
	diff := strings.TrimSuffix(o.request.Presentation.Text(), "\n")
	// 保留真实换行。Patch 中的控制符以码点显示，不让其变成终端指令。
	if o.request.Presentation.Kind == protocol.PresentationPatch {
		var safe strings.Builder
		for _, r := range diff {
			if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				fmt.Fprintf(&safe, "\\u{%04X}", r)
			} else {
				safe.WriteRune(r)
			}
		}
		diff = safe.String()
	}
	o.fileRows = append(rows, wrapApprovalDiff(diff, w)...)
}

func (o *approvalOverlay) fileControls(w int, color, stopping bool) []string {
	options := []string{"Yes, allow once", "Yes, allow all edits during this session", "No"}
	if o.request.Capability == "fs.write" {
		options[1] = "Yes, allow creating and overwriting files this session"
	}
	if o.createOnly() {
		options = []string{"Yes, create once", "No"}
	}
	if o.request.MCP != nil {
		options = []string{"Yes, allow once", "No"}
	}
	if o.feedback.text != "" {
		for i, d := range o.request.Decisions {
			if d == protocol.ApprovalDeny {
				options[i] = "No + feedback"
			}
		}
	}
	var lines []string
	for i, name := range options {
		prefix := "  "
		if i == o.selected {
			prefix = roleMarker(color, ">", "›")
		}
		for _, s := range strings.Split(ansi.Wordwrap(name, w-2, ""), "\n") {
			line := prefix + s
			if i == o.selected {
				line = styled(color, "1;36", line)
			}
			lines = append(lines, line)
			prefix = "  "
		}
	}
	hint := "↑↓ choose · Enter decide · Esc stop"
	switch {
	case stopping:
		return append(lines, "Stopping…")
	case o.submitted:
		return append(lines, truncateRunes(o.note, w))
	case o.editing:
		const prompt = "Feedback (what should EasyCode do instead?): "
		input := o.feedbackRows()
		if len(input) == 1 && ansi.StringWidth(prompt+input[0]) <= w {
			lines = append(lines, prompt+strings.TrimPrefix(input[0], "> "))
		} else {
			lines = append(lines, "Feedback (send with No)")
			lines = append(lines, input...)
		}
		hint = "Enter deny · Esc back"
	case o.request.Decisions[o.selected] == protocol.ApprovalDeny:
		hint = "↑↓ choose · Enter deny · Tab feedback · Esc stop"
	}
	if o.note != "" {
		hint = o.note
	} else if ansi.StringWidth(hint) > w {
		hint = "↑↓ Enter · Esc stop"
		if o.request.Decisions[o.selected] == protocol.ApprovalDeny {
			hint = "↑↓ Enter · Tab · Esc stop"
		}
	}
	return append(lines, styled(color, "2", truncateRunes(hint, w)))
}

func (m Model) filePanel() approvalPanel {
	o := m.approval
	w, h := m.widthOrDefault(), m.heightOrDefault()
	tiny := func() approvalPanel {
		msg := "Approval disabled: resize · Esc stop"
		if o.rewriteTooSmall(w, h) {
			msg = "Approval disabled: resize terminal to at least 32×18. Esc: cancel."
		}
		if m.turnStop != nil {
			msg = "Stopping…"
		}
		rows := wrapApprovalDiff(msg, w)
		return approvalPanel{disabled: true, lines: rows[:min(h, len(rows))]}
	}
	if w < 28 || o.rewriteTooSmall(w, h) {
		return tiny()
	}
	w = o.fileWidth
	color := m.history.markdown.color
	title := "Approve file patch"
	if o.request.MCP != nil {
		title = "Allow MCP tool call?"
	} else {
		switch o.request.Presentation.Kind {
		case protocol.PresentationWriteCreate:
			title = "Create file"
			if o.createOnly() {
				title += " · " + o.request.Presentation.WriteCreate.Source
			}
		case protocol.PresentationWriteOverwrite:
			title = "Overwrite file"
		}
	}
	controls := o.fileControls(w, color, m.turnStop != nil)
	if m.workMode.mode == domain.WorkModePlan {
		controls = append(controls, planModeLabel)
	}
	space := h - 2 - len(o.fileHeader) - len(controls)
	if space < 1 {
		return tiny()
	}
	p := approvalPanel{count: len(o.fileRows)}
	size := min(p.count, reviewHeight(space, h))
	p.scroll = min(o.scroll, p.count-size)
	if o.atEnd {
		p.scroll = p.count - size
	}
	end := p.scroll + size
	p.lines = append(p.lines, styled(color, "1;33", title+" "+strings.Repeat("─", max(0, w-ansi.StringWidth(title)-1))))
	for _, s := range o.fileHeader {
		p.lines = append(p.lines, styled(color, "1", s))
	}
	if size < p.count {
		position := fmt.Sprintf("%d-%d/%d · PgUp/PgDn", p.scroll+1, end, p.count)
		p.lines = append(p.lines, styled(color, "2", truncateRunes(position, w)))
	}
	p.area = screenArea{0, len(p.lines), w, len(p.lines) + size}
	for _, s := range o.fileRows[p.scroll:end] {
		tone := ""
		switch {
		case strings.HasPrefix(s, "+"):
			tone = "32"
		case strings.HasPrefix(s, "-"):
			tone = "31"
		case strings.HasPrefix(s, "@@"):
			tone = "36"
		}
		p.lines = append(p.lines, styled(color, tone, s))
	}
	p.lines = append(p.lines, controls...)
	return p
}

// commandDisplayText 仅清理终端投影，保留原始候选和持久化结果的字节语义。
func commandDisplayText(value string) string {
	return strings.Map(func(character rune) rune {
		if character == '\n' || character == '\t' {
			return character
		}
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return '�'
		}
		return character
	}, value)
}

func wrapApprovalDiff(diff string, width int) []string {
	return strings.Split(ansi.Hardwrap(diff, max(1, width), true), "\n")
}
