package tui

import (
	"strconv"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"github.com/charmbracelet/x/ansi"
)

func statusNumber(value uint64) string {
	text := strconv.FormatUint(value, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

func statusProvider(family domain.ProviderFamily) string {
	if family == domain.ProviderAnthropic {
		return "Anthropic"
	}
	return "OpenAI"
}

func (panel *sessionStatusPanel) sessionStatusLines(version string, scope chatScope) []string {
	p := panel.snapshot
	title := panel.title
	if title == "" {
		title = "Untitled · /rename to add a name"
	}
	model := statusProvider(p.Effort.Family) + " / " + p.Model
	profile := "Profile     " + panel.profile.label()
	if panel.modelOnly {
		lines := []string{model, profile, "Protocol    " + panel.profile.wire}
		lines = append(lines, statusEffortLines(p.Effort)...)
		if panel.profile.name == "" {
			lines = append(lines, "Define profiles and default_profile in the configuration file to choose another model.")
		}
		return lines
	}
	lines := []string{
		"EasyCode " + version + "    " + model, profile, "",
		"Title       " + title,
		"Session     " + string(scope.sessionID),
		"Thread      " + string(scope.threadID),
	}
	if p.ParentThreadID != "" {
		lines = append(lines, "Parent      "+string(p.ParentThreadID))
	}
	lines = append(lines, "", "Chat mode   "+modeName(p.WorkMode))
	lines = append(lines, statusEffortLines(p.Effort)...)
	lines = append(lines, statusWindowLines(p.Window)...)
	return append(lines, "Details     /context   /cache")
}

func statusEffortLines(effort protocol.EffortSnapshotPayload) []string {
	var lines []string
	if active := effort.Active; active != nil {
		kind := "Turn"
		if active.Kind() == "manual_compaction" {
			kind = "Manual compaction"
		} else if effort.Activity == "compacting" {
			kind = "Auto compaction"
		}
		activity := kind + " " + active.Phase()
		if active.CancelRequested() {
			activity += " · cancellation requested"
		}
		lines = append(lines, "Activity    "+activity, "Captured    "+effortValueText(active.Effort()))
	} else {
		lines = append(lines, "Activity    Idle")
	}
	return append(lines, "Next effort "+effortValueText(effort.Selected)+" ("+effort.Source+")", "")
}

func statusWindowLines(window *protocol.StatusWindowPayload) []string {
	if window == nil {
		return []string{"Context     Committed window unavailable"}
	}
	estimate := "unknown"
	if window.Total.Tokens != nil {
		estimate = "~" + statusNumber(*window.Total.Tokens)
	}
	if !window.WindowConfigured {
		return []string{"Context     " + estimate + " tokens · committed · window not configured"}
	}
	budget := strings.ReplaceAll(window.BudgetState, "_", " ")
	return []string{
		"Window      " + estimate + " / " + statusNumber(window.Window) + " tokens · committed · " + budget,
		"Reserved    " + statusNumber(window.ReservedOutput) + " output · " + statusNumber(window.SafetyMargin) + " safety",
		panelInputLimit(*window),
	}
}

// 两页使用同一高度，只有安装快照和终端缩放才需要重新折行。
func (panel *sessionStatusPanel) resize(version string, scope chatScope, width, screenHeight int) {

	if panel.phase != statusReady {
		return
	}

	lines := [statusPageCount][]string{panel.sessionStatusLines(version, scope)}
	if !panel.modelOnly {
		lines[usagePage] = threadUsageLines(panel.snapshot.Usage, width)
	}
	for page, source := range lines {
		var rows []string
		for _, line := range source {
			text := ansi.Wordwrap(safeComposerText(line), width, "")
			for _, row := range strings.Split(ansi.Hardwrap(text, width, true), "\n") {
				rows = append(rows, ansi.Truncate(row, width, ""))
			}
		}
		panel.rows[page] = rows
	}
	height := panel.bodyRows(screenHeight)
	for page, rows := range panel.rows {
		panel.scroll[page] = min(panel.scroll[page], max(0, len(rows)-height))
	}
}

func (panel sessionStatusPanel) bodyRows(screenHeight int) int {
	rows := panel.rows
	return max(1, min(screenHeight-2, max(len(rows[statusPage]), len(rows[usagePage]))))
}

func statusHeader(page, width int) string {
	tabs, active := "[Status]   Usage", "[Status]"
	if page == usagePage {
		tabs, active = " Status   [Usage]", "[Usage]"
	}
	const stamp = "Snapshot at open"
	if width < len(tabs)+len(stamp)+2 {
		tabs = active
	}
	if width >= len(tabs)+len(stamp)+1 {
		return tabs + strings.Repeat(" ", min(width, 80)-len(tabs)-len(stamp)) + stamp
	}
	return ansi.Truncate(active, width, "")
}

func (model Model) statusFooter() string {
	width := model.widthOrDefault()
	action, short, compact := "Esc  Back", "Esc Back", "Esc"
	if model.statusCanCancel() {
		action += "    Ctrl+C  Stop current work"
		short += " · Ctrl+C Stop"
		compact += "  Ctrl+C Stop"
	}
	if model.statusPanel.modelOnly {
		if ansi.StringWidth("↑↓ Scroll · "+short) <= width {
			return "↑↓ Scroll · " + short
		}
		return ansi.Truncate(compact, width, "")
	}
	for _, hint := range []string{
		"Tab / ← →  Switch    ↑ ↓  Scroll    " + action,
		"Tab Switch · ↑↓ Scroll · " + short,
		"Tab ↔  ↑↓  " + short, "Tab ↔  ↑↓  " + compact, short, compact, "Esc Back",
	} {
		if ansi.StringWidth(hint) <= width {
			return hint
		}
	}
	return ansi.Truncate("Esc", width, "")
}

func (model Model) renderStatusPanel() string {
	width := model.widthOrDefault()
	footer := model.statusFooter()
	if model.heightOrDefault() == 1 {
		return footer
	}
	p := &model.statusPanel
	header := statusHeader(p.page, width)
	if p.modelOnly {
		header = ansi.Truncate("[Current model]", width, "")
	}
	if model.heightOrDefault() == 2 {
		return header + "\n" + footer
	}
	if p.phase != statusReady {
		message := "Loading session status…"
		if p.phase == statusFailed {
			message = "Session status unavailable · Reopen to retry"
		}
		return header + "\n" + ansi.Truncate(message, width, "…") + "\n" + footer
	}
	height := model.statusPanel.bodyRows(model.heightOrDefault())
	rows := p.rows[p.page][p.scroll[p.page]:]
	lines := make([]string, height+2)
	lines[0] = header
	copy(lines[1:1+height], rows)
	lines[height+1] = footer
	return strings.Join(lines, "\n")
}
