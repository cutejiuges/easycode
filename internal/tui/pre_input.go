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
	selected := false
	for i := range b.items {
		if b.items[i].Activity.InvocationID == id {
			b.items[i].PreHook = &p
			b.items[i].DetailSequence = max(b.items[i].DetailSequence, p.PreInput.Sequence())
			if p.PreInput.Kind() == protocol.PreInputSelected {
				b.items[i].Activity.Summary = p.PreInput.Summary()
			}

			selected = b.selected == i
		}
	}
	b.invalidateCall(id, protocol.TranscriptPreHooks, firstPre)
	if selected && b.detail && firstPre {
		b.positions[detailPositionIndex(protocol.TranscriptInput, "")] = transcriptDetailPosition{}
		if b.stream == "" && (b.source == protocol.TranscriptInput || b.source == protocol.TranscriptResult && b.loading) {
			b.offset, b.previous = 0, nil
			return m.loadTranscriptDetail(), ""
		}
	}
	if m.detailOpen && !b.detail {
		return m.refreshChangedList(), ""
	}
	if m.detailOpen && b.detail && selected && b.source == protocol.TranscriptPreHooks && b.stream == "" {
		b.invalidate()
		b.page = nil
		scroll := m.detailScroll
		read := m.loadTranscriptDetail()
		m.detailScroll = scroll
		return read, ""
	}
	return nil, ""
}
