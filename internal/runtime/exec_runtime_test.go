package runtime

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type fixedExecComponents struct {
	candidate      tool.ExecCandidate
	calls          int
	onExecute      func(context.Context)
	onObserve      func(tool.ExecObserver)
	onProgress     func(func(tool.ExecProgress))
	resultOverride func(tool.ExecCandidate) tool.InvocationResult
}

func (components *fixedExecComponents) Prepare(tool.ExecInvocation) (tool.ExecCandidate, error) {
	return components.candidate, nil
}
func (components *fixedExecComponents) Execute(ctx context.Context, candidate tool.ExecCandidate, observer tool.ExecObserver) tool.InvocationResult {
	components.calls++
	if components.onObserve != nil {
		components.onObserve(observer)
	}
	if components.onExecute != nil {
		components.onExecute(ctx)
	}
	if components.onProgress != nil {
		components.onProgress(observer.Progress)
	}
	if components.resultOverride != nil {
		return components.resultOverride(candidate)
	}
	metadata, _ := tool.NewExecResultMetadata(candidate.Invocation().Input().Workdir(), 0, true, 0, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
	preview, _ := tool.NewModelPreview("completed")
	result, _ := tool.NewExecInvocationResult(candidate.Invocation(), tool.ResultSuccess, "ok", preview, metadata)
	return result
}

func runtimeExecFixture(t *testing.T, journal Journal) (*Runtime, tool.Invocation, *fixedExecComponents) {
	t.Helper()
	input, _ := tool.NewExecInput("printf hello", "", 1000)
	call, _ := tool.NewExecReadyCall("call-exec", input)
	id, _ := tool.ParseInvocationID("018f1d8a-7b5c-7def-8abc-456789abcdef")
	invocation, _ := tool.NewInvocation(id, call)
	exec, _ := invocation.Exec()
	shell, _ := tool.NewShellProfile("sh", "/bin/sh")
	environment, _ := tool.NewEnvironmentPolicy("minimal", []string{"PATH"})
	sandbox, _ := tool.NewSandboxProfile("workspace", false, true)
	candidate, err := tool.NewExecCandidate(exec, shell, environment, sandbox)
	requireNoError(t, err)
	components := &fixedExecComponents{candidate: candidate}
	runtime := &Runtime{journal: journal, sessionID: runtimeSessionID, threadID: runtimeThreadID, tools: tool.Components{PrepareExec: components, Exec: components}, newApprovalRequestID: tool.GenerateApprovalRequestID, interactiveApprovals: true}
	return runtime, invocation, components
}

func execApprovalEmitter(t *testing.T, runtime *Runtime, decision tool.ApprovalDecision, events *[]protocol.Event) Emitter {
	t.Helper()
	return func(event protocol.Event) {
		*events = append(*events, event)
		if event.Kind != protocol.EventToolApprovalRequested {
			return
		}
		payload, err := protocol.DecodeToolApprovalRequested(event)
		requireNoError(t, err)
		requestID, _ := tool.ParseApprovalRequestID(payload.RequestID)
		invocationID, _ := tool.ParseInvocationID(payload.InvocationID)
		response, err := tool.NewApprovalResponse(requestID, runtimeTurnID, invocationID, tool.CandidateFingerprint(payload.Fingerprint), decision, "")
		requireNoError(t, err)
		for _, invalid := range []struct {
			request     tool.ApprovalRequestID
			fingerprint tool.CandidateFingerprint
			decision    tool.ApprovalDecision
		}{
			{requestID, tool.NewCandidateFingerprint([]byte("stale candidate")), decision},
			{tool.ApprovalRequestID("018f1d8a-7b5c-7def-8123-456789abcdee"), tool.CandidateFingerprint(payload.Fingerprint), decision},
			{requestID, tool.CandidateFingerprint(payload.Fingerprint), tool.ApprovalAllowSession},
		} {
			stale, err := tool.NewApprovalResponse(invalid.request, runtimeTurnID, invocationID, invalid.fingerprint, invalid.decision, "")
			requireNoError(t, err)
			if runtime.ResolveToolApproval(stale) == nil {
				t.Fatal("stale or session-wide Exec approval accepted")
			}
		}
		if err := runtime.ResolveToolApproval(response); err != nil {
			t.Fatal(err)
		}
		if err := runtime.ResolveToolApproval(response); err == nil {
			t.Fatal("duplicate Exec approval accepted")
		}
	}
}

type execAdmissionCancelJournal struct {
	fakeJournal
	cancel   context.CancelFunc
	accepted bool
}

func (journal *execAdmissionCancelJournal) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	if len(drafts) == 1 && drafts[0].EventKind() == session.EventToolExecutionStarted {
		journal.cancel()
		if !journal.accepted {
			return nil, context.Canceled
		}
	}
	return journal.fakeJournal.AppendBatch(ctx, drafts)
}

func TestExecAdmissionCancellationLinearization(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		journal := &execAdmissionCancelJournal{cancel: cancel, accepted: accepted}
		runtime, invocation, executor := runtimeExecFixture(t, journal)
		var events []protocol.Event
		result, _, err := executeExecActivityTest(t, runtime, ctx, execApprovalEmitter(t, runtime, tool.ApprovalAllowOnce, &events), runtimeTurnID, invocation)
		cancel()
		if err != nil || runtime.executionBlocked.Load() {
			t.Fatalf("known cancellation poisoned execution: %v", err)
		}
		if accepted {
			if executor.calls != 1 {
				t.Fatal("accepted Exec was not invoked exactly once")
			}
		} else if executor.calls != 0 || result.Status() != tool.ResultCancelled || result.Code() != "cancelled_before_execution" {
			t.Fatal("unaccepted Exec created side effects")
		}
	}
}

func TestAcceptedExecApprovalSurvivesCancellationBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	journal := &fakeJournal{}
	runtime, invocation, executor := runtimeExecFixture(t, journal)
	var events []protocol.Event
	approve := execApprovalEmitter(t, runtime, tool.ApprovalAllowOnce, &events)
	result, _, err := executeExecActivityTest(t, runtime, ctx, func(event protocol.Event) {
		approve(event)
		if event.Kind == protocol.EventToolApprovalRequested {
			cancel()
		}
	}, runtimeTurnID, invocation)
	if err != nil || executor.calls != 0 || result.Code() != "cancelled_before_execution" {
		t.Fatalf("accepted approval and execution cancellation were conflated: %v, %v", result.Code(), err)
	}
	batches := journal.snapshot()
	if len(batches) != 2 || len(batches[0]) != 1 || len(batches[1]) != 1 || batches[1][0].EventKind() != session.EventToolCallResult {
		t.Fatal("expected one approval fact and one result without execution started")
	}
	draft := batches[0][0]
	fact, err := session.DecodeToolApprovalDecidedPayload(session.Record{EventKind: draft.EventKind(), Payload: draft.PayloadBytes()})
	if err != nil || fact.Outcome != tool.ApprovalOutcomeAllowOnce || fact.Source != session.ApprovalSourceInteractive {
		t.Fatalf("accepted interactive approval was rewritten: %v, %v", fact, err)
	}
}

func TestExecProgressCallbacksAreSerializedAndClosedAtReturn(t *testing.T) {
	_, _, executor := runtimeExecFixture(t, &fakeJournal{})
	var callback func(tool.ExecProgress)
	executor.onProgress = func(submit func(tool.ExecProgress)) {
		callback = submit
		var writers sync.WaitGroup
		for index := 0; index < 8; index++ {
			writers.Add(1)
			go func() {
				defer writers.Done()
				for update := 0; update < 100; update++ {
					progress, err := tool.NewExecProgress(1, 1, 0, 0, 0, "x", false)
					if err != nil {
						t.Error(err)
						return
					}
					submit(progress)
				}
			}()
		}
		writers.Wait()
	}
	count := 0
	result := executeWithProgress(context.Background(), executor, executor.candidate, &commandWork{slot: &commandSlot{}}, func(progress tool.ExecProgress) {
		// 非原子计数也必须通过race测试，因为只有当前owner可以调用此投影。
		count++
		if progress.Recent() != "x" {
			t.Error("progress snapshot changed")
		}
	})
	if count == 0 || result.Status() != tool.ResultSuccess {
		t.Fatal("final progress was not delivered")
	}
	before := count
	late, _ := tool.NewExecProgress(2, 2, 0, 0, 0, "late", false)
	callback(late)
	if count != before {
		t.Fatal("late progress escaped after completion")
	}
}

func TestForegroundCancellationWhileProgressBlocked(t *testing.T) {
	_, _, executor := runtimeExecFixture(t, &fakeJournal{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled := make(chan struct{})
	executor.onObserve = func(o tool.ExecObserver) {
		o.Progress(tool.ExecProgress{})
	}
	executor.onExecute = func(run context.Context) {
		<-run.Done()
		close(cancelled)
	}
	w := &commandWork{slot: &commandSlot{activation: "mount"}, target: protocol.ShellTarget{Started: 1}}
	executeWithProgress(ctx, executor, executor.candidate, w, func(tool.ExecProgress) {
		cancel()
		select {
		case <-cancelled:
		case <-time.After(2 * time.Second):
			t.Error("executor cancellation depended on returning the progress frame")
		}
	})
}

func TestBackgroundExecOwnershipAndRewrite(t *testing.T) {
	for _, mode := range []string{"exit-first", "stop", "sync", "install", "uncertain"} {
		t.Run(mode, func(t *testing.T) {
			j := &fakeJournal{}
			_, original, _ := runtimeExecFixture(t, j)
			r := newTestRuntime(t, &fakeConversation{}, j)
			r.interactiveApprovals = true
			input, err := domain.NewHookExecInput("printf "+strings.Repeat("a", 4500), "subdir", 5000)
			requireNoError(t, err)
			_, tg, _, _, _, prepare, execute := prepareRewriteRuntime(t, r, original, input, false)
			s := &r.commands
			s.activation, s.wake = "mount", make(chan struct{}, 1)
			executor := r.tools.Exec.(*fixedExecComponents)
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			if mode == "uncertain" {
				executor.resultOverride = func(c tool.ExecCandidate) tool.InvocationResult {
					return tool.NewExecErrorResult(c.Invocation(), tool.ResultOutcomeUncertain, "process_cleanup_uncertain", "Cleanup failed")
				}
			}
			executor.onObserve = func(o tool.ExecObserver) {
				o.Ready(time.Now().Add(5 * time.Second))
				s.mu.Lock()
				w := s.current
				if w == nil {
					s.mu.Unlock()
					t.Error("rewrite blocked eligible command")
					return
				}
				at := w.offerAt
				scheduled, early := w.advanceOffer(at.Add(-time.Nanosecond), true)
				_, offered := w.advanceOffer(at, true)
				s.mu.Unlock()
				old := w.target
				old.Activation = "stale"
				cancelled := make(chan struct{})
				close(cancelled)
				if !scheduled || early || !offered || s.control(old, false, nil) || w.controllable(w.deadline) || s.control(w.target, false, cancelled) {
					t.Error("wrong offer or target accepted")
				}
				if mode == "exit-first" {
					o.Draining()
					if s.control(w.target, false, nil) {
						t.Error("draining command accepted")
					}
					return
				}
				if !s.control(w.target, false, nil) || s.control(w.target, false, nil) {
					t.Error("handoff count")
					return
				}
				<-release
			}
			result, _, err := tg.executeExclusiveCall(t.Context(), postApprovalEmitter(t, r, original, protocol.HookTrustSession, tool.ApprovalAllowOnce), runtimeTurnID, original)
			requireNoError(t, err)
			text := result.Preview().Text()
			if prepare() != 1 || execute() != 1 || len(text) <= 4096 || tg.resultBudget.TurnUsed() != len(text) || countRewriteFact(t, j, session.EventToolCallResult) != 1 {
				t.Fatal("incorrect execution, receipt or charge", result.Code(), len(text), tg.resultBudget.TurnUsed())
			}
			if mode == "exit-first" {
				if result.Status() != tool.ResultSuccess || s.busy() {
					t.Fatal("exit lost")
				}
				return
			}
			if result.Status() != tool.ResultBackgrounded || !strings.HasSuffix(text, tool.BackgroundReceipt) {
				t.Fatal("receipt lost")
			}
			w := s.current
			s.pair(tg.ordered[0].resultSequence)
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			requireNoError(t, r.collectCommand(cancelled, true))
			s.cancelTurn("other-turn")
			if !s.busy() || w.stopping || w.waiting {
				t.Fatal("later turn cancelled command")
			}
			if mode == "stop" && (!s.control(w.target, true, nil) || s.control(w.target, true, nil)) {
				t.Fatal("stop not unique")
			}
			unblock()
			<-w.done
			if s.control(w.target, true, nil) || s.uncertain.Load() != (mode == "uncertain") {
				t.Fatal("lost terminal state")
			}
			if mode == "sync" {
				j.failAt = j.calls + 1
			}
			if mode == "install" {
				r.toolHistory = failedResultObserver{}
			}
			err = r.collectCommand(t.Context(), false)
			if (err == nil) != (mode == "stop") || r.executionBlocked.Load() != (err != nil) {
				t.Fatal("settlement failure not isolated", err)
			}
			writes := j.calls
			_ = r.closeCommand(t.Context())
			if j.calls != writes || countRewriteFact(t, j, session.EventBackgroundExecFinished) != map[bool]int{true: 0, false: 1}[mode == "sync"] || tg.resultBudget.TurnUsed() != len(text) {
				t.Fatal("retried settlement or double charged")
			}
		})
	}
}

func TestCommandHandoffHookEligibility(t *testing.T) {
	var call toolExecutionCall
	for _, check := range []struct {
		event          domain.HookEvent
		scope          domain.HookMatcher
		async, allowed bool
	}{
		{domain.HookPostToolUse, domain.HookMatchPatch, false, true},
		{domain.HookPostToolUse, domain.HookMatchExec, false, false},
		{domain.HookPostToolUseFailure, domain.HookMatchExec, true, false},
	} {
		d, err := domain.NewHookDeclaration(domain.HookSourceUser, check.event, domain.HookFeedbackNone, domain.HookDigest(nil), "check", check.scope, "true", 5)
		requireNoError(t, err)
		d.Reference.Async = check.async
		d, err = domain.NewHookCommand(d.Reference, d.Scope, "true")
		requireNoError(t, err)
		call.hookConfig.snapshot, err = domain.NewHookSnapshot([]domain.HookDeclaration{d}, nil)
		requireNoError(t, err)
		if call.canHandoff() != check.allowed {
			t.Fatal("incorrect post hook eligibility", check)
		}
	}
	call.hookConfig = hookExecutionConfig{}
	call.pre = &session.ReplayedHookGate{Plan: domain.HookPlan{Hooks: []domain.HookReference{{Feedback: domain.HookFeedbackModel}}}}
	if call.canHandoff() {
		t.Fatal("empty feedback lost model obligation")
	}
}

type completeCommandRead struct{}

func (completeCommandRead) Execute(_ context.Context, inv tool.ReadInvocation) tool.ReadExecution {
	result := tool.RenderReadSuccess(inv, "README.md", []string{"data"}, 1)
	evidence, _ := tool.NewFileBaseEvidence(tool.NewContentDigest([]byte("data")), 4, 0644, 1, 2)
	obs, _ := tool.NewCompleteReadObservation(result, evidence)
	read, _ := tool.NewReadExecution(result, obs)
	return read
}

func TestCommandOverlappingReadNeverEnablesOverwrite(t *testing.T) {
	j := &fakeJournal{}
	r, inv, exec := runtimeExecFixture(t, j)
	r.tools.Read = completeCommandRead{}
	r.commands.activation = "mount"
	reads := testRuntimeInvocations(t, 4)
	step := func(calls ...tool.Invocation) *toolGroup {
		g := &toolGroup{session: r}
		var events []protocol.Event
		_, err := executeReadyFixtureCalls(t, g, t.Context(), runtimeTurnID, calls, execApprovalEmitter(t, r, tool.ApprovalAllowOnce, &events))
		requireNoError(t, err)
		return g
	}
	complete := func() bool { return r.readObservations.lookup("README.md").Kind() == tool.ReadObservationComplete }
	step(reads[0]).activate()
	if !complete() {
		t.Fatal("fixture has no prior read")
	}
	exec.onObserve = func(tool.ExecObserver) {
		if r.commands.current != nil || complete() {
			t.Error("middle command offered or stale read retained")
		}
	}
	step(reads[1], inv, reads[2]).activate()
	if !complete() {
		t.Fatal("read after foreground exit lost")
	}
	r.commands.current = &commandWork{accepted: true}
	r.readObservations.clear()
	g := step(reads[3])
	r.commands.current = nil
	g.activate()
	if complete() {
		t.Fatal("overlapping read authorized overwrite")
	}
}
