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
	text := "frozen new"
	if query.Cursor.Sequence == 1 {
		text = "frozen old"
	}
	return protocol.TranscriptBodyPage{Text: text, NextOffset: uint64(len(text)), TotalBytes: uint64(len(text))}, nil
}
func (q *browserQueries) ReadToolOutput(_ context.Context, query protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	q.reads++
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

func TestTranscriptReadingPagePrecedesPrefetch(t *testing.T) {
	m, q, _ := browserModel(t)
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, cmd())
	b := &m.history.browser
	b.mainListPinned = true
	b.mainListKey = transcriptPageKey{mode: protocol.TranscriptMain}
	b.install(cachedTranscriptPage{key: b.mainListKey}, true)
	anchor := transcriptPageKey{kind: transcriptBodyPage, cursor: protocol.TranscriptCursor{Sequence: 3}, source: protocol.TranscriptText}
	b.install(cachedTranscriptPage{key: anchor}, true)
	// 同一游标已经离屏的后续分页不能占用正文锚点的保护名额。
	other := anchor
	other.offset = 64 << 10
	b.install(cachedTranscriptPage{key: other}, true)
	read := m.history.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyEnter})
	reply := m.readDetail(read)().(transcriptReply)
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
	fresh := m.history.refreshChangedList()
	m = updateModel(t, m, first)
	if !b.loading || !b.listDirty || fresh == nil {
		t.Fatal("superseded list became selectable")
	}
	m = updateModel(t, m, m.readDetail(fresh)())
	m.history.openTranscriptBrowser()
	b.invalidateCall(id, protocol.TranscriptResult, false)
	if m.history.refreshChangedList() != nil || m.history.openTranscriptBrowser() == nil {
		t.Fatal("closed transcript re-used the stale list")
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
