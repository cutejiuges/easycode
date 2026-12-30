package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/subagent"
)

// 在同一个写入边界两侧取消，只有已经被接收的采样能安装为终答。
type agentCommitGate struct {
	journal  fakeJournal
	cancel   context.CancelFunc
	accepted bool
}

func (g *agentCommitGate) Poisoned() bool { return g.journal.Poisoned() }
func (g *agentCommitGate) AppendBatch(ctx context.Context, d []session.RecordDraft) ([]session.Record, error) {
	if !g.accepted {
		g.cancel()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	records, err := g.journal.AppendBatch(ctx, d)
	g.cancel()
	return records, err
}

func TestAgentCommitCancellation(t *testing.T) {
	for _, variant := range []string{"before", "accepted", "before-read"} {
		accept := variant == "accepted"
		ctx, cancel := context.WithCancel(t.Context())
		gate := &agentCommitGate{cancel: cancel, accepted: accept}
		r := newTestRuntime(t, &fakeConversation{}, gate)
		child, err := domain.GenerateThreadID()
		requireNoError(t, err)
		slot, ok := subagent.NewTree(r.threadID).Reserve(&subagent.Turn{}, r.threadID, 1, child)
		if !ok || !slot.Confirm() || !slot.Charge(100, 4096) {
			t.Fatal("agent admission")
		}
		r.agent = &agentRun{slot: slot}
		installed := false
		batch := sampleBatch{op: &operation{session: r, profile: r.profile, emit: func(protocol.Event) {}}, sample: newPreparedSample(t, func() { installed = true }), usage: testRuntimeUsage(t)}
		_, plan, err := batch.op.planTurnInput()
		requireNoError(t, err)
		batch.sources, err = r.freezeCacheSources(plan)
		requireNoError(t, err)
		if variant == "before-read" {
			batch.sample = newPreparedSampleWithReady(t, testRuntimeReadyCall(t, "child-read"))
		}
		batch.startSamplePresentation(0)
		requireNoError(t, batch.prepareSamplePresentation(batch.sample))
		if variant == "before-read" {
			tr := turnRun{id: runtimeTurnID, op: batch.op}
			ready, readErr := batch.sample.ReadyCalls()
			requireNoError(t, readErr)
			_, err = tr.commitCallSample(ctx, &batch, ready)
		} else {
			requireNoError(t, batch.prepare(runtimeTurnID, 1))
			err = batch.commitFinalSample(ctx, runtimeTurnID, []domain.SampleUsage{batch.usage})
		}
		cancel()
		slot.Release()
		if accept != (err == nil) || !accept && !errors.Is(err, context.Canceled) || installed != accept || (len(gate.journal.batches) != 0) != accept || r.executionUnavailable() {
			t.Fatalf("%s installed=%v err=%v", variant, installed, err)
		}
	}
}

func TestAgentCancelRetainsCloseAndDropsProgress(t *testing.T) {
	r := newTestRuntime(t, &fakeConversation{}, &fakeJournal{})
	child, err := domain.GenerateThreadID()
	requireNoError(t, err)
	p := protocol.AgentProgress{InvocationID: string(runtimeTurnID), Child: child, Role: domain.Explore, Sequence: 3, Phase: "sampling"}
	outputs := make(chan protocol.ControlItem, 2)
	state := agentLoopRunState{loop: &AgentLoop{runtime: r, outputs: outputs}, active: &activeLoopTurn{requestID: "agent"}}
	usage := testRuntimeUsage(t).Fields()
	p.Stats = domain.AgentStats{Samples: 1, Usage: &usage}
	report := func(reads uint8) {
		t.Helper()
		p.Stats.Reads.Read = reads
		event, err := protocol.NewAgentProgress(p)
		requireNoError(t, err)
		state.handleTurnEvent(runtimePublication{event: r.decorate(event, runtimeTurnID)}, true)
		p.Sequence++
	}
	report(0)
	report(1)
	report(2)
	if len(outputs) != 1 || state.runErr != nil {
		t.Fatalf("unexpected initial progress: %d, %v", len(outputs), state.runErr)
	}
	<-outputs
	// 由测试直接推进窗口，避免依赖调度与真实等待时间。
	_, _, due := state.activeChannels()
	if due == nil {
		t.Fatal("missing progress deadline")
	}
	state.active.progress.publish(outputs)
	report(3)
	state.active.progress.publish(outputs)
	if len(outputs) != 1 {
		t.Fatal("agent progress queued behind pending host output")
	}
	latest, err := protocol.DecodeAgentProgress(receiveTurnEvent(t, outputs, "agent", protocol.EventAgentProgress))
	requireNoError(t, err)
	if latest.Stats.Reads.Read != 2 || latest.Sequence != 5 {
		t.Fatal("stale progress after a burst of reads")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	ready := make(chan struct{})
	worker := startLoopWorker(t.Context(), r, r.profile, func(ctx context.Context, op *operation) error {
		finish := interruptOnCancel(ctx, func() error { close(entered); <-release; return errAgentTimeout })
		close(ready)
		<-ctx.Done()
		op.emit(protocol.Event{Kind: protocol.EventAgentProgress})
		return finish()
	})
	<-ready
	state.active.worker = worker
	report(4)
	state.cancelActiveTurn()
	report(5)
	if _, _, due := state.activeChannels(); due != nil || len(outputs) != 0 {
		t.Error("pending or late progress survived interrupt")
	}
	<-entered
	select {
	case <-worker.finished:
		t.Fatal("cleanup ownership lost")
	default:
	}
	close(release)
	select {
	case err := <-worker.finished:
		if !errors.Is(err, errAgentTimeout) {
			t.Fatal("lost close outcome")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("slow observer blocked shutdown")
	}
}
