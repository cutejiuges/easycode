package tui

import (
	"context"
	"strings"

	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type hydrationState uint8

const (
	hydrationUnrequested hydrationState = iota
	hydrationRequested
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
	if !model.browser.install(page, false) {
		model.main.attempted[reply.cursor] = hydrationPaged
	}
	return true
}

func (main *mainTranscript) resetHydration() {
	if main.hydrationCancel != nil {
		main.hydrationCancel()
		main.hydrationCancel = nil
	}
	main.hydrationEpoch++
	main.attempted = nil
	main.hydrating = false
}

func (h *transcriptState) nextHydration(width, height int) (protocol.TranscriptCursor, *operationHandle) {
	if h.browser.queries == nil || h.main.request != nil || h.main.hydrating || h.detailOpen {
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
		if item.role != "Assistant" || !item.more || !visible[item.cursor] || h.main.attempted[item.cursor] != hydrationUnrequested {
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
	if h.browser.slot(key, false) < 0 {
		return protocol.TranscriptCursor{}, nil
	}
	if h.main.attempted == nil {
		h.main.attempted = make(map[protocol.TranscriptCursor]hydrationState)
	}
	h.main.attempted[candidate] = hydrationRequested
	h.main.hydrating = true
	handle := &operationHandle{}
	h.main.hydrationCancel = handle.revoke
	h.main.hydrationEpoch++
	return candidate, handle
}
