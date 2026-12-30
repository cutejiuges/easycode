package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

type hookProbe func(context.Context, domain.HookRunIdentity, domain.HookInput, time.Duration) domain.HookExecution

func (hookProbe) Preflight(context.Context) domain.HookCode { return domain.HookOK }
func (p hookProbe) Run(ctx context.Context, id domain.HookRunIdentity, _ domain.HookDeclaration, input domain.HookInput, budget time.Duration) domain.HookExecution {
	return p(ctx, id, input, budget)
}

func probeSuccess(id domain.HookRunIdentity) domain.HookExecution {
	return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Origin: "execution", Status: domain.HookContinue, Code: domain.HookOK, CleanupConfirmed: true, ExitKnown: true}}
}
func probeDeclaration(t *testing.T, event domain.HookEvent, async bool) domain.HookDeclaration {
	t.Helper()
	var scope domain.HookScope
	var err error
	switch {
	case event.Tool():
		scope, err = domain.NewToolHookScope(domain.HookMatchAll)
	case event.Observer():
		scope, err = domain.NewObservationHookScope(event, "*")
	case event == domain.HookUserPromptSubmit:
		scope = domain.NewUserPromptSubmitHookScope()
	case event == domain.HookSessionStart:
		scope, err = domain.ParseSessionStartHookScope("*")
	case event == domain.HookPreCompact || event == domain.HookPostCompact:
		scope, err = domain.ParseCompactionHookScope("*")
	}
	requireNoError(t, err)
	ref := domain.HookReference{Event: event, Source: domain.HookSourceUser, Feedback: domain.HookFeedbackNone, Async: async, ID: "observe-" + strings.ToLower(string(event)), Revision: domain.HookDigest(nil), TimeoutSeconds: 5}
	d, err := domain.NewHookCommand(ref, scope, "true")
	requireNoError(t, err)
	return d
}
func installProbes(t *testing.T, r *Runtime, p hookProbe, ds ...domain.HookDeclaration) {
	t.Helper()
	r.interactiveApprovals = true
	installRuntimeTestHooks(t, r, p, "/workspace", ds)
	for _, d := range ds {
		r.hooks.trust[d.Reference.Key()] = protocol.HookTrustSession
	}
}

func TestAsyncHookAdmissionAndShutdown(t *testing.T) {
	ctx := context.Background()
	j := &fakeJournal{}
	r, inv, _, _ := hookRuntimeFixture(t, j, 1)
	entered := make(chan error, 4)
	runner := hookProbe(func(ctx context.Context, id domain.HookRunIdentity, input domain.HookInput, budget time.Duration) domain.HookExecution {
		entered <- ctx.Err()
		<-ctx.Done()
		return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: domain.HookCancel, Code: domain.HookCancelled, Cancelled: true, CleanupConfirmed: true, Origin: "execution"}}
	})
	d := probeDeclaration(t, domain.HookPreToolUse, true)
	installProbes(t, r, runner, d, probeDeclaration(t, domain.HookPreCompact, true), probeDeclaration(t, domain.HookPreModelRequest, true))
	input, err := r.hookInput(runtimeTurnID, inv, "/workspace")
	requireNoError(t, err)
	dispatch := func() error {
		id, err := domain.GenerateInputID()
		requireNoError(t, err)
		target, err := domain.NewToolHookTarget(string(id), domain.HookPatch)
		requireNoError(t, err)
		return r.dispatchAsync(ctx, r.captureHookExecution(), target, input, nil)
	}
	for range 4 {
		requireNoError(t, dispatch())
		requireNoError(t, <-entered)
	}
	id, _ := domain.GenerateCompactionID()
	requireNoError(t, r.dispatchCompact(ctx, id, domain.ManualCompactionScope(), "", nil))
	index := uint32(0)
	r.observe(ctx, domain.HookObservation{Event: domain.HookPreModelRequest, TurnID: runtimeTurnID, Kind: "sampling", Attempt: 1, Sample: &index, RequestID: "logical", Model: "model", Provider: domain.ProviderOpenAI})
	if len(r.background.waiting) != 0 {
		t.Fatal("time-sensitive preflight queued behind running work")
	}
	for range 33 {
		requireNoError(t, dispatch())
	}
	if len(j.snapshot()) != 4 || len(r.background.waiting) != 32 || r.hookActivity(d.Reference).Code != domain.HookQueueFull {
		t.Fatal("queue admission exceeded bounds")
	}
	r.cancelHookWork(runtimeTurnID)
	requireNoError(t, r.quiesceHookWork())
	if r.hookWorkBusy() || len(j.snapshot()) != 8 || len(entered) != 0 {
		t.Fatal("cancelled queued work ran or cleanup incomplete")
	}
	// 纯异步匹配超限不影响前台，也不得运行部分前缀。
	var excess []domain.HookDeclaration
	for i := range domain.MaxHookMatches + 1 {
		ref := d.Reference
		ref.ID = fmt.Sprintf("async-%d", i)
		decl, err := domain.NewHookCommand(ref, d.Scope, d.Command)
		requireNoError(t, err)
		excess = append(excess, decl)
	}
	r, _, _, _ = hookRuntimeFixture(t, j, 1)
	installProbes(t, r, runner, excess...)
	if checks, err := r.captureHookExecution().snapshot.Match(domain.HookPreToolUse, domain.HookPatch); err != nil || len(checks) != 0 {
		t.Fatal("background limit changed foreground checks", err)
	}
	requireNoError(t, dispatch())
	if len(j.snapshot()) != 8 || r.hookWorkBusy() || r.hookActivity(excess[0].Reference).Code != domain.HookMatchLimit {
		t.Fatal("over-limit background group ran a prefix or lost its diagnostic")
	}
	excess[0] = probeDeclaration(t, domain.HookPreToolUse, false)
	mixed, err := domain.NewHookSnapshot(excess, nil)
	requireNoError(t, err)
	if checks, err := mixed.Match(domain.HookPreToolUse, domain.HookPatch); err != domain.HookMatchLimit || len(checks) != 0 {
		t.Fatal("mixed group split the match limit", err)
	}
	for _, invalid := range []*fakeJournal{{failAt: 1}, {omitReceiptAt: 1}} {
		r, _, _, _ = hookRuntimeFixture(t, invalid, 1)
		installProbes(t, r, runner, d)
		if dispatch() == nil || !r.executionBlocked.Load() || r.hookWorkBusy() || len(entered) != 0 {
			t.Fatal("failed admission started command")
		}
	}
	// 已接收启动记录，Sync 返回前取消。执行器必须得到取消信号，仍按原身份结清。
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	j = &fakeJournal{hook: func([]session.RecordDraft) { cancel() }}
	r, _, _, _ = hookRuntimeFixture(t, j, 1)
	installProbes(t, r, runner, probeDeclaration(t, domain.HookPreCompact, true))
	requireNoError(t, r.dispatchCompact(ctx, id, domain.ManualCompactionScope(), "", nil))
	if <-entered != context.Canceled {
		t.Error("pre-compact command launched after cancellation during admission")
	}
	requireNoError(t, r.quiesceHookWork())
	if r.hookWorkBusy() || countRewriteFact(t, j, session.EventHookRunFinished) != 1 {
		t.Fatal("cancelled pre-compact command left an open run")
	}
}

func TestUncertainHookCleanupClosesAdmission(t *testing.T) {
	ctx := context.Background()
	calls := 0
	uncertain := hookProbe(func(_ context.Context, id domain.HookRunIdentity, _ domain.HookInput, _ time.Duration) domain.HookExecution {
		calls++
		return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain, Origin: "execution"}}
	})
	// 前置观察的清理异常不能改写请求结果，也不能再启动后置观察。
	j := &fakeJournal{}
	r, _, requests := newStopRuntimeFixture(t, j)
	installProbes(t, r, uncertain, probeDeclaration(t, domain.HookPreModelRequest, false), probeDeclaration(t, domain.HookPostModelRequest, false))
	requireNoError(t, r.runFixtureTurn(ctx, runtimeInputs("read"), func(protocol.Event) {}))
	if calls != 1 || requests.Load() != 1 || r.executionBlocked.Load() || countRewriteFact(t, j, session.EventTurnCompleted) != 1 {
		t.Fatal("uncertain observer repeated a launch or changed the business outcome")
	}
	// 复用已有摘要不会启动生成，必须在交付许可前发现已排空的观察清理异常。
	loop, err := NewAgentLoop(r, DefaultAgentLoopConfig())
	requireNoError(t, err)
	owner := newAgentLoopRunState(ctx, loop)
	err = owner.handleResume(resumeRequest{permit: &ResumePermit{intent: HandoffBranch}})
	if err == nil || owner.resumePermit != nil || !owner.shouldExit() || !r.executionUnavailable() {
		t.Fatal("uncertain observer allowed the source to prepare another session")
	}
	// 已写入 started 的异步命令必须先落下唯一的 uncertain，再停止本实例接纳。
	j = &fakeJournal{}
	r, inv, _, _ := hookRuntimeFixture(t, j, 1)
	installProbes(t, r, uncertain, probeDeclaration(t, domain.HookPreToolUse, true))
	input, err := r.hookInput(runtimeTurnID, inv, "/workspace")
	requireNoError(t, err)
	target, err := domain.NewToolHookTarget(string(inv.InvocationID()), domain.HookPatch)
	requireNoError(t, err)
	requireNoError(t, r.dispatchAsync(ctx, r.captureHookExecution(), target, input, nil))
	if !r.hookWorkBusy() {
		t.Fatal("background hook was not admitted")
	}
	if err := r.settleHook(ctx, <-r.background.finished); err == nil || !r.executionBlocked.Load() || r.hookWorkBusy() || calls != 2 || countRewriteFact(t, j, session.EventHookRunFinished) != 1 {
		t.Fatal("uncertain background cleanup was not settled before closing admission")
	}
}

func TestHookObserversUseCommittedAttemptsAndLeaveJournalUntouched(t *testing.T) {
	ctx := context.Background()
	j := &fakeJournal{}
	r, _, requests := newStopRuntimeFixture(t, j)
	var mu sync.Mutex
	var observed []domain.HookObservation
	runner := hookProbe(func(_ context.Context, id domain.HookRunIdentity, input domain.HookInput, budget time.Duration) domain.HookExecution {
		var o domain.HookObservation
		encoded, err := input.Bytes()
		decoded, decodeErr := domain.DecodeHookInput(encoded)
		if err != nil || decodeErr != nil || json.Unmarshal(encoded, &o) != nil || !decoded.MatchesTarget(id.Target) ||
			budget > 1500*time.Millisecond || bytes.Contains(encoded, []byte("private prompt")) {
			t.Error("unsafe observation")
		}
		mu.Lock()
		observed = append(observed, o)
		mu.Unlock()
		return probeSuccess(id)
	})
	var checks []domain.HookDeclaration
	for _, event := range []domain.HookEvent{domain.HookPreModelRequest, domain.HookPostModelRequest, domain.HookStopFailure, domain.HookSessionEnd, domain.HookSubagentStart, domain.HookSubagentStop} {
		checks = append(checks, probeDeclaration(t, event, false))
	}
	installProbes(t, r, runner, checks...)
	r.ActivateHooks()
	requireNoError(t, r.runFixtureTurn(ctx, runtimeInputs("private prompt"), func(protocol.Event) {}))
	if requests.Load() != 1 || len(observed) != 2 || observed[0].RequestID != observed[1].RequestID || observed[1].Status != "completed" || observed[1].Usage == nil {
		t.Fatalf("wrong sampling pair: %+v", observed)
	}
	before := len(j.snapshot())
	a, _ := domain.GenerateThreadID()
	b, _ := domain.GenerateThreadID()
	pair := subagent.NewTree(r.threadID).Reserve(&subagent.Turn{}, r.threadID, time.Now(), subagent.Position{Ready: 1, Child: a}, subagent.Position{Ready: 2, Child: b})
	turn := observed[0].TurnID
	if !pair[0].Confirm(nil, subagent.ExecutionControl{}) || !pair[1].Confirm(nil, subagent.ExecutionControl{}) {
		t.Fatal("invalid admission")
	}
	var wg sync.WaitGroup
	for _, slot := range pair {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer slot.Release()
			run := agentRun{slot: slot, observeParent: r.observe, trace: session.AgentTrace{Origin: session.AgentOrigin{Parent: tool.ToolCallOrigin{TurnID: turn}, Link: domain.AgentLink{Child: slot.Child(), Role: domain.Explore}}}}
			stopped, cancel := context.WithCancel(ctx)
			cancel()
			run.observe(stopped, domain.HookSubagentStart, "")
			run.observe(ctx, domain.HookSubagentStart, "")
			run.observe(ctx, domain.HookSubagentStop, "cancelled")
		}()
	}
	wg.Wait()
	perChild := map[domain.ThreadID][]domain.HookObservation{}
	for _, o := range observed[2:] {
		if o.TurnID != turn || o.Filter() != "Explore" {
			t.Fatal("invalid observer scope")
		}
		perChild[o.Child] = append(perChild[o.Child], o)
	}
	for _, child := range []domain.ThreadID{a, b} {
		events := perChild[child]
		if len(events) != 2 || events[0].Event != domain.HookSubagentStart || events[0].Status != "" || events[1].Event != domain.HookSubagentStop || events[1].Status != "cancelled" {
			t.Fatal("subagent observations are not isolated")
		}
	}
	if !r.retireHooks("branch") || r.retireHooks("shutdown") {
		t.Fatal("shutdown replaced an accepted handoff reason")
	}
	requireNoError(t, r.closeHookOwner())
	requireNoError(t, r.closeHookOwner())
	if len(observed) != 7 || observed[6].Reason != "branch" || observed[6].TurnID != "" || len(j.snapshot()) != before || countRewriteFact(t, j, session.EventHookRunStarted) != 0 {
		t.Fatal("observer changed durable facts or retired twice")
	}
}

func TestIdleLoopSettlesBackgroundWithoutSampling(t *testing.T) {
	started, release, settled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	j := &fakeJournal{hook: func(d []session.RecordDraft) {
		if d[0].EventKind() == session.EventHookRunFinished {
			close(settled)
		}
	}}
	r, _, requests := newStopRuntimeFixture(t, j)
	installProbes(t, r, func(_ context.Context, id domain.HookRunIdentity, _ domain.HookInput, _ time.Duration) domain.HookExecution {
		close(started)
		<-release
		return probeSuccess(id)
	}, probeDeclaration(t, domain.HookUserPromptSubmit, true))
	loop, err := NewAgentLoop(r, DefaultAgentLoopConfig())
	requireNoError(t, err)
	done := startAgentLoop(t, loop)
	submitLoopCommand(t, loop, "async", "hello")
	<-started
	receiveTurnEvent(t, loop.Outputs(), "async", protocol.EventTurnCompleted)
	close(release)
	select {
	case <-settled:
	case <-time.After(3 * time.Second):
		t.Fatal("idle loop did not settle background work")
	}
	requireNoError(t, loop.CloseInput(context.Background()))
	requireNoError(t, <-done)
	if requests.Load() != 1 || r.hookWorkBusy() || countRewriteFact(t, j, session.EventHookRunFinished) != 1 {
		t.Fatal("background completion triggered a new turn or failed to release slot")
	}
}

func TestReadyHookFeedbackUsesAdmissionOrderAndWholeBlocks(t *testing.T) {
	r, _, _, _ := hookRuntimeFixture(t, &fakeJournal{}, 1)
	d := probeDeclaration(t, domain.HookUserPromptSubmit, true)
	d.Reference.Feedback = domain.HookFeedbackModel
	d, err := domain.NewHookCommand(d.Reference, d.Scope, d.Command)
	requireNoError(t, err)
	activation, err := r.hookActivation()
	requireNoError(t, err)
	for i := 20; i > 0; i-- {
		key, _ := domain.GenerateInputID()
		target, _ := domain.NewUserPromptSubmitHookTarget(domain.PromptSubmitTarget{InputID: key, TurnID: runtimeTurnID})
		id, err := domain.NewIndependentHookIdentity(target, d.Reference, activation, 0)
		requireNoError(t, err)
		job := &hookJob{id: id, turn: runtimeTurnID, declaration: d, sequence: uint64(i)}
		execution := probeSuccess(id)
		execution.Feedback, err = domain.NewHookFeedbackCandidate(fmt.Sprintf("%04096d", i))
		requireNoError(t, err)
		requireNoError(t, r.settleHook(context.Background(), hookCompletion{job, execution}))
	}
	items := r.readyHookFeedback()
	if len(items) != 3 || items[0].Sequence >= items[1].Sequence || r.background.bytes > 64<<10 || len(r.background.ready) >= 20 {
		t.Fatal("wrong delivery window")
	}
	r.resolveHookFeedback(items, true)
	if next := r.readyHookFeedback(); len(next) == 0 || next[0].Sequence <= items[2].Sequence {
		t.Fatal("delivery lost suffix or recycled prefix")
	}
	r.dropHookFeedback(d.Reference, false)
	if r.background.bytes != 0 || len(r.readyHookFeedback()) != 0 {
		t.Fatal("revoked feedback survived")
	}
}

func TestObserverFailureClassAndCancellation(t *testing.T) {
	for _, kind := range []string{"stream_error", "provider_error", "local_error", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			conversation := &fakeConversation{stream: func(context.Context, provider.TurnInput) (<-chan provider.StreamEvent, error) {
				events := make(chan provider.StreamEvent, 1)
				if kind != "stream_error" {
					code := fault.CodeStreamProtocol
					if kind == "provider_error" {
						code = fault.CodeProviderRequest
					}
					event, err := provider.NewFailedStreamEvent(fault.New(code, "private response"))
					requireNoError(t, err)
					events <- event
				}
				close(events)
				return events, nil
			}}
			j := &fakeJournal{}
			r := newTestRuntime(t, conversation, j)
			ds := []domain.HookDeclaration{probeDeclaration(t, domain.HookPostModelRequest, false), probeDeclaration(t, domain.HookStopFailure, false)}
			if kind == "cancelled" {
				ds = append(ds, probeDeclaration(t, domain.HookPreModelRequest, false))
			}
			var post, failure domain.HookObservation
			installProbes(t, r, func(cmd context.Context, id domain.HookRunIdentity, input domain.HookInput, _ time.Duration) domain.HookExecution {
				data, err := input.Bytes()
				requireNoError(t, err)
				if bytes.Contains(data, []byte("private response")) || cmd.Err() != nil {
					t.Fatal("unsafe failure observation")
				}
				switch id.Event {
				case domain.HookPreModelRequest:
					cancel()
				case domain.HookPostModelRequest:
					requireNoError(t, json.Unmarshal(data, &post))
				case domain.HookStopFailure:
					requireNoError(t, json.Unmarshal(data, &failure))
				}
				return probeSuccess(id)
			}, ds...)
			if err := r.runFixtureTurn(ctx, runtimeInputs("task"), func(protocol.Event) {}); err == nil || post.Usage != nil || post.Sent == nil {
				t.Fatal("missing failed attempt")
			}
			if kind == "cancelled" {
				if post.Status != "cancelled" || *post.Sent || conversation.calls.Load() != 0 {
					t.Fatal("request sent after cancellation")
				}
			} else if post.ErrorType != kind || !*post.Sent || conversation.calls.Load() != 1 {
				t.Fatal("request failure misclassified", post)
			}
			remote := kind == "provider_error" || kind == "stream_error"
			if remote != (failure.RequestID != "") || remote && (failure.RequestID != post.RequestID || failure.ErrorType != kind) || countRewriteFact(t, j, session.EventTurnFailed) != 1 {
				t.Fatal("incorrect failure ownership")
			}
		})
	}
}

func TestManualSummaryRunsTimedChecksOnlyAtCommitBoundaries(t *testing.T) {
	ctx := context.Background()
	j := &fakeJournal{}
	conversation := newCompactionConversation()
	r := newTestRuntime(t, conversation, j)
	var ds []domain.HookDeclaration
	for _, e := range []domain.HookEvent{domain.HookPreCompact, domain.HookPostCompact, domain.HookSessionStart, domain.HookPreModelRequest, domain.HookPostModelRequest} {
		ds = append(ds, probeDeclaration(t, e, !e.Observer()))
	}
	checks := make(chan domain.HookEvent, 5)
	installProbes(t, r, func(_ context.Context, id domain.HookRunIdentity, input domain.HookInput, budget time.Duration) domain.HookExecution {
		if input.TurnID != "" || !input.MatchesTarget(id.Target) {
			t.Error("manual summary invented turn or target")
		}
		if id.Event == domain.HookPostModelRequest && !conversation.installed.Load() {
			t.Error("premature usage")
		}
		checks <- id.Event
		return probeSuccess(id)
	}, ds...)
	admission, code := r.preflightCompactionFor(r.profile, "")
	if code != "" {
		t.Fatal(code)
	}
	id, _ := domain.GenerateCompactionID()
	requireNoError(t, r.runTestCompaction(ctx, id, admission, func(protocol.Event) {}))
	requireNoError(t, r.quiesceHookWork())
	close(checks)
	seen := map[domain.HookEvent]bool{}
	for e := range checks {
		seen[e] = true
	}
	if len(seen) != len(ds) || conversation.generated.Load() != 1 {
		t.Fatal("missing summary lifecycle checks", seen)
	}
	batches := j.snapshot()
	if len(batches) != 8 || batches[0][0].EventKind() != session.EventCompactionStarted || batches[1][0].EventKind() != session.EventHookRunStarted || batches[2][0].EventKind() != session.EventCompactionCompleted {
		t.Fatal("unexpected compaction admission order")
	}
}

func TestStopPreflightRunsBeforeTrust(t *testing.T) {
	j := &fakeJournal{}
	r, _, _ := newStopRuntimeFixture(t, j)
	runner := &fakeHookRunner{preflight: domain.HookSandboxUnavailable}
	r.hooks.runner = runner
	reviews := 0
	err := r.runFixtureTurn(context.Background(), runtimeInputs("task"), hookTrustEmitter(t, r, protocol.HookTrustSession, &reviews))
	if err == nil || errors.Is(err, context.Canceled) || reviews != 0 || runner.runs != 0 || runner.preflights != 1 || countRewriteFact(t, j, session.EventTurnStopHookDecided) != 1 {
		t.Fatal("unavailable Stop reached trust or execution", err)
	}
}
