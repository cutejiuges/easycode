package tui

import (
	"fmt"
	"strings"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func commandConclusion(a protocol.ToolActivityPayload) string {
	return "Background command · " + activityOutcome(a) + " · /ps · " + strings.Join(strings.Fields(commandDisplayText(a.Summary)), " ")
}

func (m Model) canOfferCommand() bool {
	v := &m.commands
	a := v.update.Current
	return (m.background.update.Current == nil || m.background.update.Current.Phase != protocol.BackgroundAgentOffered) && a != nil && a.Phase == protocol.ShellOffered && a.Target.Turn == m.activeTurnID && !m.history.toolClosed[a.Target.Invocation] && v.accepted && v.pending == "" && !v.blurred && m.chatComposerEditable() && m.editor.composer.text == "" && m.editor.candidateRows() == 0 && m.help.surface != helpShortcuts && m.handoffIntent == nil
}

func (v *commandPanel) phase() string {
	a := v.update.Current
	if a == nil {
		return ""
	}
	switch a.Phase {
	case protocol.ShellTransferring:
		return "Moving to background…"
	case protocol.ShellStopping:
		return "Stopping"
	case protocol.ShellDraining:
		return "Draining"
	case protocol.ShellSaving:
		return "Saving"
	case protocol.ShellRunning:
		if v.pending != "" {
			return "Stop requested"
		}
		return "Running"
	}
	return ""
}

func (v *commandPanel) stats() string {
	p := v.update.Current.Progress
	return fmt.Sprintf("%ds · stdout %d B / %d lines · stderr %d B / %d lines", v.elapsed/1000, p.StdoutBytes, p.StdoutLines, p.StderrBytes, p.StderrLines)
}

func (m Model) commandLines(w, available int) ([]string, bool, bool) {
	v := &m.commands
	if m.canOfferCommand() {
		hint := "Ctrl+B to run in background"
		if v.tmux {
			hint = "Ctrl+B Ctrl+B to background (tmux default)"
		}
		if ansi.StringWidth(hint) <= w {
			return []string{hint}, true, false
		}
	}
	var lines []string
	if a := v.update.Current; a != nil && a.Phase != protocol.ShellOffered {
		header := v.phase() + " · /ps"
		if a.Phase == protocol.ShellRunning || a.Phase == protocol.ShellStopping {
			header = "1 background · " + header
		}

		if a.Waiting {
			header += " · Changes waiting"
		}
		lines = append(lines, truncateRunes(header+" · "+v.stats(), w))
		if tail := strings.TrimRight(commandDisplayText(a.Progress.Recent), "\n"); tail != "" && available > 2 {
			parts := strings.Split(tail, "\n")
			for _, s := range parts[max(0, len(parts)-min(3, available-2)):] {
				lines = append(lines, truncateRunes("  "+s, w))
			}
		}
	}
	if len(lines) < available {
		if v.failed {
			lines = append(lines, truncateRunes("Command history unavailable · /ps", w))
		} else if len(v.notices) > 0 {
			return append(lines, truncateRunes(v.notices[0], w)), false, true
		} else if v.notice != "" {
			lines = append(lines, truncateRunes(v.notice, w))
		}
	}
	return lines, false, false
}

func (v *commandPanel) canStop(w, h int) bool {
	a := v.update.Current
	row := v.selection()
	return w >= 40 && h >= 8 && v.open && v.accepted && !v.failed && !v.blurred && v.pending == "" && a != nil && a.Phase == protocol.ShellRunning && row.Call.Activity.InvocationID == a.Target.Invocation && row.Call.CommandSequence == 0 && row.Command != ""
}

func (m *Model) leaveCommandDetail() {
	v := &m.commands
	if v.detail && m.history.detailOpen {
		m.history.leaveChangeDetail()
	}
	v.detail, v.confirm, v.stop, v.scroll = false, false, false, 0
}

// 确认和活动详情共用相同的命令与目录换行。确认从首行读，活动详情默认跟随末尾。
func (v *commandPanel) commandBody(width int) []string {
	row := v.selection()
	text := "In " + commandDirectory(row.Call.Activity.Workdir) + "\n$ " + commandDisplayText(row.Command)
	if a := v.update.Current; !v.confirm && a != nil && a.Target.Invocation == row.Call.Activity.InvocationID && a.Progress.Recent != "" {
		text += "\n" + commandDisplayText(a.Progress.Recent)
	}
	return wrapApprovalDiff(text, width)
}

func (v *commandPanel) scrollBody(key tea.KeyType, width, height int) bool {
	space := max(1, height-3)
	var delta int
	switch key {
	case tea.KeyUp:
		delta = -1
	case tea.KeyDown:
		delta = 1
	case tea.KeyPgUp:
		delta = -space
	case tea.KeyPgDown:
		delta = space
	default:
		return false
	}
	last := max(0, len(v.commandBody(width))-space)
	offset := &v.confirmScroll
	if !v.confirm {
		offset, delta = &v.scroll, -delta
	}
	*offset = min(last, max(0, min(last, *offset)+delta))
	return true
}

func (m Model) commandKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	v := &m.commands
	if key.Paste || key.Alt || v.blurred {
		v.stop = false
		return m, nil
	}
	if key.Type == tea.KeyEsc || key.Type == tea.KeyCtrlC {
		switch {
		case v.confirm:
			v.confirm, v.stop = false, false
		case v.detail:
			m.leaveCommandDetail()
		default:
			if v.request != nil {
				v.request.revoke()
				v.request, v.dirty = nil, true
			}
			v.open = false
			v.rows = nil
		}
		return m, nil
	}
	canStop := v.canStop(m.width, m.height)
	if v.confirm && !canStop {
		v.confirm, v.stop = false, false
		return m, nil
	}
	if (v.confirm || v.detail && !m.history.detailOpen && !v.failed) && v.scrollBody(key.Type, m.widthOrDefault(), m.heightOrDefault()) {
		return m, nil
	}
	if v.confirm {
		switch key.Type {
		case tea.KeyLeft:
			v.stop = false
		case tea.KeyRight:
			v.stop = true
		case tea.KeyEnter:
			if v.stop {
				return m.sendShellControl(true)
			}
			v.confirm = false
		}
		return m, nil
	}
	if key.Type == tea.KeyRunes && string(key.Runes) == "x" && canStop && v.shown == (commandFrame{target: v.update.Current.Target, panel: true}) {
		v.confirm, v.stop, v.confirmScroll = true, false, 0
		return m, nil
	}
	if len(v.rows) == 0 || v.failed {
		return m, nil
	}
	if v.detail && m.history.detailOpen {
		read := m.history.handleTranscriptBrowserKey(key)
		return m, m.readDetail(read)
	}
	switch key.Type {
	case tea.KeyUp:
		v.selected = max(0, v.selected-1)
	case tea.KeyDown:
		v.selected = min(len(v.rows)-1, v.selected+1)
	case tea.KeyEnter:
		if !v.detail {
			v.detail = true
			if row := v.selection(); row.Call.CommandSequence != 0 {
				read := m.history.enterToolDetail(row.Call)
				return m, m.readDetail(read)
			}
		}
	}
	return m, nil
}

func stopChoices(subject string, stop bool) string {
	if stop {
		return "  Keep running    › Stop " + subject
	}
	return "› Keep running      Stop " + subject
}

func (m Model) renderCommands() string {
	v := &m.commands
	w, h := m.widthOrDefault(), m.heightOrDefault()
	if h < 5 || w < 20 {
		return truncateRunes("Background · Esc", w)
	}
	var lines []string
	add := func(text string) { lines = append(lines, truncateRunes(text, w)) }
	add("Background commands")
	if v.failed {
		lines[0] = truncateRunes("Stale · Esc, then /ps to retry", w)
	}
	if len(v.rows) == 0 {
		if v.failed {
			add("History unavailable")
		} else if v.request != nil {
			add("Loading…")
		} else {
			add("No background commands")
		}
		add("Esc back")
		return strings.Join(lines, "\n")
	}
	row := v.selection()
	canStop := v.canStop(w, h)
	if v.confirm && canStop {
		lines[0] = "Stop background command?"
		body := v.commandBody(w)
		start := min(v.confirmScroll, max(0, len(body)-(h-3)))
		lines = append(lines, body[start:min(len(body), start+h-3)]...)
		add(stopChoices("command", v.stop))
		add("←/→ choose · Enter · ↑/↓ read · Esc")
		return strings.Join(lines, "\n")
	}
	if v.detail && m.history.detailOpen {
		title := m.history.transcriptToolTitle(transcriptDetailItem{TranscriptListItem: row.Call})
		if v.failed {
			title = "Stale · " + title
		}
		return strings.Join(m.history.transcriptDetailLines(w, h, title, "Esc: background commands"), "\n")
	}
	footer := "↑/↓ select · Enter details · Esc back"
	if v.detail {
		footer = "↑/↓ read · Esc back"
	}
	if canStop {
		footer = "x stop · " + footer
	}
	if v.detail {
		if a := v.update.Current; a != nil && row.Call.Activity.InvocationID == v.activeID() {
			add(v.phase() + " · " + v.stats())
			body := v.commandBody(w)
			space := h - 3
			start := max(0, len(body)-space-v.scroll)
			lines = append(lines, body[start:min(len(body), start+space)]...)
		} else {
			add("Updating…")
		}
	} else {
		space := h - len(lines) - 1
		start := max(0, v.selected-space+1)
		for i := start; i < min(len(v.rows), start+space); i++ {
			line := v.rows[i]
			a := line.Call.Activity
			prefix := "  "
			if i == v.selected {
				prefix = "› "
			}
			status := activityOutcome(a)
			if line.Call.CommandSequence == 0 {
				status = "Updating…"
				if a.InvocationID == v.activeID() {
					status = v.phase() + fmt.Sprintf(" %ds", v.elapsed/1000)
				}
			}
			add(prefix + status + " · " + strings.Join(strings.Fields(commandDisplayText(a.Summary)), " "))
		}
	}
	add(footer)
	return strings.Join(lines, "\n")
}

func commandDirectory(dir string) string {
	if dir == "" {
		return "."
	}
	return commandDisplayText(dir)
}
