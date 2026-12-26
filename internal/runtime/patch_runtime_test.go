package runtime

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

type fixedPatchPreparer struct {
	candidate tool.PatchCandidate
	calls     int
	onPrepare func()
}

func (preparer *fixedPatchPreparer) Prepare(context.Context, tool.PatchInvocation) (tool.PatchCandidate, error) {
	preparer.calls++
	if preparer.onPrepare != nil {
		preparer.onPrepare()
	}
	return preparer.candidate, nil
}

type fixedPatchExecutor struct {
	outcome   tool.ResultStatus
	calls     int
	onExecute func()
}

func (executor *fixedPatchExecutor) Execute(_ context.Context, candidate tool.PatchCandidate) tool.InvocationResult {
	executor.calls++
	if executor.onExecute != nil {
		executor.onExecute()
	}
	if executor.outcome != "" {
		return postPatchOutcome{executor.outcome}.Execute(context.Background(), candidate)
	}
	return tool.NewPatchSuccessResult(candidate)
}

type allowPatchPolicy struct{}

func (allowPatchPolicy) Decide(call tool.ReadyCall) tool.PolicyDecision {
	if call.Validate() == nil {
		return tool.PolicyAllow
	}
	return tool.PolicyDeny
}

type timelineReadExecutor struct {
	mu       *sync.Mutex
	timeline *[]string
}

func (executor timelineReadExecutor) Execute(_ context.Context, invocation tool.ReadInvocation) tool.ReadExecution {
	executor.mu.Lock()
	*executor.timeline = append(*executor.timeline, "read:"+string(invocation.ProviderCallID()))
	executor.mu.Unlock()
	result, _ := tool.NewReadExecution(tool.RenderReadSuccess(invocation, "README.md", []string{"content"}, 1), tool.UnavailableReadObservation())
	return result
}

func runtimePatchInvocation(t *testing.T) (tool.Invocation, tool.PatchCandidate) {
	t.Helper()
	replacement, _ := tool.NewPatchLineReplacement([]string{"old"}, []string{"new"})
	input, _ := tool.NewPatchInput("main.go", []tool.PatchReplacement{replacement})
	callID, _ := tool.ParseProviderCallID("call-patch")
	ready, _ := tool.NewPatchReadyCall(callID, tool.WireCustomFreeform, input)
	invocationID, _ := tool.ParseInvocationID("018f1d8a-7b5c-7def-8123-456789abcdef")
	invocation, _ := tool.NewInvocation(invocationID, ready)
	patch, _ := invocation.Patch()
	base := []byte("old\n")
	evidence, _ := tool.NewFileBaseEvidence(tool.NewContentDigest(base), int64(len(base)), 0o644, 1, 2)
	metadata, _ := tool.NewPatchResultMetadata("main.go", 1, 1, 1)
	final := []byte("new\n")
	fingerprint, _ := tool.PatchFingerprint(input, evidence, final)
	candidate, err := tool.NewPatchCandidate(patch, evidence, final, "--- a/main.go\n+++ b/main.go\n-old\n+new\n", fingerprint, metadata)
	requireNoError(t, err)
	return invocation, candidate
}

func patchDraftEvents(t *testing.T) (provider.StreamEvent, provider.StreamEvent) {
	t.Helper()
	p := protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, ReceivedBytes: 54, Path: "main.go",
		Lines: []protocol.PatchDraftLine{{Kind: protocol.PatchDraftRemove, Text: "old"}, {Kind: protocol.PatchDraftAdd, Text: "new"}}}
	progress, err := protocol.NewPatchDraftUpdated(p)
	requireNoError(t, err)
	p.Stage, p.ReceivedBytes = protocol.PatchDraftCollected, 68
	collected, err := protocol.NewPatchDraftUpdated(p)
	requireNoError(t, err)
	return semanticProviderEvent(t, progress), semanticProviderEvent(t, collected)
}

func TestPatchDraftSkipsWindowAndStatusRefresh(t *testing.T) {
	plans := 0
	conv := &fakeConversation{footprint: func() (domain.NativeHistoryFootprint, error) {
		plans++
		return (&fakeConversation{}).HistoryFootprint()
	}}
	loop := newControlledAgentLoop(t, conv, &fakeJournal{})
	state := newAgentLoopRunState(t.Context(), loop)
	state.active = &activeLoopTurn{profile: state.selectedProfile, requestID: "patch", turnID: runtimeTurnID}
	state.refreshContextSnapshot()
	state.status.id = "watch"
	pendingStatus(t, state)
	state.status.send = nil
	before := plans
	progress, collected := patchDraftEvents(t)
	for _, draft := range []provider.StreamEvent{progress, collected} {
		e := loop.runtime.decorate(draft.Semantic(), runtimeTurnID)
		state.handleTurnEvent(loop.runtime.publishContext(state.selectedProfile, e), true)
		if before == 0 || plans != before || state.status.dirty || state.threadUsage == nil || len(loop.outputs) != 1 {
			t.Fatal("draft changed the published window or status", plans, before, state.runErr)
		}
		requireNoError(t, state.prepareStatus())
		if item := <-loop.outputs; item.RequestID() != "patch" || state.status.send != nil {
			t.Fatal("draft lost its request identity or scheduled a status update")
		}
	}
	// 采样已通过取消检查，但控制循环先处理了停止命令，再接到在途草稿。
	next, err := protocol.NewPatchDraftUpdated(protocol.PatchDraftUpdatedPayload{
		DraftIndex: 1, Stage: protocol.PatchDraftGenerating, Lines: []protocol.PatchDraftLine{},
	})
	requireNoError(t, err)
	inFlight := loop.runtime.publishContext(state.selectedProfile, loop.runtime.decorate(next, runtimeTurnID))
	_, state.active.worker.cancel = context.WithCancel(t.Context())
	state.cancelActiveTurn()
	state.handleTurnEvent(inFlight, true)
	if state.runErr != nil || len(loop.outputs) != 0 {
		t.Fatal("draft was published after cancellation", state.runErr)
	}
}

func TestPatchDraftSampleSettlement(t *testing.T) {
	progress, collected := patchDraftEvents(t)
	scoped := progress.Semantic()
	scoped.SessionID, scoped.ThreadID, scoped.TurnID = runtimeSessionID, runtimeThreadID, runtimeTurnID
	indexed, _, err := protocol.BindPatchDraftSample(progress.Semantic(), 1)
	requireNoError(t, err)
	for _, invalid := range []protocol.Event{scoped, indexed} {
		state := samplePresentationState{index: 1}
		_, producerErr := provider.NewSemanticStreamEvent(invalid)
		if _, err := state.bindPatchDraft(invalid, domain.WorkModeDefault); producerErr == nil || err == nil {
			t.Fatal("provider assigned a runtime draft identity")
		}
	}
	inv, _ := runtimePatchInvocation(t)
	ready, err := inv.ReadyCall()
	requireNoError(t, err)
	for _, test := range []struct {
		name    string
		prefix  []provider.StreamEvent
		visible int
		want    protocol.SampleDisposition
	}{
		{"plan", []provider.StreamEvent{progress, collected}, 0, protocol.SampleNotCommitted},
		{"missing collection", []provider.StreamEvent{progress}, 1, protocol.SampleNotCommitted},
		{"invalid after cancel", []provider.StreamEvent{progress, progress, collected}, 1, protocol.SampleNotCommitted},
		{"accepted before cancel", []provider.StreamEvent{progress, collected}, 1, ""},
		{"sync", []provider.StreamEvent{progress, collected}, 2, protocol.SampleUncertain},
		{"projection", []provider.StreamEvent{progress, collected}, 2, protocol.SampleDurable},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			j := &fakeJournal{}
			sample := newPreparedSampleWithReady(t, ready)
			// 流中的事件已经全部入队，取消只抑制后续展示，不能跳过入站校验。
			stream := fixedStream(append(test.prefix, completedProviderEventWithSample(t, sample))...)
			r := newTestRuntime(t, &fakeConversation{stream: stream}, j)
			switch test.name {
			case "plan":
				profile, err := r.profile.WithWorkMode(domain.WorkModePlan)
				requireNoError(t, err)
				r.profile = profile
			case "sync":
				j.failAt = 3
			case "projection":
				r.toolHistory = failedResultObserver{rejectReady: true}
			}
			visible, commits := 0, 0
			events, runErr := collectTurn(r, ctx, func(e protocol.Event) {
				if e.Kind == protocol.EventPatchDraftUpdated {
					visible++
					if test.name == "accepted before cancel" || test.name == "invalid after cancel" {
						cancel()
					}
				}
				if e.Kind == protocol.EventTranscriptCommitted {
					if p, _ := protocol.DecodeTranscriptCommitted(e); p.Origin == protocol.TranscriptCommitSample {
						commits++
					}
				}
			})
			p, err := protocol.DecodeTurnFailed(events[len(events)-1])
			if err != nil || runErr == nil || visible != test.visible || !sample.Finalized() && sample.Discard() == nil {
				t.Fatal("unexpected failure or unresolved prepared sample", err, runErr, visible)
			}
			if test.want == "" {
				if commits != 1 || !sample.Finalized() || !p.Cancelled || p.Resolution != nil {
					t.Fatal("cancellation changed an accepted sample", p)
				}
			} else if commits != 0 || p.Resolution == nil || p.Resolution.Disposition != test.want ||
				test.want == protocol.SampleNotCommitted && (p.Code != string(fault.CodeStreamProtocol) || sample.Finalized()) {
				t.Fatal("incorrect sample resolution", p)
			}
		})
	}
}

func TestPatchApprovalDurabilityPrecedesExecution(t *testing.T) {
	invocation, candidate := runtimePatchInvocation(t)
	journal := &fakeJournal{}
	preparer := &fixedPatchPreparer{candidate: candidate}
	executor := &fixedPatchExecutor{}
	approvalID, _ := tool.ParseApprovalRequestID("018f1d8a-7b5c-7def-8abc-456789abcdef")
	runtime := &Runtime{journal: journal, sessionID: runtimeSessionID, threadID: runtimeThreadID, tools: tool.Components{PreparePatch: preparer, Patch: executor, Policy: tool.NewApprovalPolicy()}, newApprovalRequestID: func() (tool.ApprovalRequestID, error) { return approvalID, nil }, interactiveApprovals: true}
	events := make(chan protocol.Event, 2)
	type outcome struct {
		results []tool.InvocationResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := executeReadyFixtureCalls(t, &toolGroup{session: runtime}, context.Background(), runtimeTurnID, []tool.Invocation{invocation}, func(event protocol.Event) {
			if event.Kind == protocol.EventToolApprovalRequested || event.Kind == protocol.EventToolApprovalResolved {
				events <- event
			}
		})
		done <- outcome{results, err}
	}()
	requested := <-events
	payload, err := protocol.DecodeToolApprovalRequested(requested)
	requireNoError(t, err)
	response, err := tool.NewApprovalResponse(approvalID, runtimeTurnID, invocation.InvocationID(), candidate.Fingerprint(), tool.ApprovalAllowOnce, "")
	requireNoError(t, err)
	requireNoError(t, runtime.ResolveToolApproval(response))
	resolved := <-events
	if _, err := protocol.DecodeToolApprovalResolved(resolved); err != nil {
		t.Fatal(err)
	}
	result := <-done
	if result.err != nil || len(result.results) != 1 || result.results[0].Status() != tool.ResultSuccess {
		t.Fatalf("result=%#v error=%v", result.results, result.err)
	}
	if payload.Fingerprint != string(candidate.Fingerprint()) || preparer.calls != 1 || executor.calls != 1 {
		t.Fatalf("payload=%#v calls=%d/%d", payload, preparer.calls, executor.calls)
	}
	batches := journal.snapshot()
	want := []session.EventKind{session.EventToolApprovalDecided, session.EventToolExecutionStarted, session.EventToolCallResult}
	if len(batches) != len(want) {
		t.Fatalf("batches=%#v", batches)
	}
	for index, kind := range want {
		if len(batches[index]) != 1 || batches[index][0].EventKind() != kind {
			t.Fatalf("batch[%d]=%#v", index, batches[index])
		}
	}
}

func TestPatchCreatesExclusiveBarrierBetweenReadBatches(t *testing.T) {
	patchInvocation, candidate := runtimePatchInvocation(t)
	reads := testRuntimeInvocations(t, 2)
	invocations := []tool.Invocation{reads[0], patchInvocation, reads[1]}
	var mu sync.Mutex
	var timeline []string
	appendTimeline := func(value string) {
		mu.Lock()
		timeline = append(timeline, value)
		mu.Unlock()
	}
	runtime := &Runtime{
		journal: &fakeJournal{}, sessionID: runtimeSessionID, threadID: runtimeThreadID,
		tools: tool.Components{
			Read:         timelineReadExecutor{mu: &mu, timeline: &timeline},
			PreparePatch: &fixedPatchPreparer{candidate: candidate, onPrepare: func() { appendTimeline("prepare") }},
			Patch:        &fixedPatchExecutor{onExecute: func() { appendTimeline("patch") }},
			Policy:       allowPatchPolicy{},
		},
		newApprovalRequestID: tool.GenerateApprovalRequestID,
	}
	results, err := executeReadyFixtureCalls(t, &toolGroup{session: runtime}, context.Background(), runtimeTurnID, invocations)
	if err != nil || len(results) != 3 {
		t.Fatalf("results=%#v error=%v", results, err)
	}
	want := []string{"read:call-0", "prepare", "patch", "read:call-1"}
	if fmt.Sprint(timeline) != fmt.Sprint(want) {
		t.Fatalf("timeline=%#v want=%#v", timeline, want)
	}
}
