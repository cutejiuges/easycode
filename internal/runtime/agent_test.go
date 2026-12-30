package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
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
	child    domain.ThreadID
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
	for i := range records {
		records[i].SessionID, records[i].ThreadID = runtimeSessionID, g.child
	}
	g.cancel()
	return records, err
}

func TestAgentCommitCancellation(t *testing.T) {
	for _, started := range []bool{false, true} {
		a := agentRun{cause: errAgentTimeout, trace: session.AgentTrace{Started: started}}
		if code := a.failure(nil); started && code != "subagent_timeout" || !started && code != "subagent_start_failed" {
			t.Fatal("incorrect deadline", code)
		}
		a.cause = context.Canceled
		if a.failure(nil) != "subagent_cancelled" {
			t.Fatal("stop classified as timeout")
		}
	}
	for _, variant := range []string{"before", "accepted", "before-read", "terminal", "input"} {
		accept := variant == "accepted" || variant == "terminal" || variant == "input"
		ctx, cancel := context.WithCancel(t.Context())
		gate := &agentCommitGate{cancel: cancel, accepted: accept}
		r := newTestRuntime(t, &fakeConversation{}, gate)
		child, err := domain.GenerateThreadID()
		requireNoError(t, err)
		tree := subagent.NewTree(r.threadID)
		gate.child = child
		slot := tree.Reserve(&subagent.Turn{}, r.threadID, time.Now(), subagent.Position{Ready: 1, Child: child})[0]
		if !slot.Confirm(nil, subagent.ExecutionControl{Invocation: "agent", Done: ctx.Done(), Cancel: cancel}) || !slot.Charge(ctx, 100, 4096) {
			t.Fatal("agent admission")
		}
		gate.cancel = func() {
			if variant != "terminal" {
				if stop, _ := tree.TakeStop("agent", child); stop != nil {
					stop()
				}
			}
		}
		trace := session.AgentTrace{Origin: session.AgentOrigin{Link: domain.AgentLink{Child: child}, Parent: tool.ToolCallOrigin{SessionID: runtimeSessionID}}, Turn: runtimeTurnID, Started: variant != "input"}
		r.agent = &agentRun{slot: slot, writer: gate, trace: trace, abort: func() { t.Error("invalid private receipt") }}
		r.journal = r.agent
		if variant == "input" {
			tr := fixtureTurn(r, nil, func(protocol.Event) {})
			res := tr.commitInputs(ctx, runtimeInputs("inspect"))
			if res.err != nil || !r.agent.trace.Started || ctx.Err() == nil {
				t.Fatalf("lost admitted input: %v", res.err)
			}
			slot.Release()
			cancel()
			continue
		}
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
		if variant == "terminal" {
			if stop, _ := tree.TakeStop("agent", child); r.agent.trace.Terminal == 0 || stop != nil || ctx.Err() != nil {
				t.Fatal("terminal agent remained stoppable")
			}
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
	// 单项停止回执不能清空另一项的重试窗口。
	r.tree = subagent.NewTree(r.threadID)
	slot := r.tree.Reserve(&subagent.Turn{}, r.threadID, time.Now(), subagent.Position{Ready: 1, Child: child})[0]
	defer slot.Release()
	selected, stop := context.WithCancel(t.Context())
	defer stop()
	slot.Confirm(nil, subagent.ExecutionControl{Invocation: original.InvocationID, Done: selected.Done(), Cancel: stop})
	state.active.turnID = runtimeTurnID
	state.recent = newRecentRequestLedger(1)
	state.outstanding = make(map[protocol.RequestID]struct{})
	command, _ := protocol.NewStopForegroundSubagentCommand("stop", protocol.ForegroundTarget{Session: r.sessionID, Parent: r.threadID, Turn: runtimeTurnID, Invocation: original.InvocationID, Child: child})
	state.handleCommand(t.Context(), loopCommandRequest{command: command, result: make(chan loopCommandResponse, 1)})
	if result, _ := (<-outputs).CommandResult(); result.Disposition() != protocol.CommandDispositionStopping || selected.Err() == nil {
		t.Fatal("stop not accepted")
	}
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

// B 已关闭，A 尚未交付。单项停止后父取消不能撤销已经冻结的 B。
func TestAgentStopThenInterrupt(t *testing.T) {
	g := agentPairFixture(t, &fakeJournal{sequence: 2}, nil)
	parent, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	a, b := g.ordered[0], g.ordered[1]
	first, _ := domain.GenerateThreadID()
	second, _ := domain.GenerateThreadID()
	tree := g.session.tree
	slots := tree.Reserve(&g.turn.agentBudget, g.session.threadID, time.Now(),
		subagent.Position{Ready: a.readySequence, Child: first}, subagent.Position{Ready: b.readySequence, Child: second})
	requireNoError(t, g.resultBudget.BeginSample(len(g.ordered)))
	allowance, err := g.resultAllowance(a.original)
	requireNoError(t, err)
	for i, c := range g.ordered {
		defer slots[i].Release()
		child, stop := context.WithCancel(parent)
		defer stop()
		plan, err := g.agentCandidate(c.original)
		requireNoError(t, err)
		_, err = g.admitAgent(child, stop, c, plan, nil, slots[i], allowance)
		requireNoError(t, err)
	}
	usage := testRuntimeUsage(t).Fields()
	budget, err := tool.NewResultBudgetMetadata(allowance, 4, tool.BudgetPreserved)
	requireNoError(t, err)
	peer, err := tool.NewAgentResult(b.original, "ok", "peer", &tool.AgentReceipt{
		Child: second, Sequence: 6, Digest: domain.ContentFingerprint(nil), OriginalBytes: 4, Stats: domain.AgentStats{Samples: 1, Usage: &usage},
	}, budget)
	requireNoError(t, err)
	done := make(chan agentDelivery, 2)
	slots[1].Finish()
	done <- agentDelivery{index: 1, result: peer}
	stop, _ := tree.TakeStop(string(a.original.InvocationID()), first)
	if stop == nil {
		t.Fatal("missing active target")
	}
	stop()
	interrupt()
	slots[0].Finish()
	done <- agentDelivery{index: 0, result: agentFailure(a.original, "subagent_cancelled")}
	requireNoError(t, g.collectAgents(context.WithoutCancel(parent), parent, g.ordered, done, nil, g.session.blockExecution))
	if !g.complete() || a.result.Code() != "subagent_cancelled" || b.result.Code() != "ok" || a.resultSequence >= b.resultSequence || b.result.AgentResult().Receipt.Child != second {
		t.Fatal("lost completed peer on interrupt")
	}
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
			var firstDone <-chan struct{}
			var g *toolGroup
			g = agentPairFixture(t, j, func(child context.Context, o session.AgentOrigin, abort func()) (*session.JournalWriter, session.Publication, error) {
				if o.Parent.CallIndex == 0 {
					firstDone = child.Done()
					if mode == "blocked-cleanup" {
						close(j.entered)
						<-child.Done()
						close(interrupted)
					}
					return nil, session.NotPublished, errors.New("preparation failed")
				}
				select {
				case <-j.entered:
					if mode != "blocked-cleanup" && !signalClosed(firstDone) {
						t.Error("completed child kept its deadline during parent delivery")
					}
				case <-ctx.Done():
					t.Error("no first dispatch")
				}
				abort()
				if mode == "blocked-cleanup" {
					select {
					case <-interrupted:
						if !g.session.executionUnavailable() {
							t.Error("peer stopped before parent sealed")
						}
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
	for _, mode := range []string{"first", "second", "between", "projection", "stop-first", "stop-both", "stop-only", "low-balance", "last-slot"} {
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
			case "stop-first", "stop-both", "stop-only":
				if mode == "stop-only" {
					g.ordered = g.ordered[:1]
				}
				var start protocol.ToolActivityPayload
				stop := func(p protocol.ToolActivityPayload) {
					f, _ := g.session.tree.TakeStop(p.InvocationID, p.AgentChild)
					if f == nil || len(published) != 0 {
						t.Fatal("start was not controllable before dispatch")
					}
					f()
				}
				g.emit = func(event protocol.Event) {
					if event.Kind == protocol.EventToolStarted {
						p, err := protocol.DecodeToolActivity(event)
						requireNoError(t, err)
						if p.InvocationID == string(a.original.InvocationID()) && mode != "stop-only" {
							start = p
						} else if mode != "stop-first" {
							stop(p)
						}
					}
				}
				j.hook = func(d []session.RecordDraft) {
					if j.calls == 2 && d[0].EventKind() == session.EventToolExecutionStarted {
						stop(start)
					}
				}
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
					if !slot.Confirm(nil, subagent.ExecutionControl{}) {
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
			case "stop-first", "stop-both", "stop-only":
				requireNoError(t, errors.Join(err, s.cause))
				if !g.complete() || a.result.Code() != "subagent_cancelled" || a.result.AgentResult().Receipt != nil || mode == "stop-first" && (len(published) != 1 || <-published != 1 || b.resultSequence <= a.resultSequence) || mode == "stop-both" && (len(published) != 0 || b.result.Code() != "subagent_cancelled") {
					t.Fatal("incorrect targeted result")
				}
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

// 使用真实私有日志，将取消放在打开方交接资源的两侧。
type openingAgentHost struct {
	repo                     *session.Repository
	handOff                  bool
	opened, closing, release chan struct{}
}

func (h *openingAgentHost) PublishAgent(ctx context.Context, o session.AgentOrigin, abort func()) (*session.JournalWriter, session.Publication, error) {
	return h.repo.PublishAgent(ctx, o, abort)
}
func (h *openingAgentHost) OpenAgent(ctx context.Context, _ session.AgentOrigin, _ domain.InferenceSettings, _ func()) (AgentResources, error) {
	close(h.opened)
	<-ctx.Done()
	cleanup := func() error { close(h.closing); <-h.release; return nil }
	if !h.handOff {
		return AgentResources{}, errors.Join(ctx.Err(), cleanup())
	}
	return AgentResources{CloseProvider: cleanup, CloseStorage: func() error { return nil }}, nil
}
func TestAgentStopDuringOpen(t *testing.T) {
	for _, handOff := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		repo, err := session.OpenOrCreateRepository(filepath.Join(t.TempDir(), "sessions"))
		requireNoError(t, err)
		defer repo.Close()
		h := &openingAgentHost{repo: repo, handOff: handOff, opened: make(chan struct{}), closing: make(chan struct{}), release: make(chan struct{})}
		j := &fakeJournal{sequence: 2}
		g := agentPairFixture(t, j, nil)
		g.ordered = g.ordered[:1]
		r := g.session
		r.agentHost = h
		loop, err := NewAgentLoop(r, DefaultAgentLoopConfig())
		requireNoError(t, err)
		state := newAgentLoopRunState(ctx, loop)
		state.active = &activeLoopTurn{turnID: runtimeTurnID}
		done := make(chan error, 1)
		release := sync.OnceFunc(func() { close(h.release) })
		go func() {
			defer close(done)
			_, err := g.executeToolCalls(ctx, runtimeTurnID)
			done <- err
		}()
		defer func() {
			cancel()
			release()
			<-done
		}()
		select {
		case <-h.opened:
		case err := <-done:
			t.Fatal("not opened", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		o := g.ordered[0].agent
		command, _ := protocol.NewStopForegroundSubagentCommand("stop", protocol.ForegroundTarget{Session: r.sessionID, Parent: r.threadID, Turn: runtimeTurnID, Invocation: string(o.Invocation), Child: o.Link.Child})
		state.handleCommand(ctx, loopCommandRequest{command: command, result: make(chan loopCommandResponse, 1)})
		select {
		case <-h.closing:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if result, _ := (<-loop.outputs).CommandResult(); result.Disposition() != protocol.CommandDispositionStopping || len(done) != 0 || r.tree.CanPair(&subagent.Turn{}, 1, 1) {
			t.Error("stop lost cleanup ownership")
		}
		if _, err = repo.OpenAgent(ctx, o.Link); !session.IsJournalBusy(err) {
			t.Error("lost child lease", err)
		}
		q, _ := protocol.NewQueryTasksCommand("tasks")
		state.handleCommand(ctx, loopCommandRequest{command: q, result: make(chan loopCommandResponse, 1)})
		if result, _ := (<-loop.outputs).CommandResult(); result.Disposition() != protocol.CommandDispositionQueried {
			t.Error("blocked query")
		}
		release()
		requireNoError(t, <-done)
		lease, err := repo.OpenAgent(ctx, o.Link)
		requireNoError(t, err)
		log, err := session.NewLoader().Load(ctx, lease)
		requireNoError(t, errors.Join(err, lease.Close()))
		if len(log.Records) != 1 || g.ordered[0].result.Code() != "subagent_cancelled" || !r.tree.CanPair(&subagent.Turn{}, 1, 1) {
			t.Fatal("unexpected startup or settlement")
		}
	}
}
