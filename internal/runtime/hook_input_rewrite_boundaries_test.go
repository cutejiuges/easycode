package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func singleRewriteRuntime(t *testing.T, j *fakeJournal, withPost bool) (*Runtime, *toolGroup, tool.Invocation, tool.Invocation, *postTestRunner, func() int, func() int) {
	t.Helper()
	r, original, _, _ := hookRuntimeFixture(t, j, 0)
	return prepareRewriteRuntime(t, r, original, rewrittenFixtureInput(t, original, false), withPost)
}

func prepareRewriteRuntime(t *testing.T, r *Runtime, original tool.Invocation, input domain.HookToolInput, withPost bool) (*Runtime, *toolGroup, tool.Invocation, tool.Invocation, *postTestRunner, func() int, func() int) {
	t.Helper()
	tg := &toolGroup{session: r}
	seedRuntimeToolCall(t, tg, runtimeTurnID, original, 0, 0)
	effective, err := tool.RewriteInvocation(original, input)
	requireNoError(t, err)
	prepare, execute, _ := rewriteCandidateFixture(t, r, effective)
	d, _ := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackNone, domain.HookDigest(nil), "rewrite", 7, "true", 5)
	ds := []domain.HookDeclaration{d}
	if withPost {
		for _, event := range []domain.HookEvent{domain.HookPostToolUse, domain.HookPostToolUseFailure} {
			post, _ := domain.NewHookDeclaration(domain.HookSourceProject, event, domain.HookFeedbackModel, domain.HookDigest(nil), map[domain.HookEvent]string{domain.HookPostToolUse: "post", domain.HookPostToolUseFailure: "failure"}[event], 7, "true", 5)
			ds = append(ds, post)
		}
	}
	runner := &postTestRunner{run: func(_ context.Context, id domain.HookRunIdentity, _ domain.HookDeclaration, in domain.HookInput, _ time.Duration) domain.HookExecution {
		stats := domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, ExitKnown: true, CleanupConfirmed: true, Origin: "execution"}
		if id.Event.Post() {
			return domain.HookExecution{Result: stats}
		}
		replacement, err := domain.NewHookInputReplacement(input, in.RewriteContext().Profile())
		requireNoError(t, err)
		return domain.HookExecution{Result: stats, Replacement: replacement}
	}}
	installRuntimeTestHooks(t, r, runner, "/workspace", ds)
	tg.resultBudget = tool.NewResultBudget()
	requireNoError(t, tg.resultBudget.BeginSample(1))
	return r, tg, original, effective, runner, prepare, execute
}

type failingPreHistory struct{ calls, failAt int }

func (h *failingPreHistory) PreHooksCommitted(tool.Invocation, uint64, session.ReplayedHookGate) error {
	h.calls++
	if h.calls == h.failAt {
		return errors.New("fixture host install failed")
	}
	return nil
}
func (*failingPreHistory) PostHooksCommitted(tool.InvocationID, uint64, session.ReplayedPostHooks) error {
	return nil
}

func TestPreRewriteDurableInstallAndSyncFailuresPoisonBeforeOrdinaryEffects(t *testing.T) {
	for _, hostFailure := range []bool{false, true} {
		for _, at := range []int{1, 2, 3} {
			t.Run(map[bool]string{true: "host", false: "sync"}[hostFailure]+string(rune('0'+at)), func(t *testing.T) {
				j := &fakeJournal{}
				r, tg, original, _, runner, prepare, execute := singleRewriteRuntime(t, j, false)
				emissions := 0
				tg.emit = func(e protocol.Event) {
					p, err := protocol.DecodeHookActivity(e)
					state := tg.toolCalls[original.InvocationID()]
					if err != nil || state.pre == nil || state.detailSequence != p.PreInput.Sequence() || !state.original.Equal(original) {
						t.Fatal("activity preceded committed snapshot installation", err)
					}
					emissions++
				}
				if hostFailure {
					r.hookHistory = &failingPreHistory{failAt: at}
				} else {
					j.failAt = at
				}
				_, _, err := tg.executeExclusiveCall(context.Background(), postApprovalEmitter(t, r, original, protocol.HookTrustSession, tool.ApprovalAllowOnce), runtimeTurnID, original)
				if err == nil || !r.executionBlocked.Load() || emissions != at-1 || prepare() != 0 || execute() != 0 || countRewriteFact(t, j, session.EventToolApprovalDecided) != 0 || countRewriteFact(t, j, session.EventToolExecutionStarted) != 0 {
					t.Fatal("failed install continued", err)
				}
				before, runs := len(j.snapshot()), runner.calls
				if _, _, err := tg.executeExclusiveCall(context.Background(), nil, runtimeTurnID, original); err == nil || runner.calls != runs || len(j.snapshot()) != before {
					t.Fatal("poisoned rewrite reran")
				}
			})
		}
	}
}

func TestPermissionChecksResolveOnlyFrozenCandidate(t *testing.T) {
	const match = domain.HookMatchPatch
	check, _ := domain.NewHookDeclaration(domain.HookSourceUser, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "review", match, "true", 5)
	check.Delegatable = true
	project, _ := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "restrict", match, "true", 5)
	pre, _ := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackModel, domain.HookDigest(nil), "ask", match, "true", 5)
	for _, test := range []struct {
		name            string
		checks          []domain.HookDeclaration
		decision        session.ApprovalDecisionSource
		delegate, grant bool
	}{
		{"delegated", []domain.HookDeclaration{check}, session.ApprovalSourceHook, true, false},
		{"later-deny", []domain.HookDeclaration{check, project}, session.ApprovalSourceHook, true, false},
		{"trusted-only", []domain.HookDeclaration{check}, session.ApprovalSourceInteractive, false, false},
		{"forced", []domain.HookDeclaration{check, pre}, session.ApprovalSourceInteractive, true, true},
		{"grant", []domain.HookDeclaration{check}, session.ApprovalSourceSessionGrant, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			j := &fakeJournal{}
			r, tg, inv, runner, _, executor := postRuntimeFixture(t, j)
			installRuntimeTestHooks(t, r, runner, "/workspace", test.checks)
			key := check.Reference.Key()
			r.hooks.trust[key], r.hooks.delegated[key] = protocol.HookTrustSession, test.delegate
			r.approvals.patchGrant.Store(test.grant)
			var requested, resolved, checked int
			respond := postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce)
			emit := func(e protocol.Event) {
				switch e.Kind {
				case protocol.EventToolApprovalRequested:
					requested++
					if countRewriteFact(t, j, session.EventHookRunFinished) != checked {
						t.Fatal("requested human approval before checks settled")
					}
				case protocol.EventToolApprovalResolved:
					resolved++
				}
				respond(e)
			}
			runner.run = func(_ context.Context, id domain.HookRunIdentity, d domain.HookDeclaration, input domain.HookInput, _ time.Duration) domain.HookExecution {
				result := domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, ExitKnown: true, CleanupConfirmed: true, Origin: "execution", Permission: domain.HookPermissionAllow}
				if id.Event == domain.HookPreToolUse {
					result.Permission = domain.HookPermissionAsk
					text, _ := domain.NewHookFeedbackCandidate("reviewed")
					return domain.HookExecution{Result: result, Feedback: text}
				}
				checked++
				if checked > 1 {
					result.Permission = ""
				}
				b, err := input.Bytes()
				requireNoError(t, err)
				wire, err := domain.DecodeHookInput(b)
				if err != nil || wire.ToolUseID != string(inv.ProviderCallID()) || wire.CWD != "" || wire.Delegated() || input.Delegated() != (test.delegate && d == check) || countRewriteFact(t, j, session.EventHookRunStarted) != checked {
					t.Fatal("mismatched permission candidate or missing admission", err)
				}
				if d == project {
					result.Status, result.Code, result.ExitCode, result.Permission = domain.HookBlock, domain.HookDenied, 2, ""
				}
				return domain.HookExecution{Result: result}
			}
			result, _, err := tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, inv)
			requireNoError(t, err)
			if (requested == 1) != (test.decision == session.ApprovalSourceInteractive) || requested != resolved || r.approvals.patchGrant.Load() != test.grant || countRewriteFact(t, j, session.EventToolApprovalDecided) != 1 {
				t.Fatal("unexpected prompt, grant or decision count", requested, resolved)
			}
			for _, batch := range j.snapshot() {
				for _, d := range batch {
					if d.EventKind() == session.EventToolApprovalDecided {
						p, err := session.DecodeToolApprovalDecidedPayload(session.Record{EventKind: d.EventKind(), Payload: d.PayloadBytes()})
						if err != nil || p.Source != test.decision {
							t.Fatal("approval source", p.Source, err)
						}
					}
				}
			}
			if (checked == 0) != (test.name == "grant") || (result.Code() == string(domain.HookDenied)) != (test.name == "later-deny") || (executor.calls == 1) != (test.name != "later-deny") || (result.PreFeedbackBytes() > 0) != (test.name == "forced") {
				t.Fatal("wrong effects", checked, executor.calls, result.Code(), result.PreFeedbackBytes())
			}
			_, _, err = tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, inv)
			if tg.resultBudget.TurnUsed() != result.Budget().ActualBytes()+result.PreFeedbackBytes() || tg.resultBudget.BeginSample(1) != nil {
				t.Fatal("shared result ticket was charged twice or not closed")
			}
			if err != nil || executor.calls > 1 || countRewriteFact(t, j, session.EventToolApprovalDecided) != 1 {
				t.Fatal("replayed approval or execution", err)
			}
			if test.name == "delegated" {
				// 相同指纹换成新的 invocation，检查返回无决定时仍须重新询问。
				patch, _ := inv.Patch()
				ready, _ := tool.NewPatchReadyCall("retry", inv.WireKind(), patch.Input())
				inv, err = tool.NewInvocation("01890f3e-7bcd-7abc-8abc-0123456789ae", ready)
				requireNoError(t, err)
				tg = &toolGroup{session: r, resultBudget: tg.resultBudget, emit: tg.emit}
				seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 1, 0)
				_, attempts, _ := rewriteCandidateFixture(t, r, inv)
				respond = postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalDeny)
				result, _, err = tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, inv)
				if err != nil || result.Status() != tool.ResultDenied || attempts() != 0 || checked != 2 || requested != 1 || resolved != 1 {
					t.Fatal("delegation reused across candidates", err, result.Code(), checked, requested)
				}
			}
		})
	}
}

func TestPermissionFailuresCannotFallThroughToHumanReview(t *testing.T) {
	for _, phase := range []string{"overflow", "sandbox", "cancel", "start-sync", "finish-sync", "approval-sync", "headless-async"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			fail := map[string]session.EventKind{"start-sync": session.EventHookRunStarted, "finish-sync": session.EventHookRunFinished, "approval-sync": session.EventToolApprovalDecided}[phase]
			j := &hookFaultJournal{kind: fail, after: true, failure: errors.New("unconfirmed Sync")}
			r, tg, inv, runner, prepare, execute := postRuntimeFixture(t, j)
			check, _ := domain.NewHookDeclaration(domain.HookSourceUser, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "review", 1, "true", 5)
			if phase == "headless-async" {
				check.Reference.Async = true
				check, _ = domain.NewHookCommand(check.Reference, check.Scope, check.Command)
				r.interactiveApprovals = false
			} else {
				check.Delegatable = true
			}
			installRuntimeTestHooks(t, r, runner, "/workspace", []domain.HookDeclaration{check})
			key := check.Reference.Key()
			r.hooks.trust[key], r.hooks.delegated[key] = protocol.HookTrustSession, check.Delegatable
			if phase == "overflow" {
				patch, _ := inv.Patch()
				c := prepare.candidate
				large, err := tool.NewPatchCandidate(patch, c.Evidence(), c.FinalBytes(), strings.Repeat("\\", tool.MaxApprovalDiffBytes), c.Fingerprint(), c.ResultMetadata())
				requireNoError(t, err)
				prepare.candidate = large
			}
			runner.run = func(_ context.Context, id domain.HookRunIdentity, _ domain.HookDeclaration, _ domain.HookInput, _ time.Duration) domain.HookExecution {
				result := domain.HookRunResult{Identity: id, Origin: "execution", CleanupConfirmed: true}
				switch phase {
				case "sandbox":
					result.Status, result.Code = domain.HookError, domain.HookSandboxUnavailable
				case "cancel":
					cancel()
					result.Status, result.Code, result.Cancelled = domain.HookCancel, domain.HookCancelled, true
				default:
					result.Status, result.Code, result.Permission, result.ExitKnown = domain.HookContinue, domain.HookOK, domain.HookPermissionAllow, true
				}
				return domain.HookExecution{Result: result}
			}
			result, _, err := tg.executeExclusiveCall(ctx, func(e protocol.Event) { t.Fatalf("unexpected prompt: %s", e.Kind) }, runtimeTurnID, inv)
			if (err != nil) != (fail != "") || r.executionBlocked.Load() != (fail != "") || execute.calls != 0 || runner.calls > 1 {
				t.Fatal("failed permission check escaped", err, runner.calls, execute.calls)
			}
			if phase == "headless-async" && (prepare.calls != 0 || result.Code() != string(domain.HookTrustRequired)) || phase == "overflow" && (runner.calls != 0 || result.Code() != string(domain.HookInputLimit)) || phase == "sandbox" && result.Code() != string(domain.HookSandboxUnavailable) || phase == "start-sync" && runner.calls != 0 || phase == "cancel" && result.Status() != tool.ResultCancelled {
				t.Fatal("wrong permission failure", result.Code(), runner.calls)
			}
		})
	}
}

func TestAsyncPermissionCannotReplaceOrUndoHumanDecision(t *testing.T) {
	j := &fakeJournal{}
	r, tg, inv, _, _, executor := postRuntimeFixture(t, j)
	check := probeDeclaration(t, domain.HookPermissionRequest, true)
	release := make(chan struct{})
	installProbes(t, r, func(ctx context.Context, id domain.HookRunIdentity, input domain.HookInput, _ time.Duration) domain.HookExecution {
		select {
		case <-release:
		case <-ctx.Done():
		}
		exec := probeSuccess(id)
		exec.Result.Status, exec.Result.Code, exec.Result.ExitCode = domain.HookError, domain.HookExitFailed, 2
		return exec
	}, check)
	ctx := context.Background()
	result, _, err := tg.executeExclusiveCall(ctx, postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce), runtimeTurnID, inv)
	close(release)
	defer r.quiesceHookWork()
	if err != nil || result.Status() != tool.ResultSuccess || executor.calls != 1 || countRewriteFact(t, j, session.EventHookRunStarted) != 1 || countRewriteFact(t, j, session.EventHookRunFinished) != 0 {
		t.Fatal("observer changed the approval path", err, result.Code())
	}
	requireNoError(t, r.settleHook(ctx, <-r.background.finished))
	if countRewriteFact(t, j, session.EventToolApprovalDecided) != 1 || countRewriteFact(t, j, session.EventToolCallResult) != 1 || countRewriteFact(t, j, session.EventHookRunFinished) != 1 || r.hookWorkBusy() {
		t.Fatal("late observer repeated approval or left pending work")
	}
}
