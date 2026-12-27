package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type historyWindow struct {
	mainTestQueries
	total, queries int
	folded         bool
}

func (q *historyWindow) ListTranscript(_ context.Context, r protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	q.queries++
	left, right := 1, q.total
	if r.Before.Valid() {
		if r.Newer {
			left = int(r.Before.Item) + 1
		} else {
			right = int(r.Before.Item) - 1
		}
	}
	if r.Newer || r.FromStart {
		right = min(right, left+int(r.Limit)-1)
	} else {
		left = max(left, right-int(r.Limit)+1)
	}
	var p protocol.TranscriptListPage
	for i := right; i >= left; i-- {
		item := protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 2, Item: uint64(i)}, TurnID: domain.TurnID(resumeThreadA), Kind: domain.TranscriptAssistant, Text: "same"}
		if q.folded {
			if i == 1 {
				item.Kind = domain.TranscriptUser
				item.InputID = domain.InputID(resumeThreadA)
				item.Text = "question"
			} else {
				item.Kind = domain.TranscriptCall
				item.Text = ""
				item.Activity = protocol.ToolActivityPayload{InvocationID: fmt.Sprintf("01900000-0000-7000-8000-%012d", i), Tool: protocol.ToolRead, Summary: "read", Target: "a", Status: "success", Code: "ok"}
			}
		}
		p.Items = append(p.Items, item)
		if i == left && left > 1 {
			p.NextBefore = item.Cursor
		}
	}
	return p, p.Validate()
}

func TestContinuousWindow(t *testing.T) {
	q := &historyWindow{total: 121}
	var m Model
	open := func(height int) {
		q.queries = 0
		m = NewModel(testOperations{context.Background()}, "test", nil).WithTranscriptQueries(resumeThreadA, q)
		m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: height})
		m = updateModel(t, m, m.initialTranscriptQuery()())
	}
	move := func(d int) {
		if cmd := m.moveHistory(d); cmd != nil {
			m = updateModel(t, m, cmd())
		}
		if len(m.history.browser.cache) > 4 || len(m.history.main.items) > 50 {
			t.Fatal("window exceeded budget")
		}
	}
	check := func(first, last uint64) {
		a := m.history.reading.visibleAnchors(m.transcriptHeight())
		if len(a) == 0 || len(a) != int(last-first)+1 || a[0].key.cursor.Item != first || a[len(a)-1].key.cursor.Item != last {
			t.Log(m.View())
			t.Fatalf("want %d…%d got %d rows at %d, %d reads", first, last, len(a), m.history.reading.anchor.key.cursor.Item, q.queries)
		}
	}
	open(13)
	check(114, 121)
	for i := 113; i >= 1; i-- {
		move(-1)
		check(uint64(i), uint64(i+7))
	}
	move(-1)
	if q.queries != 4 {
		t.Fatal(q.queries)
	}
	for i := 2; i <= 114; i++ {
		move(1)
		check(uint64(i), uint64(i+7))
	}
	open(55)
	check(72, 121)
	move(-1)
	check(71, 120)
	move(1)
	check(72, 121)
	for range 25 {
		move(-1)
	}
	check(47, 96)
	if q.queries != 4 {
		t.Fatal("lost adjacent batch", q.queries)
	}
	stale := m.moveHistory(-1)()
	move(1)
	view := m.View()
	m = updateModel(t, m, stale)
	if view != m.View() {
		t.Fatal("superseded move changed screen")
	}
	// 用户请求返回后，新提交先于旧尾页到达。旧回复不能将未读内容标为已读。
	open(13)
	first := m.jumpHistory(firstPage, transcriptAnchor{})
	m = updateModel(t, m, first())
	m.history.reading.newContent = true
	previous := m.jumpHistory(latestPage, transcriptAnchor{})()
	q.total++
	advanced, refresh := m.replaceMain(3)
	m = updateModel(t, advanced.(Model), previous)
	if !m.history.reading.detached || !m.history.reading.newContent || refresh == nil {
		t.Fatal("stale tail accepted after newer commit")
	}
	m = updateModel(t, m, refresh())
	check(115, 122)
	if m.history.reading.detached {
		t.Fatal("latest navigation lost")
	}

	q.total, q.folded = 61, true
	open(13)
	move(-1)
	if q.queries != 2 || !strings.Contains(m.View(), "question") || !strings.Contains(m.View(), "Read 1 file") || len(m.history.reading.anchors) != 2 {
		t.Fatal(q.queries, m.View())
	}
}

type rangeHistory struct {
	mainTestQueries
	raw   string
	count int
}

func (q *rangeHistory) ReadTranscriptBody(_ context.Context, r protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	if r.Source != protocol.TranscriptText && r.Source != protocol.TranscriptMainUserText || r.Validate() != nil {
		return protocol.TranscriptBodyPage{}, context.Canceled
	}
	q.count++
	start, end := int(r.Offset), min(len(q.raw), int(r.Offset)+int(r.Limit))
	if r.Backward {
		end = start
		start = max(0, end-int(r.Limit))
	}
	for !utf8.RuneStart(q.raw[start]) {
		start++
	}
	for end < len(q.raw) && !utf8.RuneStart(q.raw[end]) {
		end--
	}
	return protocol.NewTranscriptBodyPage(protocol.TranscriptBodyPage{Text: q.raw[start:end], Offset: uint64(start), NextOffset: uint64(end), TotalBytes: uint64(len(q.raw))})
}

func TestRangeReading(t *testing.T) {
	q := &rangeHistory{raw: strings.Repeat("一个\t好e\u0301 "+strings.Repeat("x", 67)+"\n", 2200)}
	q.page.Items = []protocol.TranscriptListItem{{Kind: domain.TranscriptAssistant, Text: "一个", More: true, TextBytes: uint64(len(q.raw)), Cursor: protocol.TranscriptCursor{Sequence: 4}, TurnID: domain.TurnID(resumeThreadA)},
		{Kind: domain.TranscriptUser, Text: "question", InputID: domain.InputID(resumeThreadA), TurnID: domain.TurnID(resumeThreadA), Cursor: protocol.TranscriptCursor{Sequence: 3}}}
	m := NewModel(testOperations{context.Background()}, "test", nil).WithTranscriptQueries(resumeThreadA, q)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 96, Height: 68})
	m = updateModel(t, m, m.initialTranscriptQuery()())
	move := func(key tea.KeyType) {
		var cmd tea.Cmd
		m, cmd = browserKey(t, m, key)
		if cmd != nil {
			m = updateModel(t, m, cmd())
		}
	}
	move(tea.KeyCtrlHome)
	move(tea.KeyPgDown)
	for _, step := range []tea.KeyType{tea.KeyPgDown, tea.KeyPgUp} {
		edge := 0
		if step == tea.KeyPgUp {
			edge = len(q.raw)
		}
		for range 60 {
			a := m.history.reading.visibleAnchors(m.transcriptHeight())
			if a[0].inputID.Valid() {
				if len(a) < 2 || a[1].source != 0 {
					t.Fatal("lost answer start above the first raw window")
				}
				a = a[1:]
			}
			first, last := a[0].source, a[len(a)-1].end
			if first > edge || last < edge {
				t.Fatalf("gap at %d: %d…%d", edge, first, last)
			}
			if step == tea.KeyPgDown {
				edge = last
				if edge == len(q.raw) {
					break
				}
			} else {
				edge = first
				if edge == 0 {
					break
				}
			}
			move(step)
		}
		if step == tea.KeyPgDown && edge != len(q.raw) || step == tea.KeyPgUp && edge != 0 {
			t.Fatal("stuck at", edge, q.count)
		}
	}
	if q.count > 5 {
		t.Fatal("range read loop", q.count)
	}
	// 从长回答反向跨到长问题时，不能先显示问题的开头再跳到问题的末尾。
	question := &q.page.Items[1]
	question.More, question.TextBytes = true, uint64(len(q.raw))
	m.history = m.history.applyMainTranscript(q.page)
	m.prepareReading()
	answer := transcriptAnchor{key: markdownViewKey{cursor: q.page.Items[0].Cursor}}
	if cmd, _ := m.enterRange(answer, 1, false); cmd != nil {
		m = updateModel(t, m, cmd())
	}
	m.prepareReading()
	if m.history.reading.visibleAnchors(m.transcriptHeight())[0].key != answer.key {
		t.Fatal("expected start of answer")
	}
	move(tea.KeyPgUp)
	a := m.history.reading.visibleAnchors(m.transcriptHeight())
	if !a[len(a)-1].inputID.Valid() || a[len(a)-1].end != len(q.raw) {
		t.Fatal("expected question tail before its preview", a[0].source, a[len(a)-1].end)
	}
	// 新尾页正文读取失败时必须保留用户正在看的原范围。
	m.history.main.newer = true
	m.history.reading.newContent = true
	saved := m.history.browser.bodyRange
	m.history.browser.queries = &q.mainTestQueries
	move(tea.KeyCtrlL)
	if !m.history.main.newer || !m.history.reading.newContent || m.history.browser.bodyRange != saved || m.history.reading.notice == "" {
		t.Fatal("lost position after failed tail read")
	}
	m.history.browser.queries = q
	move(tea.KeyCtrlL)
	if m.history.reading.detached || m.history.reading.newContent || m.history.browser.bodyRange.cursor != answer.key.cursor {
		t.Fatal("could not retry tail read")
	}
}

func TestLivePositionSurvivesTailEviction(t *testing.T) {
	h := transcriptState{assistantItem: -1, markdown: newMarkdownViewCache()}
	h.appendDelta(protocol.AssistantTextDeltaPayload{Text: "same\n\nsame\n\n"})
	h.prepareMarkdownView(50, 5, false, true, nil)
	h.reading.setTop(1)
	saved := h.reading.anchor.source
	h.appendDelta(protocol.AssistantTextDeltaPayload{Text: strings.Repeat("more", 17000)})
	h.prepareMarkdownView(50, 5, false, true, nil)
	if len(h.reading.frozen) == 0 || !strings.Contains(h.markdown.lines[0], "same") || h.reading.anchor.source != saved {
		t.Fatal("lost live screen")
	}
	total := uint64(h.main.liveBytes)
	text := domain.TextPresentation{State: domain.TextExact, LiveBytes: total, Ranges: []domain.TextRange{{LiveEnd: 6}, {LiveStart: 6, LiveEnd: total, Item: 2, TextStart: 3}}}
	pending := h
	pending.mapLiveText(protocol.TranscriptCommittedPayload{Sequence: 9, Sample: &protocol.SampleCommitPayload{Text: domain.UnlocatedText(total)}})
	pending.sampleStartID = pending.nextTextID
	pending.main.sequence = 9
	pending = pending.applyMainTranscript(protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 9}, Kind: domain.TranscriptAssistant, Text: "saved"}}})
	if pending.reading.frozen != nil || pending.reading.notice == "" || !pending.reading.detached {
		t.Fatal("unlocated commit stranded the live screen")
	}
	h.browser.queries = &mainTestQueries{}
	h.openTranscriptBrowser(protocol.TranscriptCursor{})
	h.browser.listPinned, h.browser.listKey = true, h.browser.requested
	h.browser.items = []transcriptDetailItem{{TranscriptListItem: protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 3}}}}
	h.mapLiveText(protocol.TranscriptCommittedPayload{Sequence: 9, Sample: &protocol.SampleCommitPayload{ItemCount: 3, Text: text}})
	h.main.sequence = 9
	h.refreshDetailList()
	if h.browser.entryCursor != h.reading.anchor.key.cursor || h.browser.entryOffset != saved-6+3 {
		t.Fatal("list refresh replaced the live detail target")
	}
	if a := h.reading.anchor; a.key.cursor.Item != 2 || a.source != saved-6+3 || h.reading.unread.source != 9 {
		t.Fatal(a, h.reading.unread)
	}
}
