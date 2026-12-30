package runtime

import (
	"context"
	"sync"

	"easycode/internal/session"
)

// agentGate 串行登记唯一父操作和唯一在途批次。致命撤销独立于普通取消收尾。
type agentGate struct {
	mu            sync.Mutex
	failed        bool
	worker, write *agentCancellation
}

type agentCancellation struct{ cancel context.CancelFunc }

func (g *agentGate) register(target **agentCancellation, cancel context.CancelFunc) func() {
	c := &agentCancellation{cancel}
	g.mu.Lock()
	*target = c
	failed := g.failed
	g.mu.Unlock()
	if failed {
		cancel()
	}
	return func() {
		g.mu.Lock()
		if *target == c {
			*target = nil
		}
		g.mu.Unlock()
	}
}

func (g *agentGate) fail() {
	g.mu.Lock()
	g.failed = true
	op, write := g.worker, g.write
	g.mu.Unlock()
	if write != nil {
		write.cancel()
	}
	if op != nil {
		op.cancel()
	}
}

type agentJournal struct {
	Journal
	slot *agentSlot
}

func (j agentJournal) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	s := j.slot
	s.mu.Lock()
	live := s.current != nil
	s.mu.Unlock()
	if live {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		defer s.gate.register(&s.gate.write, cancel)()
	} else {
		s.gate.mu.Lock()
		failed := s.gate.failed
		s.gate.mu.Unlock()
		if failed {
			return nil, context.Canceled
		}
	}
	records, err := j.Journal.AppendBatch(ctx, drafts)
	if err == nil && live && len(records) > 0 {
		last := records[len(records)-1]
		if last.EventKind == session.EventTurnCompleted || last.EventKind == session.EventTurnFailed {
			s.mu.Lock()
			if w := s.current; w != nil && last.TurnID == w.source.Parent.TurnID {
				w.closedTurn = true
			}
			s.mu.Unlock()
		}
	}
	return records, err
}
