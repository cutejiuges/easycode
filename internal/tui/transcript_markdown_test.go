package tui

import (
	"context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"testing"
)

type markdownHydrationQueries struct {
	page  protocol.TranscriptListPage
	text  string
	reads int
}

func (q *markdownHydrationQueries) ListTranscript(context.Context, protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	return q.page, nil
}
func (q *markdownHydrationQueries) ReadTranscriptBody(context.Context, protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	q.reads++
	return protocol.TranscriptBodyPage{Text: q.text, NextOffset: uint64(len(q.text)), TotalBytes: uint64(len(q.text))}, nil
}
func (q *markdownHydrationQueries) ReadToolOutput(context.Context, protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	return protocol.ToolOutputPage{}, context.Canceled
}
func TestMarkdownHandoffWaitsForBodyAndRetainsNewDelta(t *testing.T) {
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000001")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000002")
	queries := &markdownHydrationQueries{text: "# committed answer\n\nbody", page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 10}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "summary", More: true}}}}
	model := NewModel(testOperations{context.Background()}, "test", nil).WithTranscriptQueries(thread, queries)
	model.history.transcript = []transcriptMessage{{role: "Assistant", text: "visible before commit"}}
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 80, Height: 24})
	next, query := model.replaceMain(10)
	model = next.(Model)
	next, body := model.Update(query())
	model = next.(Model)
	if body == nil || !strings.Contains(model.View(), "visible before commit") || strings.Contains(model.View(), "summary") {
		t.Fatalf("projection replaced before hydration: %s", model.View())
	}
	model.history.transcript = append(model.history.transcript, transcriptMessage{role: "Assistant", text: "new delta"})
	model.history.prepareMarkdownView(model.widthOrDefault(), model.transcriptHeight(), model.planReview.open, model.state == stateStreaming)
	next, follow := model.Update(body())
	model = next.(Model)
	if follow != nil || queries.reads != 1 || model.history.main.handoff != nil {
		t.Fatal("hydration did not settle")
	}
	view := model.View()
	if strings.Count(view, "committed answer") != 1 || strings.Count(view, "new delta") != 1 || strings.Contains(view, "visible before commit") {
		t.Fatalf("handoff duplicated or lost content: %s", view)
	}
	reads := queries.reads
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 34, Height: 12})
	if queries.reads != reads {
		t.Fatal("resize performed query")
	}
	model.history.main.invalidate()
}

func TestHelpKeepsTranscriptReadsAndScrollIndependent(t *testing.T) {
	queries := &markdownHydrationQueries{text: strings.Repeat("older line\n\n", 40)}
	m := completionModel(t, "/help").WithTranscriptQueries(resumeThreadA, queries)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 20, Height: 4})
	m.history = m.history.applyMainTranscript(protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 10}, Kind: domain.TranscriptAssistant, Text: "summary", More: true,
	}}})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	question := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyTab}, {Type: tea.KeyPgDown}, esc, question, esc} {
		var cmd tea.Cmd
		m, cmd = updateModelWithCommand(t, m, key)
		if cmd != nil || queries.reads != 0 || m.history.main.hydrating || !m.history.main.awaitingProjection {
			t.Fatalf("help key %v scheduled work or settled the projection", key)
		}
	}
	m, body := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if body == nil {
		t.Fatal("normal navigation could not hydrate the visible body")
	}
	m = updateModel(t, updateModel(t, m, question), body())
	if m.help.surface != helpShortcuts || m.history.main.awaitingProjection || queries.reads != 1 {
		t.Fatal("shortcut guide blocked the in-flight result")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	anchor := m.history.reading.anchor
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	delta, _ := protocol.NewAssistantTextDelta("new output")
	m = updateModel(t, m, RuntimeEventMsg{Event: delta})
	m = updateModel(t, m, esc)
	if !m.history.reading.detached || m.history.reading.anchor != anchor || !strings.Contains(m.View(), "New content") || queries.reads != 1 {
		t.Fatalf("help changed the reading position or lost a background update: %s", m.View())
	}
}

func TestDetachedTranscriptHydratesRowsRevealedByResize(t *testing.T) {
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, &markdownHydrationQueries{text: "older body"})
	m.history.main.invalidate()
	m.history.main.items = []transcriptMessage{
		{role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: 1}, text: "older summary", more: true},
		{role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: 2}, text: strings.Repeat("recent\n\n", 5)},
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 9})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	anchor := m.history.reading.anchor
	m, cmd := updateModelWithCommand(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if cmd != nil || !strings.Contains(m.View(), "older summary") {
		t.Fatalf("resize must reveal the summary without reading its body: %s", m.View())
	}
	// 已关闭面板的接纳不能触发由缩放延迟的正文补读。
	command, _ := protocol.NewQueryCacheCommand("closed")
	result, _ := protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionQueried)
	late, _ := protocol.NewCommandResultItem(result)
	m = updateModel(t, m, late)
	if m.history.main.hydrating {
		t.Fatal("late control acknowledgement triggered a body read")
	}
	m, body := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if body == nil {
		t.Fatal("ordinary input did not hydrate newly visible history")
	}
	m = updateModel(t, m, body())
	if !m.history.reading.detached || m.history.reading.anchor != anchor || !strings.Contains(m.View(), "older body") {
		t.Fatalf("hydration changed the reading position or skipped the older body: %s", m.View())
	}
}

func TestHydrationRechecksProtectionBeforeEviction(t *testing.T) {
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, &markdownHydrationQueries{text: "answer"})
	h := &m.history
	h.main.request = nil
	h.main.items = []transcriptMessage{{role: "Assistant", more: true, cursor: protocol.TranscriptCursor{Sequence: 10}}}
	h.main.awaitingProjection = true
	for seq := uint64(1); seq <= 4; seq++ {
		h.browser.install(cachedTranscriptPage{key: transcriptPageKey{kind: transcriptBodyPage, source: protocol.TranscriptText, cursor: protocol.TranscriptCursor{Sequence: seq}}}, true)
	}
	cmd := m.scheduleHydration()
	if cmd == nil || len(h.browser.cache) != 4 {
		t.Fatal("evicted before read")
	}
	for _, p := range h.browser.cache {
		h.browser.visibleCursors = append(h.browser.visibleCursors, p.key.cursor)
	}
	h.receiveHydration(cmd().(transcriptHydration))
	h.main.resetHydration()
	if _, complete := h.assistantBody(h.main.items[0]); complete || m.scheduleHydration() != nil {
		t.Fatal("evicted visible text or repeated a blocked read")
	}
}
