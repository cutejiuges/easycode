package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func (h *transcriptState) mainItem(c protocol.TranscriptCursor) (transcriptMessage, bool) {
	for _, item := range h.main.items {
		if item.cursor == c {
			return item, true
		}
	}
	return transcriptMessage{}, false
}

func (m *Model) tailBody() (tea.Cmd, bool) {
	items := m.history.main.items
	if len(items) == 0 {
		return nil, false
	}
	last := items[len(items)-1]
	if page, ok := m.history.browser.cache.lookup(m.history.browser.bodyRange); ok && page.key.cursor == last.cursor && page.body.NextOffset == last.textBytes {
		return nil, false
	}
	return m.enterRange(transcriptAnchor{key: markdownViewKey{cursor: last.cursor}}, 0, true)
}

func (item transcriptMessage) needsRange() bool {
	return item.truncatedText && (item.role == "User" || item.role == "Assistant" && item.textBytes > 64<<10)
}

func mainRangeKey(cursor protocol.TranscriptCursor, user bool, size uint64, tail bool) transcriptPageKey {
	key := transcriptPageKey{kind: transcriptBodyPage, cursor: cursor, source: protocol.TranscriptText}
	if user {
		key.source = protocol.TranscriptMainUserText
	}
	if tail && size > 64<<10 {
		key.offset, key.backward = size, true
	}
	return key
}

// 直达尾部时列表和最后一项的实际正文必须一起就绪，不能先用摘要替换旧画面。
func latestBodyKey(page protocol.TranscriptListPage) transcriptPageKey {
	if len(page.Items) == 0 {
		return transcriptPageKey{}
	}
	last := page.Items[0]
	if (last.Kind != domain.TranscriptUser && last.Kind != domain.TranscriptAssistant) || last.TextBytes <= uint64(len(last.Text)) {
		return transcriptPageKey{}
	}
	return mainRangeKey(last.Cursor, last.Kind == domain.TranscriptUser, last.TextBytes, true)
}

func (key transcriptPageKey) matchesRange(p protocol.TranscriptBodyPage, size uint64) bool {
	if p.Validate() != nil || p.TotalBytes != size || p.Offset == p.NextOffset {
		return false
	}
	if key.backward {
		return p.NextOffset == key.offset
	}
	return p.Offset == key.offset
}

// enterRange 先确认真实文字长度。附件带来的 More 不得触发主线读取。
func (m *Model) enterRange(a transcriptAnchor, distance int, tail bool) (tea.Cmd, bool) {
	h := &m.history
	item, ok := h.mainItem(a.key.cursor)
	if !ok || !item.needsRange() {
		return nil, false
	}
	key := mainRangeKey(item.cursor, item.role == "User", item.textBytes, tail)
	if !tail && item.textBytes > 64<<10 && a.source > 0 && uint64(a.source) < item.textBytes {
		key.offset = uint64(a.source)
	}
	return m.startNavigation(navigation{kind: bodyPage, key: key, target: a, distance: distance}), true
}

func (m *Model) rangeMovement(start, end, distance int) (tea.Cmd, bool) {
	h := &m.history
	v := &h.reading
	page, loaded := h.browser.cache.lookup(h.browser.bodyRange)
	// 先把交界前的正文显示出来，不能因下一屏含有长消息而越过夹在中间的行。
	first, last := start, end-1
	for i := first; i <= last; i++ {
		at := i
		if distance < 0 {
			at = last - (i - first)
		}
		a := v.anchors[at]
		if !a.key.cursor.Valid() {
			continue
		}
		if loaded && page.key.cursor == a.key.cursor {
			key := page.key
			if distance < 0 && at == start && a.source == int(page.body.Offset) && page.body.Offset > 0 {
				key.backward = true
				key.offset = page.body.Offset
			} else if distance > 0 && at == end-1 && a.end == int(page.body.NextOffset) && page.body.NextOffset < page.body.TotalBytes {
				key.backward = false
				key.offset = page.body.NextOffset
			} else {
				continue
			}
			return m.startNavigation(navigation{kind: bodyPage, key: key, distance: distance, target: a}), true
		}
		if loaded && (distance < 0 && page.key.cursor.Before(a.key.cursor) || distance > 0 && a.key.cursor.Before(page.key.cursor)) {
			continue
		}
		a.source = 0
		if cmd, entered := m.enterRange(a, distance, distance < 0); entered {
			return cmd, true
		}
	}
	return nil, false
}

func (m *Model) finishBody(n navigation, p protocol.TranscriptBodyPage) tea.Cmd {
	h := &m.history
	v := &h.reading
	item, ok := h.mainItem(n.key.cursor)
	if !ok || !n.key.matchesRange(p, item.textBytes) {
		return nil
	}
	old := h.browser.bodyRange
	h.browser.bodyRange = transcriptPageKey{}
	if !h.browser.install(cachedTranscriptPage{key: n.key, body: p}, pageRequired) {
		h.browser.bodyRange = old
		v.notice = "Display cache budget · Ctrl+O details"
		return nil
	}
	h.browser.bodyRange = n.key
	if item.role == "Assistant" {
		h.main.recordHydration(item.cursor, hydrationPaged)
	}
	v.notice = ""
	v.frozen = nil
	h.main.handoff = nil
	follow := n.distance == 0 || !v.detached && n.key.backward && p.NextOffset == p.TotalBytes && !h.main.newer && item.cursor == h.main.items[len(h.main.items)-1].cursor
	v.anchor = n.target
	v.detached = true
	v.anchor.source = int(p.Offset)
	if n.distance <= 0 {
		v.anchor.source = int(p.NextOffset) - 1
	}
	m.prepareReading()
	rows := v.anchors
	if n.distance <= 0 {
		last := len(rows) - 1
		for last >= 0 && rows[last].key.cursor != item.cursor {
			last--
		}
		if last >= 0 {
			v.setTop(max(0, last-m.transcriptHeight()+1))
		}
	} else {
		v.setTop(v.scroll)
	}
	if follow {
		v.follow()
	}
	return nil
}

func (h *transcriptState) excerptLabel() string {
	if p, ok := h.browser.cache.lookup(h.browser.bodyRange); ok && p.key.kind == transcriptBodyPage {
		if p.body.Offset != 0 || p.body.NextOffset != p.body.TotalBytes {
			return fmt.Sprintf("Excerpt · bytes %d–%d / %d", p.body.Offset+1, p.body.NextOffset, p.body.TotalBytes)
		}
	}
	return ""
}

func (h *transcriptState) hasPagedText() bool {
	for _, item := range h.main.items {
		if item.needsRange() {
			return true
		}
	}
	return false
}
