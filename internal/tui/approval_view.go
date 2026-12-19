package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"easycode/internal/protocol"
)

func (overlay *approvalOverlay) render(screenWidth, screenHeight int, cancelling bool) string {
	if overlay == nil {
		return ""
	}
	if overlay.rewriteTooSmall(screenWidth, screenHeight) {
		return hookPanel([]string{"Approval disabled: resize terminal to at least 32×18.", "Esc: cancel. Full effective input review is required."}, screenWidth, screenHeight, 0)
	}
	if overlay.request.Capability == "process.exec" {
		return overlay.renderCommand(screenWidth, screenHeight, cancelling)
	}
	width := screenWidth - 6
	if width < 20 {
		width = 20
	}
	if width > 92 {
		width = 92
	}
	contentWidth := width - 2
	height := screenHeight - 15
	if height < 2 {
		height = 2
	}
	lines := wrapApprovalDiff(overlay.request.Presentation.Text(), contentWidth)
	if overlay.request.InputRewrite.Kind() == protocol.PreInputSelected {
		lines = append(wrapApprovalDiff(overlay.request.Reason, contentWidth), lines...)
	}
	maxScroll := len(lines) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	scroll := overlay.scroll
	if scroll < 0 {
		scroll = 0
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	end := scroll + height
	if end > len(lines) {
		end = len(lines)
	}
	var output strings.Builder
	left := max(0, (screenWidth-width-2)/2)
	padding := strings.Repeat(" ", left)
	title := "Approve file patch"
	switch overlay.request.Presentation.Kind {
	case protocol.PresentationWriteCreate:
		title = "Create file"
	case protocol.PresentationWriteOverwrite:
		title = "Overwrite file"
	}
	output.WriteString(padding + "┌─ " + title + " " + strings.Repeat("─", max(0, width-ansi.StringWidth(title)-3)) + "┐\n")
	row := func(value string) {
		value = truncateRunes(value, contentWidth)
		fmt.Fprintf(&output, "%s│ %s%s │\n", padding, value, strings.Repeat(" ", max(0, contentWidth-ansi.StringWidth(value))))
	}
	row("Path: " + protocol.VisibleApprovalText(overlay.request.RelativePath))
	row("Risk: " + overlay.request.Reason)
	row(fmt.Sprintf("Diff %d-%d of %d", scroll+1, end, len(lines)))
	for _, line := range lines[scroll:end] {
		row(line)
	}
	choices := []string{"Yes", "Yes, allow all edits during this session", "No"}
	if overlay.request.Capability == "fs.write" {
		choices[1] = "Yes, allow creating and overwriting files this session"
	}
	for index, choice := range choices {
		marker := " "
		if index == overlay.selected {
			marker = ">"
		}
		row(marker + " " + choice)
	}
	if cancelling {
		row("Stopping…")
	} else if overlay.editing {
		feedback := "Feedback (what should EasyCode do instead?): " + string(overlay.feedback)
		row(feedback)
	} else if overlay.request.Decisions[overlay.selected] == protocol.ApprovalDeny {
		row("Tab: add feedback · Enter: deny · Esc: interrupt")
	} else {
		row("Enter: approve · Esc: interrupt")
	}
	if overlay.submitted && !cancelling {
		row("Submitting decision…")
	}
	output.WriteString(padding + "└" + strings.Repeat("─", width) + "┘\n")
	return output.String()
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
