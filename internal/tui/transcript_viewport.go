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
	return model.auxiliaryLayout(model.editor.candidateRows()).transcriptRows
}

// 局部操作只调整可见范围，在途补读沿用现有排版和阅读锚点。
func (h *transcriptState) syncVisibleBodies(before, after int) {
	if before != after {
		h.protectVisibleBodies(after)
	}
}

func (model *Model) navigateTranscript(key tea.KeyMsg) {
	model.history.main.resetHydration()
	view := &model.history.reading
	total, height := len(model.history.markdown.lines), model.transcriptHeight()
	start, end := view.visibleRange(total, height)
	if key.Type == tea.KeyPgUp {
		// 进入回看时还要给回看状态和重新出现的 Thinking 留出空间。
		view.detached = true
		view.scroll = max(0, start-min(height, model.transcriptHeight()))
	} else {
		bottom := max(0, total-height)
		view.scroll = min(bottom, end)
		view.detached = view.scroll < bottom
		if !view.detached && end < total && model.history.patch.preview != nil {
			// 草稿重新出现会缩短实时视区。若两屏不相接，先显示完整的末页。
			live := *model
			live.history.reading = transcriptViewport{}
			view.detached = end < total-live.transcriptHeight()
		}
	}
	view.notice = ""
	if !view.detached {
		view.newContent = false
		view.anchor = transcriptAnchor{}
		return
	}
	if view.scroll < len(view.anchors) {
		view.anchor = view.anchors[view.scroll]
	}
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
