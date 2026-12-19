package runtime

import (
	"context"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func TestHookRecoveryMatrixNeverCallsExternalCapabilities(t *testing.T) {
	for _, phase := range []string{"planned", "prefix", "started", "continued", "result", "outputs"} {
		t.Run(phase, func(t *testing.T) {
			journal := &fakeJournal{}
			r, inv, runner, ds := hookRuntimeFixture(t, journal, 2)
			tg := &toolGroup{session: r}
			seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
			refs := []domain.HookReference{ds[0].Reference, ds[1].Reference}
			p, _ := domain.NewHookPlan(string(inv.InvocationID()), domain.HookPatch, refs)
			g := &session.ReplayedHookGate{Plan: p, PlanSequence: 5}
			call := session.ReplayedToolCall{Origin: tg.toolCalls[inv.InvocationID()].origin, ReadySequence: 4, Invocation: inv, State: session.ReplayedToolCallReady, Hooks: g}
			finish := func(ordinal int) {
				id, _ := domain.NewHookRunIdentity(p, ordinal)
				input, _ := tool.HookInputForInvocation(inv)
				effect, _ := domain.NewUnchangedHookInputEffect(input)
				frozen, err := domain.NewPreHookFinished(domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, ExitKnown: true, CleanupConfirmed: true, Origin: "execution"}, refs[ordinal], effect)
				requireNoError(t, err)
				g.Finished = append(g.Finished, frozen)
			}
			if phase == "prefix" || phase == "continued" || phase == "result" {
				finish(0)
			}
			if phase == "started" {
				id, _ := domain.NewHookRunIdentity(p, 0)
				g.Started = &id
				g.StartedSequence = 6
			}
			if phase == "continued" {
				finish(1)
				d, _ := domain.NewHookGateDecision(p, domain.HookContinue, domain.HookOK, 2, -1)
				g.Decision = &d
				g.DecisionSequence = 10
			}
			if phase == "result" {
				d, _ := domain.NewHookGateDecision(p, domain.HookBlock, domain.HookTrustDenied, 1, 1)
				g.Decision = &d
				g.DecisionSequence = 9
				result := tool.NewInvocationErrorResult(inv, tool.ResultDenied, string(domain.HookTrustDenied), "frozen safe preview")
				result, _ = tool.FinalizeResult(result, tool.SafetyResultBytes, tool.BudgetPreserved)
				call.State = session.ReplayedToolCallResult
				call.ResultSequence = 10
				call.Result = result
			}
			calls := []session.ReplayedToolCall{call}
			outputs := session.ToolOutputsPending
			if phase == "outputs" {
				calls, outputs = nil, session.ToolOutputsPaired
			}
			plan, err := session.NewToolRecoveryPlan(runtimeTurnID, 1, calls, outputs)
			requireNoError(t, err)
			journal.sequence = max(call.ReadySequence, g.PlanSequence, g.StartedSequence, g.DecisionSequence, call.ResultSequence)
			requireNoError(t, r.ReconcileToolTurn(context.Background(), plan))
			if runner.runs != 0 || runner.preflights != 0 {
				t.Fatal("recovery invoked hook")
			}
			conversation := r.conversation.(*fakeConversation)
			if conversation.calls.Load() != 0 {
				t.Fatal("recovery contacted provider")
			}
			batches := journal.snapshot()
			last := batches[len(batches)-1]
			failure := decodeRuntimeFailureDraft(t, last[0])
			wantFailure := "session_interrupted"
			if phase == "started" {
				wantFailure = "outcome_uncertain"
			}
			if failure.Code != wantFailure {
				t.Fatal(failure)
			}
			if phase == "planned" || phase == "prefix" || phase == "started" {
				first := batches[0]
				want := 2
				if phase == "started" {
					want = 3
				}
				if len(first) != want || first[len(first)-1].EventKind() != session.EventToolCallResult {
					t.Fatal("non atomic compensation")
				}
				result := decodeRuntimeResultDraft(t, first[len(first)-1], inv)
				code := string(domain.HookInterrupted)
				if phase == "started" {
					code = string(domain.HookOutcomeUncertain)
				}
				id := "check-a"
				if phase == "prefix" {
					id = "check-b"
				}
				wantPreview := "Hook project:" + id + " stopped fs.patch: " + code + ". Detailed hook output was not recorded."
				if result.Status() != tool.ResultCancelled || result.Code() != code || result.Preview().Text() != wantPreview {
					t.Fatal(result.Status(), result.Code(), result.Preview().Text())
				}
			}
			if phase == "result" && (countRewriteFact(t, journal, session.EventToolCallResult) != 0 ||
				len(conversation.results) != 1 || conversation.results[0].Preview() != call.Result.Preview()) {
				t.Fatal("recovery rewrote the frozen result")
			}
		})
	}
}
