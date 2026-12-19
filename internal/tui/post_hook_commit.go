package tui

import (
	"easycode/internal/protocol"
)

func (m *transcriptState) projectPostHookCommit(e protocol.Event) (*detailRead, string) {
	p, err := protocol.DecodePostHookCommitted(e)
	if err != nil {
		return nil, "stream_protocol_error: invalid post hook commit"
	}
	if m.postHooks == nil {
		m.postHooks = make(map[string]protocol.PostHookCommittedPayload)
	}
	previous, exists := m.postHooks[p.InvocationID]
	if exists && previous.PlanDigest != p.PlanDigest {
		return nil, "stream_protocol_error: post hook plan mismatch"
	}
	if exists && previous.DetailSequence >= p.DetailSequence {
		return nil, ""
	}
	m.postHooks[p.InvocationID] = p
	b := &m.browser

	selected := false
	for i := range b.items {
		if b.items[i].Activity.InvocationID == p.InvocationID {
			b.items[i].DetailSequence = p.DetailSequence
			selected = b.selected == i
		}
	}
	b.invalidateCall(p.InvocationID, protocol.TranscriptPostHooks, false)
	if m.detailOpen && !b.detail {
		return m.refreshChangedList(), ""
	}
	if m.detailOpen && b.detail && selected {
		return m.resetHookDetail(protocol.TranscriptPostHooks), ""
	}
	return nil, ""
}
