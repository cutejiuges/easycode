package subagent

import (
	"testing"

	"easycode/internal/domain"
)

func TestReservation(t *testing.T) {

	turn := Turn{used: 206000}
	p, _ := domain.GenerateThreadID()
	c, _ := domain.GenerateThreadID()
	root := NewTree(p)
	old, _ := root.Reserve(&turn, p, 1, c)
	old.Release()
	r, ok := root.Reserve(&turn, p, 1, c)
	if !ok || old.Confirm() || !r.Confirm() || r.Confirm() {
		t.Fatal("invalid start")
	}
	old.Release()
	if _, ok = root.Reserve(&turn, p, 1, c); ok || !r.Charge(52000, 4096) || TurnTokens-turn.used != 48 || r.Charge(48, 1) {
		t.Fatal("invalid admission")
	}
	u := domain.UnknownUsageMetric()
	usage, _ := domain.NewSampleUsage(domain.KnownUsageMetric(57000), u, u, u, u)
	r.Settle(usage)
	if r.Charge(1, 1) || turn.used != TurnTokens || !r.Finish() || r.Finish() {
		t.Fatal("invalid settlement")
	}
	r.Release()
	fresh, _ := domain.GenerateThreadID()
	next := Turn{}
	if _, ok := root.Reserve(&next, c, 2, fresh); ok {
		t.Fatal("recursive execution")
	}
	ready := make(chan *Reservation, 2)
	for range 2 {
		go func() { v, _ := root.Reserve(&next, p, 2, fresh); ready <- v }()
	}
	first, second := <-ready, <-ready
	if (first == nil) == (second == nil) {
		t.Fatal("expected one owner")
	}
	if first == nil {
		first = second
	}
	if !first.Confirm() {
		t.Fatal("missing owner")
	}
	first.Release()
	if _, ok := root.Reserve(&next, p, 2, c); ok {
		t.Fatal("repeated call with a different thread")
	}
}
