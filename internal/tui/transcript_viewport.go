package tui

import (
	"strings"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type transcriptAnchor struct {
	key         markdownViewKey
	source, end int
	subline     int
	through     protocol.TranscriptCursor
	invocation  string
	inputID     domain.InputID
}

type transcriptViewport struct {
	committedPosition                     transcriptAnchor
	paused, activityChanged, resumeFollow bool
	unread                                transcriptAnchor
	frozen                                []transcriptHandoffRow
	freeBottom                            bool
	newContent                            bool
	anchors                               []transcriptAnchor
	anchor                                transcriptAnchor
	scroll                                int
	detached                              bool
	notice                                string
}

// visibleRange 让回看、交接和补读使用同一屏内容。窗口增高时向前补齐，不改动原锚点。
func (view transcriptViewport) visibleRange(total, height int) (start, end int) {
	start = max(0, total-height)
	if view.detached {
		if view.freeBottom {
			start = min(view.scroll, max(0, total-1))
		} else {
			start = min(view.scroll, start)
		}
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

func (v *transcriptViewport) follow() {
	*v = transcriptViewport{anchors: v.anchors}
}

func (v *transcriptViewport) setTop(i int) {
	v.committedPosition = transcriptAnchor{}
	v.detached = true
	v.scroll = max(0, min(i, len(v.anchors)-1))
	if len(v.anchors) > 0 {
		v.anchor = v.anchors[v.scroll]
	}
}

func (v *transcriptViewport) changed(a transcriptAnchor) {
	if !v.detached || v.newContent {
		return
	}
	v.newContent = true
	v.unread = a
}

func (m *Model) navigateTranscript(key tea.KeyMsg) tea.Cmd {
	switch key.Type {
	case tea.KeyCtrlHome:
		return m.jumpHistory(firstPage, transcriptAnchor{})
	case tea.KeyCtrlEnd, tea.KeyCtrlL:
		return m.jumpHistory(latestPage, transcriptAnchor{})
	case tea.KeyCtrlUp:
		if ref := m.history.currentPrompt(); ref.Cursor.Valid() && m.auxiliaryLayout(0).prompt == ref.Cursor {
			return m.jumpHistory(exactPage, transcriptAnchor{key: markdownViewKey{cursor: ref.Cursor}})
		}
		return nil
	case tea.KeyPgUp:
		return m.moveHistory(-max(1, m.transcriptHeight()-1))
	}
	return m.moveHistory(max(1, m.transcriptHeight()-1))
}

func (m *Model) moveHistory(distance int) tea.Cmd {
	h := &m.history
	v := &h.reading
	total, height := len(v.anchors), m.transcriptHeight()
	if height == 0 || distance == 0 {
		return nil
	}
	v.resumeFollow = false
	if h.main.move.handle != nil {
		old := &h.main.move
		if distance*old.distance > 0 {
			if distance == 1 || distance == -1 {
				old.distance = max(-2*height, min(2*height, old.distance+distance))
			} else {
				old.distance = distance
			}
			return nil
		}
		h.main.cancelMove()
	}
	if distance > 1 || distance < -1 {
		h.main.resetHydration()
	} else if !h.main.hydrating {
		h.main.resumeHydration()
	}
	v.notice = ""
	if v.frozen != nil {
		if distance < 0 {
			v.notice = "Earlier text available after commit"
			return nil
		}
		v.frozen = nil
		m.prepareReading()
		total = len(v.anchors)
	}
	start, end := v.visibleRange(total, height)
	if start == end {
		return nil
	}
	if cmd, entered := m.rangeMovement(start, end, distance); entered {
		return cmd
	}
	if distance < 0 {
		if start == 0 && !h.main.older && !v.detached && total <= height {
			return nil
		}
		following := !v.detached
		v.setTop(start)
		delta := min(-distance, height, m.transcriptHeight())
		if -distance > 1 {
			delta = min(delta, max(1, m.transcriptHeight()-1))
		}
		if delta == 0 {
			return nil
		}
		// 反向跨过省略的正文时先走完交界行，再从上一条的真实末尾进入。
		for i := start - 1; i >= max(0, start-delta); i-- {
			a := v.anchors[i]
			if !a.key.cursor.Valid() || a.key.cursor == h.browser.bodyRange.cursor {
				continue
			}
			if item, ok := h.mainItem(a.key.cursor); ok && item.needsRange() {
				if i == start-1 {
					cmd, _ := m.enterRange(a, -delta, true)
					return cmd
				}
				delta = start - i - 1
				break
			}
		}
		if start == 0 && h.main.older {
			cmd := m.neighborPage(-delta)
			if h.main.move.handle != nil {
				h.main.move.fromTail = following
			}
			return cmd
		}
		v.setTop(start - delta)
	} else {
		if end == total && h.main.newer {
			return m.neighborPage(distance)
		}
		if !v.detached {
			return nil
		}
		bottom := max(0, total-height)
		v.setTop(min(bottom, start+distance))
		if v.scroll == bottom && !v.paused && !h.main.newer {
			if page, ok := h.browser.cache.lookup(h.browser.bodyRange); ok && page.body.NextOffset < page.body.TotalBytes {
				return nil
			}
			live := *m
			live.history.reading = transcriptViewport{}
			if end > total-live.transcriptHeight() {
				v.follow()
			}
		}
	}
	return nil
}

func (h *transcriptState) currentPrompt() protocol.TranscriptPrompt {
	v := &h.reading
	if !v.detached {
		return protocol.TranscriptPrompt{}
	}
	for _, item := range h.main.items {
		if item.cursor == v.anchor.key.cursor && item.prompt.Cursor.Valid() && item.prompt.Text != "" {
			return item.prompt
		}
	}
	if v.anchor.key.local != 0 && !v.anchor.inputID.Valid() && h.livePrompt.Text != "" {
		return h.livePrompt
	}
	return protocol.TranscriptPrompt{}
}

func (view *transcriptViewport) restore(anchors []transcriptAnchor) {
	view.anchors = anchors
	if !view.detached {
		return
	}
	found := -1
	nearest := -1
	for i, anchor := range anchors {
		if anchor.through.Valid() && view.anchor.key.cursor.Valid() && anchor.key.cursor.Before(view.anchor.key.cursor) && !anchor.through.Before(view.anchor.key.cursor) {
			found = i
			break
		}
		if anchor.key == view.anchor.key && nearest < 0 {
			nearest = i
		}
		if anchor.key == view.anchor.key && anchor.source <= view.anchor.source && (found < 0 || anchor.source > anchors[found].source || anchor.source == view.anchor.source && anchor.subline == view.anchor.subline) {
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

// 增量挤出活动尾片段时，固定一屏显示副本，绝不保留被截走的正文。
func (h *transcriptState) holdScreen(height int) bool {
	v := &h.reading
	if !v.detached || h.main.handoff != nil {
		return false
	}
	if v.frozen == nil {
		if v.anchor.key.local == 0 {
			return false
		}
		for _, item := range h.transcript {
			if item.local != v.anchor.key.local || !item.excerpt || item.sourceStart <= v.anchor.source {
				continue
			}
			start, end := v.visibleRange(len(h.markdown.lines), height)
			if start >= end {
				return false
			}
			cost := (end - start) * int(unsafe.Sizeof(transcriptHandoffRow{})) * 2
			for _, s := range h.markdown.lines[start:end] {
				cost += len(s)
			}
			if cost > markdownMemoryLimit/2 {
				v.notice = "Display budget · earlier text after commit"
				return false
			}
			v.frozen = make([]transcriptHandoffRow, end-start)
			for i := range v.frozen {
				v.frozen[i] = transcriptHandoffRow{strings.Clone(h.markdown.lines[start+i]), v.anchors[start+i]}
			}
			v.notice = "More text available after commit"
			h.markdown.entries = nil
			h.markdown.externalBytes = cost
			h.markdown.lines = make([]string, len(v.frozen))
			v.anchors = make([]transcriptAnchor, len(v.frozen))
			for i, r := range v.frozen {
				h.markdown.lines[i], v.anchors[i] = r.text, r.anchor
			}
			v.scroll = 0
			break
		}
	}
	return v.frozen != nil
}

// 同一份已排版正文内移动只更新首行。接近局部原文窗口两端时才重新居中。
func (h *transcriptState) canReuseRows(height int) bool {
	v := &h.reading
	if !v.detached || height <= 0 || h.main.handoff != nil || h.main.awaitingProjection || v.frozen != nil {
		return false
	}
	first, end := v.visibleRange(len(v.anchors), height)
	if first == end || v.anchors[first].key != v.anchors[end-1].key {
		return false
	}
	key := v.anchors[first].key
	if h.browser.bodyRange.cursor.Valid() && key.cursor == h.browser.bodyRange.cursor {
		return first >= height && end+height <= len(v.anchors)
	}
	for _, entry := range h.markdown.entries {
		if entry.key == key {
			return true
		}
	}
	return false
}

// 当可见起点跨到上一条消息，下一条长正文须从开头接续。跟随时才从尾部截取。
func (v transcriptViewport) rawAnchor(key markdownViewKey, start int) int {
	if !v.detached {
		return -1
	}
	if v.anchor.key == key {
		return max(0, v.anchor.source-start)
	}
	current := v.anchor.key
	if current.cursor.Valid() && (current.cursor.Before(key.cursor) || key.local != 0) || current.local != 0 && current.local < key.local {
		return 0
	}
	return -1
}
