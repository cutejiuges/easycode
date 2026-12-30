package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func TestReplayPlannerRejectsParallelCompletionOrderPersistence(t *testing.T) {
	for _, test := range []struct {
		name      string
		want      string
		lateStart bool
	}{
		{name: "out-of-order-result", want: "order"},
		{name: "late-start-before-committed-outputs", want: "read result preceded group admission", lateStart: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newReplayFixture(t)
			fixture.appendMetadata()
			fixture.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
			fixture.appendInitialInputs(testTurnID)
			read := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ab", "call-0")
			glob := testReplayGlobInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ac", "call-1")
			fixture.appendBatch(
				mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()),
				mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)),
				mustReadyDraftForReplay(t, read, 0, 0),
				mustReadyDraftForReplay(t, glob, 0, 1),
			)
			fixture.appendBatch(mustStartedDraftForReplay(t, read))
			if test.lateStart {
				fixture.appendBatch(mustResultDraftForReplay(t, read))
			}
			fixture.appendBatch(mustStartedDraftForReplay(t, glob))
			fixture.appendBatch(mustResultDraftForReplay(t, glob))
			if test.lateStart {
				fixture.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
			}
			requireReplayRejection(t, fixture.loaded(), test.want)
		})
	}
}

func TestPrivateReceiptRejectsUnconfirmedAnswer(t *testing.T) {
	v := AgentCompletion{Origin: domain.ContentFingerprint([]byte("origin")), Terminal: 5, Code: "subagent_cancelled", Preview: "partial answer"}
	b, err := tool.NewResultBudgetMetadata(1024, len(v.Preview), tool.BudgetPreserved)
	requireNoError(t, err)
	v.Budget = b
	if _, err := NewAgentFinishedDraft(testTurnID, v); err == nil {
		t.Fatal("cancelled child exposed a partial answer")
	}
	raw, err := encodeDraft(EventAgentFinished, "", testTurnID, v)
	requireNoError(t, err)
	if err := raw.validate(); err == nil {
		t.Fatal("accepted inconsistent completion on replay")
	}
}

func TestReplayDuplicateAgentAcrossTurns(t *testing.T) {
	f := newReplayFixture(t)
	f.appendMetadata()
	input := tool.AgentInput{Role: domain.Review, Description: "Review", Prompt: "Check usage"}
	call, err := tool.NewAgentReadyCall("review", input)
	requireNoError(t, err)
	child, err := domain.GenerateThreadID()
	requireNoError(t, err)
	link := domain.AgentLink{Child: child, Role: input.Role, Input: input.Digest(), Config: domain.ContentFingerprint([]byte("fixed")), Allowance: domain.MaxAgentPreviewBytes}
	for i := 0; i < 2; i++ {
		turn, err := domain.GenerateTurnID()
		requireNoError(t, err)
		f.appendBatch(mustDraft(t, EventTurnStarted, turn, TurnStartedPayload{}))
		f.appendInitialInputs(turn)
		id, err := tool.GenerateInvocationID()
		requireNoError(t, err)
		inv, err := tool.NewInvocation(id, call)
		requireNoError(t, err)
		ready, err := NewToolCallReadyDraft(turn, inv, 0, 0)
		requireNoError(t, err)
		f.appendBatch(mustDraft(t, EventProviderNativeCommit, turn, validNativeCommit()), mustDraft(t, EventSampleUsage, turn, testSampleUsage(t)), ready)
		start, err := NewAgentStartedDraft(turn, id, link)
		requireNoError(t, err)
		f.appendBatch(start)
		if i == 0 {
			result, err := NewToolCallResultDraft(turn, tool.NewInvocationErrorResult(inv, tool.ResultError, "subagent_start_failed", ""))
			requireNoError(t, err)
			f.appendBatch(result)
			f.appendBatch(mustDraft(t, EventProviderNativeCommit, turn, validToolOutputsCommit()))
			f.appendBatch(mustDraft(t, EventTurnFailed, turn, TurnFailedPayload{Code: "turn_failed"}))
			replayBoth(t, f.loaded())
		}
	}
	requireReplayRejection(t, f.loaded(), "repeated subagent identity")
}

func TestReplayBackgroundAgent(t *testing.T) {
	f := newReplayFixture(t)
	f.appendMetadata()
	f.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
	f.appendInitialInputs(testTurnID)
	a := tool.AgentInput{Role: domain.Explore, Description: "配置 \"A\"", Prompt: "private task"}
	ready, _ := tool.NewAgentReadyCall("trace", a)
	inv, _ := tool.NewInvocation("01890f3e-7bcd-7abc-8abc-0123456789ac", ready)
	link := domain.AgentLink{Child: "01890f3e-7bcd-7abc-8abc-0123456789ae", Role: a.Role, Input: a.Digest(), Config: domain.ContentFingerprint(nil), Allowance: domain.MaxAgentPreviewBytes}
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)), mustReadyDraftForReplay(t, inv, 0, 0))
	start, err := NewAgentStartedDraft(testTurnID, inv.InvocationID(), link)
	requireNoError(t, err)
	pos := f.next
	f.appendBatch(start)
	for _, seq := range []uint64{pos + 1, pos} {
		h, err := tool.NewAgentHandoff(inv, seq, link.Allowance)
		requireNoError(t, err)
		d, err := NewToolCallResultDraft(testTurnID, h)
		requireNoError(t, err)
		f.appendBatch(d)
		if seq != pos {
			requireReplayRejection(t, f.loaded(), "input evidence")
			f.records = f.records[:len(f.records)-1]
			f.next--
		}
	}
	b, ok := replayBoth(t, f.loaded()).PendingAgent()
	if !ok {
		t.Fatal("missing independent obligation")
	}
	d, _, err := NewBackgroundAgentFinishedDraft(b, tool.InputResultRecovery, tool.InvocationResult{})
	requireNoError(t, err)
	raw, err := os.ReadFile("testdata/current/background_agent_interrupted.json")
	if err != nil || strings.TrimSpace(string(raw)) != string(d.PayloadBytes()) {
		t.Fatalf("frozen settlement %s", d.PayloadBytes())
	}
	f.appendBatch(d)
	requireReplayRejection(t, f.loaded(), "settlement out of order")
	f.records = f.records[:len(f.records)-1]
	f.next--
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	// 取消等待中的写入后，排在它后面的只读调用也只能取消或补偿。
	wait := *f
	in, _ := tool.NewWriteInput("note", "new")
	write, _ := tool.NewWriteReadyCall("write", in)
	blocked, _ := tool.NewInvocation("01890f3e-7bcd-7abc-8abc-0123456789af", write)
	later := testReplayGlobInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ab", "later")
	wait.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)),
		mustReadyDraftForReplay(t, blocked, 1, 0), mustReadyDraftForReplay(t, later, 1, 1))
	cancel := func(inv tool.Invocation) RecordDraft {
		draft, err := NewToolCallResultDraft(testTurnID, tool.NewInvocationErrorResult(inv, tool.ResultCancelled, "cancelled", "Tool cancelled"))
		requireNoError(t, err)
		return draft
	}
	wait.appendBatch(cancel(blocked))
	invalid := wait
	invalid.appendBatch(mustStartedDraftForReplay(t, later))
	requireReplayRejection(t, invalid.loaded(), "cancelled wait")
	wait.appendBatch(cancel(later))
	wait.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	wait.appendBatch(mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "user_cancelled", Cancelled: true}))
	replayBoth(t, wait.loaded())
	f.appendBatch(mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "session_interrupted"}))
	f.appendBatch(d)
	plan := replayBoth(t, f.loaded())
	report, ok := plan.PendingReport()
	if !ok || plan.HasRecoveryWork() {
		t.Fatal("settled report requires no repair")
	}
	turn, _ := domain.GenerateTurnID()
	f.appendBatch(mustDraft(t, EventTurnStarted, turn, TurnStartedPayload{}))
	f.appendInitialInputs(turn)
	value, err := report.Context(domain.AssistantSampleReference{TurnID: turn})
	if err != nil || strings.Contains(value.Text, a.Prompt) || !strings.Contains(value.Text, "配置") {
		t.Fatal("wrong public report", err)
	}
	commit := validNativeCommit()
	commit.Agent = &value.Delivery
	delivery := mustDraft(t, EventProviderNativeCommit, turn, commit)
	f.appendBatch(delivery)
	plan = replayBoth(t, f.loaded())
	if _, pending := plan.PendingReport(); pending || plan.Tools[0].Settlement.Delivered == 0 {
		t.Fatal("unconsumed delivery")
	}
	f.appendBatch(delivery)
	requireReplayRejection(t, f.loaded(), "unexpected subagent report")
}

func TestReplayAgentPairs(t *testing.T) {
	f := newReplayFixture(t)
	f.appendMetadata()
	f.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
	f.appendInitialInputs(testTurnID)
	sample := []RecordDraft{mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t))}
	var inv [4]tool.Invocation
	var starts, results [4]RecordDraft
	input := tool.AgentInput{Role: domain.Explore, Description: "Trace", Prompt: "Trace usage"}
	for i := range inv {
		ready, err := tool.NewAgentReadyCall(tool.ProviderCallID(fmt.Sprintf("child-%d", i)), input)
		requireNoError(t, err)
		id, _ := tool.GenerateInvocationID()
		inv[i], err = tool.NewInvocation(id, ready)
		requireNoError(t, err)
		sample = append(sample, mustReadyDraftForReplay(t, inv[i], 0, uint32(i)))
		child, _ := domain.GenerateThreadID()
		starts[i], err = NewAgentStartedDraft(testTurnID, id, domain.AgentLink{Child: child, Role: input.Role, Input: input.Digest(), Config: domain.ContentFingerprint(nil), Allowance: domain.MaxAgentPreviewBytes})
		requireNoError(t, err)
		results[i], err = NewToolCallResultDraft(testTurnID, tool.NewInvocationErrorResult(inv[i], tool.ResultError, "subagent_start_failed", ""))
		requireNoError(t, err)
	}
	f.appendBatch(sample...)
	appendFacts := func(prefix replayFixture, facts ...RecordDraft) replayFixture {
		prefix.records = prefix.records[:len(prefix.records):len(prefix.records)]
		for _, d := range facts {
			prefix.appendBatch(d)
		}
		return prefix
	}
	pair := appendFacts(*f, starts[0], starts[1])
	cancelled, err := NewToolCallResultDraft(testTurnID, tool.NewInvocationErrorResult(inv[0], tool.ResultCancelled, "subagent_cancelled", tool.AgentFailure("subagent_cancelled")))
	requireNoError(t, err)
	cancelledPair := appendFacts(pair, cancelled, results[1])
	replayBoth(t, cancelledPair.loaded())
	p := replayBoth(t, pair.loaded()).TurnRecovery().(ToolRecoveryPlan)
	if _, err := p.WithAgentEvidence(inv[1].InvocationID(), tool.InvocationResult{}); err == nil {
		t.Fatal("out-of-order evidence")
	}
	partial, err := p.WithAgentEvidence(inv[0].InvocationID(), tool.InvocationResult{})
	requireNoError(t, err)
	if _, err := partial.WithAgentEvidence(inv[0].InvocationID(), tool.InvocationResult{}); err == nil || partial.CheckAgentEvidence() == nil {
		t.Fatal("incomplete evidence")
	}
	for _, test := range []struct {
		prefix replayFixture
		cause  string
	}{
		{appendFacts(pair, starts[2]), "unfinished"},
		{appendFacts(pair, results[0], starts[2]), "overlapping"},
		{appendFacts(pair, results[1]), "order"},
	} {
		requireReplayRejection(t, test.prefix.loaded(), test.cause)
	}
	for _, prefix := range []replayFixture{appendFacts(pair, results[0]), appendFacts(pair, results[0], results[1], starts[2], starts[3]), appendFacts(*f, starts[0], results[0], starts[1], starts[2])} {
		replayBoth(t, prefix.loaded())
	}
	duplicate := p.Calls()
	duplicate[1].Invocation = duplicate[0].Invocation
	if _, err := NewToolRecoveryPlan(testTurnID, 1, duplicate, ToolOutputsPending); err == nil {
		t.Error("one invocation can cover both gaps")
	}
	calls := p.Calls()
	calls[0].Agent.Allowance--
	if _, err := NewToolRecoveryPlan(testTurnID, 1, calls, ToolOutputsPending); err == nil {
		t.Fatal("short overlap allowance")
	}
	recovery := func(i int, code string) RecordDraft {
		r, err := tool.FinalizeResult(tool.NewInvocationErrorResult(inv[i], tool.AgentStatus(code), code, ""), tool.SafetyResultBytes, tool.BudgetRecovery)
		requireNoError(t, err)
		d, err := NewToolCallResultDraft(testTurnID, r)
		requireNoError(t, err)
		return d
	}
	gap := appendFacts(pair, recovery(0, "outcome_uncertain"))
	illegal := appendFacts(gap, results[1])
	requireReplayRejection(t, illegal.loaded(), "unexpected execution")
	code := "subagent_run_failed"
	text := tool.AgentFailure(code)
	b, _ := tool.NewResultBudgetMetadata(domain.MaxAgentPreviewBytes, len(text), tool.BudgetPreserved)
	r, err := tool.NewAgentResult(inv[1], code, text, &tool.AgentReceipt{Child: calls[1].Agent.Child, Sequence: 3, Digest: domain.ContentFingerprint(nil)}, b)
	requireNoError(t, err)
	proof, err := NewToolCallResultDraft(testTurnID, r)
	requireNoError(t, err)
	mixed := appendFacts(gap, proof)
	completed := replayBoth(t, mixed.loaded()).TurnRecovery().(ToolRecoveryPlan).Calls()
	completed[1].Agent.Child, _ = domain.GenerateThreadID()
	if _, err := NewToolRecoveryPlan(testTurnID, 1, completed, ToolOutputsPending); err == nil {
		t.Error("accepted another child's result")
	}
	// 启动失败即使没有凭据，也必须有父侧准入。
	unstarted := appendFacts(*f, starts[0], results[0])
	completed = replayBoth(t, unstarted.loaded()).TurnRecovery().(ToolRecoveryPlan).Calls()
	completed[0].Agent, completed[0].StartedSequence = domain.AgentLink{}, 0
	if _, err := NewToolRecoveryPlan(testTurnID, 1, completed, ToolOutputsPending); err == nil {
		t.Error("accepted a startup failure without admission")
	}
	illegal = appendFacts(mixed, starts[2])
	requireReplayRejection(t, illegal.loaded(), "after settlement")
	paired := appendFacts(mixed, recovery(2, "session_interrupted_before_execution"), recovery(3, "session_interrupted_before_execution"), mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	if replayBoth(t, paired.loaded()).TurnRecovery().(ToolRecoveryPlan).Outputs() != ToolOutputsPairedUncertain {
		t.Fatal("lost uncertainty")
	}
	illegal = appendFacts(paired, mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "session_interrupted"}))
	requireReplayRejection(t, illegal.loaded(), "reason mismatch")
	paired.appendBatch(sample[:2]...)
	requireReplayRejection(t, paired.loaded(), "sample batch placement")
}

func TestReplayPlannerReportsToolRecoveryStates(t *testing.T) {
	fixture := newReplayFixture(t)
	fixture.appendMetadata()
	if replayBoth(t, fixture.loaded()).LatestLocalTurn != "" {
		t.Fatal("unexpected initial turn")
	}
	fixture.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
	if replayBoth(t, fixture.loaded()).LatestLocalTurn != testTurnID {
		t.Fatal("lost turn before first input")
	}
	fixture.appendInitialInputs(testTurnID)
	invocation := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ab", "call-1")
	sample := mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit())
	usage := mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t))
	fixture.appendBatch(sample, usage, mustReadyDraftForReplay(t, invocation, 0, 0))

	check := func(name string, want ReplayedToolCallState) {
		t.Run(name, func(t *testing.T) {
			plan := replayBoth(t, fixture.loaded())
			group, ok := plan.TurnRecovery().(ToolRecoveryPlan)
			if !ok || group.TurnID() != testTurnID || group.NextSampleIndex() != 1 || !plan.Invocations.Contains(invocation.InvocationID()) {
				t.Fatalf("tool recovery = %#v", group)
			}
			calls := group.Calls()
			if group.Outputs() != ToolOutputsPending || len(calls) != 1 || calls[0].State != want {
				t.Fatalf("pending group = %#v, want %s", group, want)
			}
		})
	}
	check("ready", ReplayedToolCallReady)
	fixture.appendBatch(mustStartedDraftForReplay(t, invocation))
	check("started", ReplayedToolCallStarted)
	fixture.appendBatch(mustResultDraftForReplay(t, invocation))
	check("result", ReplayedToolCallResult)
	fixture.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	t.Run("outputs committed", func(t *testing.T) {
		group, ok := replayBoth(t, fixture.loaded()).TurnRecovery().(ToolRecoveryPlan)
		if !ok || group.TurnID() != testTurnID || group.NextSampleIndex() != 1 || group.Outputs() != ToolOutputsPaired || len(group.Calls()) != 0 {
			t.Fatalf("paired group = %#v", group)
		}
		next := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ac", "call-1")
		duplicate := *fixture
		duplicate.appendBatch(sample, usage, mustReadyDraftForReplay(t, next, 1, 0))
		requireReplayRejection(t, duplicate.loaded(), "provider call ID is duplicated")
		reused := testReplayInvocation(t, "01890f3e-7bcd-7abc-8abc-0123456789ab", "other")
		duplicate = *fixture
		duplicate.appendBatch(sample, usage, mustReadyDraftForReplay(t, reused, 1, 0))
		requireReplayRejection(t, duplicate.loaded(), "tool invocation ID is duplicated")
	})
	t.Run("sample limit", func(t *testing.T) {
		// 第十六个样本可以配对并等待失败收尾，不能再提交一个无调用成功样本。
		for i := uint32(1); i < 16; i++ {
			call := testReplayInvocation(t, fmt.Sprintf("01890f3e-7bcd-7abc-8abc-%012x", i), fmt.Sprintf("next-%d", i))
			fixture.appendBatch(sample, usage, mustReadyDraftForReplay(t, call, i, 0))
			fixture.appendBatch(mustStartedDraftForReplay(t, call))
			fixture.appendBatch(mustResultDraftForReplay(t, call))
			fixture.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
		}
		if group, ok := replayBoth(t, fixture.loaded()).TurnRecovery().(ToolRecoveryPlan); !ok || group.NextSampleIndex() != 16 {
			t.Fatal("lost the final valid group")
		}
		fixture.appendBatch(sample, usage, mustDraft(t, EventTurnCompleted, testTurnID, TurnCompletedPayload{}))
		requireReplayRejection(t, fixture.loaded(), "sample")
	})
}

func replayBoth(t *testing.T, loaded LoadResult) ReplayPlan {
	t.Helper()
	planner := NewReplayPlanner()
	plan, err := planner.Plan(t.Context(), loaded)
	requireNoError(t, err)
	meta, err := planner.PlanMetadata(t.Context(), loaded)
	requireNoError(t, err)
	if meta.Identity != plan.Identity || meta.ServiceID != plan.ServiceID || meta.hasCommittedInput != plan.hasCommittedInput || meta.Title != plan.Title {
		t.Fatal("metadata disagrees with replay")
	}
	return plan
}

func requireReplayRejection(t *testing.T, loaded LoadResult, cause string) {
	t.Helper()
	planner := NewReplayPlanner()
	plan, full := planner.Plan(t.Context(), loaded)
	meta, partial := planner.PlanMetadata(t.Context(), loaded)
	if full == nil || partial == nil || !strings.Contains(full.Error(), cause) || full.Error() != partial.Error() ||
		!reflect.DeepEqual(plan, ReplayPlan{}) || !reflect.DeepEqual(meta, ReplayMetadata{}) {
		t.Fatalf("expected both replay modes to reject %q without a projection: %v, %v", cause, full, partial)
	}
}

func testReplayInvocation(t *testing.T, invocationValue string, callValue string) tool.Invocation {
	t.Helper()
	invocationID, err := tool.ParseInvocationID(invocationValue)
	requireNoError(t, err)
	callID, err := tool.ParseProviderCallID(callValue)
	requireNoError(t, err)
	input, _ := tool.NewReadInput("README.md", 1, 20)
	ready, _ := tool.NewReadReadyCall(callID, input)
	invocation, err := tool.NewInvocation(invocationID, ready)
	requireNoError(t, err)
	return invocation
}

func testReplayGlobInvocation(t *testing.T, invocationValue string, callValue string) tool.Invocation {
	t.Helper()
	invocationID, err := tool.ParseInvocationID(invocationValue)
	requireNoError(t, err)
	callID, err := tool.ParseProviderCallID(callValue)
	requireNoError(t, err)
	input, _ := tool.NewGlobInput("**/*.go", "", 100)
	ready, _ := tool.NewGlobReadyCall(callID, input)
	invocation, err := tool.NewInvocation(invocationID, ready)
	requireNoError(t, err)
	return invocation
}

func mustPatchApprovalDraft(t *testing.T, invocation tool.Invocation, fingerprint tool.CandidateFingerprint, outcome tool.ApprovalOutcome) RecordDraft {
	t.Helper()
	metadata, err := NewApprovalMetadata(invocation)
	requireNoError(t, err)
	source := ApprovalSourceInteractive
	if outcome == tool.ApprovalOutcomeAllowFromSession {
		source = ApprovalSourceSessionGrant
	}
	requestID, _ := tool.ParseApprovalRequestID("018f1d8a-7b5c-7def-8abc-456789abcdef")
	draft, err := NewToolApprovalDecidedDraft(testTurnID, ToolApprovalDecidedPayload{
		RequestID: requestID, InvocationID: invocation.InvocationID(), Fingerprint: fingerprint, Outcome: outcome, Source: source, Metadata: metadata,
	})
	requireNoError(t, err)
	return draft
}

func mustReadyDraftForReplay(t *testing.T, invocation tool.Invocation, sampleIndex uint32, callIndex uint32) RecordDraft {
	t.Helper()
	draft, err := NewToolCallReadyDraft(testTurnID, invocation, sampleIndex, callIndex)
	requireNoError(t, err)
	return draft
}

func mustStartedDraftForReplay(t *testing.T, invocation tool.Invocation) RecordDraft {
	t.Helper()
	draft, err := NewToolExecutionStartedDraft(testTurnID, invocation.InvocationID())
	requireNoError(t, err)
	return draft
}

func mustResultDraftForReplay(t *testing.T, invocation tool.Invocation) RecordDraft {
	t.Helper()
	var result tool.InvocationResult
	switch invocation.Capability() {
	case tool.CapabilityRead:
		readInvocation, _ := invocation.Read()
		result = tool.RenderReadSuccess(readInvocation, "README.md", []string{"content"}, 1)
	case tool.CapabilityGlob:
		globInvocation, _ := invocation.Glob()
		metadata, _ := tool.NewGlobResultMetadata([]string{"main.go"}, false, 0, 1, tool.SearchComplete, tool.SearchSkipCounts{})
		preview, _ := tool.NewModelPreview("main.go\n")
		result, _ = tool.NewGlobInvocationResult(globInvocation, tool.ResultSuccess, "ok", preview, metadata)
	default:
		t.Fatal("unsupported replay invocation capability")
	}
	draft, err := NewToolCallResultDraft(testTurnID, result)
	requireNoError(t, err)
	return draft
}

type replayFixture struct {
	t       *testing.T
	records []Record
	next    uint64
	cwd     string
}

func newReplayFixture(t *testing.T) *replayFixture {
	t.Helper()
	return &replayFixture{t: t, next: 1, cwd: filepath.Clean(t.TempDir())}
}

func (fixture *replayFixture) appendMetadata() {
	fixture.t.Helper()
	fixture.appendBatch(
		mustDraft(fixture.t, EventSessionMeta, "", fixture.sessionMetadata()),
		mustDraft(fixture.t, EventThreadMeta, "", ThreadMetaPayload{Root: true}),
	)
}

func (fixture *replayFixture) sessionMetadata() SessionMetaPayload {
	return SessionMetaPayload{
		RootThreadID: testThreadID, CreatedAt: time.Unix(0, 0).UTC(),
		Provider: domain.ProviderOpenAI, ProviderWire: "responses", Model: "fixture-model",
		ServiceID: testServiceID, CreationCWD: fixture.cwd,
	}
}

func (fixture *replayFixture) appendBatch(drafts ...RecordDraft) {
	fixture.t.Helper()
	batchID := fixture.next
	for index, draft := range drafts {
		record, err := BuildRecord(
			Identity{SessionID: testSessionID, ThreadID: testThreadID}, draft,
			fixture.next, time.Unix(0, 0).UTC(), batchID, uint32(index), uint32(len(drafts)),
		)
		if err != nil {
			fixture.t.Fatal(err)
		}
		sealed, _, err := EncodeRecord(record)
		if err != nil {
			fixture.t.Fatal(err)
		}
		fixture.records = append(fixture.records, sealed)
		fixture.next++
	}
}

func (fixture *replayFixture) loaded() LoadResult {
	return LoadResult{
		Identity: Identity{SessionID: testSessionID, ThreadID: testThreadID},
		Records:  cloneRecords(fixture.records), NextSequence: fixture.next,
	}
}

func validNativeCommit() NativeCommitPayload {
	return NativeCommitPayload{
		Provider: domain.ProviderOpenAI, Wire: "responses", Payload: json.RawMessage(`{"kind":"sample"}`),
	}
}

func validToolOutputsCommit() NativeCommitPayload {
	return NativeCommitPayload{
		Provider: domain.ProviderOpenAI, Wire: "responses", Payload: json.RawMessage(`{"kind":"tool_outputs"}`),
	}
}

func (fixture *replayFixture) appendInitialInputs(turnID domain.TurnID) {
	fixture.t.Helper()
	association, err := domain.NewInputAssociation(turnID, domain.InputInitial, 0, []domain.InputID{domain.InputID(turnID)})
	if err != nil {
		fixture.t.Fatal(err)
	}
	draft, err := NewTurnInputsCommittedDraft(association)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.appendBatch(draft, mustDraft(fixture.t, EventProviderNativeCommit, turnID, NativeCommitPayload{Provider: domain.ProviderOpenAI, Wire: "responses", Payload: json.RawMessage(`{"kind":"user_inputs"}`)}))
}

func TestPermissionReplayRequiresMatchingCompletedDelegation(t *testing.T) {
	const activation = "018f1d8a-7b5c-7def-8abc-456789abcdef"
	in, _ := tool.NewWriteInput("note", "new")
	ready, _ := tool.NewWriteReadyCall("write-1", in)
	inv, err := tool.NewInvocation("01890f3e-7bcd-7abc-8abc-0123456789ac", ready)
	requireNoError(t, err)
	declaration, _ := domain.NewHookDeclaration(domain.HookSourceUser, domain.HookPermissionRequest, domain.HookFeedbackNone, domain.HookDigest(nil), "review", domain.HookMatchWrite, "true", 5)
	plan, _ := domain.NewHookPlan(string(inv.InvocationID()), domain.HookWrite, []domain.HookReference{declaration.Reference})
	id, _ := domain.NewHookRunIdentity(plan, 0)
	metadata, _ := NewApprovalMetadata(inv)
	for _, phase := range []string{"approved", "candidate", "declaration", "missing-start", "unfinished", "trust-only", "missing-approval", "after-denial"} {
		t.Run(phase, func(t *testing.T) {
			f := newReplayFixture(t)
			f.appendMetadata()
			start, _ := NewTurnStartedDraft(testTurnID, activation)
			f.appendBatch(start)
			f.appendInitialInputs(testTurnID)
			f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)), mustReadyDraftForReplay(t, inv, 0, 0))
			target := HookApprovalTarget{RequestID: "01890f3e-7bcd-7abc-8abc-0123456789ae", Fingerprint: domain.HookDigest([]byte("candidate")), Delegated: phase != "trust-only"}
			ref := declaration.Reference
			if phase == "declaration" {
				ref.ID = "other"
			}
			if phase != "missing-start" {
				d, err := NewHookRunStartedDraft(testTurnID, HookRunStarted{ActivationID: activation, Identity: id, Reference: ref, Approval: &target})
				requireNoError(t, err)
				f.appendBatch(d)
			}
			if phase != "unfinished" {
				result := domain.HookRunResult{Identity: id, Origin: "execution", ExitKnown: true, CleanupConfirmed: true, Status: domain.HookContinue, Code: domain.HookOK, Permission: domain.HookPermissionAllow}
				if phase == "after-denial" {
					result.Status, result.Code, result.Permission = domain.HookBlock, domain.HookDenied, ""
				}
				d, err := NewHookRunFinishedDraft(testTurnID, HookRunFinished{ActivationID: activation, Result: result})
				requireNoError(t, err)
				f.appendBatch(d)
			}
			if phase != "missing-approval" {
				if phase == "candidate" {
					target.Fingerprint = domain.HookDigest(nil)
				}
				proof, _ := NewApprovalHookEvidence(plan, 0, domain.HookOK)
				p := ToolApprovalDecidedPayload{RequestID: tool.ApprovalRequestID(target.RequestID), InvocationID: inv.InvocationID(), Metadata: metadata, Fingerprint: tool.CandidateFingerprint(target.Fingerprint), Source: ApprovalSourceHook, Outcome: tool.ApprovalOutcomeAllowOnce, Hook: &proof}
				d, err := NewToolApprovalDecidedDraft(testTurnID, p)
				requireNoError(t, err)
				f.appendBatch(d)
			}
			replay, err := NewReplayPlanner().Plan(t.Context(), f.loaded())
			if phase != "approved" && phase != "missing-approval" {
				if err == nil {
					t.Fatal("accepted unverifiable delegation")
				}
				return
			}
			requireNoError(t, err)
			group, ok := replay.TurnRecovery().(ToolRecoveryPlan)
			if !ok || len(group.Calls()) != 1 {
				t.Fatal("missing approval recovery")
			}
			call := group.Calls()[0]
			if call.State != ReplayedToolCallReady || (call.ApprovalSequence != 0) != (phase == "approved") {
				t.Fatal("recovery elevated or lost approval")
			}
		})
	}
}

func TestLateAsyncToolChecksUseOriginalTurnAndResult(t *testing.T) {
	const activation = "018f1d8a-7b5c-7def-8abc-456789abcdee"
	inv := replayExecInvocation(t)
	f := newReplayFixture(t)
	f.appendMetadata()
	start, _ := NewTurnStartedDraft(testTurnID, activation)
	f.appendBatch(start)
	f.appendInitialInputs(testTurnID)
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validNativeCommit()), mustDraft(t, EventSampleUsage, testTurnID, testSampleUsage(t)), mustReadyDraftForReplay(t, inv, 0, 0))
	fp := tool.NewCandidateFingerprint([]byte("candidate"))
	f.appendBatch(mustPatchApprovalDraft(t, inv, fp, tool.ApprovalOutcomeAllowOnce))
	f.appendBatch(mustStartedDraftForReplay(t, inv))
	f.appendBatch(replayExecResult(t, inv, tool.ResultSuccess, "ok"))
	f.appendBatch(mustDraft(t, EventProviderNativeCommit, testTurnID, validToolOutputsCommit()))
	f.appendBatch(mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "user_cancelled"}))
	target, _ := domain.NewToolHookTarget(string(inv.InvocationID()), domain.HookExec)
	for index, event := range []domain.HookEvent{domain.HookPreToolUse, domain.HookPermissionRequest, domain.HookPostToolUse, domain.HookPostToolUseFailure} {
		ref, _ := domain.NewHookReference(domain.HookSourceProject, event, domain.HookFeedbackNone, domain.HookDigest(nil), "observe-"+string(rune('a'+index)), domain.HookDigest(nil), 5)
		ref.Async = true
		id, err := domain.NewIndependentHookIdentity(target, ref, activation, 0)
		requireNoError(t, err)
		s := HookRunStarted{ActivationID: activation, Identity: id, Reference: ref}
		if event == domain.HookPermissionRequest {
			s.Approval = &HookApprovalTarget{RequestID: "018f1d8a-7b5c-7def-8abc-456789abcdef", Fingerprint: string(fp)}
		}
		d, err := NewHookRunStartedDraft(testTurnID, s)
		requireNoError(t, err)
		f.appendBatch(d)
		p, err := NewReplayPlanner().Plan(t.Context(), f.loaded())
		if event == domain.HookPostToolUseFailure {
			if err == nil {
				t.Fatal("accepted failure observer for successful Exec")
			}
		} else if err != nil || len(p.independent.runs) == 0 {
			t.Fatal("lost eligible late tool observer", event, err)
		}
	}
}

// replayBoundary 在同步回放的指定检查点切换到已取消或超时的请求。
type replayBoundary struct {
	context.Context
	stop       context.Context
	at, checks int
}

func (b *replayBoundary) Err() error {
	b.checks++
	if b.checks == b.at {
		b.Context = b.stop
	}
	return b.Context.Err()
}

func TestReplayCancellationAtBatchAndHandoff(t *testing.T) {
	f := newReplayFixture(t)
	f.appendMetadata()
	root := f.loaded()
	title, err := NewSessionTitleUpdatedDraft("named")
	requireNoError(t, err)
	f.appendBatch(title)
	f.appendBatch(title)
	first, last := f.loaded(), f.loaded()
	first.Records[2].ThreadID = ""
	last.Records[3].ThreadID = ""
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, closeDeadline := context.WithDeadline(t.Context(), time.Time{})
	defer closeDeadline()
	planner := NewReplayPlanner()
	for _, metadata := range []bool{false, true} {
		check := func(ctx context.Context, loaded LoadResult, want error) {
			t.Helper()
			var plan ReplayPlan
			var meta ReplayMetadata
			var err error
			if metadata {
				meta, err = planner.PlanMetadata(ctx, loaded)
			} else {
				plan, err = planner.Plan(ctx, loaded)
			}
			if err == nil || !reflect.DeepEqual(plan, ReplayPlan{}) || !reflect.DeepEqual(meta, ReplayMetadata{}) {
				t.Fatalf("replay returned usable data, metadata=%t", metadata)
			}
			if want != nil && !errors.Is(err, want) {
				t.Fatalf("metadata=%t: got %v, want %v", metadata, err, want)
			}
		}
		check(cancelled, LoadResult{}, context.Canceled)
		// 两个对照只有非法身份所在的批次不同，避免绑定初始化阶段的检查次数。
		control := &replayBoundary{Context: t.Context()}
		check(control, first, nil)
		check(t.Context(), last, nil)
		check(&replayBoundary{Context: t.Context(), at: control.checks + 1, stop: cancelled}, last, context.Canceled)
		badTail := root
		badTail.Identity.ThreadID = ""
		control.checks = 0
		check(control, badTail, nil)
		check(&replayBoundary{Context: t.Context(), at: control.checks + 1, stop: expired}, root, context.DeadlineExceeded)
	}
	last.Records[3].BatchSize = 0
	if batches, err := replayBatches(&replayBoundary{Context: t.Context(), at: 3, stop: cancelled}, last.Records); !errors.Is(err, context.Canceled) || batches != nil {
		t.Fatal("processed damaged batch after cancellation", err)
	}
	repo, lease := installCurrentFixture(t, readCurrentFixture(t, "question_openai_complete.jsonl"))
	defer repo.Close()
	defer lease.Close()
	loaded := loadFixtureJournal(t, t.Context(), lease)
	meta := &replayBoundary{Context: t.Context()}
	_, err = planner.PlanMetadata(meta, loaded)
	requireNoError(t, err)
	full := &replayBoundary{Context: t.Context()}
	history, err := planner.Plan(full, loaded)
	requireNoError(t, err)
	if len(history.Tools) != 3 || history.Tools[0].NativeSequence >= history.Tools[2].NativeSequence || full.checks-meta.checks != 2 {
		t.Fatal("expected two ordered tool samples with independent cancellation")
	}
	// 两条路径共用的最后一次检查位于成功出口，完整路径在它之前逐样本检查。
	plan, err := planner.Plan(&replayBoundary{Context: t.Context(), at: meta.checks + 1, stop: expired}, loaded)
	if !errors.Is(err, context.DeadlineExceeded) || !reflect.DeepEqual(plan, ReplayPlan{}) {
		t.Fatal("returned partial tool history", err)
	}
}
