package tui

import (
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func reasoningModel(t *testing.T) Model {
	t.Helper()
	m, _, _ := browserModel(t)
	m.activeTurnID = domain.TurnID("018f1d8a-7b5c-7def-8123-456789abcdea")
	m.history.reasoning = activeReasoning{}
	return m
}
func reasoningUIEvent(t *testing.T, m Model, event protocol.Event) Model {
	t.Helper()
	event.TurnID = m.activeTurnID
	updated, cmd := m.projectRuntimeEvent(event)
	if cmd != nil {
		t.Fatal("reasoning delta created asynchronous work")
	}
	m = updated.(Model)
	m.history.prepareMarkdownView(m.widthOrDefault(), m.transcriptHeight(), m.planReview.open, m.state == stateStreaming)
	m.history.prepareMarkdownDetail(m.widthOrDefault(), m.heightOrDefault())
	if strings.Contains(m.errorSummary, "stream_protocol_error") {
		t.Fatal(m.errorSummary)
	}
	return m
}
func reasoningUIStart(t *testing.T, m Model, block uint32) Model {
	event, _ := protocol.NewReasoningStarted(block, domain.ReasoningOpenAISummary)
	return reasoningUIEvent(t, m, event)
}
func reasoningUIDelta(t *testing.T, m Model, block uint32, offset uint64, text string) Model {
	event, err := protocol.NewReasoningDelta(block, domain.ReasoningOpenAISummary, offset, text)
	if err != nil {
		t.Fatal(err)
	}
	return reasoningUIEvent(t, m, event)
}
func reasoningUIComplete(t *testing.T, m Model, block uint32, text string) Model {
	availability := domain.ReasoningReadable
	if text == "" {
		availability = domain.ReasoningUnavailable
	}
	event, err := protocol.NewReasoningCompleted(block, domain.ReasoningOpenAISummary, protocol.ReasoningCompletion{Availability: availability, TotalBytes: uint64(len(text)), Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return reasoningUIEvent(t, m, event)
}

func TestReasoningReaderCancellationRemainsAboveLateBoundaries(t *testing.T) {
	m := reasoningModel(t)
	m = reasoningUIStart(t, m, 0)
	m = reasoningUIDelta(t, m, 0, 0, "body")
	m.history.detailOpen = true
	m.history.mergeLiveReasoning()
	m.history.browser.selected = 0
	m.history.browser.detail = true
	m.history.prepareLiveReasoningPage()
	m, _ = browserKey(t, m, tea.KeyCtrlC)
	if !strings.Contains(m.View(), "Cancelling") || strings.Contains(m.View(), "Thinking") {
		t.Fatal("reader concealed cancellation", m.View())
	}
	m = reasoningUIComplete(t, m, 0, "body")
	if !strings.Contains(m.View(), "Cancelling") || strings.Contains(m.View(), "waiting to save") {
		t.Fatal("late boundary covered cancellation", m.View())
	}
}

func TestLiveReasoningScrollStaysWithinSelectedBlock(t *testing.T) {
	m := reasoningModel(t)
	m.height = 6
	for block, text := range []string{"- first\n- a\n- b\n- c", "- start\n- middle\n- a\n- b\n- last"} {
		m = reasoningUIStart(t, m, uint32(block))
		m = reasoningUIDelta(t, m, uint32(block), 0, text)
		m = reasoningUIComplete(t, m, uint32(block), text)
	}
	m.history.detailOpen = true
	m.history.mergeLiveReasoning()
	m, _ = browserKey(t, m, tea.KeyEnter)
	for range 6 {
		m, _ = browserKey(t, m, tea.KeyDown)
	}
	if !strings.Contains(m.View(), "last") || m.history.browser.markdown.sourceAnchor == 0 {
		t.Error("lost visible source at bottom", m.View())
	}
	m, _ = browserKey(t, m, tea.KeyUp)
	if !strings.Contains(m.View(), "middle") || strings.Contains(m.View(), "last") {
		t.Error("up did not move one line", m.View())
	}
	for _, key := range []tea.KeyType{tea.KeyEsc, tea.KeyDown, tea.KeyEnter} {
		m, _ = browserKey(t, m, key)
	}
	if !strings.Contains(m.View(), "first") {
		t.Fatal("new block inherited previous scroll", m.View())
	}
}

func TestCommittedReasoningReplacesLivePageOnHitAndReply(t *testing.T) {
	for _, cached := range []bool{true, false} {
		m := reasoningModel(t)
		m = reasoningUIStart(t, m, 0)
		const live = "live\n**here**\nline\nline\nline"
		m = reasoningUIDelta(t, m, 0, 0, live)
		m = reasoningUIComplete(t, m, 0, live)
		h := &m.history
		h.detailOpen = true
		b := &h.browser
		// 最新页先于绑定到达。推理与回答同页，或被 50 条较新的回答挤到下一页。
		key := transcriptPageKey{kind: transcriptBodyPage, cursor: protocol.TranscriptCursor{Sequence: 5}, source: protocol.TranscriptText}
		done := strings.Replace(live, "live", "done", 1)
		size := uint64(len(done))
		committed := protocol.TranscriptListItem{
			Kind: domain.TranscriptReasoning, Cursor: key.cursor, TurnID: m.activeTurnID, Text: done,
			Reasoning: &protocol.ReasoningSummaryPayload{Source: domain.ReasoningOpenAISummary, Availability: domain.ReasoningReadable, TotalBytes: size},
		}
		answers := 50
		if cached {
			answers = 1
		}
		latest := cachedTranscriptPage{key: transcriptPageKey{mode: protocol.TranscriptDetail}}
		for i := answers; i > 0; i-- {
			latest.list.Items = append(latest.list.Items, protocol.TranscriptListItem{
				Kind: domain.TranscriptAssistant, TurnID: m.activeTurnID, Cursor: protocol.TranscriptCursor{Sequence: 5, Item: uint64(i)}, Text: "answer",
			})
		}
		if cached {
			latest.list.Items = append(latest.list.Items, committed)
		} else {
			latest.list.NextBefore = protocol.TranscriptCursor{Sequence: 5, Item: 1}
		}
		b.preferLive = true
		h.receiveDetailList(latest)
		b.detail, b.source = true, protocol.TranscriptText
		h.prepareLiveReasoningPage()
		h.prepareMarkdownDetail(40, 6)
		h.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
		h.prepareMarkdownDetail(40, 6)
		h.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyDown})
		h.prepareMarkdownDetail(40, 6)
		page := cachedTranscriptPage{key: key, body: protocol.TranscriptBodyPage{Text: done, NextOffset: size, TotalBytes: size}}
		if cached {
			b.install(page, pageRequired)
		}
		sample := protocol.SampleCommitPayload{ItemCount: uint32(answers + 1), Bindings: []domain.ReasoningBinding{{Source: domain.ReasoningOpenAISummary, Availability: domain.ReasoningReadable}}}
		read, err := h.commitReasoning(protocol.TranscriptCommittedPayload{Sequence: 5, Origin: protocol.TranscriptCommitSample, Sample: &sample})
		if err != nil || cached != (read == nil) {
			t.Fatal("unexpected reasoning read", err)
		}
		if cached && (len(b.items) != 2 || b.selected != 1 || b.items[b.selected].Cursor != key.cursor) {
			t.Fatal("binding duplicated a durable row or lost the selected block")
		}
		if read != nil {
			if b.page == nil || b.page.body.Text != live {
				t.Fatal("live handoff cleared before confirmation")
			}
			h.receiveTranscriptPage(transcriptReply{generation: read.generation, page: page})
		}
		if b.page == nil || b.page.body.Text != done || b.loading {
			t.Fatal("commit restored the old excerpt", cached)
		}
		h.prepareMarkdownDetail(40, 6)
		if !b.markdown.raw || b.markdown.rows[0].text != "**here**" {
			t.Fatal("lost raw source position", cached, b.markdown.rows)
		}
		h.main.sequence = 5
		refresh := h.handleTranscriptBrowserKey(tea.KeyMsg{Type: tea.KeyEsc})
		if cached != (refresh == nil) {
			t.Fatal("unexpected list refresh after binding", cached)
		}
		if refresh != nil {
			latest.key = refresh.key
			locate, _ := h.receiveTranscriptPage(transcriptReply{generation: refresh.generation, page: latest})
			if locate == nil || locate.key.cursor != latest.list.NextBefore {
				t.Fatal("did not locate the selected block outside the newest page")
			}
		}
	}
}
