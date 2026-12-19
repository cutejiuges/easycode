package runtime

import (
	"errors"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func TestTaskTurnBudgetExhaustionPairsFailureWithoutApplyingOrExecuting(t *testing.T) {
	j := &fakeJournal{sequence: 10}
	r := taskRuntimeFixture(t, j)
	tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
	executor := &taskCountingExecutor{}
	r.tools.Task = executor
	// 使用真实 turn 账本扣满正文额度，不伪造 exhausted 标志。
	for !tg.resultBudget.BodyExhausted() {
		requireNoError(t, tg.resultBudget.BeginSample(1))
		allowance, err := tg.resultBudget.Allowance(tool.CapabilityRead)
		requireNoError(t, err)
		metadata, _ := tool.NewResultBudgetMetadata(allowance, allowance, tool.BudgetPreserved)
		requireNoError(t, tg.resultBudget.Commit(tool.CapabilityRead, metadata))
	}
	inv := taskRuntimeInvocation(t, "不得应用的候选", domain.TaskPending, "exhausted-task")
	checkTaskBudgetFailure(t, tg, inv, r.conversation.(*fakeConversation))
	if executor.calls.Load() != 0 || countRewriteFact(t, j, session.EventToolExecutionStarted) != 0 || !tg.resultBudget.BodyExhausted() {
		t.Fatal("exhausted task crossed execution admission or reset the budget")
	}
}

// checkTaskBudgetFailure 对照执行前额度耗尽和执行后输出预检失败共用的提交契约。
func checkTaskBudgetFailure(t *testing.T, tg *toolGroup, inv tool.Invocation, conversation *fakeConversation) {
	t.Helper()
	prior := taskRuntimeInvocation(t, "先前成功清单", domain.TaskCompleted, "prior")
	requireNoError(t, tg.installTaskProgress(runtimeTurnID, sessionTaskCandidateForBoundary(t, prior), 10))
	saved, used := tg.session.TaskProgress(), tg.resultBudget.TurnUsed()
	results, err := executeReadyFixtureCalls(t, tg, t.Context(), runtimeTurnID, []tool.Invocation{inv})
	if err != nil || len(results) != 1 || results[0].Status() != tool.ResultError || results[0].Code() != "result_budget_exceeded" {
		t.Fatal("task did not produce a paired budget failure", err)
	}
	result := results[0]
	if _, applied := result.TaskUpdate(); applied || result.TaskInput().IsZero() || !tg.session.TaskProgress().Equal(saved) || tg.session.executionBlocked.Load() {
		t.Fatal("budget failure changed task state or lost input")
	}
	if tg.ordered[0].ticket != nil || tg.resultBudget.TurnUsed() != used+result.Budget().ActualBytes() {
		t.Fatal("task budget was not committed exactly once")
	}
	requireNoError(t, tg.commitToolOutputs(t.Context(), runtimeTurnID))
	if len(conversation.results) != 1 || conversation.results[0].ProviderCallID() != inv.ProviderCallID() ||
		conversation.results[0].Preview() != result.Preview() || conversation.results[0].Code() != result.Code() {
		t.Fatal("budget failure native output changed identity or frozen result")
	}
}

// sessionTaskCandidateForBoundary 只构造工具候选，不声称对应结果已经落盘。
func sessionTaskCandidateForBoundary(t *testing.T, inv tool.Invocation) tool.InvocationResult {
	t.Helper()
	v, _ := inv.Task()
	result, err := tool.NewTaskInvocationResult(v)
	requireNoError(t, err)
	return result
}

type taskRejectingOutputConversation struct {
	*fakeConversation
	checks int
}

func (c *taskRejectingOutputConversation) Validate(output tool.ModelOutput) error {
	if output.Validate() != nil || output.Result().Status() != tool.ResultSuccess {
		return errors.New("invalid task preflight candidate")
	}
	c.checks++
	return errors.New("injected encoded output limit")
}

func (c *taskRejectingOutputConversation) PrepareToolOutputPreflight(inv tool.Invocation) (provider.ToolOutputPreflight, error) {
	if inv.Validate() != nil || inv.Capability() != tool.CapabilityTaskProgress {
		return nil, errors.New("invalid task preflight invocation")
	}
	return c, nil
}

func TestTaskOutputPreflightRejectionPairsBudgetFailureAndKeepsPriorState(t *testing.T) {
	j := &fakeJournal{sequence: 10}
	conversation := &taskRejectingOutputConversation{fakeConversation: &fakeConversation{}}
	executor := &taskCountingExecutor{}
	config := testRuntimeConfig(t, j)
	config.ToolBinding = testRuntimeToolBinding(t, func(tools *tool.Components) { tools.Task = executor })
	r, err := newFixtureRuntime(conversation, config)
	requireNoError(t, err)
	tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
	inv := taskRuntimeInvocation(t, "候选不能部分成功", domain.TaskInProgress, "rejected-output")
	checkTaskBudgetFailure(t, tg, inv, conversation.fakeConversation)
	if conversation.checks != 1 || executor.calls.Load() != 1 {
		t.Fatal("output preflight or execution was skipped or repeated")
	}
	batches := j.snapshot()
	if len(batches) != 3 || len(batches[0]) != 1 || batches[0][0].EventKind() != session.EventToolExecutionStarted ||
		len(batches[1]) != 1 || len(batches[2]) != 1 || batches[2][0].EventKind() != session.EventProviderNativeCommit {
		t.Fatal("preflight rejection changed the admission, result or output order")
	}
	draft := batches[1][0]
	payload, err := session.DecodeToolCallResultPayload(session.Record{EventKind: draft.EventKind(), Payload: draft.PayloadBytes()})
	if err != nil || payload.Status != tool.ResultError || payload.TaskMetadata == nil || payload.TaskMetadata.Update != nil {
		t.Fatal("encoded failure contains applied task metadata", err)
	}
}
