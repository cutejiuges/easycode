package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) projectStopHookCommit(e protocol.Event) (tea.Model, tea.Cmd) {
	p, err := protocol.DecodeStopHookCommitted(e)
	if err != nil {
		m.errorSummary = "stream_protocol_error: invalid stop hook commit"
		return m, nil
	}
	sample, _ := p.Target.AssistantSample()
	if old := m.stopCommit; old != nil {
		previous, _ := old.Target.AssistantSample()
		if previous.TurnID != sample.TurnID || sample.SampleIndex < previous.SampleIndex || p.DetailSequence <= old.DetailSequence {
			return m, nil
		}
		if previous == sample && (old.Phase == protocol.StopHookDecided || old.Phase == protocol.StopHookDelivered) && p.Phase != protocol.StopHookDecided && p.Phase != protocol.StopHookDelivered {
			return m, nil
		}
		if previous == sample && old.Phase == protocol.StopHookDelivered && p.Phase != protocol.StopHookDelivered {
			return m, nil
		}
		if previous == sample && old.PlanDigest != p.PlanDigest {
			m.errorSummary = "stream_protocol_error: stop plan mismatch"
			return m, nil
		}
	}
	m.stopCommit = &p
	switch p.Phase {
	case protocol.StopHookPlanned, protocol.StopHookStarted, protocol.StopHookFinished:
		m.stopStatus = "Checking completion"
	case protocol.StopHookDecided:
		if p.Disposition == domain.StopContinued {
			m.stopStatus = "Preparing continuation"
		}
	case protocol.StopHookDelivered:
		m.stopStatus = "Continuing after completion check"
	}
	read := m.history.refreshStop(p, sample.TurnID)
	return m, m.readDetail(read)
}
func (m *transcriptState) refreshStop(p protocol.StopHookCommittedPayload, turn domain.TurnID) *detailRead {
	b := &m.browser
	selected := false
	for i := range b.items {
		item := &b.items[i]
		if stopApplies(item.TranscriptListItem, p, turn) {
			item.StopHook = &p
			item.DetailSequence = p.DetailSequence
			selected = selected || b.selected == i
		}
	}
	b.discard(func(page cachedTranscriptPage) bool {
		if page.key.source == protocol.TranscriptStopHooks && page.key.stopTarget == p.Target {
			return true
		}
		for _, item := range page.list.Items {
			if stopApplies(item, p, turn) {
				return true
			}
		}
		return false
	})
	if m.detailOpen && !b.detail {
		return m.refreshChangedList(protocol.TranscriptCursor{})
	}
	if m.detailOpen && b.detail && selected {
		return m.resetHookDetail(protocol.TranscriptStopHooks)
	}
	return nil
}

func stopApplies(item protocol.TranscriptListItem, p protocol.StopHookCommittedPayload, turn domain.TurnID) bool {
	if item.StopHook != nil {
		return item.StopHook.Target == p.Target && item.StopHook.PlanDigest == p.PlanDigest
	}
	return p.Phase == protocol.StopHookPlanned && item.TurnID == turn && item.Cursor.Sequence+2 == p.DetailSequence
}
