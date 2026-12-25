package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type mainTestQueries struct{ page protocol.TranscriptListPage }

func (q *mainTestQueries) ListTranscript(context.Context, protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	return q.page, nil
}
func (q *mainTestQueries) ReadTranscriptBody(context.Context, protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	return protocol.TranscriptBodyPage{}, nil
}
func (q *mainTestQueries) ReadToolOutput(context.Context, protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	return protocol.ToolOutputPage{}, nil
}

func TestOpenTranscriptFollowsConfirmedRangeWithoutLosingReader(t *testing.T) {
	turn := domain.TurnID(resumeThreadA)
	item := func(seq uint64) protocol.TranscriptListItem {
		return protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: seq}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "answer"}
	}
	q := &markdownHydrationQueries{page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{item(4), item(3)}}, text: "reading"}
	m := NewModel(testOperations{context.Background()}, "test", nil).WithTranscriptQueries(resumeThreadA, q)
	m = updateModel(t, m, m.initialTranscriptQuery()())
	m.history.reading.detached = true
	m.history.reading.anchor.key.cursor = item(3).Cursor
	m, cmd := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, cmd())
	if m.history.browser.selected != 1 {
		t.Error("opened at the newest row instead of the detached anchor")
	}
	// 宿主已同时发布上下文和输入。迟到的上下文通知不能让 Enter 等待更旧的列表。
	if m.history.refreshContextTranscript(2) != nil {
		t.Fatal("delayed context narrowed the installed detail page")
	}
	m, cmd = browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, cmd())
	start := protocol.NewTurnStarted()
	start.TurnID = turn
	m = updateModel(t, m, RuntimeEventMsg{Event: start})
	if !strings.Contains(m.View(), "reading") {
		t.Error("new turn discarded the durable detail")
	}
	q.page.Items = append([]protocol.TranscriptListItem{item(5)}, q.page.Items...)
	commit, _ := protocol.NewInputTranscriptCommitted(5)
	commit.TurnID = turn
	m, cmd = updateModelWithCommand(t, m, RuntimeEventMsg{Event: commit})
	m = updateModel(t, m, cmd())
	m, cmd = browserKey(t, m, tea.KeyEsc)
	if cmd == nil {
		t.Fatal("return to list did not advance to the committed range")
	}
	m = updateModel(t, m, cmd())
	if b := m.history.browser; b.listKey.through != 5 || b.selected != 2 || b.items[b.selected].Cursor != item(3).Cursor {
		t.Fatal("list refresh did not preserve the selected cursor")
	}

	// 新提交把选中项挤出最新页，自动定位期间不能打开替代行。
	q.page.Items = nil
	for seq := uint64(53); seq > 3; seq-- {
		q.page.Items = append(q.page.Items, item(seq))
	}
	refresh := m.history.refreshContextTranscript(53)
	stale := m.readDetail(refresh)()
	m, cmd = updateModelWithCommand(t, m, stale)
	if cmd == nil {
		t.Fatal("silently selected newest instead of recovering the displaced item")
	}
	q.page.Items = []protocol.TranscriptListItem{item(3), item(2)}
	m = updateModel(t, updateModel(t, m, stale), cmd())
	m, _ = browserKey(t, m, tea.KeyEnter)
	if page := m.history.browser.page; page == nil || page.key.cursor != item(3).Cursor || !strings.Contains(m.View(), "reading") {
		t.Fatal("lost displaced selection", m.View())
	}
}

func TestMainTranscriptReplacesProvisionalExactlyOnceAndRejectsLateReplies(t *testing.T) {
	turn := domain.TurnID("018f1d8a-7b5c-7def-8123-456789abcdef")
	thread := domain.ThreadID(turn)
	q := &mainTestQueries{page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 3}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "committed answer"}}}}
	model := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{}).WithTranscriptQueries(thread, q)
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 80, Height: 24})
	model.activeTurnID = turn
	model.state = stateStreaming
	delta, _ := protocol.NewAssistantTextDelta("committed answer")
	delta.TurnID = turn
	model = updateModel(t, model, RuntimeEventMsg{Event: delta})
	if !strings.Contains(model.View(), "committed answer") {
		t.Fatal("provisional missing")
	}
	event, _ := protocol.NewInputTranscriptCommitted(3)
	event.TurnID = turn
	next, cmd := model.Update(RuntimeEventMsg{Event: event})
	model = next.(Model)
	reply := cmd()
	delta, _ = protocol.NewAssistantTextDelta("next provisional")
	delta.TurnID = turn
	model = updateModel(t, model, RuntimeEventMsg{Event: delta})
	model = updateModel(t, model, reply)
	view := model.View()
	if strings.Count(view, "committed answer") != 1 || strings.Count(view, "next provisional") != 1 {
		t.Fatalf("sample replacement: %s", view)
	}
	stale := mainTranscriptReply{generation: model.history.main.generation - 1, page: protocol.TranscriptListPage{}}
	model = updateModel(t, model, stale)
	if model.View() != view {
		t.Fatal("late reply replaced snapshot")
	}
	refresh, read := model.replaceMain(4)
	broken := refresh.(Model)
	broken.history.transcript = []transcriptMessage{{role: "Assistant", text: "after failure"}}
	q.page.Items = append([]protocol.TranscriptListItem(nil), q.page.Items...)
	q.page.Items[0].Cursor.Sequence = 5
	broken = updateModel(t, broken, read())
	if broken.history.main.handoff != nil || broken.errorSummary == "" || !strings.Contains(broken.View(), "after failure") {
		t.Fatal("invalid refresh obscured new text")
	}
	refresh, read = broken.replaceMain(5)
	if recovered := updateModel(t, refresh.(Model), read()); recovered.history.browser.mainListKey.through != 5 {
		t.Fatal("refresh did not recover")
	}
	failed, _ := protocol.NewTurnFailed("turn_failed", "failed", false)
	failed.TurnID = turn
	model = updateModel(t, model, RuntimeEventMsg{Event: failed})
	if !strings.Contains(model.View(), "Assistant (unfinished)") || !strings.Contains(model.View(), "next provisional") {
		t.Fatal("unfinished text claimed committed")
	}
	restored := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{}).WithTranscriptQueries(thread, q)
	restored = updateModel(t, restored, restored.initialTranscriptQuery()())
	if strings.Contains(restored.View(), "next provisional") || !strings.Contains(restored.View(), "committed answer") {
		t.Fatal("restore included uncommitted text")
	}
}
