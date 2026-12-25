package tui

import (
	"easycode/internal/protocol"
)

// projectPreInput 按真实提交序列更新投影；迟到 checking 无法覆盖最终选择。
func (m *transcriptState) projectPreInput(p protocol.HookActivityPayload) (*detailRead, string) {
	if m.preInputs == nil {
		m.preInputs = make(map[string]protocol.HookActivityPayload)
	}
	id := p.InvocationID()
	previous, exists := m.preInputs[id]
	if exists {
		if previous.PlanDigest != p.PlanDigest {
			return nil, "stream_protocol_error: pre hook plan mismatch"
		}
		if previous.PreInput.Sequence() >= p.PreInput.Sequence() || previous.PreInput.Kind() == protocol.PreInputSelected || previous.PreInput.Kind() == protocol.PreInputRejected {
			return nil, ""
		}
	}
	if index, ok := m.toolItems[id]; ok && index < len(m.transcript) && !m.toolClosed[id] {
		m.transcript[index].hook = &p
		if p.PreInput.Kind() == protocol.PreInputSelected && m.transcript[index].activity != nil {
			activity := *m.transcript[index].activity
			activity.Summary = p.PreInput.Summary()
			m.transcript[index].activity = &activity
		}
	}
	if p.PreInput.Kind() == protocol.PreInputNone {
		return nil, ""
	}
	m.preInputs[id] = p
	b := &m.browser
	firstPre := !exists
	if m.review.open {
		m.reviewCheckCommitted(id, protocol.TranscriptPreHooks, p.PreInput.Sequence(), firstPre)
		return nil, ""
	}
	call, selected := b.currentCall(id)
	cursor, confirmed := b.pruneCheckLists(id, call, protocol.TranscriptPreHooks, p.PreInput.Sequence())
	if confirmed {
		return nil, ""
	}
	if call != nil {
		firstPre = call.PreHook == nil
		call.PreHook = &p
		call.DetailSequence = max(call.DetailSequence, p.PreInput.Sequence())
		if p.PreInput.Kind() == protocol.PreInputSelected {
			call.Activity.Summary = p.PreInput.Summary()
		}
	}
	b.invalidateSource(id, protocol.TranscriptPreHooks, firstPre)
	if selected && b.detail && firstPre {
		b.positions[detailPositionIndex(protocol.TranscriptInput, "")] = transcriptDetailPosition{}
		if b.stream == "" && (b.source == protocol.TranscriptInput || b.source == protocol.TranscriptResult && b.loading) {
			b.offset, b.previous = 0, nil
			return m.loadTranscriptDetail(), ""
		}
	}
	if m.detailOpen && !b.detail {
		return m.refreshChangedList(cursor), ""
	}
	if m.detailOpen && b.detail && selected {
		return m.resetHookDetail(protocol.TranscriptPreHooks), ""
	}
	return nil, ""
}
