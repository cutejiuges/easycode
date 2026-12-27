package session

import (
	"testing"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func replayExecInvocation(t *testing.T) tool.Invocation {
	t.Helper()
	input, _ := tool.NewExecInput("printf hello", "src", 1000)
	ready, _ := tool.NewExecReadyCall("call-exec", input)
	id, _ := tool.ParseInvocationID("01890f3e-7bcd-7abc-8abc-0123456789ad")
	invocation, err := tool.NewInvocation(id, ready)
	requireNoError(t, err)
	return invocation
}

func replayExecResult(t *testing.T, invocation tool.Invocation, status tool.ResultStatus, code string) RecordDraft {
	t.Helper()
	exec, _ := invocation.Exec()
	result := tool.NewExecErrorResult(exec, status, code, "frozen Exec output")
	if status == tool.ResultSuccess {
		metadata, _ := tool.NewExecResultMetadata("src", 2, true, 123, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
		preview, _ := tool.NewModelPreview("frozen Exec output")
		var err error
		result, err = tool.NewExecInvocationResult(exec, status, code, preview, metadata)
		requireNoError(t, err)
	}
	draft, err := NewToolCallResultDraft(testTurnID, result)
	requireNoError(t, err)
	return draft
}

func TestBackgroundExecSettlementRequiresPairedReceipt(t *testing.T) {
	inv := replayExecInvocation(t)
	exec, _ := inv.Exec()
	f := newReplayFixture(t)
	f.appendMetadata()
	f.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
	f.appendInitialInputs(testTurnID)
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)), mustReadyDraftForReplay(t, inv, 0, 0))
	f.appendBatch(mustPatchApprovalDraft(t, inv, tool.NewCandidateFingerprint([]byte("candidate")), tool.ApprovalOutcomeAllowOnce))
	f.appendBatch(mustStartedDraftForReplay(t, inv))
	preview, _ := tool.NewModelPreview(tool.BackgroundReceipt)
	meta, _ := tool.NewExecResultMetadata("src", 0, false, 0, tool.ExecStreamStats{}, tool.ExecStreamStats{}, false, false, false)
	receipt, err := tool.NewExecInvocationResult(exec, tool.ResultBackgrounded, "user_backgrounded", preview, meta)
	requireNoError(t, err)
	draft, err := NewToolCallResultDraft(testTurnID, receipt)
	requireNoError(t, err)
	f.appendBatch(draft)
	b := replayBoth(t, f.loaded()).PendingCommand()
	if b.Receipt == 0 || b.Invocation != exec {
		t.Fatal("lost background command")
	}
	result := tool.NewExecErrorResult(exec, tool.ResultCancelled, "cancelled", "stopped")
	finish, err := NewBackgroundExecFinishedDraft(b, tool.InputResultExecution, result)
	requireNoError(t, err)
	invalid := *f
	invalid.appendBatch(finish)
	requireReplayRejection(t, invalid.loaded(), "settlement out of order")
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	f.appendBatch(mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "user_cancelled"}))
	other := b
	other.Receipt--
	wrong, err := NewBackgroundExecFinishedDraft(other, tool.InputResultExecution, result)
	requireNoError(t, err)
	invalid = *f
	invalid.appendBatch(wrong)
	requireReplayRejection(t, invalid.loaded(), "receipt binding")
	if _, err := NewBackgroundExecFinishedDraft(b, tool.InputResultRecovery, result); err == nil {
		t.Fatal("recovery invented process status")
	}
	// 后一轮已经开始时，上一轮的结算只能影响之后的历史切点。
	history := *f
	starts := map[uint64]int64{}
	for i, turn := range []domain.TurnID{"01890f3e-7bcd-7abc-8abc-0123456789ae", "01890f3e-7bcd-7abc-8abc-0123456789af"} {
		starts[history.next] = int64(i + 1)
		if i == 0 {
			invalid = *f
			invalid.appendBatch(mustDraft(t, EventTurnStarted, turn, TurnStartedPayload{}))
			requireReplayRejection(t, invalid.loaded(), "background command crossed activation")
		}
		start, err := NewTurnStartedDraft(turn, string(testTurnID))
		requireNoError(t, err)
		history.appendBatch(start)
		history.appendInitialInputs(turn)
		if i == 0 {
			history.appendBatch(finish)
		}
		history.appendBatch(mustDraft(t, EventTurnFailed, turn, TurnFailedPayload{Code: "user_cancelled"}))
	}
	loaded := history.loaded()
	loaded.historical = &historicalSnapshot{turnStarts: starts}
	view, err := NewReplayPlanner().Plan(t.Context(), loaded)
	requireNoError(t, err)
	if cuts, _ := view.HistoricalCuts(); len(cuts) != 1 || !view.HasBlockedCommandCuts() || view.HasBlockedHookCuts() {
		t.Fatal("wrong historical handoff boundary")
	}
	f.appendBatch(finish)
	plan := replayBoth(t, f.loaded())
	if plan.HasRecoveryWork() || plan.Tools[0].Result.Status() != tool.ResultBackgrounded || plan.Tools[0].LocalResult().Code() != "cancelled" {
		t.Fatal("late outcome changed native result")
	}
	f.appendBatch(finish)
	requireReplayRejection(t, f.loaded(), "settlement out of order")
}
