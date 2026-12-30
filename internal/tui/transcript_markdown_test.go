package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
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
	queries := &markdownHydrationQueries{text: "# committed answer\n\nbody", page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 10}, Kind: domain.TranscriptAssistant, Presentation: domain.AssistantAnswer, TurnID: turn, Text: "summary", More: true}}}}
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
	model.prepareChatRows()
	next, follow := model.Update(body())
	model = next.(Model)
	if follow != nil || queries.reads != 1 || model.history.main.handoff != nil {
		t.Fatal("hydration did not settle")
	}
	view := model.View()
	if strings.Count(view, "* Answer") != 1 || strings.Count(view, "committed answer") != 1 || strings.Count(view, "new delta") != 1 || strings.Contains(view, "visible before commit") {
		t.Fatalf("handoff duplicated or lost content: %s", view)
	}
	reads := queries.reads
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 34, Height: 12})
	if queries.reads != reads {
		t.Fatal("resize performed query")
	}
	model.history.main.invalidate()
}

func TestMarkdownFollowsNewAnswerAfterFourVisibleReplies(t *testing.T) {
	q := &markdownHydrationQueries{text: strings.Repeat("new reply ", 60) + "last line"}
	item := protocol.TranscriptListItem{Kind: domain.TranscriptAssistant, TurnID: mustApprovalRequested(t).TurnID, Text: "short"}
	for seq := uint64(4); seq > 0; seq-- {
		item.Cursor.Sequence = seq
		q.page.Items = append(q.page.Items, item)
	}
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, q)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updateModel(t, m, m.initialTranscriptQuery()())
	item.Cursor.Sequence, item.Text, item.More = 5, q.text[:512], true
	q.page.Items = append([]protocol.TranscriptListItem{item}, q.page.Items...)
	next, commit := m.replaceMain(5)
	m, read := updateModelWithCommand(t, next.(Model), commit())
	m, follow := updateModelWithCommand(t, m, read())
	if view := m.View(); !strings.Contains(view, "last line") || len(m.history.markdown.entries) > 4 || q.reads != 1 || follow != nil {
		t.Fatal("latest answer lost its layout", view)
	}

	// 同次提交的四条长回答共享三个正文名额，旧屏交接期间也应从最新一条开始保留。
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 50})
	q.page.Items = nil
	for i := uint64(4); i > 0; i-- {
		item.Cursor = protocol.TranscriptCursor{Sequence: 6, Item: i - 1}
		q.page.Items = append(q.page.Items, item)
	}
	next, commit = m.replaceMain(6)
	m, read = updateModelWithCommand(t, next.(Model), commit())
	for read != nil && q.reads <= 4 {
		m, read = updateModelWithCommand(t, m, read())
	}
	view := m.View()
	excerpt := strings.Index(view, "display cache budget")
	if read != nil || q.reads != 4 || strings.Count(view, "last line") != 3 || excerpt < 0 || excerpt > strings.Index(view, "last line") {
		t.Fatal("unexpected body selection", q.reads, view)
	}

	// 上一屏的三份正文仍在，追加回答时只让最早的两份让位。
	q.text = item.Text + " fresh tail"
	for i := range 2 {
		item.Cursor = protocol.TranscriptCursor{Sequence: 7, Item: uint64(i)}
		q.page.Items = append([]protocol.TranscriptListItem{item}, q.page.Items...)
	}
	next, commit = m.replaceMain(7)
	m, read = updateModelWithCommand(t, next.(Model), commit())
	for read != nil && q.reads <= 6 {
		m, read = updateModelWithCommand(t, m, read())
	}
	view = m.View()
	if read != nil || q.reads != 6 || strings.Count(view, "fresh tail") != 2 || !strings.Contains(view, "last line") ||
		strings.LastIndex(view, "display cache budget") > strings.Index(view, "last line") {
		t.Fatal("older visible bodies displaced new answers", q.reads, view)
	}

	// 回看期间保留旧正文，交接已结束后再返回底部也应让最新回答补齐。
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 48})
	m, _ = browserKey(t, m, tea.KeyPgUp)
	item.Cursor = protocol.TranscriptCursor{Sequence: 8}
	q.text = item.Text + " newest tail"
	q.page.Items = append([]protocol.TranscriptListItem{item}, q.page.Items...)
	next, commit = m.replaceMain(8)
	m, read = updateModelWithCommand(t, next.(Model), commit())
	if read != nil || !strings.Contains(m.View(), "last line") {
		t.Fatal("reading was interrupted", m.View())
	}
	m, read = browserKey(t, m, tea.KeyPgDown)
	if read == nil {
		t.Fatal("following the bottom did not restore the newest answer")
	}
	m, follow = updateModelWithCommand(t, m, read())
	if view := m.View(); follow != nil || !strings.Contains(view, "newest tail") || strings.Count(view, "fresh tail") != 2 || strings.Contains(view, "last line") {
		t.Fatal("did not keep the three newest answers", view)
	}

	// 同次提交中更晚的推理详情离屏后，不应挤占三份可见回答。
	item.Cursor.Item, item.Kind, item.Text, item.More = 1, domain.TranscriptReasoning, "note", false
	item.Reasoning = &protocol.ReasoningSummaryPayload{Source: domain.ReasoningOpenAISummary, Availability: domain.ReasoningReadable, TotalBytes: 4}
	q.page.Items = append([]protocol.TranscriptListItem{item}, q.page.Items...)
	q.text = "note"
	m, read = browserKey(t, m, tea.KeyCtrlO)
	m, read = browserKey(t, updateModel(t, m, read()), tea.KeyEnter)
	m = updateModel(t, m, read())
	q.text = "restored tail"
	m, read = browserKey(t, m, tea.KeyCtrlO)
	for read != nil && q.reads <= 10 {
		m, read = updateModelWithCommand(t, m, read())
	}
	if read != nil || q.reads != 10 || len(m.history.browser.cache) > 4 || strings.Count(m.View(), " tail") != 3 {
		t.Fatal("detail displaced a visible answer", q.reads, m.View())
	}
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
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyTab}, {Type: tea.KeyPgDown}, esc, question, esc, {Type: tea.KeyCtrlR}, question, {Type: tea.KeyPgDown}, esc} {
		var cmd tea.Cmd
		m, cmd = updateModelWithCommand(t, m, key)
		if cmd != nil || queries.reads != 0 || m.history.main.hydrating || !m.history.main.awaitingProjection {
			t.Fatalf("local key %v scheduled work or settled the projection", key)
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
	m = searchPrompts(t, m, "help")
	m = updateModel(t, updateModel(t, m, RuntimeEventMsg{Event: delta}), esc)
	if m.history.reading.anchor != anchor || !strings.Contains(m.View(), "New content") || queries.reads != 1 {
		t.Fatal("search changed the reading position or triggered a read")
	}
}

func TestDetachedTranscriptHydratesRowsRevealedByResize(t *testing.T) {
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, &markdownHydrationQueries{text: "older body"})
	m.history.main.invalidate()
	m.history.main.items = []transcriptMessage{
		{role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: 1}, text: "older summary", more: true},
		{role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: 2}, text: strings.Repeat("recent\n\n", 9)},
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
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.history.reading.detached || m.history.browser.anchorCursor.Valid() {
		t.Fatal("following live output still pins an old body")
	}
}

func TestMarkdownExcerptKeepsPositionOnResizeAndRawSwitch(t *testing.T) {
	q := &markdownHydrationQueries{text: "first\nsecond\ntarget\n" + strings.Repeat("line\n", 20) + strings.Repeat("*", markdownNodeLimit/4)}
	q.page.Items = []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 1}, Kind: domain.TranscriptAssistant, TurnID: mustApprovalRequested(t).TurnID, Text: "excerpt", More: true}}
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, q)
	m, list := browserKey(t, m, tea.KeyCtrlO)
	m, read := browserKey(t, updateModel(t, m, list()), tea.KeyEnter)
	m = updateModel(t, m, read())
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 70, Height: 8})
	if !strings.Contains(m.View(), "Markdown unavailable") {
		t.Fatal("expected the bounded fallback excerpt")
	}
	for range 3 {
		m, _ = browserKey(t, m, tea.KeyDown)
	}
	for _, msg := range []tea.Msg{tea.WindowSizeMsg{Width: 60, Height: 8}, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")}} {
		m, read = updateModelWithCommand(t, m, msg)
		if read != nil || !strings.Contains(m.View(), "\ntarget\n") || strings.Contains(m.View(), "second") {
			t.Fatal("lost excerpt position", m.View())
		}
	}
}

func TestPagedAnchorLeavesRoomForCompleteAnswers(t *testing.T) {
	m, _, _ := browserModel(t)
	m.history.main.invalidate()
	for seq := uint64(1); seq <= 5; seq++ {
		m.history.main.items = append(m.history.main.items, transcriptMessage{
			role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: seq}, text: "answer", more: seq == 1,
		})
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, body := browserKey(t, m, tea.KeyPgUp)
	page := body().(transcriptHydration)
	page.page = protocol.TranscriptBodyPage{Text: strings.Repeat("x", 64<<10), NextOffset: 64 << 10, TotalBytes: 70000}
	m = updateModel(t, m, page)
	if view := m.View(); !strings.Contains(view, "Paged text excerpt") || strings.Contains(view, "Markdown collapsed") || len(m.history.markdown.entries) != 4 {
		t.Fatal("paged anchor displaced a complete answer", view)
	}
	m, read := browserKey(t, m, tea.KeyPgDown)
	if read != nil || !strings.Contains(m.View(), "Paged text excerpt") {
		t.Fatal("navigation retried a known paged answer", m.View())
	}
}

func TestTranscriptReturnsThreeAnswersAfterReadingExcerpt(t *testing.T) {
	q := &markdownHydrationQueries{text: "complete tail"}
	item := protocol.TranscriptListItem{Kind: domain.TranscriptAssistant, TurnID: mustApprovalRequested(t).TurnID, Text: "summary", More: true}
	for seq := uint64(4); seq > 0; seq-- {
		item.Cursor.Sequence = seq
		q.page.Items = append(q.page.Items, item)
	}
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, q)
	m, read := updateModelWithCommand(t, m, m.initialTranscriptQuery()())
	if read == nil {
		t.Fatal("expected an outstanding body read")
	}
	// 自动补读尚未完成就打开详情，只有这次显式读取能确认分页。
	m, read = browserKey(t, m, tea.KeyCtrlO)
	m, read = browserKey(t, updateModel(t, m, read()), tea.KeyEnter)
	reply := read().(transcriptReply)
	reply.page.body.TotalBytes++
	m = updateModel(t, m, reply)
	m, read = browserKey(t, m, tea.KeyCtrlO)
	for read != nil && q.reads < 5 {
		m, read = updateModelWithCommand(t, m, read())
	}
	if view := m.View(); read != nil || q.reads != 4 || strings.Count(view, "complete tail") != 3 || !strings.Contains(view, "Paged text excerpt") {
		t.Fatal("partial detail displaced a complete answer", q.reads, view)
	}
}

func TestHydrationRechecksProtectionBeforeEviction(t *testing.T) {
	m := completionModel(t, "").WithTranscriptQueries(resumeThreadA, &markdownHydrationQueries{text: "answer"})
	h := &m.history
	h.main.request = nil
	h.main.items = []transcriptMessage{{role: "Assistant", more: true, cursor: protocol.TranscriptCursor{Sequence: 10}}}
	h.main.awaitingProjection = true
	for seq := uint64(1); seq <= 4; seq++ {
		h.browser.install(cachedTranscriptPage{key: transcriptPageKey{kind: transcriptBodyPage, source: protocol.TranscriptText, cursor: protocol.TranscriptCursor{Sequence: seq}}}, pageRequired)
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

func TestPatchDraftReusesMainRowsAndProtectsVisibleBodies(t *testing.T) {
	m, files := fileCompletionModel(t, "next\n@a")
	m = startPatchTurn(t, m)
	m = fileReply(t, m, m.editor.files.identity, 1, []string{"a.go"}, domain.FileSearchComplete, domain.FileDiscoveryReport{})
	q := &markdownHydrationQueries{text: "older body"}
	m = m.WithTranscriptQueries(taskTestThread, q)
	m.history.main.invalidate()
	key := transcriptPageKey{kind: transcriptBodyPage, source: protocol.TranscriptText, cursor: protocol.TranscriptCursor{Sequence: 1}}
	m.history.main.items = []transcriptMessage{
		{role: "Assistant", cursor: key.cursor, text: "older summary", more: true},
		{role: "Assistant", cursor: protocol.TranscriptCursor{Sequence: 2}, text: strings.Repeat("later\n\n", 4)},
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 18})
	if !m.history.browser.visibleBody(key) || m.editor.files.rows == 0 {
		t.Fatal(m.View())
	}
	main := &m.history.markdown.lines[0]
	p := protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, ReceivedBytes: 1, Lines: []protocol.PatchDraftLine{}}
	draft := patchDraftMessage(t, m, p)
	item, _ := protocol.NewCorrelatedTurnItem(m.activeRequest, draft.Event)
	m, wait := updateModelWithCommand(t, m, item)
	if wait == nil || m.history.main.hydrating || main != &m.history.markdown.lines[0] {
		t.Fatal("draft refreshed a pending main window")
	}
	body := m.scheduleHydration()
	if body == nil {
		t.Fatal(m.View())
	}
	p.ReceivedBytes, p.Path = 100, "x.go"
	for range 3 {
		p.Lines = append(p.Lines, protocol.PatchDraftLine{Kind: protocol.PatchDraftRemove, Text: "x"}, protocol.PatchDraftLine{Kind: protocol.PatchDraftAdd, Text: "y"})
	}
	m, cmd := updateModelWithCommand(t, m, patchDraftMessage(t, m, p))
	priority, _ := m.history.hydrationPolicy(key)
	if cmd != nil || priority != pageOptional || main != &m.history.markdown.lines[0] || len(files.queries) != 1 || !strings.Contains(m.View(), "a.go") {
		t.Fatal(m.View())
	}
	// 面板隐藏片段，退出时恢复大草稿，随后切到只有标题的下一项。
	m, _ = openDiff(t, m, &diffFixture{})
	expanded := p
	expanded.DraftIndex, expanded.Truncated = 1, true
	m = updateModel(t, m, patchDraftMessage(t, m, expanded))
	m, cmd = browserKey(t, m, tea.KeyEsc)
	priority, _ = m.history.hydrationPolicy(key)
	if cmd != nil || priority != pageOptional || strings.Contains(m.View(), "older summary") {
		t.Fatal(m.View())
	}
	pending := protocol.PatchDraftUpdatedPayload{DraftIndex: 2, Stage: p.Stage, Lines: []protocol.PatchDraftLine{}}
	m, cmd = updateModelWithCommand(t, m, patchDraftMessage(t, m, pending))
	priority, _ = m.history.hydrationPolicy(key)
	if cmd != nil || priority != pageFollowing || main != &m.history.markdown.lines[0] || !strings.Contains(m.View(), "older summary") {
		t.Fatal(m.View())
	}
	m = updateModel(t, m, body())
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 10})
	m, _ = browserKey(t, m, tea.KeyPgUp)
	anchor := m.history.reading.anchor
	p.Path, p.Lines = "", []protocol.PatchDraftLine{}
	m = updateModel(t, m, patchDraftMessage(t, m, p))
	if !m.history.reading.detached || anchor != m.history.reading.anchor || strings.Contains(m.View(), "Draft") {
		t.Fatal(m.View())
	}
	m, _ = browserKey(t, m, tea.KeyPgDown)
	if v := m.View(); q.reads != 1 || strings.Contains(v, "x.go") || !strings.Contains(v, "Draft 1 · Generating · 100 B") {
		t.Fatal(v)
	}
}

func TestPatchDraftDoesNotSkipLastHistoryPage(t *testing.T) {
	m := startPatchTurn(t, completionModel(t, ""))
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 90, Height: 19})
	// 回看能放下十二行，回到实时输出时只能放下十行。
	text, _ := protocol.NewAssistantTextDelta(strings.Repeat("before\n\n", 12) + "between\n\n" + strings.Repeat("after\n\n", 10))
	m = updateModel(t, m, RuntimeEventMsg{Event: text})
	p := protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, ReceivedBytes: 100, Path: "x.go",
		Lines: []protocol.PatchDraftLine{{Kind: protocol.PatchDraftRemove, Text: "x"}, {Kind: protocol.PatchDraftAdd, Text: "y"}}}
	m = updateModel(t, m, patchDraftMessage(t, m, p))
	m, _ = browserKey(t, m, tea.KeyPgUp)
	m, _ = browserKey(t, m, tea.KeyPgUp)
	m, _ = browserKey(t, m, tea.KeyPgDown)
	if view := m.View(); !strings.Contains(view, "between") || strings.Contains(view, "Draft") {
		t.Fatal(view)
	}
	m, _ = browserKey(t, m, tea.KeyPgDown)
	if !strings.Contains(m.View(), "Draft 1") {
		t.Fatal(m.View())
	}

	// 只有标题的下一项可以借用 Thinking 行，向上回看还要归还这一行。
	text, _ = protocol.NewAssistantTextDelta("\n\nadjacent\n\n" + strings.Repeat("latest\n\n", 13))
	m = updateModel(t, m, RuntimeEventMsg{Event: text})
	m = reasoningUIStart(t, m, 0)
	p = protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, DraftIndex: 1, Lines: []protocol.PatchDraftLine{}}
	m = updateModel(t, m, patchDraftMessage(t, m, p))
	m, _ = browserKey(t, m, tea.KeyPgUp)
	if !strings.Contains(m.View(), "adjacent") {
		t.Fatal(m.View())
	}
}
