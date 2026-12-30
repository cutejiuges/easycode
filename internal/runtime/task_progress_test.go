package runtime

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
	"easycode/internal/tool/builtin"
)

func taskRuntimeFixture(t *testing.T, journal Journal) *Runtime {
	t.Helper()
	c := &fakeConversation{}
	config := testRuntimeConfig(t, journal)
	config.ToolBinding = testRuntimeToolBinding(t, func(tools *tool.Components) { tools.Task = builtin.NewTaskExecutor() })
	r, err := newFixtureRuntime(c, config)
	requireNoError(t, err)
	return r
}

func taskRuntimeInvocation(t *testing.T, label string, status domain.TaskStatus, call string) tool.Invocation {
	t.Helper()
	var items []domain.TaskStep
	if label != "" {
		step, err := domain.NewTaskStep(label, "", status)
		requireNoError(t, err)
		items = []domain.TaskStep{step}
	}
	update, err := domain.NewTaskUpdate(items, "进度说明")
	requireNoError(t, err)
	input, err := tool.NewTaskInput(tool.TaskProfileUpdatePlan, update)
	requireNoError(t, err)
	ready, err := tool.NewTaskReadyCall(tool.ProviderCallID(call), input)
	requireNoError(t, err)
	id, _ := tool.GenerateInvocationID()
	inv, err := tool.NewInvocation(id, ready)
	requireNoError(t, err)
	return inv
}

// resultAdmissionJournal 用明确接收边界注入取消，避免依赖调度概率。
type resultAdmissionJournal struct {
	fakeJournal
	before  bool
	entered chan struct{}
	release chan struct{}
	gated   atomic.Bool
	group   *toolGroup
	tickets []*tool.ResultBudgetTicket
}

func (j *resultAdmissionJournal) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	if j.group != nil && len(drafts) == 1 && drafts[0].EventKind() == session.EventToolCallResult {
		j.tickets = append(j.tickets, j.group.ordered[0].ticket)
	}

	if len(drafts) == 1 && drafts[0].EventKind() == session.EventToolCallResult && j.gated.CompareAndSwap(false, true) {
		close(j.entered)
		<-j.release
		if j.before && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return j.fakeJournal.AppendBatch(context.WithoutCancel(ctx), drafts)
}

func TestTaskRejectsMissingOrForeignBudgetBeforeAdmission(t *testing.T) {
	journal := &fakeJournal{}
	tg := &toolGroup{session: taskRuntimeFixture(t, journal), resultBudget: tool.NewResultBudget()}
	budget := tg.resultBudget
	requireNoError(t, budget.BeginSample(2))
	first := taskRuntimeInvocation(t, "第一步", domain.TaskPending, "first")
	next := taskRuntimeInvocation(t, "第二步", domain.TaskPending, "next")
	seedRuntimeToolCall(t, tg, runtimeTurnID, first, 0, 0)
	seedRuntimeToolCall(t, tg, runtimeTurnID, next, 0, 1)
	reject := func(inv tool.Invocation) {
		t.Helper()
		if _, _, err := tg.executeExclusiveCall(t.Context(), nil, runtimeTurnID, inv); err == nil || len(journal.snapshot()) != 0 || budget.TurnUsed() != 0 {
			t.Fatal("invalid budget reached execution or charged a result")
		}
	}
	tg.resultBudget = nil
	reject(first)
	tg.resultBudget = budget
	ticket, err := budget.Reserve(first.Capability(), false)
	requireNoError(t, err)
	tg.ordered[0].ticket = ticket
	reject(next)
	requireNoError(t, ticket.AbortReservation())
	reject(first)
}

func TestTaskResultAdmissionCancellationAndSyncProjection(t *testing.T) {
	for _, before := range []bool{true, false} {
		name := "after_acceptance"
		if before {
			name = "before_acceptance"
		}
		t.Run(name, func(t *testing.T) {
			j := &resultAdmissionJournal{before: before, entered: make(chan struct{}), release: make(chan struct{})}
			r := taskRuntimeFixture(t, j)
			tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
			j.group = tg
			requireNoError(t, tg.resultBudget.BeginSample(1))
			inv := taskRuntimeInvocation(t, "验证结果", domain.TaskInProgress, "task")
			seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			type outcome struct {
				result tool.InvocationResult
				err    error
			}
			done := make(chan outcome, 1)
			var notifications atomic.Int32
			tg.emit = func(e protocol.Event) {
				if e.Kind == protocol.EventTaskProgressUpdated {
					if r.TaskProgress().Kind() != domain.TaskProgressSnapshot {
						t.Error("notification before projection")
					}
					notifications.Add(1)
				}
			}
			go func() {
				result, _, err := tg.executeExclusiveCall(ctx, tg.emit, runtimeTurnID, inv)
				done <- outcome{result, err}
			}()
			<-j.entered
			if r.TaskProgress().Kind() != domain.TaskProgressNone {
				t.Fatal("candidate escaped before Sync")
			}
			cancel()
			select {
			case <-done:
				t.Fatal("owner abandoned pending resolution")
			default:
			}
			close(j.release)
			got := <-done
			if got.err != nil || r.executionBlocked.Load() || j.Poisoned() {
				t.Fatalf("normal cancellation poisoned: %v", got.err)
			}
			want := tool.ResultSuccess
			if before {
				want = tool.ResultCancelled
			}
			if got.result.Status() != want || tg.ordered[0].ticket != nil || tg.resultBudget.BodyExhausted() || tg.resultBudget.TurnUsed() != got.result.Budget().ActualBytes() {
				t.Fatalf("result/ticket mismatch: %s", got.result.Status())
			}
			batches := j.snapshot()
			if len(batches) != 2 || batches[0][0].EventKind() != session.EventToolExecutionStarted || batches[1][0].EventKind() != session.EventToolCallResult {
				t.Fatal("duplicate result or admission")
			}
			if before {
				if len(j.tickets) != 2 || j.tickets[0] == nil || j.tickets[0] != j.tickets[1] {
					t.Fatal("cancelled result did not reuse its sole ticket")
				}
				if r.TaskProgress().Kind() != domain.TaskProgressNone || notifications.Load() != 0 {
					t.Fatal("cancelled candidate applied")
				}
			} else {
				state := r.TaskProgress()
				source, _ := state.Source()
				if source.ResultSequence() != 2 || source.InvocationID() != string(inv.InvocationID()) || notifications.Load() != 1 {
					t.Fatal("source did not use actual synced result")
				}
				// 同一调用重入只返回冻结结果，不增加记录或再次应用。
				again, _, err := tg.executeExclusiveCall(context.Background(), tg.emit, runtimeTurnID, inv)
				if err != nil || again.Status() != tool.ResultSuccess || len(j.snapshot()) != 2 || notifications.Load() != 1 {
					t.Fatal("durable success was repeated", err)
				}
			}
		})
	}
}

func TestTaskResultFailuresRetainPriorStateAndStopAdmission(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		j := &fakeJournal{sequence: 10, failAt: failAt}
		r := taskRuntimeFixture(t, j)
		tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
		requireNoError(t, tg.resultBudget.BeginSample(1))
		old := taskRuntimeInvocation(t, "原清单", domain.TaskCompleted, "old")
		requireNoError(t, tg.installTaskProgress(runtimeTurnID, sessionTaskCandidateForBoundary(t, old), 10))
		inv := taskRuntimeInvocation(t, "候选清单", domain.TaskPending, "new")
		seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
		_, _, err := tg.executeExclusiveCall(context.Background(), tg.emit, runtimeTurnID, inv)
		state := r.TaskProgress()
		source, _ := state.Source()
		if err == nil || !r.executionBlocked.Load() || source.ResultSequence() != 10 {
			t.Fatal("uncertain write applied candidate", err)
		}
		if _, err := executeReadyFixtureCalls(t, tg, context.Background(), runtimeTurnID, []tool.Invocation{inv}); err == nil {
			t.Fatal("poisoned owner admitted more work")
		}
	}
}

// taskJournalFacts 按零起点夹具的实际提交顺序定位记录，保留跨批次序号。
func taskJournalFacts(batches [][]session.RecordDraft) map[session.EventKind][]session.Record {
	facts := make(map[session.EventKind][]session.Record)
	for i, d := range slices.Concat(batches...) {
		kind := d.EventKind()
		facts[kind] = append(facts[kind], session.Record{Sequence: uint64(i + 1), TurnID: d.TurnID(), EventKind: kind, Payload: d.PayloadBytes()})
	}
	return facts
}

func TestTaskReplacementRegressionClearAndOrderedReadBarrier(t *testing.T) {
	j := &fakeJournal{}
	r := taskRuntimeFixture(t, j)
	tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
	reads := testRuntimeInvocations(t, 2)
	read, after := reads[0], reads[1]
	task := taskRuntimeInvocation(t, "检查代码", domain.TaskCompleted, "task-complete")
	results, err := executeReadyFixtureCalls(t, tg, context.Background(), runtimeTurnID, []tool.Invocation{read, task, after})
	if err != nil || len(results) != 3 {
		t.Fatal("ordered sample failed", err)
	}
	var resultsOrder []tool.InvocationID
	for _, record := range taskJournalFacts(j.snapshot())[session.EventToolCallResult] {
		payload, err := session.DecodeToolCallResultPayload(record)
		requireNoError(t, err)
		resultsOrder = append(resultsOrder, payload.InvocationID)
	}
	if !slices.Equal(resultsOrder, []tool.InvocationID{read.InvocationID(), task.InvocationID(), after.InvocationID()}) {
		t.Fatal("exclusive task crossed read barrier", resultsOrder)
	}
	if r.TaskProgress().Kind() != domain.TaskProgressSnapshot {
		t.Fatal("all completed deleted list")
	}
	for i, inv := range []tool.Invocation{taskRuntimeInvocation(t, "检查代码", domain.TaskPending, "regress"), taskRuntimeInvocation(t, "", domain.TaskPending, "clear")} {
		if _, err := executeReadyFixtureCalls(t, &toolGroup{session: r, resultBudget: tg.resultBudget}, context.Background(), runtimeTurnID, []tool.Invocation{inv}); err != nil {
			t.Fatal(err)
		}
		update, _ := r.TaskProgress().Update()
		if i == 0 && update.Items()[0].Status() != domain.TaskPending {
			t.Fatal("valid regression rejected")
		}
	}
	if r.TaskProgress().Kind() != domain.TaskProgressClear {
		t.Fatal("clear lost its durable identity")
	}
	tg.ordered[0], tg.ordered[1] = tg.ordered[1], tg.ordered[0]
	if tg.commitToolOutputs(context.Background(), runtimeTurnID) == nil {
		t.Fatal("reordered results were paired")
	}

}

func TestTaskQueryIsCoherentWhileResultSyncIsPendingAndDoesNoIO(t *testing.T) {
	j := &resultAdmissionJournal{entered: make(chan struct{}), release: make(chan struct{})}
	r := taskRuntimeFixture(t, j)
	tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
	requireNoError(t, tg.resultBudget.BeginSample(1))
	inv := taskRuntimeInvocation(t, "等待落盘", domain.TaskInProgress, "pending")
	seedRuntimeToolCall(t, tg, runtimeTurnID, inv, 0, 0)
	done := make(chan error, 1)
	go func() {
		_, _, err := tg.executeExclusiveCall(context.Background(), tg.emit, runtimeTurnID, inv)
		done <- err
	}()
	<-j.entered
	loop, err := NewAgentLoop(r, DefaultAgentLoopConfig())
	requireNoError(t, err)
	state := newAgentLoopRunState(context.Background(), loop)
	query := func(id protocol.RequestID, want domain.TaskProgressKind) {
		t.Helper()
		before := len(j.snapshot())
		command, _ := protocol.NewQueryTasksCommand(id)
		reply := make(chan loopCommandResponse, 1)
		state.handleCommand(t.Context(), loopCommandRequest{command: command, result: reply})
		got := <-reply
		if got.err != nil || got.result.Disposition() != protocol.CommandDispositionQueried {
			t.Fatal("query admission", got.err)
		}
		first := <-loop.outputs
		second := <-loop.outputs
		response, ok := first.CommandResult()
		if !ok || response.RequestID() != id {
			t.Fatal("query response did not precede snapshot")
		}
		event, ok := second.ContextEvent()
		payload, err := protocol.DecodeTaskProgressSnapshot(event)
		if !ok || err != nil || payload.Progress.Kind() != want || event.TurnID != "" || event.CompactionID != "" || second.RequestID() != id {
			t.Fatal("query coherent scope", err)
		}
		if len(j.snapshot()) != before {
			t.Fatal("query appended journal")
		}
	}
	query("pending", domain.TaskProgressNone)
	close(j.release)
	requireNoError(t, <-done)
	query("committed", domain.TaskProgressSnapshot)
}

// taskCountingExecutor 记录任何恢复期间错误的重新执行。
type taskCountingExecutor struct{ calls atomic.Int32 }

func (e *taskCountingExecutor) Execute(ctx context.Context, inv tool.TaskInvocation) tool.InvocationResult {
	e.calls.Add(1)
	return builtin.NewTaskExecutor().Execute(ctx, inv)
}

func TestTaskSuccessRemainsAppliedAfterNativeOutputSyncFailure(t *testing.T) {
	j := &fakeJournal{failAt: 3}
	r := taskRuntimeFixture(t, j)
	tg := &toolGroup{session: r, resultBudget: tool.NewResultBudget()}
	inv := taskRuntimeInvocation(t, "先保存清单", domain.TaskPending, "task")
	_, err := executeReadyFixtureCalls(t, tg, context.Background(), runtimeTurnID, []tool.Invocation{inv})
	requireNoError(t, err)
	before := r.TaskProgress()
	if before.Kind() != domain.TaskProgressSnapshot {
		t.Fatal("task waited for native outputs")
	}
	if err := tg.commitToolOutputs(context.Background(), runtimeTurnID); err == nil || !r.executionBlocked.Load() {
		t.Fatal("native Sync failure was not fatal")
	}
	if !r.TaskProgress().Equal(before) || len(j.snapshot()) != 2 {
		t.Fatal("native output failure rolled back durable task")
	}
}

func TestTaskIsExclusiveWithoutApprovalHookOrGrantAuthority(t *testing.T) {
	j := &fakeJournal{}
	r, _, runner, _ := hookRuntimeFixture(t, j, 1)
	// 次项在采样时没有明确拒绝，但任务执行只接受明确允许，不能转交人审。
	first, _ := taskRuntimeInvocation(t, "仅报告进度", domain.TaskCompleted, "task").ReadyCall()
	second, _ := taskRuntimeInvocation(t, "拒绝候选", domain.TaskPending, "denied").ReadyCall()
	r.tools.Policy = callPolicyOverride{second.ProviderCallID(), tool.PolicyAsk}
	executor := &taskCountingExecutor{}
	r.tools.Task = executor
	c := r.conversation.(*fakeConversation)
	c.stream = fixedStream(completedProviderEventWithSample(t, newPreparedSampleWithReady(t, first, second)))
	c.onFinalize = func() {
		c.stream = fixedStream(completedProviderEventWithSample(t, newPreparedSample(t, func() {})))
	}
	var saved domain.TaskProgressState
	updates := 0
	err := r.runFixtureTurn(t.Context(), runtimeInputs("progress"), func(e protocol.Event) {
		switch e.Kind {
		case protocol.EventToolApprovalRequested, protocol.EventHookTrustRequested, protocol.EventHookActivity:
			t.Error("task requested mutation authority", e.Kind)
		case protocol.EventTaskProgressUpdated:
			payload, err := protocol.DecodeTaskProgressUpdated(e)
			requireNoError(t, err)
			saved = payload.Progress
			updates++
		}
	})
	requireNoError(t, err)
	if runner.runs != 0 || runner.preflights != 0 || r.approvals.patchGrant.Load() || r.approvals.writeGrant.Load() {
		t.Fatal("task acquired mutation authority")
	}
	contents, _ := saved.Update()
	if updates != 1 || saved.Counts().Completed != 1 || !contents.Equal(first.TaskInput().Update()) ||
		!saved.Equal(r.TaskProgress()) || executor.calls.Load() != 1 {
		t.Fatal("denied task executed or replaced the first result")
	}
	batches := j.snapshot()
	facts := taskJournalFacts(batches)
	starts, results := facts[session.EventToolExecutionStarted], facts[session.EventToolCallResult]
	if len(c.results) != 2 || len(batches) < 3 || c.prepareCalls.Load() != 1 || c.finalized.Load() != 1 ||
		len(facts[session.EventToolApprovalDecided]) != 0 || len(starts) != 1 || len(results) != 2 {
		t.Fatal("unexpected admission or output accounting")
	}
	started, err := session.DecodeToolExecutionStartedPayload(starts[0])
	requireNoError(t, err)
	source, ok := saved.Source()
	if !ok || started.InvocationID != c.results[0].InvocationID() || source.InvocationID() != string(started.InvocationID) ||
		source.ResultSequence() != results[0].Sequence || source.TurnID() != results[0].TurnID {
		t.Fatal("task admission or projection did not identify the first committed update")
	}
	batch := batches[2]
	if _, applied := c.results[1].TaskUpdate(); applied || len(batch) != 4 || c.results[0].Status() != tool.ResultSuccess ||
		c.results[1].Status() != tool.ResultDenied || c.results[1].Code() != "permission_denied" {
		t.Fatal("invalid paired task results")
	}
	for i, call := range []tool.ReadyCall{first, second} {
		draft := batch[i+2]
		ready, err := session.DecodeToolCallReadyPayload(session.Record{EventKind: draft.EventKind(), Payload: draft.PayloadBytes()})
		requireNoError(t, err)
		inv, err := ready.Domain()
		requireNoError(t, err)
		stored, err := session.DecodeToolCallResultPayload(results[i])
		requireNoError(t, err)
		frozen, err := stored.Domain(inv)
		requireNoError(t, err)
		result := c.results[i]
		if ready.ProviderCallID != call.ProviderCallID() || result.InvocationID() != ready.InvocationID || result.ProviderCallID() != ready.ProviderCallID ||
			!result.TaskInput().Equal(call.TaskInput()) || !frozen.TaskInput().Equal(result.TaskInput()) ||
			frozen.Status() != result.Status() || frozen.Code() != result.Code() || frozen.Preview() != result.Preview() {
			t.Fatal("task output differs from its ready call or durable result", i)
		}
	}
}

// callPolicyOverride 只替换指定调用的策略分类，其他调用仍走生产默认策略。
type callPolicyOverride struct {
	call     tool.ProviderCallID
	decision tool.PolicyDecision
}

func (p callPolicyOverride) Decide(call tool.ReadyCall) tool.PolicyDecision {
	if call.ProviderCallID() == p.call {
		return p.decision
	}
	return tool.NewApprovalPolicy().Decide(call)
}
