package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

type transcriptAnchor struct {
	key    markdownViewKey
	source int
}
type transcriptViewport struct {
	lastKey    markdownViewKey
	lastLength int
	newContent bool
	anchors    []transcriptAnchor
	anchor     transcriptAnchor
	scroll     int
	detached   bool
	notice     string
}

// visibleRange 让回看、交接和补读使用同一屏内容。窗口增高时向前补齐，不改动原锚点。
func (view transcriptViewport) visibleRange(total, height int) (start, end int) {
	start = max(0, total-height)
	if view.detached {
		start = min(view.scroll, start)
	}
	return start, min(total, start+height)
}

func (view transcriptViewport) visibleAnchors(height int) []transcriptAnchor {
	start, end := view.visibleRange(len(view.anchors), height)
	return view.anchors[start:end]
}

func (model Model) transcriptHeight() int {
	return model.auxiliaryLayout(model.candidateRows()).transcriptRows
}

func (model Model) navigateTranscript(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	model.main.resetHydration()
	view := &model.reading
	height := model.transcriptHeight()
	view.scroll, _ = view.visibleRange(len(model.markdown.lines), height)
	if key.Type == tea.KeyPgUp {
		view.scroll = max(0, view.scroll-height)
		view.detached = true
	} else {
		bottom := max(0, len(model.markdown.lines)-height)
		view.scroll = min(bottom, view.scroll+height)
		view.detached = view.scroll < bottom
	}
	view.notice = ""
	if !view.detached {
		view.newContent = false
	}
	if view.scroll < len(view.anchors) {
		view.anchor = view.anchors[view.scroll]
	}
	return model, nil
}
func (view *transcriptViewport) restore(anchors []transcriptAnchor) {
	view.anchors = anchors
	if !view.detached {
		return
	}
	found := -1
	nearest := -1
	for i, anchor := range anchors {
		if anchor.key == view.anchor.key && nearest < 0 {
			nearest = i
		}
		if anchor.key == view.anchor.key && anchor.source <= view.anchor.source && (found < 0 || anchor.source > anchors[found].source) {
			found = i
		}
	}
	if found >= 0 {
		view.scroll = found
		return
	}
	if nearest >= 0 {
		view.scroll = nearest
		view.anchor = anchors[nearest]
		view.notice = "Original source position is no longer available"
		return
	}
	view.scroll = 0
	view.notice = "Earlier position left this window · Ctrl+O for history"
	if len(anchors) > 0 {
		view.anchor = anchors[0]
	}
}
