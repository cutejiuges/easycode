package tui

import (
	"context"
	tea "github.com/charmbracelet/bubbletea"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type stopBrowserQueries struct {
	browserQueries
	binding  protocol.StopHookQueryTarget
	sequence uint64
}

func (q *stopBrowserQueries) ReadTranscriptBody(ctx context.Context, query protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	if query.Source != protocol.TranscriptStopHooks {
		return q.browserQueries.ReadTranscriptBody(ctx, query)
	}
	if query.StopHook == nil || *query.StopHook != q.binding || query.DetailSequence != q.sequence {
		return protocol.TranscriptBodyPage{}, protocol.TranscriptChanged
	}
	return protocol.TranscriptBodyPage{DetailSequence: q.sequence, Text: "frozen completion details", NextOffset: 25, TotalBytes: 25}, nil
}
func TestStopHistoryInvalidatesOnlyBoundPagesAndRejectsLateReplies(t *testing.T) {
	m, _, _ := browserModel(t)
	m.activeTurnID = "01900000-0000-7000-8000-000000000001"
	target := m.stopTestTarget(t)
	binding := protocol.StopHookQueryTarget{Target: target, PlanDigest: domain.HookDigest(nil)}
	queries := &stopBrowserQueries{binding: binding, sequence: 21}
	m.history.browser.queries = queries
	old := protocol.StopHookCommittedPayload{Target: target, PlanDigest: binding.PlanDigest, DetailSequence: 20, Phase: protocol.StopHookDecided, Disposition: domain.StopContinued}
	item := protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 6}, Kind: domain.TranscriptAssistant, TurnID: m.activeTurnID, Text: "saved answer", DetailSequence: 20, StopHook: &old}
	if err := item.Validate(); err != nil {
		t.Fatal(err)
	}
	m.history.browser.items = detailItems([]protocol.TranscriptListItem{item})
	m.history.browser.selected = 0
	m.history.detailOpen = true
	m.history.browser.detail = true
	m.history.browser.source = protocol.TranscriptStopHooks
	m.history.browser.generation = 7
	m.history.browser.offset = 400
	m.history.browser.previous = []uint64{0}
	m.stopCommit = &old
	key := transcriptPageKey{kind: transcriptBodyPage, cursor: item.Cursor, source: protocol.TranscriptStopHooks, detailSequence: 20, stopTarget: target, stopPlanDigest: binding.PlanDigest, offset: 400}
	stale := cachedTranscriptPage{key: key, body: protocol.TranscriptBodyPage{DetailSequence: 20, Offset: 400, NextOffset: 403, TotalBytes: 403, Text: "old"}}
	stable := cachedTranscriptPage{key: transcriptPageKey{kind: transcriptBodyPage, cursor: item.Cursor, source: protocol.TranscriptText}, body: protocol.TranscriptBodyPage{Text: "saved answer", NextOffset: 12, TotalBytes: 12}}
	m.history.browser.cache = []cachedTranscriptPage{stale, stable}
	m.history.browser.page = &stale
	m.editor.composer.text = "kept draft"
	p := old
	p.DetailSequence = 21
	p.Phase = protocol.StopHookDelivered
	// 回看正文期间，旧检查的偏移也不能用于新一版检查。
	off := m.history
	off.browser.items = detailItems([]protocol.TranscriptListItem{item})
	off.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyLeft})
	if off.refreshStop(p, m.activeTurnID) != nil {
		t.Fatal("inactive Stop update caused an unnecessary read")
	}
	if read := off.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyRight}); read == nil || read.key.offset != 0 || read.key.detailSequence != 21 {
		t.Fatal("reopening Stop reused the offset from an earlier check")
	}
	event, _ := protocol.NewStopHookCommitted(p)
	event.TurnID = m.activeTurnID
	updated, cmd := m.projectHookEvent(event)
	m = updated.(Model)
	if cmd == nil || m.history.browser.generation <= 7 || m.history.browser.offset != 0 || len(m.history.browser.previous) != 0 || m.editor.composer.text != "kept draft" || len(m.history.browser.cache) != 1 || m.history.browser.cache[0].key != stable.key {
		t.Fatal("Stop refresh lost anchor, draft or bounded cache")
	}
	m.history.receiveTranscriptPage(transcriptReply{generation: 7, page: stale})
	if m.history.browser.page != nil {
		t.Fatal("late old page installed")
	}
	m.history.receiveTranscriptPage(cmd().(transcriptReply))
	if m.history.browser.page == nil || m.history.browser.page.body.DetailSequence != 21 || m.history.browser.errorText != "" {
		t.Fatal("fresh bound page missing", m.history.browser.errorText)
	}
	m.history.browser.previous = nil
	m.history.browser.offset = 25
	m, cmd = browserKey(t, m, tea.KeyPgUp)
	if cmd == nil {
		t.Fatal("no reverse query")
	}
	reverse := cmd().(transcriptReply)
	if reverse.err != nil || !reverse.page.key.backward {
		t.Fatal("reverse lost stop identity")
	}
	m = updateModel(t, m, reverse)
	if m.history.browser.offset != 0 || m.history.browser.page == nil {
		t.Fatal("failed to install reverse page")
	}
	for range 8 {
		extra := stable
		extra.key.offset = uint64(len(m.history.browser.cache) + 100)
		m.history.browser.install(extra, pageRequired)
	}
	if len(m.history.browser.cache) > 4 {
		t.Fatal("Stop escaped global page bound")
	}
	mismatch := p
	mismatch.PlanDigest = domain.HookDigest([]byte("other"))
	mismatch.DetailSequence++
	event, _ = protocol.NewStopHookCommitted(mismatch)
	event.TurnID = m.activeTurnID
	updated, _ = m.projectHookEvent(event)
	next := updated.(Model)
	if next.stopCommit.PlanDigest != p.PlanDigest || next.stopCommit.DetailSequence != 21 {
		t.Fatal("wrong plan replaced current history")
	}
}
