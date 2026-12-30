package subagent

import (
	"context"
	"testing"
	"time"

	"easycode/internal/domain"
)

func TestReservation(t *testing.T) {
	turn := Turn{used: 206000}
	p, _ := domain.GenerateThreadID()
	c, _ := domain.GenerateThreadID()
	root := NewTree(p)
	at := time.Unix(100, 0)
	call := Position{1, c}
	old := root.Reserve(&turn, p, at, call)[0]
	old.Release()
	r := root.Reserve(&turn, p, at, call)[0]
	if old.Confirm(nil, ExecutionControl{}) || !r.Confirm(nil, ExecutionControl{}) || r.Confirm(nil, ExecutionControl{}) {
		t.Fatal("invalid start")
	}
	old.Release()
	if root.Reserve(&turn, p, at, call) != nil || !r.Charge(t.Context(), 52000, 4096) || TurnTokens-turn.used != 48 || r.Charge(t.Context(), 48, 1) {
		t.Fatal("invalid admission")
	}
	u := domain.UnknownUsageMetric()
	usage, _ := domain.NewSampleUsage(domain.KnownUsageMetric(57000), u, u, u, u)
	r.Settle(usage)
	if r.Charge(t.Context(), 1, 1) || turn.used != TurnTokens || !r.Finish() || r.Finish() {
		t.Fatal("invalid settlement")
	}
	r.Release()
	fresh, _ := domain.GenerateThreadID()
	next := Turn{}
	if root.Reserve(&next, c, at, Position{2, fresh}) != nil {
		t.Fatal("recursive execution")
	}
	ready := make(chan []*Reservation, 2)
	for range 2 {
		go func() { ready <- root.Reserve(&next, p, at, Position{2, fresh}) }()
	}
	first, second := <-ready, <-ready
	if (first == nil) == (second == nil) {
		t.Fatal("expected one owner")
	}
	if first == nil {
		first = second
	}
	seal := make(chan struct{})
	if !first[0].Confirm(seal, ExecutionControl{}) {
		t.Fatal("missing owner")
	}
	close(seal)
	if first[0].Charge(t.Context(), 1, 1) || next.used != 0 {
		t.Fatal("charged a sealed batch")
	}
	first[0].Release()
	if root.Reserve(&next, p, at, Position{2, c}) != nil {
		t.Fatal("repeated call with a different thread")
	}
	for _, early := range []bool{true, false} {
		batchTurn := Turn{used: TurnTokens - 100001, starts: 2}
		pair := root.Reserve(&batchTurn, p, at, call, Position{2, fresh})
		if len(pair) != 2 || pair[1].Confirm(nil, ExecutionControl{}) || !pair[0].Confirm(nil, ExecutionControl{}) || !pair[1].Confirm(nil, ExecutionControl{}) {
			t.Fatal("pair admission")
		}
		a, b := pair[0], pair[1]
		if !a.Deadline().Equal(time.Unix(220, 0)) || b.Deadline() != a.Deadline() {
			t.Fatal("deadline moved")
		}
		if a.limit != 50001 || b.limit != 50000 || !a.Charge(t.Context(), 14900, 100) || !b.Charge(t.Context(), 47900, 100) {
			t.Fatal("invalid split")
		}
		a.Settle(domain.SampleUsage{})
		extra, _ := domain.NewSampleUsage(domain.KnownUsageMetric(60000), u, u, u, u)
		if early {
			b.Settle(extra)
		}
		admitted := a.Charge(t.Context(), 29900, 100)
		if !early {
			b.Settle(extra)
		}
		if b.used != 50000 || early == admitted || early && TurnTokens-batchTurn.used != 25001 || !early && batchTurn.used != TurnTokens {
			t.Fatal("bad shared settlement", batchTurn.used)
		}
		a.Finish()
		a.Release()
		if root.Reserve(&Turn{}, p, at, call) != nil {
			t.Fatal("borrowed a retiring slot")
		}
		b.Release()
		if root.Reserve(&batchTurn, p, at, Position{3, fresh}) != nil {
			t.Fatal("fifth start")
		}
	}
	low := Turn{used: TurnTokens - 8194}
	if root.CanPair(&low, 4098, 4098) || !root.CanPair(&low, 4097, 4097) || low.starts != 0 {
		t.Fatal("incorrect estimate preflight")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	take := func(inv string, id domain.ThreadID, revoked ...<-chan struct{}) context.CancelFunc {
		cancel, _ := root.TakeStop(inv, id, revoked...)
		return cancel
	}
	control := ExecutionControl{Invocation: "first", Done: ctx.Done(), Cancel: cancel}
	for _, mode := range []string{"expired", "sealed", "withdrawn", "handoff", "active"} {
		start := time.Now()
		if mode == "expired" {
			start = at
		}
		closed := make(chan struct{})
		close(closed)
		ledger := &Turn{}
		slot := root.Reserve(ledger, p, start, call)[0]
		var blocked <-chan struct{}
		if mode == "sealed" {
			blocked = closed
		}
		if take("first", c) != nil || !slot.Confirm(blocked, control) {
			t.Fatal("invalid control before start")
		}
		old.WithdrawStop()
		if mode == "withdrawn" {
			slot.WithdrawStop()
		}
		if take("other", c) != nil || take("first", fresh) != nil || take("first", c, closed) != nil || take("first", c, nil, closed) != nil {
			t.Fatal("stale control")
		}
		if mode == "active" {
			withdrawn := make(chan struct{})
			result := make(chan context.CancelFunc, 1)
			root.mu.Lock()
			go func() { result <- take("first", c, withdrawn) }()
			close(withdrawn)
			root.mu.Unlock()
			if <-result != nil {
				t.Fatal("accepted a revoked request")
			}
		}
		if slot.ClaimBackground(closed) || slot.TakeBackgroundStop() != nil {
			t.Fatal("stale background control")
		}
		if mode == "handoff" {
			if !slot.ClaimBackground() || slot.CancelForeground() || take("first", c) != nil || slot.ClaimBackground() || slot.TakeBackgroundStop(closed) != nil || slot.TakeBackgroundStop() == nil || slot.TakeBackgroundStop() != nil || ledger.starts != 1 {
				t.Fatal("background cancellation changed owners twice")
			}
		}
		stop, sealed := root.TakeStop("first", c)
		if sealed != (mode == "sealed") || (stop != nil) != (mode == "active") || take("first", c) != nil || ctx.Err() != nil {
			t.Fatal("unexpected cancellation", mode)
		}
		if slot.ClaimBackground() {
			t.Fatal("claimed after retirement", mode)
		}
		if stop != nil {
			if !slot.Charge(ctx, 1, 10) {
				t.Fatal("stop not yet effective")
			}
			stop()
		}
		if root.CanPair(ledger, 1, 1) || ledger.starts != 1 || mode == "active" && ledger.used != 11 {
			t.Fatal("released on stop")
		}
		slot.Release()
	}
	last := Turn{starts: 3}
	if root.Reserve(&last, p, at, call, Position{2, fresh}) != nil || root.Reserve(&last, p, at, call) == nil {
		t.Fatal("overbooked last slot")
	}
}
