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
	"easycode/internal/tool"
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
		slot := subagent.NewTree(r.threadID).Reserve(&subagent.Turn{}, r.threadID, time.Now(), subagent.Position{Ready: 1, Child: child})[0]
		if !slot.Confirm(nil) || !slot.Charge(ctx, 100, 4096) {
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
	state.active.progress.publish(outputs, state.active.progress.slots[0].next)
	report(3)
	state.active.progress.publish(outputs, state.active.progress.slots[0].next)
	if len(outputs) != 1 {
		t.Fatal("agent progress queued behind pending host output")
	}
	latest, err := protocol.DecodeAgentProgress(receiveTurnEvent(t, outputs, "agent", protocol.EventAgentProgress))
	requireNoError(t, err)
	if latest.Stats.Reads.Read != 2 || latest.Sequence != 5 {
		t.Fatal("stale progress after a burst of reads")
	}
	// 等待快照进入出口后仍可能在宿主丢失，下一次必须沿用同一凭据。
	peer, _ := domain.GenerateThreadID()
	other, _ := domain.GenerateTurnID()
	original := p
	p.InvocationID, p.Child, p.Phase = string(other), peer, "awaiting_delivery"
	report(1)
	window := &state.active.progress
	window.publish(outputs, window.slots[1].next)
	<-outputs
	window.publish(outputs, window.slots[1].next)
	retried, err := protocol.DecodeAgentProgress(receiveTurnEvent(t, outputs, "agent", protocol.EventAgentProgress))
	requireNoError(t, err)
	if retried.Sequence != p.Sequence-1 || retried.Child != peer || retried.Phase != p.Phase {
		t.Fatal("lost waiting snapshot")
	}
	window.finish(original.InvocationID)
	if window.hasEntries() {
		t.Fatal("stale waiting delivery")
	}
	p = original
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
	<-outputs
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

// 只替换发布边界，保留生产的准入、父票据、派发和提交。
type agentPublisher func(context.Context, session.AgentOrigin, func()) (*session.JournalWriter, session.Publication, error)

func (f agentPublisher) PublishAgent(ctx context.Context, o session.AgentOrigin, abort func()) (*session.JournalWriter, session.Publication, error) {
	return f(ctx, o, abort)
}
func (agentPublisher) OpenAgent(context.Context, session.AgentOrigin, domain.InferenceSettings, func()) (AgentResources, error) {
	return AgentResources{}, errors.New("unexpected agent open")
}

func agentPairFixture(t *testing.T, j Journal, host agentPublisher) *toolGroup {
	t.Helper()
	r := newTestRuntime(t, &fakeConversation{}, j)
	r.tree, r.rootID, r.serviceID, r.agentHost = subagent.NewTree(r.threadID), r.threadID, domain.ServiceID(domain.ContentFingerprint(nil)), host
	g := &toolGroup{session: r, turn: &turnRun{op: &operation{session: r, profile: r.profile}}, resultBudget: tool.NewResultBudget(), emit: func(protocol.Event) {}}
	for i, name := range []string{"first", "second"} {
		call, err := tool.NewAgentReadyCall(tool.ProviderCallID(name), tool.AgentInput{Description: "Trace", Role: domain.Explore, Prompt: name})
		requireNoError(t, err)
		id, _ := tool.GenerateInvocationID()
		inv, err := tool.NewInvocation(id, call)
		requireNoError(t, err)
		requireNoError(t, g.registerToolCall(runtimeFixtureOrigin(t, 0, uint32(i)), inv, uint64(i+1)))
	}
	return g
}

func TestAgentDeliveryFailure(t *testing.T) {
	for _, mode := range []string{"before", "accepted", "missing-receipt", "blocked-cleanup"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			j := &resultAdmissionJournal{entered: make(chan struct{}), release: make(chan struct{}), before: mode == "before"}
			j.sequence = 2
			if mode == "missing-receipt" {
				j.omitReceiptAt = 3
			}
			interrupted := make(chan struct{})
			g := agentPairFixture(t, j, func(child context.Context, o session.AgentOrigin, abort func()) (*session.JournalWriter, session.Publication, error) {
				if o.Parent.CallIndex == 0 {
					if mode == "blocked-cleanup" {
						close(j.entered)
						<-child.Done()
						close(interrupted)
					}
					return nil, session.NotPublished, errors.New("preparation failed")
				}
				select {
				case <-j.entered:
				case <-ctx.Done():
					t.Error("no first dispatch")
				}
				abort()
				if mode == "blocked-cleanup" {
					select {
					case <-interrupted:
					case <-ctx.Done():
						t.Error("interrupt waited for cleanup")
					}
				}
				close(j.release)
				return nil, session.PublicationUncertain, errors.New("publication failed")
			})
			_, err := g.executeToolCalls(ctx, runtimeTurnID)
			want := 2
			if mode == "accepted" || mode == "missing-receipt" {
				want++
			}
			if err == nil || ctx.Err() != nil || !g.session.executionUnavailable() || len(j.snapshot()) != want || (g.ordered[0].resultSequence != 0) != (mode == "accepted") || g.ordered[1].resultSequence != 0 {
				t.Fatalf("incorrect parent prefix: err=%v records=%d", err, len(j.snapshot()))
			}
		})
	}
}

type agentStartGate struct {
	fakeJournal
	expire int
}

func (j *agentStartGate) AppendBatch(ctx context.Context, d []session.RecordDraft) ([]session.Record, error) {
	if d[0].EventKind() == session.EventToolExecutionStarted && j.calls+1 == j.expire {
		j.expire = 0
		return nil, context.DeadlineExceeded
	}
	return j.fakeJournal.AppendBatch(ctx, d)
}

func TestAgentAdmissionInterruption(t *testing.T) {
	for _, mode := range []string{"first", "second", "between", "projection", "low-balance", "last-slot"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			j := &agentStartGate{}
			j.sequence = 2
			published := make(chan uint32, 2)
			g := agentPairFixture(t, j, func(_ context.Context, o session.AgentOrigin, _ func()) (*session.JournalWriter, session.Publication, error) {
				published <- o.Parent.CallIndex
				return nil, session.NotPublished, errors.New("not published")
			})
			a, b := g.ordered[0], g.ordered[1]
			switch mode {
			case "first":
				j.expire = 1
			case "second":
				j.expire = 2
			case "between":
				j.hook = func([]session.RecordDraft) { cancel() }
			case "projection":
				g.session.toolHistory = failedResultObserver{rejectStart: b.original.InvocationID()}
			default:
				for i := 0; i < 3; i++ {
					id, _ := domain.GenerateThreadID()
					slot := g.session.tree.Reserve(&g.turn.agentBudget, g.session.threadID, time.Now(), subagent.Position{Ready: uint64(10 + i), Child: id})[0]
					if !slot.Confirm(nil) {
						t.Fatal("missing setup admission")
					}
					if mode == "low-balance" {
						if !slot.Charge(ctx, 1, 1) {
							t.Fatal("missing setup charge")
						}
						u := domain.UnknownUsageMetric()
						usage, _ := domain.NewSampleUsage(domain.KnownUsageMetric(subagent.TurnTokens-8194), u, u, u, u)
						slot.Settle(usage)
					}
					slot.Finish()
					slot.Release()
					if mode == "low-balance" {
						break
					}
				}
			}
			s, err := g.executeToolCalls(ctx, runtimeTurnID)
			switch mode {
			case "projection":
				if err == nil || !g.session.executionUnavailable() || len(j.snapshot()) != 2 || len(published) != 0 {
					t.Fatal("executed after projection failure")
				}
			case "between":
				if err != nil || !errors.Is(s.cause, context.Canceled) || len(published) != 0 || a.result.Code() != "subagent_cancelled" || b.result.Code() != "cancelled" {
					t.Fatal("wrong cancellation boundary", err)
				}
			default:
				requireNoError(t, errors.Join(err, s.cause))
				if !g.complete() || a.resultSequence >= b.resultSequence {
					t.Fatal("unfinished group")
				}
				if mode == "low-balance" {
					if len(published) != 2 || b.admission.Sequence() <= a.resultSequence {
						t.Fatal("failed to replan at low balance")
					}
					return
				}
				if len(published) != 1 || (<-published == 1) != (mode == "first") || mode == "first" && a.result.Code() != "cancelled" || mode == "second" && b.result.Code() != "cancelled" || mode == "last-slot" && b.result.Code() != "subagent_limit_exceeded" {
					t.Fatal("admitted wrong position")
				}
			}
		})
	}
}
