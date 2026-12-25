package tui

import (
	"easycode/internal/domain"
	"easycode/internal/protocol"
)

// 活动只绑定接收时对应的提交。下一次提交到达时，上一条活动的序号保持不变。
func (m *transcriptState) projectPostActivity(p protocol.HookActivityPayload) {
	id := p.InvocationID()
	index, ok := m.toolItems[id]
	if !ok || !m.toolClosed[id] {
		return
	}
	row, post := &m.transcript[index], m.postHooks[id]
	if post.PlanDigest != p.PlanDigest || post.DetailSequence <= row.postSequence {
		return
	}
	status := row.activity.Status
	if p.Reference.Event == domain.HookPostToolUse && status != "success" || p.Reference.Event == domain.HookPostToolUseFailure && status != "error" && status != "conflict" {
		return
	}
	phase := protocol.PostHookFinished
	switch p.State {
	case protocol.HookActivityChecking:
		phase = protocol.PostHookStarted
	case protocol.HookActivityCompleted, protocol.HookActivitySkipped, protocol.HookActivityState(domain.HookCancel), protocol.HookActivityState(domain.HookUncertain):
		phase = protocol.PostHookCompleted
	}
	if post.Phase == phase {
		row.hook, row.postSequence = &p, post.DetailSequence
	}
}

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
	if m.review.open {
		m.reviewCheckCommitted(p.InvocationID, protocol.TranscriptPostHooks, p.DetailSequence, false)
		return nil, ""
	}

	call, selected := b.currentCall(p.InvocationID)
	cursor, confirmed := b.pruneCheckLists(p.InvocationID, call, protocol.TranscriptPostHooks, p.DetailSequence)
	if confirmed {
		return nil, ""
	}
	if call != nil {
		call.DetailSequence = p.DetailSequence
	}
	b.invalidateSource(p.InvocationID, protocol.TranscriptPostHooks, false)
	if m.detailOpen && !b.detail {
		return m.refreshChangedList(cursor), ""
	}
	if m.detailOpen && b.detail && selected {
		return m.resetHookDetail(protocol.TranscriptPostHooks), ""
	}
	return nil, ""
}
