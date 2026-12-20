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

type postTestRunner struct {
	calls int
	run   func(context.Context, domain.HookRunIdentity, domain.HookDeclaration, domain.HookInput, time.Duration) domain.HookExecution
}

func (*postTestRunner) Preflight(context.Context) domain.HookCode { return domain.HookOK }
func (f *postTestRunner) Run(ctx context.Context, id domain.HookRunIdentity, d domain.HookDeclaration, input domain.HookInput, timeout time.Duration) domain.HookExecution {
	f.calls++
	if f.run != nil {
		return f.run(ctx, id, d, input, timeout)
	}
	return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, ExitKnown: true, CleanupConfirmed: true, Origin: "execution"}}
}
func postRuntimeFixture(t *testing.T, journal Journal, policies ...domain.HookFeedbackPolicy) (*Runtime, *toolGroup, tool.Invocation, *postTestRunner, *fixedPatchPreparer, *fixedPatchExecutor) {
	t.Helper()
	r, inv, _, _ := hookRuntimeFixture(t, journal, 0)
	tg := &toolGroup{session: r}
	seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
	ds := make([]domain.HookDeclaration, len(policies))
	for i, policy := range policies {
		d, err := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPostToolUse, policy, strings.Repeat("a", 64), "post-"+string(rune('a'+i)), 7, "true", 5)
		requireNoError(t, err)
		ds[i] = d
	}
	runner := &postTestRunner{}
	installRuntimeTestHooks(t, r, runner, "/workspace", ds)
	_, candidate := runtimePatchInvocation(t)
	preparer := &fixedPatchPreparer{candidate: candidate}
	executor := &fixedPatchExecutor{}
	r.tools.PreparePatch, r.tools.Patch = preparer, executor
	tg.resultBudget = tool.NewResultBudget()
	requireNoError(t, tg.resultBudget.BeginSample(1))
	return r, tg, inv, runner, preparer, executor
}
func postApprovalEmitter(t *testing.T, r *Runtime, inv tool.Invocation, trust protocol.HookTrustDecision, approval tool.ApprovalDecision) Emitter {
	t.Helper()
	trusted := hookTrustEmitter(t, r, trust, nil)
	return func(e protocol.Event) {
		trusted(e)
		if e.Kind == protocol.EventToolApprovalRequested {
			p, err := protocol.DecodeToolApprovalRequested(e)
			requireNoError(t, err)
			id, _ := tool.ParseApprovalRequestID(p.RequestID)
			response, err := tool.NewApprovalResponse(id, runtimeTurnID, inv.InvocationID(), tool.CandidateFingerprint(p.Fingerprint), approval, "")
			requireNoError(t, err)
			requireNoError(t, r.ResolveToolApproval(response))
		}
	}
}

type failedPostStartHistory struct{ failingPreHistory }

func (*failedPostStartHistory) PostHooksCommitted(_ tool.InvocationID, _ uint64, state session.ReplayedPostHooks) error {
	if state.Started != nil {
		return context.DeadlineExceeded
	}
	return nil
}

func TestPostStartProjectionFailureRetainsCommittedPrefix(t *testing.T) {
	j := &fakeJournal{}
	r, tg, inv, runner, _, _ := postRuntimeFixture(t, j, domain.HookFeedbackModel)
	r.hookHistory = &failedPostStartHistory{}
	emit := postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce)
	_, _, err := tg.executeExclusiveCall(t.Context(), emit, runtimeTurnID, inv)
	batches := j.snapshot()
	if !errors.Is(err, context.DeadlineExceeded) || !r.executionBlocked.Load() || runner.calls != 0 || batches[len(batches)-1][0].EventKind() != session.EventHookExecutionStarted {
		t.Fatal("host projection failure replaced an accepted start with cancellation", err)
	}
}

func TestPostEverySyncFailurePreservesRealResultAndStops(t *testing.T) {
	for _, kind := range []session.EventKind{session.EventToolPostHookPlanned, session.EventToolCallResult, session.EventHookExecutionStarted, session.EventHookExecutionFinished, session.EventToolPostHookCompleted} {
		for _, after := range []bool{false, true} {
			t.Run(string(kind)+map[bool]string{false: "/before", true: "/after"}[after], func(t *testing.T) {
				j := &hookFaultJournal{kind: kind, after: after, failure: errors.New("unconfirmed Sync")}
				r, tg, inv, runner, _, executor := postRuntimeFixture(t, j, domain.HookFeedbackModel)
				_, _, err := tg.executeExclusiveCall(context.Background(), postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce), runtimeTurnID, inv)
				if kind == session.EventToolPostHookPlanned && (tg.ordered[0].ticket != nil) != after {
					t.Fatal("wrong reservation owner after plan failure")
				}
				if err == nil || !r.executionBlocked.Load() {
					t.Fatal("failed Sync did not poison", err)
				}
				wantRuns := 1
				if kind == session.EventToolPostHookPlanned || kind == session.EventToolCallResult || kind == session.EventHookExecutionStarted {
					wantRuns = 0
				}
				if runner.calls != wantRuns {
					t.Fatal("crossed durable admission", runner.calls, wantRuns)
				}
				count := 0
				for _, batch := range j.snapshot() {
					for _, draft := range batch {
						if draft.EventKind() == session.EventToolCallResult {
							count++
							p, decodeErr := session.DecodeToolCallResultPayload(session.Record{EventKind: draft.EventKind(), Payload: draft.PayloadBytes()})
							if decodeErr != nil || p.Status != tool.ResultSuccess {
								t.Fatal("rewrote real result", decodeErr)
							}
						}
					}
				}
				if count > 1 || kind != session.EventToolPostHookPlanned && executor.calls != 1 {
					t.Fatal("duplicate result/effect", count, executor.calls)
				}
			})
		}
	}
}

func TestPostCachedFactsRejectChangedInputAndForgedResult(t *testing.T) {
	j := &fakeJournal{}
	r, tg, inv, runner, _, executor := postRuntimeFixture(t, j, domain.HookFeedbackNone)
	emit := postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce)
	result, _, err := tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, inv)
	requireNoError(t, err)
	before := len(j.snapshot())
	replacement, _ := tool.NewPatchReplacement("old", "forged", false)
	input, _ := tool.NewPatchInput("main.go", []tool.PatchReplacement{replacement})
	ready, _ := tool.NewPatchReadyCall(inv.ProviderCallID(), inv.WireKind(), input)
	changed, _ := tool.NewInvocation(inv.InvocationID(), ready)
	if _, _, err := tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, changed); err == nil {
		t.Fatal("same identity with changed input reused result")
	}
	tg.toolCalls[inv.InvocationID()].result = tool.NewInvocationErrorResult(inv, tool.ResultError, "forged", "forged cached result")
	if _, _, err := tg.executeExclusiveCall(context.Background(), emit, runtimeTurnID, inv); err == nil {
		t.Fatal("forged cached result accepted")
	}
	tg.toolCalls[inv.InvocationID()].result = result
	if runner.calls != 1 || executor.calls != 1 || len(j.snapshot()) != before {
		t.Fatal("cache mismatch produced new side effects/facts")
	}
}

func TestPreAndPostShareOneReservationAcrossActualRoute(t *testing.T) {
	for _, event := range []domain.HookEvent{domain.HookPostToolUse, domain.HookPostToolUseFailure} {
		t.Run(string(event), func(t *testing.T) {
			r, tg, inv, runner, _, _ := postRuntimeFixture(t, &fakeJournal{})
			var checks []domain.HookDeclaration
			for _, e := range []domain.HookEvent{domain.HookPreToolUse, event} {
				d, err := domain.NewHookDeclaration(domain.HookSourceUser, e, domain.HookFeedbackModel, domain.HookDigest(nil), map[bool]string{true: "before", false: "after"}[e == domain.HookPreToolUse], 7, "true", 5)
				requireNoError(t, err)
				checks = append(checks, d)
			}
			installRuntimeTestHooks(t, r, runner, "/workspace", checks)
			// 剩余额度仅够 Pre 安全提示。成功分支还需 Post，失败分支不匹配则只结清 Pre。
			budget := tool.NewResultBudget()
			requireNoError(t, budget.BeginSample(3))
			for _, actual := range []int{tool.MaxModelPreviewBytes, tool.MaxModelPreviewBytes - tool.SafetyResultBytes - domain.PreFeedbackMinimum(1)} {
				allowance, _ := budget.Allowance(inv.Capability())
				meta, err := tool.NewResultBudgetMetadata(allowance, actual, tool.BudgetPreserved)
				requireNoError(t, err)
				requireNoError(t, budget.Commit(inv.Capability(), meta))
			}
			tg.resultBudget = budget
			before := budget.TurnUsed()
			runner.run = func(_ context.Context, id domain.HookRunIdentity, _ domain.HookDeclaration, in domain.HookInput, _ time.Duration) domain.HookExecution {
				b, _ := in.Bytes()
				if id.Event.Post() && strings.Contains(string(b), "pre-check") {
					t.Fatal("post saw unrelated pre disclosure")
				}
				candidate, _ := domain.NewHookFeedbackCandidate(strings.Repeat("pre-check", 300))
				return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, Origin: "execution", ExitKnown: true, CleanupConfirmed: true}, Feedback: candidate}
			}
			result, _, err := tg.executeExclusiveCall(context.Background(), postApprovalEmitter(t, r, inv, protocol.HookTrustSession, tool.ApprovalAllowOnce), runtimeTurnID, inv)
			requireNoError(t, err)
			section := result.PreFeedback()
			state := tg.toolCalls[inv.InvocationID()].post
			if section == nil || state.terminal == nil || state.terminal.Budget.PreActual != section.Bytes || budget.TurnUsed()-before != result.Budget().ActualBytes()+section.Bytes || budget.BeginSample(1) != nil {
				t.Fatal("inconsistent shared budget")
			}
			if event == domain.HookPostToolUse {
				if section.Delivery != domain.HookDeliveryUnavailable || section.Bytes != 0 || runner.calls != 2 {
					t.Fatal("exposed feedback below combined minimum")
				}
			} else if len(section.Items) != 1 || !section.Items[0].Matches || section.Items[0].Code != domain.HookFeedbackBudgetExceeded || section.Items[0].Content != "" || state.terminal.Code != domain.HookEventUnmatched || runner.calls != 1 {
				t.Fatal("unmatched post consumed or truncated pre disclosure")
			}
		})
	}
}
