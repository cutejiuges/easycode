package tui

import (
	"context"
	"math"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/protocol"
)

const neighborCount = 25

type navigationKind uint8

const (
	neighbor navigationKind = iota
	firstPage
	latestPage
	exactPage
	bodyPage
)

type navigation struct {
	fromTail bool
	handle   *operationHandle
	kind     navigationKind
	query    protocol.TranscriptListQuery
	key      transcriptPageKey
	target   transcriptAnchor
	prompt   protocol.TranscriptPrompt
	more     bool
	distance int
}

type navigationReply struct {
	handle *operationHandle
	list   protocol.TranscriptListPage
	body   protocol.TranscriptBodyPage
	err    error
}

func afterCursor(c protocol.TranscriptCursor) (protocol.TranscriptCursor, bool) {
	if c.Item < math.MaxUint64 {
		c.Item++
		return c, true
	}
	if c.Sequence == math.MaxUint64 {
		return c, false
	}
	return protocol.TranscriptCursor{Sequence: c.Sequence + 1}, true
}

func navigationKey(k tea.KeyMsg) bool {
	if k.Paste || k.Alt {
		return false
	}
	switch k.Type {
	case tea.KeyPgUp, tea.KeyPgDown, tea.KeyCtrlHome, tea.KeyCtrlEnd, tea.KeyCtrlL, tea.KeyCtrlUp:
		return true
	}
	return false
}

func (main *mainTranscript) cancelMove() {
	if main.move.handle != nil {
		main.move.handle.revoke()
	}
	main.move = navigation{}
}

func (h *transcriptState) acceptNavigation(r navigationReply) bool {
	return r.handle != nil && h.main.move.handle == r.handle && h.browser.queries != nil
}

func (m *Model) startNavigation(n navigation) tea.Cmd {
	h := &m.history
	queries, thread := h.browser.queries, h.browser.thread
	if queries == nil {
		return nil
	}
	h.main.cancelMove()
	h.main.resetHydration()
	n.handle = &operationHandle{}
	h.main.move = n
	h.reading.notice = ""
	if n.kind == bodyPage {
		if p, ok := h.browser.cache.lookup(n.key); ok {
			return m.finishNavigation(navigationReply{handle: n.handle, body: p.body})
		}
	} else if n.kind == neighbor {
		if p, ok := h.browser.cache.lookup(n.key); ok {
			h.main.move.more = p.moreAdjacent
			return m.finishNavigation(navigationReply{handle: n.handle, list: p.list})
		}
	}
	return m.operation(n.handle, func(ctx context.Context) tea.Msg {
		r := navigationReply{handle: n.handle}
		if n.kind == bodyPage {
			r.body, r.err = queries.ReadTranscriptBody(ctx, n.key.bodyQuery(thread))
		} else {
			r.list, r.err = queries.ListTranscript(ctx, n.query)
			if r.err == nil && n.kind == latestPage {
				if key := latestBodyKey(r.list); key.cursor.Valid() {
					r.body, r.err = queries.ReadTranscriptBody(ctx, key.bodyQuery(thread))
				}
			}
		}
		return r
	}, navigationReply{handle: n.handle, err: context.Canceled})
}

func (h *transcriptState) dropNeighbor() {
	h.browser.discard(func(p cachedTranscriptPage) bool { return p.key.kind == transcriptAdjacentPage })
}

func (m *Model) jumpHistory(kind navigationKind, target transcriptAnchor) tea.Cmd {
	h := &m.history
	v := &h.reading
	h.main.cancelMove()
	v.notice = ""
	v.resumeFollow = false
	if kind == latestPage && !h.main.newer {
		if cmd, entered := m.tailBody(); entered {
			return cmd
		}
		v.follow()
		if p, ok := h.browser.cache.lookup(h.browser.bodyRange); ok && p.body.NextOffset < p.body.TotalBytes {
			h.browser.bodyRange = transcriptPageKey{}
		}
		return nil
	}
	if kind == firstPage && !h.main.older && len(v.anchors) > 0 {
		if len(h.main.items) > 0 {
			target := transcriptAnchor{key: markdownViewKey{cursor: h.main.items[0].cursor}}
			if cmd, entered := m.enterRange(target, 1, false); entered {
				return cmd
			}
		}
		v.frozen = nil
		h.browser.bodyRange = transcriptPageKey{}
		v.detached = false
		m.prepareReading()
		v.setTop(0)
		return nil
	}
	if kind == exactPage {
		if item, ok := h.mainItem(target.key.cursor); ok {
			if !item.inputID.Valid() || item.inputID != h.currentPrompt().InputID {
				v.notice = "Original position unavailable"
				return nil
			}
			if cmd, entered := m.enterRange(target, 1, false); entered {
				return cmd
			}
			v.frozen = nil
			h.browser.bodyRange = transcriptPageKey{}
			m.prepareReading()
			v.notice = ""
		}
		for i, a := range v.anchors {
			if a.key.cursor == target.key.cursor {
				v.setTop(i)
				return nil
			}
		}
	}
	q := mainTranscriptQuery(h.browser.thread, h.main.through)
	switch kind {
	case firstPage:
		q.FromStart = true
	case latestPage:
		q.Through = 0
	case exactPage:
		upper, ok := afterCursor(target.key.cursor)
		if !ok || !target.key.cursor.Valid() {
			v.notice = "Original position unavailable"
			return nil
		}
		q.Before = upper
	}
	return m.startNavigation(navigation{kind: kind, query: q, target: target, prompt: h.currentPrompt()})
}

func (m *Model) neighborPage(distance int) tea.Cmd {
	h := &m.history
	items := h.main.items
	if len(items) == 0 || h.browser.queries == nil {
		return nil
	}
	q := mainTranscriptQuery(h.browser.thread, h.main.through)
	q.Newer = distance > 0
	q.Before = items[0].cursor
	if q.Newer {
		q.Before = items[len(items)-1].cursor
	}
	key := transcriptPageKey{kind: transcriptAdjacentPage, cursor: q.Before, backward: !q.Newer, through: q.Through}
	n := navigation{kind: neighbor, query: q, key: key, distance: distance, target: h.reading.anchor}
	if !q.Newer {
		if p, ok := h.browser.cache.lookup(h.browser.mainListKey); ok && len(p.list.Items) > len(items) {
			h.main.move = n
			earlier := p.list
			earlier.Items = earlier.Items[len(items):]
			return m.finishNavigation(navigationReply{list: earlier})
		}
	}
	n.query.Limit = neighborCount
	return m.startNavigation(n)
}

// neighborRoom 以这次移动后仍需保留的真实交界限制驱逐量。整组只占一行。
func (m Model) neighborRoom(distance int) int {
	h := &m.history
	items := h.main.items
	visible := h.reading.visibleAnchors(m.transcriptHeight())
	room := 50 - len(items)
	if len(visible) == 0 {
		return 50
	}
	if distance < 0 {
		if len(visible)+distance <= 0 {
			return 50
		}
		last := visible[len(visible)+distance].key.cursor
		for i := len(items) - 1; i >= 0 && last.Before(items[i].cursor); i-- {
			room++
		}
	} else {
		if distance >= len(visible) {
			return 50
		}
		first := visible[distance]
		boundary := first.key.cursor
		if first.through.Valid() {
			boundary = first.through
		}
		for _, item := range items {
			if !item.cursor.Before(boundary) {
				break
			}
			room++
		}
	}
	return max(1, room)
}

func (m *Model) mergeNeighbor(n navigation, page protocol.TranscriptListPage) bool {
	h := &m.history
	old, ok := h.browser.cache.lookup(h.browser.mainListKey)
	if !ok {
		return false
	}
	current := old.list.Items
	// 默认页可带压缩点以前的项，不能把尚未揭示的旧项加入两次。
	current = current[:min(len(current), len(h.main.items))]
	take := min(m.neighborRoom(n.distance), len(page.Items))
	older, newer := h.main.older, h.main.newer
	count := min(len(current), 50-take)
	var joined, rest []protocol.TranscriptListItem
	if n.query.Newer {
		cut := len(page.Items) - take
		joined = append(slices.Clone(page.Items[cut:]), current[:count]...)
		rest = page.Items[:cut]
		older = older || count < len(current)
		newer = len(rest) > 0 || n.more || len(page.Items) == int(n.query.Limit) || n.query.Through != h.main.through
	} else {
		joined = append(slices.Clone(current[len(current)-count:]), page.Items[:take]...)
		rest = page.Items[take:]
		older = len(rest) > 0 || page.NextBefore.Valid()
		newer = newer || count < len(current)
	}
	install := protocol.TranscriptListPage{Items: joined}
	if older {
		install.NextBefore = joined[len(joined)-1].Cursor
	}
	if !validMainPage(install, n.query.Through) {
		return false
	}
	h.dropNeighbor()
	*h = h.installWindow(install, false)
	h.main.newer = newer
	if len(rest) > 0 {
		key := n.key
		key.cursor = install.Items[len(joined)-1].Cursor
		if n.query.Newer {
			key.cursor = joined[0].Cursor
		}
		remainder := protocol.TranscriptListPage{Items: slices.Clone(rest), NextBefore: page.NextBefore}
		if n.query.Newer {
			remainder.NextBefore = rest[len(rest)-1].Cursor
		}
		h.browser.install(cachedTranscriptPage{key: key, list: remainder, moreAdjacent: n.more || len(page.Items) == int(n.query.Limit)}, pageOptional)
	}
	return true
}

func (m *Model) finishNavigation(r navigationReply) tea.Cmd {
	h := &m.history
	n := h.main.move
	h.main.cancelMove()
	v := &h.reading
	v.notice = "Could not load history · retry"
	if r.err != nil {
		return nil
	}
	if n.kind == bodyPage {
		return m.finishBody(n, r.body)
	}
	page := r.list
	if !validMainPage(page, n.query.Through) || len(page.Items) > int(n.query.Limit) {
		return nil
	}
	if len(page.Items) == 0 {
		if n.kind == neighbor {
			v.notice = ""
			if n.query.Newer {
				if n.query.Through != h.main.through {
					return nil
				}
				h.main.newer = false
				if !v.paused {
					v.follow()
				}
			} else {
				h.main.older = false
				if n.fromTail && !v.newContent && !v.activityChanged {
					v.follow()
				}
			}
		}
		return nil
	}
	switch n.kind {
	case neighbor:
		for _, item := range page.Items {
			if n.query.Newer && !n.query.Before.Before(item.Cursor) || !n.query.Newer && !item.Cursor.Before(n.query.Before) {
				return nil
			}
		}
		if !m.mergeNeighbor(n, page) {
			return nil
		}
	case firstPage, exactPage:
		first := page.Items[0]
		if n.kind == exactPage && (first.Cursor != n.target.key.cursor || !n.prompt.InputID.Valid() || first.InputID != n.prompt.InputID || first.TurnID != n.prompt.TurnID) {
			v.notice = "Original position unavailable"
			return nil
		}
		h.dropNeighbor()
		*h = h.installWindow(page, false)
		h.main.newer = n.kind == exactPage || len(page.Items) == 50 || n.query.Through != h.main.through
		h.browser.bodyRange = transcriptPageKey{}
	case latestPage:
		key := latestBodyKey(page)
		if key.cursor.Valid() {
			if !key.matchesRange(r.body, page.Items[0].TextBytes) || r.body.NextOffset != r.body.TotalBytes {
				return nil
			}
			browser := h.browser
			browser.bodyRange = transcriptPageKey{}
			browser.anchorCursor = protocol.TranscriptCursor{}
			if !browser.install(cachedTranscriptPage{key: key, body: r.body}, pageRequired) {
				v.notice = "Display cache budget · Ctrl+O details"
				return nil
			}
			h.browser = browser
		}
		h.main.through = 0
		*h = h.applyMainTranscript(page)
		if key.backward || key.source == protocol.TranscriptMainUserText {
			h.browser.bodyRange = key
		}
		v.follow()
		return nil
	}
	v.notice = ""
	v.frozen = nil
	v.detached = true
	v.freeBottom = h.main.newer
	m.prepareReading()
	switch n.kind {
	case firstPage:
		v.notice = ""
		v.setTop(0)
		if len(v.anchors) > 0 {
			cmd, _ := m.enterRange(v.anchors[0], 1, false)
			return cmd
		}
	case exactPage:
		v.anchor = n.target
		v.notice = ""
		v.restore(v.anchors)
		cmd, _ := m.enterRange(n.target, 1, false)
		return cmd
	case neighbor:
		// 原交界在极高窗口可能已被淘汰，按行对齐新窗口的首尾。
		if v.notice != "" {
			v.notice = ""
			if n.distance < 0 {
				v.setTop(0)
			} else {
				v.setTop(max(0, len(v.anchors)-m.transcriptHeight()))
			}
		} else {
			remaining := 0
			if n.distance < 0 {
				remaining = min(0, v.scroll+n.distance)
			} else {
				remaining = max(0, v.scroll+n.distance-max(v.scroll, len(v.anchors)-m.transcriptHeight()))
			}
			v.setTop(v.scroll + n.distance - remaining)
			if remaining != 0 && (remaining < 0 && h.main.older || remaining > 0 && h.main.newer) && !v.anchor.through.Valid() && v.anchor.key != n.target.key {
				return m.neighborPage(remaining)
			}
		}
		if n.distance > 0 && v.scroll+m.transcriptHeight() >= len(v.anchors) && !h.main.newer && !v.paused {
			v.follow()
		}
	}
	return nil
}

func (m *Model) prepareReading() {
	m.prepareChatRows()
}
