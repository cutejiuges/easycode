package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m Model) readingControl(w int) (string, screenArea) {
	v := m.history.reading
	label := "Reading history"
	switch {
	case m.history.main.move.handle != nil:
		label = "Loading…"
	case v.notice != "":
		label = v.notice
	case v.newContent:
		label = "New content below"
		if w < 33 {
			label = "New below"
		}
	case v.activityChanged:
		label = "Activity updated"
	case v.paused:
		label = "Selecting text"
	}
	button := "[Ctrl+L latest]"
	if w < 24 {
		button = "[^L]"
	}
	if w < len(button) {
		return ansi.Truncate("^L latest", w, ""), screenArea{}
	}
	left := w - len(button)
	label = ansi.Truncate(label, max(0, left-1), "…")
	return label + strings.Repeat(" ", left-ansi.StringWidth(label)) + button, screenArea{left: left, right: w}
}

func (h *transcriptState) unreadLine(height int) int {
	v := h.reading
	if !v.newContent || !v.detached || v.unread.key == (markdownViewKey{}) {
		return -1
	}
	start, end := v.visibleRange(len(v.anchors), height)
	for i := start; i < end; i++ {
		a := v.anchors[i]
		if a.key == v.unread.key && (a.source == v.unread.source || a.source < v.unread.source && a.end > v.unread.source) {
			return i
		}
	}
	return -1
}
