package tui

import (
	"context"
	"slices"
	"strings"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type hydrationState uint8

const (
	hydrationUnrequested hydrationState = iota
	hydrationRequested
	hydrationSinglePage
	hydrationFailed
	hydrationPaged
)

type transcriptHydration struct {
	epoch      uint64
	generation uint64
	cursor     protocol.TranscriptCursor
	page       protocol.TranscriptBodyPage
	err        error
}

func (item transcriptMessage) needsBody() bool {
	return item.role == "Assistant" && item.more && !item.rangeText
}

// 详情和主线可按任意顺序到达。只记住当前窗口中已确认不能单页展示的回答。
func (main *mainTranscript) observeBody(p cachedTranscriptPage) {
	if p.key.mainBody() && p.body.NextOffset < p.body.TotalBytes && slices.ContainsFunc(main.items, func(item transcriptMessage) bool {
		return item.cursor == p.key.cursor && item.needsBody()
	}) {
		main.recordHydration(p.key.cursor, hydrationPaged)
	}
}

func (main *mainTranscript) recordHydration(cursor protocol.TranscriptCursor, state hydrationState) {
	if main.attempted == nil {
		main.attempted = make(map[protocol.TranscriptCursor]hydrationState)
	}
	main.attempted[cursor] = state
}

func (model transcriptState) assistantBody(message transcriptMessage) (string, bool) {
	if !message.more {
		return message.text, true
	}
	key := transcriptPageKey{kind: transcriptBodyPage, cursor: message.cursor, source: protocol.TranscriptText}
	if page, ok := model.browser.cache.lookup(key); ok && page.body.NextOffset == page.body.TotalBytes {
		return page.body.Text, true
	}
	return message.text, false
}
func (model *Model) scheduleHydration() tea.Cmd {
	candidate, handle := model.history.nextHydration(model.widthOrDefault(), model.transcriptHeight())
	if handle == nil {
		return nil
	}
	epoch := model.history.main.hydrationEpoch
	generation, queries, thread := model.history.main.generation, model.history.browser.queries, model.history.browser.thread
	return model.operation(handle, func(ctx context.Context) tea.Msg {
		page, err := queries.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: candidate, Source: protocol.TranscriptText, Limit: 64 << 10})
		return transcriptHydration{epoch, generation, candidate, page, err}
	}, transcriptHydration{epoch: epoch, generation: generation, cursor: candidate, err: context.Canceled})
}
func (model *transcriptState) receiveHydration(reply transcriptHydration) bool {
	if reply.generation != model.main.generation || reply.epoch != model.main.hydrationEpoch || !model.main.hydrating || model.main.attempted[reply.cursor] != hydrationRequested {
		return false
	}
	model.main.hydrating = false
	model.main.hydrationCancel = nil
	page := cachedTranscriptPage{key: transcriptPageKey{kind: transcriptBodyPage, cursor: reply.cursor, source: protocol.TranscriptText}, body: reply.page}
	if reply.err != nil || !page.validDetail() {
		model.main.attempted[reply.cursor] = hydrationFailed
		return true
	}
	if reply.page.NextOffset < reply.page.TotalBytes {
		model.main.attempted[reply.cursor] = hydrationPaged
		return true
	}
	// 即使返回时已无空位，完整单页也只受本轮补读限制。
	model.main.attempted[reply.cursor] = hydrationSinglePage
	priority, keep := model.hydrationPolicy(page.key)
	model.browser.install(page, priority, keep...)
	return true
}

func (h *transcriptState) hydrationPolicy(key transcriptPageKey) (transcriptPagePriority, []transcriptPageKey) {
	if h.reading.detached || h.main.handoff == nil && !h.browser.visibleBody(key) {
		return pageOptional, nil
	}
	// 交接时可见行还属于旧屏，额外保留新主线中已补齐的较新回答。
	var keep []transcriptPageKey
	if h.main.handoff != nil && h.browser.cache.full() {
		for _, item := range h.main.items {
			if !item.needsBody() || !key.cursor.Before(item.cursor) {
				continue
			}
			if _, complete := h.assistantBody(item); complete {
				keep = append(keep, transcriptPageKey{kind: transcriptBodyPage, cursor: item.cursor, source: protocol.TranscriptText})
			}
		}
	}
	return pageFollowing, keep
}

// 审阅可能逐出可见正文。仅让已读完的单页重新参与缓存命中判断。
func (main *mainTranscript) resumeHydration() {
	for cursor, state := range main.attempted {
		if state == hydrationSinglePage {
			delete(main.attempted, cursor)
		}
	}
}

func (main *mainTranscript) resetHydration() {
	if main.hydrationCancel != nil {
		main.hydrationCancel()
		main.hydrationCancel = nil
	}
	main.hydrationEpoch++
	for cursor, state := range main.attempted {
		if state != hydrationPaged {
			delete(main.attempted, cursor)
		}
	}
	main.hydrating = false
}

func (h *transcriptState) nextHydration(width, height int) (protocol.TranscriptCursor, *operationHandle) {
	if h.main.move.handle != nil || h.browser.queries == nil || h.main.request != nil || h.main.hydrating || h.detailOpen {
		return protocol.TranscriptCursor{}, nil
	}
	visible := make(map[protocol.TranscriptCursor]bool)

	if h.main.awaitingProjection {
		remaining := height
		for i := len(h.main.items) - 1; i >= 0 && remaining > 0; i-- {
			item := h.main.items[i]
			visible[item.cursor] = true
			body, _ := h.assistantBody(item)
			for _, line := range strings.Split(body, "\n") {
				remaining -= max(1, (len(line)+max(1, width-2)-1)/max(1, width-2))
			}
		}
		if h.reading.detached {
			visible[h.reading.anchor.key.cursor] = true
		}
	} else {
		for _, anchor := range h.reading.visibleAnchors(height) {
			visible[anchor.key.cursor] = true
		}
	}
	candidate := protocol.TranscriptCursor{}
	for i := len(h.main.items) - 1; i >= 0; i-- {
		item := h.main.items[i]
		if !item.needsBody() || !visible[item.cursor] || h.main.attempted[item.cursor] != hydrationUnrequested {
			continue
		}
		if _, complete := h.assistantBody(item); complete {
			continue
		}
		if !candidate.Valid() {
			candidate = item.cursor
		}
		if h.reading.anchor.key.cursor == item.cursor {
			candidate = item.cursor
			break
		}
	}
	if !candidate.Valid() {
		return protocol.TranscriptCursor{}, nil
	}
	key := transcriptPageKey{kind: transcriptBodyPage, cursor: candidate, source: protocol.TranscriptText}
	priority, keep := h.hydrationPolicy(key)
	if h.browser.slot(key, priority, keep...) < 0 {
		return protocol.TranscriptCursor{}, nil
	}
	h.main.recordHydration(candidate, hydrationRequested)
	h.main.hydrating = true
	handle := &operationHandle{}
	h.main.hydrationCancel = handle.revoke
	h.main.hydrationEpoch++
	return candidate, handle
}
