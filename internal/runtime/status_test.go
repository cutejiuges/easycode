package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

func readThreadStatus(t *testing.T, ctx context.Context, host *ChatSession, id protocol.RequestID) protocol.StatusSnapshotPayload {
	t.Helper()
	result, err := host.QueryStatus(ctx, id)
	if err != nil || result.Disposition() != protocol.CommandDispositionQueried {
		t.Fatal("status admission failed", result, err)
	}
	for {
		item := receivePlanControl(t, ctx, host)
		if item.RequestID() != id {
			continue
		}
		if ack, ok := item.CommandResult(); !ok || ack != result {
			t.Fatal("missing status receipt before snapshot")
		}
		snapshot := receivePlanControl(t, ctx, host)
		event, ok := snapshot.ContextEvent()
		payload, err := protocol.DecodeStatusSnapshot(event)
		if !ok || snapshot.RequestID() != id || err != nil {
			t.Fatal("status snapshot correlation failed", err)
		}
		return payload
	}
}

func TestStatusQueryKeepsUsageAndWindowAtOnePublication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	var projections atomic.Int32
	// 在独立缓存通知之后阻塞窗口计算，随后模拟估算失败。
	sample := newPreparedSample(t, func() {})
	c := &fakeConversation{stream: fixedStream(completedProviderEventWithSample(t, sample))}
	c.footprint = func() (domain.NativeHistoryFootprint, error) {
		if !sample.Finalized() {
			return (&fakeConversation{}).HistoryFootprint()
		}
		if projections.Add(1) == 1 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		return domain.NativeHistoryFootprint{}, errors.New("window unavailable")
	}
	journal := &fakeJournal{}
	host := NewChatSession(newTestRuntime(t, c, journal))
	requireNoError(t, host.StartInteractive(ctx))
	t.Cleanup(func() { _ = host.Shutdown(context.Background()) })
	input, _ := domain.NewLiteralInputDraft("status")
	turn, err := host.Append(ctx, input)
	requireNoError(t, err)
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("missing publication barrier")
	}
	before := len(journal.snapshot())
	choice, _ := domain.NewExplicitEffortChoice("high")
	_, err = host.SetEffort(ctx, "select", choice)
	requireNoError(t, err)
	got := readThreadStatus(t, ctx, host, "pending")
	if got.Window == nil || got.Usage.Samples.Count != 0 || !got.Effort.Pending ||
		got.Effort.Active == nil || got.Effort.Selected.Value != "high" || projections.Load() != 1 {
		t.Fatal("query mixed an unpublished sample with the previous window or replanned")
	}
	close(release)
	receiveTurnEvent(t, host.Outputs(), turn.RequestID(), protocol.EventTurnCompleted)
	got = readThreadStatus(t, ctx, host, "finished")
	if got.Window != nil || got.Usage.Samples.Count != 1 || c.calls.Load() != 1 || len(journal.snapshot()) != before {
		t.Fatal("failed window hid usage or query produced side effects")
	}
	cmd, _ := protocol.NewQueryStatusCommand("foreign")
	for _, other := range []<-chan struct{}{nil, make(chan struct{})} {
		if _, err := host.loop.submit(ctx, cmd, other); fault.Project(err).Code != fault.CodeInvalidInput {
			t.Fatal("non-owner status query admitted")
		}
	}
	duplicate, err := host.QueryStatus(ctx, "finished")
	requireNoError(t, err)
	assertRejectedCode(t, duplicate, protocol.ControlErrorDuplicateRequest)
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := host.QueryStatus(cancelled, "cancelled"); fault.Project(err).Code != fault.CodeUserCancelled {
		t.Fatal("cancelled status query admitted")
	}
	requireNoError(t, host.Shutdown(ctx))
	if _, err := host.QueryStatus(ctx, "closed"); err == nil {
		t.Fatal("query survived shutdown")
	}
}
