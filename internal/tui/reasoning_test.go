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

func TestCommittedReasoningReplacesLivePageOnHitAndReply(t *testing.T) {
	for _, cached := range []bool{true, false} {
		m := reasoningModel(t)
		m = reasoningUIStart(t, m, 0)
		m = reasoningUIDelta(t, m, 0, 0, "live")
		m = reasoningUIComplete(t, m, 0, "live")
		h := &m.history
		h.detailOpen = true
		h.mergeLiveReasoning()
		b := &h.browser
		b.detail, b.source = true, protocol.TranscriptText
		h.prepareLiveReasoningPage()
		key := transcriptPageKey{kind: transcriptBodyPage, cursor: protocol.TranscriptCursor{Sequence: 5}, source: protocol.TranscriptText}
		page := cachedTranscriptPage{key: key, body: protocol.TranscriptBodyPage{Text: "done", NextOffset: 4, TotalBytes: 4}}
		if cached {
			b.install(page, true)
		}
		sample := protocol.SampleCommitPayload{ItemCount: 1, Bindings: []domain.ReasoningBinding{{Source: domain.ReasoningOpenAISummary, Availability: domain.ReasoningReadable}}}
		read, err := h.commitReasoning(protocol.TranscriptCommittedPayload{Sequence: 5, Origin: protocol.TranscriptCommitSample, Sample: &sample})
		if err != nil || cached != (read == nil) {
			t.Fatal("unexpected reasoning read", err)
		}
		if read != nil {
			if b.page == nil || b.page.body.Text != "live" {
				t.Fatal("live handoff cleared before confirmation")
			}
			h.receiveTranscriptPage(transcriptReply{generation: read.generation, page: page})
		}
		if b.page == nil || b.page.body.Text != "done" || b.loading {
			t.Fatal("commit restored the old excerpt", cached)
		}
	}
}
