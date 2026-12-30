package app

import (
	"context"
	"sort"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func agentHistory(thread domain.ThreadID, e *session.ToolHistoryEntry) *protocol.AgentHistory {
	a := &protocol.AgentHistory{Started: e.Admission.Sequence(), Receipt: e.ResultSequence}
	if s := e.Settlement; s != nil {
		p := s.Outcome
		a.Finished, a.Delivered = s.Sequence, s.Delivered
		a.HistoryOnly = thread != e.Origin.ThreadID
		a.Status, a.Code, a.Truncated = string(p.Status), p.Code, p.Budget.Reason() == tool.BudgetShortened
		if r := p.Metadata.Receipt; r != nil {
			stats := r.Stats.Clone()
			a.Stats = &stats
		}
	}
	return a
}

// NextAgentResult 在本次挂载的结算区间内只取最早一项。原调用和正文仍由同一查询投影。
func (q *transcriptQueries) NextAgentResult(ctx context.Context, thread domain.ThreadID, after, through uint64) (protocol.TranscriptListItem, error) {
	if thread != q.thread || after >= through {
		return protocol.TranscriptListItem{}, tool.ArtifactReadUnauthorized
	}
	ctx, done, err := q.begin(ctx)
	if err != nil {
		return protocol.TranscriptListItem{}, err
	}
	defer done()
	q.mu.Lock()
	i := sort.Search(len(q.agentFinishes), func(i int) bool { return q.tools[q.agentFinishes[i]].Settlement.Sequence > after })
	if q.closed || q.invalid || i == len(q.agentFinishes) || q.tools[q.agentFinishes[i]].Settlement.Sequence > through {
		q.mu.Unlock()
		return protocol.TranscriptListItem{}, tool.ArtifactReadUnavailable
	}
	e := q.tools[q.agentFinishes[i]]
	cursor, snapshot := q.toolCursorLocked(e), *e
	q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return protocol.TranscriptListItem{}, err
	}
	item, _, err := transcriptToolItem(thread, cursor, snapshot, true)
	if err != nil {
		return protocol.TranscriptListItem{}, err
	}
	return item, item.Validate()
}
