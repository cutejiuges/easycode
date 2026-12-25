package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func (m Model) changeRows() int {
	if m.widthOrDefault() < 24 || m.heightOrDefault() < 6 {
		return 0
	}
	return m.heightOrDefault() - 5
}

func (m Model) renderChanges() string {
	h := &m.history
	r := &h.review
	w, rows := m.widthOrDefault(), m.changeRows()
	if rows == 0 {
		return truncateRunes("Changes · enlarge terminal", w)
	}
	active := r.turn.Valid() && r.turn == m.activeTurnID
	title := "Changes · Recent turn"
	if active {
		title = "Changes · Current turn"
	}
	var notices []string
	if r.switched {
		notices = append(notices, "New turn")
	}
	if r.request != nil {
		notices = append(notices, "Refreshing")
	}
	if r.failed && r.request == nil {
		title = "Changes · Unavailable"
	} else if len(notices) > 0 {
		status := strings.Join(notices, " · ")
		if ansi.StringWidth(title+" · "+status) > w {
			title = "Changes"
		}
		title += " · " + status
		if ansi.StringWidth(title) > w {
			title = status
		}
	}
	lines := []string{title}
	p := r.page
	switch {
	case r.failed && r.request != nil:
		lines = append(lines, "Unavailable · retrying")
	case r.failed:
		lines = append(lines, "Reopen to retry.")
	case !r.turn.Valid():
		lines = append(lines, "No local turn yet")
	case !r.readable || p != nil && p.Total == 0:
		lines = append(lines, "No Patch, Write or Shell calls this turn")
	case p == nil:
		lines = append(lines, "Loading…")
	default:
		totals := changeCount(p.Paths, "path") + " · " + changeCount(p.FileOperations, "file operation") + " · " + changeCount(p.Commands, "command")
		if w < len(totals) {
			totals = fmt.Sprintf("Files %d Ops %d Cmd %d", p.Paths, p.FileOperations, p.Commands)
		}
		lines = append(lines, totals)
		selected := p.Items[r.selected]
		checks := changeChecks(selected, w)
		if h.detailOpen {
			if rows < 5 || w < 36 {
				return truncateRunes("Changes · enlarge for details", w)
			}
			if checks != "" {
				lines = append(lines, checks)
			}
			detail := h.transcriptDetailLines(w, m.heightOrDefault()-len(lines), changeLine(selected, active), "Esc: changes")
			return changeLines(append(lines, detail...), w)
		}
		for i := r.top; i < min(len(p.Items), r.top+rows); i++ {
			marker := "  "
			if i == r.selected {
				marker = "> "
			}
			item := p.Items[i]
			lines = append(lines, fmt.Sprintf("%s%d %s", marker, r.start+i+1, changeLine(item, active)))
		}
		place := fmt.Sprintf("%d/%d", r.start+r.selected+1, p.Total)
		if r.pinned && r.start+r.selected+1 < p.Total {
			place += " · More below"
		}
		if checks != "" {
			lines = append(lines, checks)
		}
		lines = append(lines, place+" · "+changeNotes(selected))
	}
	lines = append(lines, "↑/↓ select · PgUp/PgDn page · Enter details · Esc close")
	return changeLines(lines, w)
}

func changeCount(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

func changeLines(lines []string, width int) string {
	for i, line := range lines {
		line = strings.ReplaceAll(strings.ReplaceAll(commandDisplayText(line), "\n", " "), "\t", " ")
		lines[i] = truncateRunes(line, width)
	}
	return strings.Join(lines, "\n")
}

func changeStatus(call protocol.TranscriptListItem, active bool) string {
	a := call.Activity
	if hasToolResult(a) {
		if a.Tool == protocol.ToolShell && a.Status == "success" {
			if a.ExitKnown && a.ExitCode == 0 {
				return "normal"
			}
			return "nonzero"
		}
		return a.Status
	}
	if !active {
		return "unconfirmed"
	}
	if call.ExecutionAdmitted {
		return "admitted"
	}
	if call.PreHook != nil && call.PreHook.PreInput.Kind() == protocol.PreInputCandidate {
		return "checking"
	}
	return "pending"
}

func changeLine(item protocol.TurnChange, active bool) string {
	call := item.Call
	a := call.Activity
	status := changeStatus(call, active)
	if a.Tool == protocol.ToolShell {
		if a.ExitKnown {
			status += fmt.Sprintf(" exit %d", a.ExitCode)
		}
		if a.ExitKnown || a.ElapsedMillis > 0 {
			status += fmt.Sprintf(" %dms", a.ElapsedMillis)
		}
		return status + " Shell " + a.Summary
	}
	label := status + " " + string(a.Tool)
	if meta := item.Write; meta != nil {
		label = "Created"
		if !meta.Created {
			label = "Overwrote"
		}
		label += " " + changeCount(meta.Lines, "line") + " " + changeCount(meta.Bytes, "byte")
	}
	if patch := item.Patch; patch != nil {
		label = fmt.Sprintf("Patched +%d -%d (%s)", patch.Added, patch.Removed, changeCount(patch.Replacements, "replacement"))
	}
	if item.PathOperations > 1 {
		label += fmt.Sprintf(" · %d operations", item.PathOperations)
	}
	return label + "  " + a.Target
}

// 独立呈现工具执行与检查结论。失败和改写优先于检查码及普通状态。
func changeChecks(item protocol.TurnChange, width int) string {
	var alerts, details []string
	add := func(label string, hook *protocol.HookActivityPayload) {
		if hook == nil {
			return
		}
		if hook.Code == domain.HookOK {
			details = append(details, label+" "+string(hook.State))
			return
		}
		state := string(hook.State)
		switch hook.State {
		case protocol.HookActivityCompleted, protocol.HookActivityState(domain.HookError):
			state = "failed"
		case protocol.HookActivityState(domain.HookUncertain):
			state = "uncertain"
		}
		alerts = append(alerts, label+" "+state)
		details = append(details, string(hook.Code))
	}
	add("Pre", item.Call.PreHook)
	add("Post", item.Call.PostHook)
	if item.Rewritten {
		alerts = append(alerts, "Rewritten")
	}
	if len(alerts) > 0 {
		primary := strings.Join(alerts, " ")
		if len(primary) >= width {
			return primary
		}
		details = append([]string{primary}, details...)
	}
	return strings.Join(details, " · ")
}

func changeNotes(item protocol.TurnChange) string {
	var notes []string
	a := item.Call.Activity
	if a.Code != "" && a.Code != "ok" {
		notes = append(notes, a.Code)
	}
	if a.Tool == protocol.ToolShell {
		dir := a.Workdir
		if dir == "" {
			dir = "."
		}
		notes = append(notes, "Workdir "+dir)
	} else {
		notes = append(notes, a.Target)
	}
	return strings.Join(notes, " · ")
}
