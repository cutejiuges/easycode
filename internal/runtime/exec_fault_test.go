package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type failedResultObserver struct {
	rejectNative bool
	rejectOutput *fakeConversation
	rejectReady  bool
	rejectStart  tool.InvocationID
}

func (o failedResultObserver) NativeCommitted(_ uint64, entries []session.ToolHistoryEntry) error {
	if o.rejectNative || o.rejectReady && len(entries) > 0 || o.rejectOutput != nil && o.rejectOutput.finalized.Load() > 0 {
		return context.DeadlineExceeded
	}
	return nil
}
func (o failedResultObserver) RejectedBatchCommitted(uint64, uint64, session.ToolBatchRejectedPayload) error {
	return fmt.Errorf("unexpected rejected batch")
}
func (o failedResultObserver) ToolStarted(id tool.InvocationID, _ tool.ExecutionAdmission) error {
	if id == o.rejectStart {
		return context.DeadlineExceeded
	}
	return nil
}
func (o failedResultObserver) ToolResult(uint64, tool.InvocationResult, tool.InputResultEvidence) error {
	if o.rejectOutput != nil {
		return nil
	}
	return fmt.Errorf("install failed")
}

type execOutputFaultConversation struct {
	*fakeConversation
	prepared *provider.PreparedToolOutputs
}

func (conversation *execOutputFaultConversation) PrepareToolOutputs(results []tool.ModelOutput) (*provider.PreparedToolOutputs, error) {
	prepared, err := conversation.fakeConversation.PrepareToolOutputs(results)
	conversation.prepared = prepared
	return prepared, err
}

func TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary(t *testing.T) {
	for _, boundary := range []string{
		"append-1", "append-2", "append-3", "append-4", "append-5", "append-6", "append-7", "append-8",
		"sample-finalizer", "output-finalizer", "final-finalizer",
		"uncertain-result", "invalid-result", "wrong-workdir", "uncertain-with-plan", "uncertain-terminal", "uncertain-skip",
		"pre-uncertain", "post-uncertain", "uncertain-observer", "started-observer", "started-blocked", "approval-receipt", "output-receipt", "output-observer", "ready-observer",
	} {
		t.Run(boundary, func(t *testing.T) {
			journal := &fakeJournal{omitReceiptAt: map[string]int{"approval-receipt": 4, "output-receipt": 7}[boundary]}
			for index := 1; index <= 8; index++ {
				if boundary == fmt.Sprintf("append-%d", index) {
					journal.failAt = index
				}
			}
			withPlan := boundary == "uncertain-with-plan" || boundary == "uncertain-skip"
			if boundary == "uncertain-terminal" || boundary == "uncertain-skip" {
				journal.failAt = 8
			}
			_, invocation, executor := runtimeExecFixture(t, journal)
			exec, _ := invocation.Exec()
			ready, _ := tool.NewExecReadyCall(exec.ProviderCallID(), exec.Input())
			first, final := newPreparedSampleWithReady(t, ready), newPreparedSample(t, func() {})
			base := &fakeConversation{}
			conversation := &execOutputFaultConversation{fakeConversation: base}
			base.stream = func(ctx context.Context, input provider.TurnInput) (<-chan provider.StreamEvent, error) {
				sample := first
				if base.calls.Load() == 2 {
					sample = final
				}
				return fixedStream(completedProviderEventWithSample(t, sample))(ctx, input)
			}
			journal.hook = func(drafts []session.RecordDraft) {
				var err error
				if boundary == "sample-finalizer" && len(drafts) == 3 && drafts[2].EventKind() == session.EventToolCallReady {
					err = first.Finalize()
				}
				if boundary == "output-finalizer" && len(drafts) == 1 && drafts[0].EventKind() == session.EventProviderNativeCommit {
					err = conversation.prepared.Finalize()
				}
				if boundary == "final-finalizer" && len(drafts) == 3 && drafts[2].EventKind() == session.EventTurnCompleted {
					err = final.Finalize()
				}
				if err != nil {
					t.Error(err)
				}
			}
			if boundary == "uncertain-result" || withPlan || boundary == "uncertain-terminal" || boundary == "uncertain-observer" {
				executor.resultOverride = func(candidate tool.ExecCandidate) tool.InvocationResult {
					return tool.NewExecErrorResult(candidate.Invocation(), tool.ResultOutcomeUncertain, "process_cleanup_uncertain", "Exec cleanup is uncertain")
				}
			}
			if boundary == "wrong-workdir" {
				m, err := tool.NewExecResultMetadata("other", 0, true, 0, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
				requireNoError(t, err)
				p, _ := tool.NewModelPreview("completed")
				wrong, err := tool.NewExecInvocationResult(exec, tool.ResultSuccess, "ok", p, m)
				requireNoError(t, err)
				executor.resultOverride = func(tool.ExecCandidate) tool.InvocationResult { return wrong }
			}
			if boundary == "invalid-result" {
				executor.resultOverride = func(tool.ExecCandidate) tool.InvocationResult { return tool.InvocationResult{} }
			}
			config := testRuntimeConfig(t, journal)
			config.ToolBinding = testRuntimeToolBinding(t, func(tools *tool.Components) { tools.PrepareExec, tools.Exec = executor, executor })
			config.InteractiveApprovals = true
			if boundary == "uncertain-observer" {
				config.ToolHistory = failedResultObserver{}
			} else if boundary == "output-observer" {
				config.ToolHistory = failedResultObserver{rejectOutput: base}
			} else if boundary == "ready-observer" {
				config.ToolHistory = failedResultObserver{rejectReady: true}
			} else if boundary == "started-observer" {
				config.ToolHistory = failedResultObserver{rejectStart: invocation.InvocationID()}
			}
			if boundary == "started-observer" || boundary == "started-blocked" {
				executor.onExecute = func(ctx context.Context) {
					if ctx.Err() == nil {
						t.Error("accepted execution was not cancelled")
					}
				}
			}
			config.GenerateTurnID = func() (domain.TurnID, error) { return runtimeTurnID, nil }
			config.GenerateInvocationID = func() (tool.InvocationID, error) { return invocation.InvocationID(), nil }
			runtime, err := newFixtureRuntime(conversation, config)
			requireNoError(t, err)
			switch boundary {
			case "started-blocked":
				journal.hook = func(ds []session.RecordDraft) {
					if ds[0].EventKind() == session.EventToolExecutionStarted {
						runtime.blockExecution()
					}
				}
			case "pre-uncertain", "post-uncertain":
				journal.hook = func(ds []session.RecordDraft) {
					if ds[0].EventKind() == session.EventHookExecutionFinished && !runtime.executionBlocked.Load() {
						t.Error("uncertain check allowed execution until after commit")
					}
				}
			}
			var events []protocol.Event
			runner := &fakeHookRunner{}
			var ref domain.HookReference
			if withPlan || boundary == "pre-uncertain" || boundary == "post-uncertain" {
				event := domain.HookPostToolUse
				if boundary == "pre-uncertain" {
					event = domain.HookPreToolUse
				}
				d, e := domain.NewHookDeclaration(domain.HookSourceUser, event, domain.HookFeedbackModel, domain.HookDigest(nil), "check", 7, "true", 5)
				requireNoError(t, e)
				ref = d.Reference
				runner.onRun = func(_ context.Context, id domain.HookRunIdentity) domain.HookRunResult {
					return domain.HookRunResult{Identity: id, Origin: "execution", Status: domain.HookUncertain, Code: domain.HookOutcomeUncertain}
				}
				installRuntimeTestHooks(t, runtime, runner, "/workspace", []domain.HookDeclaration{d})
			}
			approve := execApprovalEmitter(t, runtime, tool.ApprovalAllowOnce, &events)
			trust := hookTrustEmitter(t, runtime, protocol.HookTrustSession, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if boundary == "uncertain-result" {
				executor.onExecute = func(context.Context) { cancel() }
			}
			err = runtime.runFixtureTurn(ctx, runtimeInputs("run command"), func(event protocol.Event) { trust(event); approve(event) })
			if err == nil || !runtime.executionBlocked.Load() {
				t.Fatalf("boundary did not poison: %v", err)
			}
			wantExecutions := 1
			if journal.failAt > 0 && journal.failAt <= 5 || boundary == "approval-receipt" || boundary == "sample-finalizer" || boundary == "ready-observer" || boundary == "pre-uncertain" {
				wantExecutions = 0
			}
			if executor.calls != wantExecutions {
				t.Fatalf("executions = %d want %d", executor.calls, wantExecutions)
			}
			terminals := 0
			for _, event := range events {
				if event.Kind == protocol.EventTurnFailed || event.Kind == protocol.EventTurnCompleted {
					terminals++
				}
			}
			if terminals != 1 {
				t.Fatalf("turn terminals = %d", terminals)
			}
			batches := journal.snapshot()
			if boundary == "ready-observer" && (len(batches) != 3 || !first.Finalized() || !runtime.invocations.occupied(invocation.InvocationID(), nil) || conversation.prepareCalls.Load() != 0) {
				t.Fatal("lost durable identity after failed ready projection")
			}
			if boundary == "output-observer" && (len(batches) != 7 || batches[6][0].EventKind() != session.EventProviderNativeCommit || conversation.finalized.Load() != 1 || base.calls.Load() != 1) {
				t.Fatal("advanced after failed output projection")
			}
			if boundary == "output-receipt" && (len(batches) != 7 || conversation.finalized.Load() != 0 || conversation.prepared.Finalize() == nil) {
				t.Fatal("unconfirmed output candidate was not discarded")
			}
			if (boundary == "started-observer" || boundary == "started-blocked") && (len(batches) != 5 || batches[4][0].EventKind() != session.EventToolExecutionStarted || conversation.prepareCalls.Load() != 0) {
				t.Fatal("advanced after failed start projection")
			}
			if boundary == "uncertain-observer" && (len(batches) != 6 || batches[5][0].EventKind() != session.EventToolCallResult || conversation.prepareCalls.Load() != 0) {
				t.Fatal("continued after failed result installation")
			}
			if boundary == "uncertain-skip" || boundary == "uncertain-terminal" {
				if journal.calls != 8 || !journal.Poisoned() || len(batches) != 7 || runner.runs != 0 {
					t.Fatal("advanced across unknown commit", journal.calls)
				}
			}
			if boundary == "uncertain-result" || boundary == "wrong-workdir" || boundary == "invalid-result" || boundary == "uncertain-with-plan" || boundary == "pre-uncertain" || boundary == "post-uncertain" {
				end := len(batches) - 1
				if batches[end][0].EventKind() != session.EventTurnFailed || batches[end-1][0].EventKind() != session.EventProviderNativeCommit || conversation.finalized.Load() != 1 {
					t.Fatalf("missing output or terminal, last=%s", batches[end][0].EventKind())
				}
				want := tool.ResultOutcomeUncertain
				switch boundary {
				case "pre-uncertain":
					want = tool.ResultCancelled
				case "post-uncertain":
					want = tool.ResultSuccess
				}
				if len(conversation.results) != 1 || conversation.results[0].Status() != want {
					t.Fatal("tool outcome was overwritten by the hook")
				}
				if (boundary == "wrong-workdir" || boundary == "invalid-result") && conversation.results[0].Code() != "invalid_tool_result" {
					t.Fatal("invalid result was not normalized")
				}
				if boundary == "pre-uncertain" || boundary == "post-uncertain" {
					activity := runtime.hookActivity(ref)
					if activity.Phase != "failed" || activity.Code != domain.HookOutcomeUncertain {
						t.Fatalf("unsettled synchronous check: %s %s", activity.Phase, activity.Code)
					}
				}
				failure := decodeRuntimeFailureDraft(t, batches[end][0])
				public, e := protocol.DecodeTurnFailed(events[len(events)-1])
				if e != nil || failure.Code != "outcome_uncertain" || failure.Cancelled || public.Code != "session_write_failed" || public.Cancelled {
					t.Fatal("lost uncertainty", failure, public, e)
				}
				if withPlan {
					d := batches[end-2][0]
					skip, e := session.DecodeToolPostHookCompleted(session.Record{EventKind: d.EventKind(), Payload: d.PayloadBytes()})
					if e != nil || skip.Disposition != domain.PostHookSkipped || skip.Code != domain.HookToolNotSuccessful || skip.Origin != "execution" || runner.runs != 0 {
						t.Fatal("post checks executed", e)
					}
				}
			}
			providerCalls, prepareCalls := base.calls.Load(), conversation.prepareCalls.Load()
			if _, err := collectTurn(runtime, context.Background(), nil); err == nil {
				t.Fatal("poisoned session admitted another turn")
			}
			if executor.calls != wantExecutions || base.calls.Load() != providerCalls || conversation.prepareCalls.Load() != prepareCalls {
				t.Fatal("poisoned session repeated a side effect")
			}
			if journal.failAt > 0 && journal.failAt < 7 && final.Finalized() {
				t.Fatal("failed durable boundary finalized final sample")
			}
			if journal.failAt == 2 && first.Finalized() {
				t.Fatal("ready sample finalized without Sync")
			}
			if journal.failAt == 6 && conversation.finalized.Load() != 0 {
				t.Fatal("outputs finalized without Sync")
			}
		})
	}
}

func (failedResultObserver) CommandFinished(uint64, session.CommandOutcome) error {
	return errors.New("command result rejected")
}

func (failedResultObserver) AgentFinished(session.AgentSettlement) error {
	return errors.New("agent result rejected")
}
func (failedResultObserver) AgentDelivered(tool.InvocationID, uint64) error {
	return errors.New("agent report rejected")
}
