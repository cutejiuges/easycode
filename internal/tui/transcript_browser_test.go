package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type browserQueries struct {
	lists           int
	reads           int
	inputs          int
	failOutput      bool
	inheritedOrigin domain.ThreadID
}

func (q *browserQueries) ListTranscript(context.Context, protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	q.lists++
	turn := domain.TurnID("018f1d8a-7b5c-7def-8123-456789abcdea")
	activity := protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: "018f1d8a-7b5c-7def-8123-456789abcdeb", Summary: "printf new", Status: "success", Code: "ok", ExitKnown: true}
	first := protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 2}, Kind: domain.TranscriptCall, TurnID: turn, Activity: activity, Stdout: protocol.ToolOutputSummary{Status: "partial", Reason: "stream_limit", Readable: true, SavedBytes: 100000, ObservedBytes: 200000}, Stderr: protocol.ToolOutputSummary{Status: "complete", Readable: true, SavedBytes: 3, ObservedBytes: 3, Complete: true}}
	second := first
	second.Cursor.Sequence = 1
	second.Activity.InvocationID = "018f1d8a-7b5c-7def-8123-456789abcdec"
	second.Activity.Summary = "printf old"
	if q.inheritedOrigin.Valid() {
		first.Stdout.Readable, first.Stderr.Readable = false, false
		first.Stdout.SourceThreadID, first.Stderr.SourceThreadID = q.inheritedOrigin, q.inheritedOrigin
	}
	return protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{first, second}}, nil
}

func TestCommandDetailOnlyOffersReadableOutput(t *testing.T) {
	for _, want := range []protocol.ToolOutputSource{"", protocol.ToolStderr} {
		m, q, _ := browserModel(t)
		m, cmd := browserKey(t, m, tea.KeyCtrlO)
		m = updateModel(t, m, cmd())
		item := &m.history.browser.items[0]
		item.Stdout = protocol.ToolOutputSummary{}
		if want == "" {
			item.Stderr = protocol.ToolOutputSummary{}
		}
		m, cmd = browserKey(t, m, tea.KeyEnter)
		m = updateModel(t, m, cmd())
		if view := m.View(); strings.Contains(view, "/saved") != (want != "") || strings.Contains(view, "Tab: stream") {
			t.Fatal(view)
		}
		for _, key := range []tea.KeyType{tea.KeyTab, tea.KeyRight, tea.KeyTab} {
			m, cmd = browserKey(t, m, key)
			if cmd != nil {
				t.Fatal("read an absent or already prefetched stream")
			}
		}
		if m.history.browser.stream != want || (q.reads == 0) != (want == "") {
			t.Fatal("wrong saved output selection")
		}
	}
}

func TestTranscriptResultCarriesSearchLimit(t *testing.T) {
	for _, tc := range []struct{ direct, shortened bool }{{}, {direct: true}, {direct: true, shortened: true}} {
		m, q, _ := browserModel(t)
		m, list := browserKey(t, m, tea.KeyCtrlO)
		page := list().(transcriptReply)
		call := &page.page.list.Items[0]
		call.Activity.Tool, call.Activity.ExitKnown = protocol.ToolGrep, false
		call.Stdout, call.Stderr = protocol.ToolOutputSummary{}, protocol.ToolOutputSummary{}
		call.Preview = "search preview"
		call.Search = protocol.ToolOutputSummary{Status: "complete", Readable: true, SavedBytes: 8, ObservedBytes: 8, Complete: true}
		if !tc.direct {
			call.Search.SavedBytes, call.Search.ObservedBytes = 123456, 123456
			m = updateModel(t, m, tea.WindowSizeMsg{Width: 32, Height: 7})
		}
		m = updateModel(t, m, page)
		m, read := browserKey(t, m, tea.KeyEnter)
		reply := read().(transcriptReply)
		reply.page.body.CoverageIncomplete = true
		notes := protocol.TranscriptResultNotes{CoverageIncomplete: true, ModelShortened: tc.shortened}
		if tc.direct {
			// 保存输出先到，迟到的旧正文不得补写其他提示。
			m, read = browserKey(t, m, tea.KeyRight)
			saved := read().(transcriptReply)
			saved.page.output = protocol.ToolOutputPage{Text: "head", NextOffset: 4, StoredBytes: 8, SourceComplete: true, TranscriptResultNotes: notes}
			m, read = updateModelWithCommand(t, m, saved)
			reply.page.body.ModelShortened = true
			if view := m.View(); read != nil || !strings.Contains(view, "search_result") || !strings.Contains(view, "Search range was limited") {
				t.Fatal("saved search missed the range limit", view)
			}
		}
		m, next := updateModelWithCommand(t, m, reply)
		if view := m.View(); next != nil || q.lists != 1 || !strings.Contains(view, "Search range was limited") || strings.Contains(view, "shortened") != tc.shortened {
			t.Fatal("search limit was lost or confused with truncation", view)
		}
		if !tc.direct && !strings.Contains(m.View(), "Saved complete") {
			t.Fatal("byte count clipped saved status", m.View())
		}
		if tc.shortened {
			for _, size := range []struct {
				width  int
				stream string
			}{{36, "search_result"}, {32, "search"}} {
				m, next = updateModelWithCommand(t, m, tea.WindowSizeMsg{Width: size.width, Height: 7})
				view := m.View()
				if next != nil || !strings.HasPrefix(view, "Grep · success\n") || strings.Count(view, "\n") >= 7 ||
					!strings.Contains(view, size.stream+" · complete · More") || !strings.Contains(view, "Model saw a shortened result") || !strings.Contains(view, "Search range was limited") {
					t.Fatal("saved page clipped its title or status", size.width, view)
				}
			}
			m, read = browserKey(t, m, tea.KeyPgDown)
			last := read().(transcriptReply)
			failed := last
			failed.err = context.DeadlineExceeded
			for status, view := range map[string]string{"Loading…": m.View(), "Saved output unavailable": updateModel(t, m, failed).View()} {
				if !strings.Contains(view, status) || !strings.Contains(view, "search_result · complete") || strings.Count(view, "\n") >= 7 ||
					!strings.Contains(view, "Model saw a shortened result") || !strings.Contains(view, "Search range was limited") || strings.Contains(view, "head") || strings.Contains(view, "More") {
					t.Fatal("saved read lost known limits or showed the old page", view)
				}
			}
			last.page.output = protocol.ToolOutputPage{Text: "tail", Offset: 4, NextOffset: 8, StoredBytes: 8, StoredEOF: true, SourceComplete: true, TranscriptResultNotes: notes}
			m = updateModel(t, m, last)
			if view := m.View(); !strings.Contains(view, "search · complete · End") || !strings.Contains(view, "tail") {
				t.Fatal("missing end of saved search", view)
			}
			m, read = browserKey(t, m, tea.KeyLeft)
			failed = read().(transcriptReply)
			failed.err = context.DeadlineExceeded
			for status, view := range map[string]string{"Loading…": m.View(), "Content unavailable": updateModel(t, m, failed).View()} {
				if !strings.Contains(view, status) || !strings.Contains(view, "Saved complete") || !strings.Contains(view, "search preview") ||
					!strings.Contains(view, "Model saw a shortened result") || !strings.Contains(view, "Search range was limited") || strings.Contains(view, "tail") {
					t.Fatal("return to model result lost known limits or showed saved output", view)
				}
			}
			m, _ = browserKey(t, m, tea.KeyLeft)
			if view := m.View(); !strings.Contains(view, "Search range was limited") || strings.Contains(view, "search preview") {
				t.Fatal("input read lost search limit or reused result preview", view)
			}
		}
	}
}

func TestSavedStreamDoesNotShowModelPreview(t *testing.T) {
	m, _, _ := browserModel(t)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 36, Height: 10})
	m, list := browserKey(t, m, tea.KeyCtrlO)
	page := list().(transcriptReply)
	page.page.list.Items[0].Preview = "stdout preview"
	m = updateModel(t, m, page)
	m, _ = browserKey(t, m, tea.KeyEnter)
	if !strings.Contains(m.View(), "stdout preview") {
		t.Fatal("missing result preview", m.View())
	}
	m, read := browserKey(t, m, tea.KeyLeft)
	if view := m.View(); !strings.Contains(view, "Loading") || strings.Contains(view, "stdout preview") {
		t.Fatal(view)
	}
	input := read().(transcriptReply)
	input.err = protocol.TranscriptChanged
	m = updateModel(t, m, input)
	if view := m.View(); !strings.Contains(view, "Content unavailable") || strings.Contains(view, "stdout preview") || strings.Contains(view, "← returns") {
		t.Fatal(view)
	}
	m, read = browserKey(t, m, tea.KeyRight)
	m = updateModel(t, m, read())
	m, read = browserKey(t, m, tea.KeyTab)
	if view := m.View(); !strings.Contains(view, "Loading") || !strings.Contains(view, "stderr") || strings.Contains(view, "stdout preview") {
		t.Fatal(view)
	}
	failed := read().(transcriptReply)
	failed.err = protocol.TranscriptChanged
	m = updateModel(t, m, failed)
	if view := m.View(); !strings.Contains(view, "Saved output unavailable") || strings.Contains(view, "stdout preview") {
		t.Fatal(view)
	}
	m, read = browserKey(t, m, tea.KeyLeft)
	if read != nil || !strings.Contains(m.View(), "frozen new") {
		t.Fatal("lost model result", m.View())
	}
}

func TestInheritedCommandOutputDoesNotRequestForeignArtifactPages(t *testing.T) {
	m, queries, _ := browserModel(t)
	queries.inheritedOrigin = resumeThreadA
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, cmd())
	m, cmd = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, cmd())
	view := strings.ReplaceAll(m.View(), "\n", "")
	for _, expected := range []string{"/resume " + string(resumeThreadA), "stdout: Saved 100000 bytes · partial prefix", "stderr: Saved 3 bytes · complete", "frozen new"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("inherited saved output lost %q: %s", expected, view)
		}
	}
	m, cmd = browserKey(t, m, tea.KeyTab)
	if cmd != nil || m.history.browser.stream != "" || queries.reads != 0 {
		t.Fatal("inherited output consumed raw artifact paging")
	}
	m, _ = browserKey(t, m, tea.KeyEsc)
	m, _ = browserKey(t, m, tea.KeyDown)
	m, cmd = browserKey(t, m, tea.KeyEnter)
	updateModel(t, m, cmd())
	if queries.reads != 1 {
		t.Fatal("the current conversation's saved output was no longer prefetched")
	}
}
func (q *browserQueries) ReadTranscriptBody(_ context.Context, query protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	if query.Source == protocol.TranscriptInput {
		q.inputs++
	}
	text := "frozen new"
	if query.Cursor.Sequence == 1 {
		text = "frozen old"
	}
	if query.OriginalInput {
		text = "Original request O"
	}
	return protocol.TranscriptBodyPage{Text: text, DetailSequence: query.DetailSequence, NextOffset: uint64(len(text)), TotalBytes: uint64(len(text))}, nil
}
func (q *browserQueries) ReadToolOutput(_ context.Context, query protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	q.reads++
	if q.failOutput {
		return protocol.ToolOutputPage{}, context.DeadlineExceeded
	}
	text := string(query.Stream) + " new\x1b[31m"
	offset := query.Offset
	if query.Backward {
		offset -= uint64(len(text))
	}
	return protocol.ToolOutputPage{Offset: offset, NextOffset: offset + uint64(len(text)), StoredBytes: 100000, Text: text}, nil
}

func browserModel(t *testing.T) (Model, *browserQueries, *fakeChatSession) {
	t.Helper()
	queries, session := &browserQueries{}, &fakeChatSession{}
	m := NewModel(testOperations{context.Background()}, "test", session).WithTranscriptQueries(domain.ThreadID("018f1d8a-7b5c-7def-8123-456789abcdef"), queries)
	m.width, m.height = 80, 24
	m.editor.composer = composerWithText(t, "kept draft")
	return m, queries, session
}

func browserKey(t *testing.T, model Model, key tea.KeyType) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := model.Update(tea.KeyMsg{Type: key})
	return next.(Model), cmd
}

func TestCommandBrowserSessionChangeInvalidatesOldReplies(t *testing.T) {
	m, queries, _ := browserModel(t)
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	old := cmd()
	m = m.WithTranscriptQueries(domain.ThreadID("018f1d8a-7b5c-7def-8123-456789abcdee"), queries)
	m, _ = browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, old)
	if len(m.history.browser.items) != 0 {
		t.Fatal("old session history entered new session")
	}
}

func TestTranscriptRecoversSavedOutput(t *testing.T) {
	m, q, _ := browserModel(t)
	m, list := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, list())
	q.failOutput = true
	m, result := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, result())
	if !strings.Contains(m.View(), "Saved output unavailable") {
		t.Fatal(m.View())
	}
	q.failOutput = false
	m, output := browserKey(t, m, tea.KeyRight)
	m = updateModel(t, m, output())
	if !strings.Contains(m.View(), "partial prefix") {
		t.Fatal("lost storage truncation", m.View())
	}
	b := &m.history.browser
	key := b.page.key
	m, back := browserKey(t, m, tea.KeyLeft)
	if back != nil || b.detailNotice() != "" {
		t.Fatal("stale failure after recovery", m.View())
	}
	// 单独逐出结果，重读时输入与保存输出都应复用，仍记住与结果的关联。
	resultKey := b.page.key
	b.discard(func(p cachedTranscriptPage) bool { return p.key == resultKey })
	read := m.history.loadTranscriptDetail()
	m = updateModel(t, m, m.readDetail(read)())
	if q.inputs != 1 || q.reads != 2 || len(b.cache) != 4 || b.detailNotice() != "" {
		t.Fatal("reloaded cached extras", q.inputs, q.reads, m.View())
	}
	b.discard(func(p cachedTranscriptPage) bool { return p.key == key })
	if !strings.Contains(b.detailNotice(), "budget") {
		t.Fatal("eviction reported as a read error", m.View())
	}
}

func TestTranscriptReadingPagePrecedesPrefetch(t *testing.T) {
	m, q, _ := browserModel(t)
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, cmd())
	b := &m.history.browser
	anchor := transcriptPageKey{kind: transcriptBodyPage, cursor: protocol.TranscriptCursor{Sequence: 3}, source: protocol.TranscriptText}
	b.install(cachedTranscriptPage{key: anchor}, pageRequired)
	// 同一游标已经离屏的后续分页不能占用正文锚点的保护名额。
	other := anchor
	other.offset = 64 << 10
	b.install(cachedTranscriptPage{key: other}, pageRequired)
	read := m.history.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyEnter})
	reply := m.readDetail(read)().(transcriptReply)
	// 两项预取发出后主线列表到达，锚点也重新可见，交付时只剩结果页名额。
	b.mainListPinned = true
	b.mainListKey = transcriptPageKey{mode: protocol.TranscriptMain}
	b.install(cachedTranscriptPage{key: b.mainListKey}, pageRequired)
	b.anchorCursor = anchor.cursor
	m.history.receiveTranscriptPage(reply)
	if len(b.cache) != 4 || b.page == nil || b.page.body.Text != "frozen new" || !strings.Contains(b.detailNotice(), "budget") {
		t.Fatal("preload displaced a protected page or hid its omission")
	}
	if _, ok := b.cache.lookup(anchor); !ok {
		t.Fatal("lost reading anchor")
	}
	if m.history.loadTranscriptDetail() != nil || q.reads != 1 || !strings.Contains(b.detailNotice(), "budget") {
		t.Fatal("cache hit lost omission or read extra output")
	}
	id := b.items[0].Activity.InvocationID
	b.invalidateCall(id, protocol.TranscriptResult, false)
	stale := m.history.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyEsc})
	first := m.readDetail(stale)()
	b.invalidateCall(id, protocol.TranscriptResult, false)
	fresh := m.history.refreshChangedList(b.items[0].Cursor)
	m = updateModel(t, m, first)
	if !b.loading || !b.listDirty || fresh == nil {
		t.Fatal("superseded list became selectable")
	}
	m = updateModel(t, m, m.readDetail(fresh)())
	m.history.openTranscriptBrowser(protocol.TranscriptCursor{})
	b.invalidateCall(id, protocol.TranscriptResult, false)
	if m.history.refreshChangedList(protocol.TranscriptCursor{}) != nil || m.history.openTranscriptBrowser(protocol.TranscriptCursor{}) == nil {
		t.Fatal("closed transcript re-used the stale list")
	}
}

func TestTranscriptKeepsChecksAheadOfNotifications(t *testing.T) {
	m, _, _ := browserModel(t)
	m, list := browserKey(t, m, tea.KeyCtrlO)
	reply := list().(transcriptReply)
	call := &reply.page.list.Items[0]
	applyCheckSnapshot(call, 10)
	call.Preview = "result preview"
	m = updateModel(t, m, reply)
	m, _ = browserKey(t, m, tea.KeyEnter)
	m, pre := browserKey(t, m, tea.KeyLeft)
	if view := m.View(); strings.Contains(view, "result preview") || !strings.Contains(view, "Loading") {
		t.Fatal(view)
	}
	early := *call.PreHook
	early.State = protocol.HookActivityChecking
	early.PreInput, _ = protocol.NewPreInputProjection(protocol.PreInputCandidate, 7, early.PlanDigest, call.Activity.Summary)
	if read, problem := m.history.projectPreInput(early); read != nil || problem != "" {
		t.Fatal("replaced the pending check with an older one", problem)
	}
	m = updateModel(t, m, pre())
	b := &m.history.browser
	m.history.detailScroll = 2
	if read, _ := m.history.projectPreInput(*call.PreHook); read != nil || b.page == nil || b.page.body.DetailSequence != 8 || m.history.detailScroll != 2 {
		t.Fatal("lost the confirmed pre-check or its position")
	}
	m, _ = browserKey(t, m, tea.KeyRight)
	m, post := browserKey(t, m, tea.KeyRight)
	commit := protocol.PostHookCommittedPayload{InvocationID: call.Activity.InvocationID, PlanDigest: early.PlanDigest, DetailSequence: 9, Phase: protocol.PostHookFinished}
	event, _ := protocol.NewPostHookCommitted(commit)
	if read, problem := m.history.projectPostHookCommit(event); read != nil || problem != "" {
		t.Fatal("replaced the pending post-check", problem)
	}
	m = updateModel(t, m, post())
	if b.listDirty || b.page == nil || b.page.body.DetailSequence != 10 {
		t.Fatal("lost the confirmed post-check")
	}
	commit.DetailSequence = 11
	event, _ = protocol.NewPostHookCommitted(commit)
	if read, _ := m.history.projectPostHookCommit(event); read == nil || read.key.detailSequence != 11 || b.page != nil || !b.listDirty {
		t.Fatal("missed a newer post-check")
	}
}

func TestTranscriptKeepsIndependentPageRead(t *testing.T) {
	m, _, _ := browserModel(t)
	m, list := browserKey(t, m, tea.KeyCtrlO)
	page := list().(transcriptReply)
	call := &page.page.list.Items[0]
	applyCheckSnapshot(call, 10)
	call.Cursor.Sequence, page.page.list.Items[1].Cursor.Sequence = 4, 3
	page.page.list.NextBefore = page.page.list.Items[1].Cursor
	m = updateModel(t, m, page)
	m, next := browserKey(t, m, tea.KeyPgDown)
	older := next().(transcriptReply)
	older.page.list.Items = []protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 2}, TurnID: call.TurnID, Kind: domain.TranscriptAssistant, Text: "older",
	}}
	older.page.list.NextBefore = older.page.list.Items[0].Cursor
	if read, problem := m.history.projectPreInput(*call.PreHook); read != nil || problem != "" {
		t.Fatal("confirmed check restarted independent paging", problem)
	}
	m = updateModel(t, m, older)
	m, next = browserKey(t, m, tea.KeyPgDown)
	last := next().(transcriptReply)
	last.page.list.Items = []protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 1}, TurnID: call.TurnID, Kind: domain.TranscriptAssistant, Text: "oldest",
	}}
	event, _ := protocol.NewPostHookCommitted(protocol.PostHookCommittedPayload{
		InvocationID: call.Activity.InvocationID, PlanDigest: call.PostHook.PlanDigest, Phase: protocol.PostHookFinished, DetailSequence: 10,
	})
	if read, problem := m.history.projectPostHookCommit(event); read != nil || problem != "" {
		t.Fatal("earlier cached check restarted third page", problem)
	}
	if _, ok := m.history.browser.cache.lookup(page.page.key); !ok {
		t.Fatal("lost confirmed first page")
	}
	event, _ = protocol.NewPostHookCommitted(protocol.PostHookCommittedPayload{
		InvocationID: call.Activity.InvocationID, PlanDigest: call.PostHook.PlanDigest, Phase: protocol.PostHookCompleted, DetailSequence: 11,
	})
	if read, problem := m.history.projectPostHookCommit(event); read != nil || problem != "" {
		t.Fatal("new check outside query restarted third page", problem)
	}
	if _, ok := m.history.browser.cache.lookup(page.page.key); ok {
		t.Fatal("kept outdated first page")
	}
	m = updateModel(t, m, last)
	if b := &m.history.browser; b.loading || len(b.items) != 1 || b.items[0].Cursor.Sequence != 1 {
		t.Fatal("valid older page discarded", m.View())
	}
}

func TestTranscriptStopsAtNewestPage(t *testing.T) {
	m, _, _ := browserModel(t)
	m, list := browserKey(t, m, tea.KeyCtrlO)
	top := list().(transcriptReply)
	items := top.page.list.Items
	items[0].Cursor.Sequence, items[1].Cursor.Sequence = 4, 3
	top.page.list.NextBefore = items[1].Cursor
	m = updateModel(t, m, top)
	m, down := browserKey(t, m, tea.KeyPgDown)
	older := down().(transcriptReply)
	older.page.list.Items = []protocol.TranscriptListItem{{
		Cursor: protocol.TranscriptCursor{Sequence: 2}, TurnID: items[0].TurnID, Kind: domain.TranscriptAssistant, Text: "older",
	}}
	m = updateModel(t, m, older)
	m, up := browserKey(t, m, tea.KeyPgUp)
	newer := up().(transcriptReply)
	newer.page.list = top.page.list
	m = updateModel(t, m, newer)
	m, _ = browserKey(t, m, tea.KeyDown)
	m, up = browserKey(t, m, tea.KeyPgUp)
	end := up().(transcriptReply)
	end.page.list = protocol.TranscriptListPage{}
	// 到顶的回复与原列表失效交错，同一上界刷新仍需保留到顶结论。
	m.history.browser.invalidateCall(items[0].Activity.InvocationID, protocol.TranscriptResult, false)
	m, reload := updateModelWithCommand(t, m, end)
	if reload == nil {
		t.Fatal("lost refresh at newest page")
	}
	fresh := reload().(transcriptReply)
	if fresh.page.key != newer.page.key {
		t.Fatal("refresh changed the selected range")
	}
	fresh.page.list = top.page.list
	m = updateModel(t, m, fresh)
	m, again := browserKey(t, m, tea.KeyPgUp)
	if b := &m.history.browser; again != nil || len(b.items) != 2 || b.items[b.selected].Cursor != items[1].Cursor {
		t.Fatal("lost position at newest page", m.View())
	}
	past, _ := browserKey(t, m, tea.KeyPgDown)
	if b := &past.history.browser; len(b.items) != 1 || b.items[0].Text != "older" {
		t.Fatal("lost older page", past.View())
	}

	read := m.history.refreshContextTranscript(5)
	if read == nil || !read.key.backward || read.key.cursor != newer.page.key.cursor || read.key.through != 5 {
		t.Fatal("advancing the upper bound jumped to the latest page")
	}
	advanced := m.readDetail(read)().(transcriptReply)
	advanced.page.list = top.page.list
	m = updateModel(t, m, advanced)
	m, up = browserKey(t, m, tea.KeyPgUp)
	if b := &m.history.browser; up == nil || b.items[b.selected].Cursor != items[1].Cursor || b.requested.cursor != items[0].Cursor {
		t.Fatal("new commits must be reachable without moving the selection")
	}

	// 再次到顶后选中实时推理。原反向页已满，正式游标在原页之外。
	end = up().(transcriptReply)
	end.page.list = protocol.TranscriptListPage{}
	m = updateModel(t, m, end)
	m.activeTurnID = items[0].TurnID
	m = reasoningUIStart(t, m, 0)
	m = reasoningUIDelta(t, m, 0, 0, "note")
	m = reasoningUIComplete(t, m, 0, "note")
	m, _ = browserKey(t, m, tea.KeyUp)
	m, _ = browserKey(t, m, tea.KeyUp)
	sample := protocol.SampleCommitPayload{Text: domain.UnlocatedText(0), ItemCount: 2, Bindings: []domain.ReasoningBinding{{Item: 1, Source: domain.ReasoningOpenAISummary, Availability: domain.ReasoningReadable}}}
	if _, err := m.history.commitSample(protocol.TranscriptCommittedPayload{Sequence: 6, Origin: protocol.TranscriptCommitSample, Sample: &sample}); err != nil {
		t.Fatal(err)
	}
	target := m.history.browser.items[0].TranscriptListItem
	target.Text = "note"
	refresh := m.history.refreshContextTranscript(6)
	page := m.readDetail(refresh)().(transcriptReply)
	page.page.list = top.page.list
	m, recoverRow := updateModelWithCommand(t, m, page)
	if recoverRow == nil || target.Cursor != (protocol.TranscriptCursor{Sequence: 6, Item: 1}) {
		t.Fatal("lost committed reasoning outside reverse page")
	}
	bound := recoverRow().(transcriptReply)
	bound.page.list = protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{target}}
	m = updateModel(t, m, bound)
	m, detail := browserKey(t, m, tea.KeyEnter)
	if detail == nil || m.history.browser.requested.cursor != target.Cursor {
		t.Fatal("opened another row after reasoning commit", m.View())
	}
}

func TestPreHookReplacesOnlyUnboundInput(t *testing.T) {
	m, _, _ := browserModel(t)
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, cmd())
	m, cmd = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, cmd())
	b := &m.history.browser
	if m.history.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyLeft}) != nil || b.page == nil {
		t.Fatal("missing command input preload")
	}
	target, err := domain.NewToolHookTarget(b.items[0].Activity.InvocationID, domain.HookExec)
	if err != nil {
		t.Fatal(err)
	}
	change := protocol.HookActivityPayload{Target: target, PlanDigest: strings.Repeat("a", 64)}
	change.PreInput, err = protocol.NewPreInputProjection(protocol.PreInputCandidate, 3, change.PlanDigest, "updated")
	if err != nil {
		t.Fatal(err)
	}
	read, problem := m.history.projectPreInput(change)
	if read == nil || problem != "" || b.page != nil {
		t.Fatal("pre-hook retained obsolete input")
	}
	m = updateModel(t, m, m.readDetail(read)())
	change.PreInput, err = protocol.NewPreInputProjection(protocol.PreInputSelected, 4, change.PlanDigest, "selected")
	if read, problem = m.history.projectPreInput(change); err != nil || problem != "" || read != nil || b.page == nil {
		t.Fatal("subsequent selection evicted original input")
	}
	// 从输入页切换流时，仍应命中该调用在结果页预取的同一份 stdout。
	tab := tea.KeyMsg{Type: tea.KeyTab}
	m.history.handleTranscriptBrowserKey(tab)
	if read := m.history.handleTranscriptBrowserKey(tab); read != nil || b.page == nil || b.page.key.stream != protocol.ToolStdout {
		t.Fatal("same saved stream depended on the source tab")
	}
}
