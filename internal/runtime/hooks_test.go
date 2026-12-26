package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type fakeHookRunner struct {
	runs, preflights int
	preflight        domain.HookCode
	status           domain.HookOutcome
	code             domain.HookCode
	onRun            func(context.Context, domain.HookRunIdentity) domain.HookRunResult
	timeouts         []time.Duration
}

func (f *fakeHookRunner) Preflight(context.Context) domain.HookCode {
	f.preflights++
	if f.preflight != "" {
		return f.preflight
	}
	return domain.HookOK
}
func (f *fakeHookRunner) Run(ctx context.Context, id domain.HookRunIdentity, _ domain.HookDeclaration, _ domain.HookInput, timeout time.Duration) domain.HookExecution {
	f.runs++
	f.timeouts = append(f.timeouts, timeout)
	if f.onRun != nil {
		return domain.HookExecution{Result: f.onRun(ctx, id)}
	}
	status, code := f.status, f.code
	if status == "" {
		status, code = domain.HookContinue, domain.HookOK
	}
	r := domain.HookRunResult{Identity: id, Status: status, Code: code, CleanupConfirmed: true, Origin: "execution", ExitKnown: true}
	if status == domain.HookBlock {
		r.ExitCode = 2
	}
	return domain.HookExecution{Result: r}
}
func installRuntimeTestHooks(t *testing.T, runtime *Runtime, runner HookRunner, cwd string, declarations []domain.HookDeclaration) {
	t.Helper()
	snapshot, err := domain.NewHookSnapshot(declarations, nil)
	requireNoError(t, err)
	requireNoError(t, runtime.InstallHooks(snapshot, runner, cwd, domain.HookOK))
}

func hookRuntimeFixture(t *testing.T, journal Journal, count int) (*Runtime, tool.Invocation, *fakeHookRunner, []domain.HookDeclaration) {
	t.Helper()
	r := newTestRuntime(t, &fakeConversation{}, journal)
	r.interactiveApprovals = true
	inv, _ := runtimePatchInvocation(t)
	var declarations []domain.HookDeclaration
	for i := range count {
		d, err := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackNone, strings.Repeat("a", 64), "check-"+string(rune('a'+i)), 7, "cat >/dev/null; printf '{}'", 5)
		requireNoError(t, err)
		declarations = append(declarations, d)
	}
	runner := &fakeHookRunner{}
	installRuntimeTestHooks(t, r, runner, "/workspace", declarations)
	return r, inv, runner, declarations
}
func hookTrustEmitter(t *testing.T, r *Runtime, decision protocol.HookTrustDecision, count *int) Emitter {
	t.Helper()
	return func(e protocol.Event) {
		if e.Kind != protocol.EventHookTrustRequested {
			return
		}
		if count != nil {
			*count++
		}
		p, err := protocol.DecodeHookTrustRequested(e)
		requireNoError(t, err)
		response, err := protocol.NewHookTrustResponse(r.sessionID, r.threadID, e.TurnID, p, decision)
		requireNoError(t, err)
		requireNoError(t, r.ResolveHookTrust(response))
		if err := r.ResolveHookTrust(response); err == nil {
			t.Fatal("duplicate response accepted")
		}
	}
}
func TestHookGateKeepsTrustSeparateAndCachesDurableDenial(t *testing.T) {
	journal := &fakeJournal{}
	r, inv, runner, ds := hookRuntimeFixture(t, journal, 2)
	tg := &toolGroup{session: r}
	seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
	requests := 0
	runner.status, runner.code = domain.HookBlock, domain.HookDenied
	result, blocked, err := tg.checkToolHooks(context.Background(), hookTrustEmitter(t, r, protocol.HookTrustSession, &requests), runtimeTurnID, inv)
	if err != nil || !blocked || result.Code() != string(domain.HookDenied) || result.Status() != tool.ResultDenied || runner.runs != 1 || requests != 1 {
		t.Fatalf("gate failed: %v %v %s", err, blocked, result.Code())
	}
	if result.Preview().Text() != "Hook project:check-a stopped fs.patch: hook_denied. Detailed hook output was not recorded." {
		t.Fatal("unexpected blocker preview")
	}
	batches := journal.snapshot()
	last := batches[len(batches)-1]
	if len(last) != 3 || last[0].EventKind() != session.EventHookExecutionFinished || last[1].EventKind() != session.EventToolHookGateDecided || last[2].EventKind() != session.EventToolCallResult {
		t.Fatal("non-atomic denial")
	}
	before := len(batches)
	again, _, err := tg.checkToolHooks(context.Background(), hookTrustEmitter(t, r, protocol.HookTrustSession, &requests), runtimeTurnID, inv)
	if err != nil || again.Preview().Text() != result.Preview().Text() || runner.runs != 1 || len(journal.snapshot()) != before {
		t.Fatal("durable denial reran")
	}
	entries := r.HookEntries()
	if entries[0].State != "trusted" || entries[1].State != "untrusted" {
		t.Fatal("trust broadened")
	}
	if entries[0].Activity.Phase != "blocked" || entries[0].Activity.RunID == "" || entries[1].Activity.Phase != "" {
		t.Fatal("latest run did not distinguish the blocking check from its unexecuted suffix")
	}
	target := protocol.HookControl{Expected: r.hookView().Version, Action: protocol.HookReset, Reference: ds[0].Reference}
	if !r.applyHookChange(target, nil) || r.HookEntries()[0].State != "untrusted" {
		t.Fatal("reset failed")
	}
	r.active.Store(true)
	target.Expected = r.hookView().Version
	if r.applyHookChange(target, nil) {
		t.Fatal("active reset accepted")
	}
	r.active.Store(false)
}
func TestHookGateContinueStillRequiresOrdinaryApproval(t *testing.T) {
	for _, allow := range []bool{true, false} {
		t.Run(map[bool]string{true: "allow", false: "deny"}[allow], func(t *testing.T) {
			journal := &fakeJournal{}
			r, inv, runner, _ := hookRuntimeFixture(t, journal, 2)
			r.newInvocationID = func() (tool.InvocationID, error) { return inv.InvocationID(), nil }
			ready, err := inv.ReadyCall()
			requireNoError(t, err)
			generating, collected := patchDraftEvents(t)
			first := fixedStream(generating, collected, completedProviderEventWithSample(t, newPreparedSampleWithReady(t, ready)))
			conv := r.conversation.(*fakeConversation)
			var before int
			conv.stream = func(ctx context.Context, input provider.TurnInput) (<-chan provider.StreamEvent, error) {
				if conv.calls.Load() == 1 {
					before = len(journal.snapshot())
					return first(ctx, input)
				}
				return fixedStream(completedProviderEventWithSample(t, newPreparedSample(t, func() {})))(ctx, input)
			}
			_, candidate := runtimePatchInvocation(t)
			preparer := &fixedPatchPreparer{candidate: candidate}
			executor := &fixedPatchExecutor{}
			r.tools.PreparePatch, r.tools.Patch = preparer, executor
			trust := hookTrustEmitter(t, r, protocol.HookTrustSession, nil)
			var stages []protocol.PatchDraftStage
			var committed, approvalRequested bool
			decision := tool.ApprovalDeny
			if allow {
				decision = tool.ApprovalAllowOnce
			}
			emit := func(e protocol.Event) {
				// emit 同步阻塞流消费。在首个可读片段和收齐两个位置检查实际副作用。
				switch e.Kind {
				case protocol.EventPatchDraftUpdated:
					p, err := protocol.DecodePatchDraftUpdated(e)
					requireNoError(t, err)
					if committed || approvalRequested || runner.preflights != 0 || runner.runs != 0 || preparer.calls != 0 || executor.calls != 0 || len(journal.snapshot()) != before {
						t.Fatal("patch draft crossed the tool admission boundary")
					}
					stages = append(stages, p.Stage)
				case protocol.EventTranscriptCommitted:
					p, _ := protocol.DecodeTranscriptCommitted(e)
					committed = p.Origin == protocol.TranscriptCommitSample
				case protocol.EventToolReady, protocol.EventHookTrustRequested:
					if !committed {
						t.Fatal("tool activity preceded sample commit")
					}
				}
				trust(e)
				if e.Kind == protocol.EventToolApprovalRequested {
					approvalRequested = true
					p, _ := protocol.DecodeToolApprovalRequested(e)
					id, _ := tool.ParseApprovalRequestID(p.RequestID)
					response, _ := tool.NewApprovalResponse(id, runtimeTurnID, inv.InvocationID(), tool.CandidateFingerprint(p.Fingerprint), decision, "")
					requireNoError(t, r.ResolveToolApproval(response))
				}
			}
			err = r.runFixtureTurn(t.Context(), runtimeInputs("patch"), emit)
			if err != nil || runner.runs != 2 || preparer.calls != 1 || len(conv.results) != 1 || !approvalRequested {
				t.Fatal("gate did not continue through ordinary approval", err)
			}
			if len(stages) != 2 || stages[0] != protocol.PatchDraftGenerating || stages[1] != protocol.PatchDraftCollected {
				t.Fatal("missing pre-commit patch preview", stages)
			}
			result := conv.results[0]
			if allow && (executor.calls != 1 || result.Status() != tool.ResultSuccess) {
				t.Fatal("approved tool not executed")
			}
			if !allow && (executor.calls != 0 || result.Status() != tool.ResultDenied) {
				t.Fatal("hook trust authorized tool")
			}
			kinds := journal.snapshot()
			gate, approval := -1, -1
			for i, batch := range kinds {
				for _, d := range batch {
					if d.EventKind() == session.EventToolHookGateDecided {
						gate = i
					}
					if d.EventKind() == session.EventToolApprovalDecided {
						approval = i
					}
				}
			}
			if gate < 0 || approval <= gate {
				t.Fatal("approval preceded gate")
			}
		})
	}
}

type hookFaultJournal struct {
	fakeJournal
	kind    session.EventKind
	cancel  context.CancelFunc
	after   bool
	failure error
}

func (j *hookFaultJournal) AppendBatch(ctx context.Context, ds []session.RecordDraft) ([]session.Record, error) {
	match := false
	for _, d := range ds {
		match = match || d.EventKind() == j.kind
	}
	if match && !j.after {
		if j.cancel != nil {
			j.cancel()
		}
		if j.failure != nil {
			return nil, j.failure
		}
	}
	records, err := j.fakeJournal.AppendBatch(ctx, ds)
	if match && j.after {
		if j.cancel != nil {
			j.cancel()
		}
		if j.failure != nil {
			return records, j.failure
		}
	}
	return records, err
}

func requireNoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestHookReviewSeparatesDelegationFromTrust(t *testing.T) {
	r := newTestRuntime(t, newControlledConversation(), &fakeJournal{})
	runner := &fakeHookRunner{}
	d, err := domain.NewHookDeclaration(domain.HookSourceUser, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "files", 3, "true", 5)
	requireNoError(t, err)
	d.Delegatable = true
	for _, matcher := range []domain.HookMatcher{5, 7} {
		other, err := domain.NewHookDeclaration(domain.HookSourceUser, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "mixed", matcher, "true", 5)
		requireNoError(t, err)
		other.Delegatable = true
		if other.Validate() == nil {
			t.Fatal("accepted a command-capable delegate")
		}
	}
	installRuntimeTestHooks(t, r, runner, "/workspace", []domain.HookDeclaration{d})
	control := func(action protocol.HookAction) protocol.HookControl {
		return protocol.HookControl{Action: action, Expected: r.hookView().Version, Reference: d.Reference}
	}
	apply := func(action protocol.HookAction, want bool) {
		t.Helper()
		if ok := r.applyHookChange(control(action), nil); ok != want {
			t.Fatalf("%s returned %t", action, ok)
		}
	}
	stale := control(protocol.HookReviewTrust)
	apply(protocol.HookDelegate, false)
	apply(protocol.HookReviewDeny, true)
	apply(protocol.HookReviewTrust, false)
	apply(protocol.HookReset, true)
	apply(protocol.HookReviewTrust, true)
	apply(protocol.HookDelegate, true)
	if !r.hookDelegated(d.Reference) {
		t.Fatal("delegation not applied")
	}
	apply(protocol.HookRevoke, true)
	if !r.hookTrusted(d) || r.hookDelegated(d.Reference) {
		t.Fatal("revocation changed trust or left delegation")
	}
	apply(protocol.HookDelegate, true)
	apply(protocol.HookDisable, true)
	snapshot := r.captureHookExecution().snapshot
	if len(snapshot.Declarations()) != 0 || r.hookDelegated(d.Reference) || r.hookTrusted(d) {
		t.Fatal("disabled check retained authority")
	}
	apply(protocol.HookEnable, true)
	if r.hookTrusted(d) || r.applyHookChange(stale, nil) {
		t.Fatal("prior decision revived")
	}
	apply(protocol.HookReviewTrust, true)
	apply(protocol.HookDelegate, true)
	d.Delegatable = false
	candidate, err := domain.NewHookSnapshot([]domain.HookDeclaration{d}, nil)
	requireNoError(t, err)
	reload := protocol.HookControl{Action: protocol.HookReload, Expected: r.hookView().Version}
	if !r.applyHookChange(reload, &hookChange{candidate: candidate}) || !r.hookTrusted(d) || r.hookDelegated(d.Reference) {
		t.Fatal("eligibility not refreshed independently")
	}
	apply(protocol.HookDelegate, false)
	stale = control(protocol.HookReviewTrust)
	installRuntimeTestHooks(t, r, runner, "/workspace", []domain.HookDeclaration{d})
	if r.applyHookChange(stale, nil) || r.hookTrusted(d) || runner.runs != 0 {
		t.Fatal("review escaped activation or ran a command")
	}
}
