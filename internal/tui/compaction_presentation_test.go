package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestPreCompactPresentationIgnoresStaleReviewAndStageEvents(t *testing.T) {
	session := domain.SessionID("01900000-0000-7000-8000-000000000021")
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000022")
	id := domain.CompactionID("01900000-0000-7000-8000-000000000023")
	scope := domain.ManualCompactionScope()
	target, _ := domain.NewPreCompactHookTarget(id, scope)
	matcher, _ := domain.ParseCompactionHookScope("manual")
	declaration, err := domain.NewPreCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackModel, strings.Repeat("a", 64), "verify", matcher, "printf '{}'", 5)
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Repeat("b", 64)
	review := protocol.HookTrustRequestedPayload{RequestID: "01900000-0000-7000-8000-000000000024", Target: target, PlanDigest: plan, Declaration: declaration}
	requested, err := protocol.NewHookTrustRequested(review)
	if err != nil {
		t.Fatal(err)
	}
	requested.SessionID, requested.ThreadID = session, thread
	model := NewModel(testOperations{context.Background()}, "test", &fakeHookSession{})
	model.prepareCompaction(id, scope)
	if err := model.editor.composer.replace(0, 0, "draft to keep"); err != nil {
		t.Fatal(err)
	}
	thatUpdate := func(event protocol.Event) {
		t.Helper()
		item, err := protocol.NewCorrelatedContextItem("compact-1", event)
		if err != nil {
			t.Fatal(err)
		}
		model = updateModel(t, model, item)
	}
	thatUpdate(requested)
	if model.hookTrust != nil {
		t.Fatal("review opened before the durable start")
	}
	started, _ := protocol.NewCompactionStarted(session, thread, id, 1, scope)
	thatUpdate(started)
	thatUpdate(requested)
	if model.hookTrust == nil || model.hookTrust.request != review {
		t.Fatal("current review did not open")
	}
	waitingReview := model
	response, _ := protocol.NewHookTrustResponse(session, thread, "", review, protocol.HookTrustSession)
	resolved, _ := protocol.NewHookTrustResolved(response)
	thatUpdate(resolved)
	thatUpdate(requested)
	if model.hookTrust != nil {
		t.Fatal("duplicate review reopened the modal")
	}
	checking, err := protocol.NewHookActivity(protocol.HookActivityPayload{Target: target, PlanDigest: plan, Reference: declaration.Reference, State: protocol.HookActivityChecking, Code: domain.HookOK})
	if err != nil {
		t.Fatal(err)
	}
	checking.SessionID, checking.ThreadID = session, thread
	thatUpdate(checking)
	if model.compaction.stage != compactionChecking {
		t.Fatal("checking phase was not active")
	}
	summarizing, _ := protocol.NewCompactionSummarizing(session, thread, id, scope)
	thatUpdate(summarizing)
	thatUpdate(checking)
	thatUpdate(requested)
	if model.compaction.stage != compactionSummarizing || model.hookTrust != nil {
		t.Fatal("late check regressed summary status")
	}
	failed, _ := protocol.NewCompactionFailed(session, thread, id, protocol.CompactionFailedPayload{Scope: scope, Code: protocol.CompactionFailureCancelled, Durable: true, UsageState: "unavailable"})
	thatUpdate(failed)
	model = updateModel(t, model, hookTrustFailedMsg{request: review.RequestID, target: target, err: errors.New("old callback")})
	model = updateModel(t, model, compactionCancelFailedMsg{id: id, summary: "old cancellation"})
	thatUpdate(resolved)
	if model.activeCompactionID != "" || model.hookTrust != nil || model.editor.composer.text != "draft to keep" || model.errorSummary != "" {
		t.Fatal("stale callback changed the next input state")
	}

	// 本地取消先显示，另一端已经通过审查并提交摘要。
	model = updateModel(t, waitingReview, tea.KeyMsg{Type: tea.KeyCtrlC})
	thatUpdate(resolved)
	thatUpdate(summarizing)
	post := protocol.PostCompactInstalledPayload{Scope: scope, CheckpointSequence: 8, Revision: 2, PlanDigest: strings.Repeat("c", 64), Count: 1}
	installed, err := protocol.NewPostCompactInstalled(session, thread, id, post)
	if err != nil {
		t.Fatal(err)
	}
	thatUpdate(installed)
	if model.hookTrust != nil || model.compaction.post != post || !strings.Contains(model.compactionMessage(), "Conversation compacted · cancelling PostCompact") {
		t.Fatal("cancelled pre review hid the successful post installation")
	}
}

func TestPostCompactPresentationKeepsInstalledWindowDuringCancellation(t *testing.T) {
	session := domain.SessionID("01900000-0000-7000-8000-000000000021")
	thread := domain.ThreadID("01900000-0000-7000-8000-000000000022")
	id := domain.CompactionID("01900000-0000-7000-8000-000000000023")
	turn := domain.TurnID("01900000-0000-7000-8000-000000000024")
	scope, err := domain.NewAutoCompactionScope(turn, 1)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := domain.NewCompactionHookTarget(id, scope)
	matcher, _ := domain.ParseCompactionHookScope("*")
	plan := strings.Repeat("b", 64)
	post, err := domain.NewPostCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, strings.Repeat("a", 64), "verify", matcher, "verify-saved-summary", 5)
	if err != nil {
		t.Fatal(err)
	}
	pre, err := domain.NewPreCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, strings.Repeat("a", 64), "pre", matcher, "printf '{}'", 5)
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHookSession{}
	model := NewModel(testOperations{context.Background()}, "test", host).WithTaskProgressScope(session, thread)
	model.statusLine = statusLineView{enabled: true, id: "compact-watch", accepted: true}
	model.activeTurnID = turn
	model.refreshState()
	model.width, model.height = 100, 24
	if err := model.editor.composer.replace(0, 0, "draft to keep"); err != nil {
		t.Fatal(err)
	}
	thatUpdate := func(event protocol.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		event.SessionID, event.ThreadID = session, thread
		item, err := protocol.NewCorrelatedContextItem("turn-1", event)
		if err != nil {
			t.Fatal(err)
		}
		model = updateModel(t, model, item)
	}
	postReview := protocol.HookTrustRequestedPayload{RequestID: "01900000-0000-7000-8000-000000000025", Target: target, PlanDigest: plan, Declaration: post}
	thatUpdate(protocol.NewCompactionStarted(session, thread, id, 1, scope))
	thatUpdate(protocol.NewHookTrustRequested(postReview))
	if model.hookTrust != nil {
		t.Fatal("post review opened before the checkpoint was installed")
	}
	thatUpdate(protocol.NewCompactionSummarizing(session, thread, id, scope))
	installed := protocol.PostCompactInstalledPayload{Scope: scope, CheckpointSequence: 8, Revision: 2, PlanDigest: plan, Count: 1}
	thatUpdate(protocol.NewPostCompactInstalled(session, thread, id, installed))
	p := testEffortSnapshot("compacting")
	active, _ := protocol.NewTurnEffortActive(turn, "running", protocol.EffortValuePayload{State: "explicit", Value: "high"}, 0, true)
	p.Active, p.Pending, p.SelectionRevision, p.Source = &active, true, 1, "runtime"
	p.Selected = protocol.EffortValuePayload{State: "explicit", Value: "low"}
	tokens := uint64(22000)
	window := &protocol.StatusWindowPayload{
		Total:            protocol.ContextEstimatePayload{Method: "test", State: domain.TokenEstimateEstimated, Tokens: &tokens},
		WindowConfigured: true, Window: 100000, ReservedOutput: 8000, SafetyMargin: 2000, BudgetState: "within_limit",
	}
	model = updateModel(t, model, statusUpdate(t, model, p, window))
	preReview := protocol.HookTrustRequestedPayload{RequestID: "01900000-0000-7000-8000-000000000026", Target: target, PlanDigest: plan, Declaration: pre}
	thatUpdate(protocol.NewHookTrustRequested(preReview))
	wrongPlan := postReview
	wrongPlan.PlanDigest = strings.Repeat("c", 64)
	thatUpdate(protocol.NewHookTrustRequested(wrongPlan))
	if model.hookTrust != nil {
		t.Fatal("wrong event or plan reached the current trust modal")
	}
	thatUpdate(protocol.NewHookTrustRequested(postReview))
	if model.hookTrust == nil || model.hookTrust.trust {
		t.Fatal("post review was missing or defaulted to trust")
	}
	review := model.renderHookTrust()
	if !strings.Contains(review, "reads the current compaction summary on stdin") || !strings.Contains(review, post.Command) {
		t.Fatalf("post review omitted disclosure or command: %s", review)
	}
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 19, Height: 5})
	model, command := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if command != nil || !model.hookReviewUnavailable() {
		t.Fatal("narrow terminal allowed an incomplete review")
	}
	model, command = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if command == nil || !strings.Contains(model.compactionMessage(), "Conversation compacted · cancelling PostCompact") {
		t.Fatalf("cancellation lost the status of the saved window: %s", model.compactionMessage())
	}
	command()
	if host.interrupts != 1 {
		t.Fatal("cancellation was not routed to the automatic turn")
	}
	resolved, _ := protocol.NewHookTrustResponse(session, thread, turn, postReview, protocol.HookTrustSession)
	thatUpdate(protocol.NewHookTrustResolved(resolved))
	if model.hookTrust == nil {
		t.Fatal("late trust response retired an active cleanup")
	}
	before, _ := domain.NewEstimatedTokenEstimate("test", 20)
	after, _ := domain.NewEstimatedTokenEstimate("test", 10)
	metric := domain.UnknownUsageMetric()
	usage, _ := domain.NewSampleUsage(metric, metric, metric, metric, metric)
	thatUpdate(protocol.NewCompactionCompleted(session, thread, id, 2, before, after, usage, scope))
	if model.activeCompactionID != id {
		t.Fatal("premature completion retired the cleanup owner")
	}
	result := protocol.PostCompactClosedPayload{Scope: scope, CheckpointSequence: 8, PlanDigest: plan, CloseSequence: 9, State: protocol.PostCompactCancelled, Code: domain.HookCancelled}
	thatUpdate(protocol.NewPostCompactClosed(session, thread, id, result))
	queries := &markdownHydrationQueries{text: "after compact", page: protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{{Cursor: protocol.TranscriptCursor{Sequence: 10}, Kind: domain.TranscriptAssistant, TurnID: turn, Text: "summary", More: true}, {Cursor: protocol.TranscriptCursor{Sequence: 8}, Kind: domain.TranscriptCompaction, CompactionID: id, Text: "Conversation compacted", More: true}}}}
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 80, Height: 24})
	model = model.WithTranscriptQueries(thread, queries)
	model.history.main.sequence, model.history.main.hydrating = 5, true
	old := transcriptHydration{generation: model.history.main.generation}
	completed, err := protocol.NewCompactionCompleted(session, thread, id, 2, before, after, usage, scope)
	if err != nil {
		t.Fatal(err)
	}
	next, refresh := model.projectContextEvent(completed)
	model = updateModel(t, next.(Model), old)
	if model.history.main.hydrating {
		t.Fatal("stale hydration still blocks new page")
	}
	model, read := updateModelWithCommand(t, model, refresh())
	if read == nil || model.history.browser.mainListKey.through != 10 {
		t.Fatal("latest page rejected after compaction")
	}
	model = updateModel(t, model, read())
	if queries.reads != 1 || model.history.main.hydrating {
		t.Fatal("missing hydration after compaction")
	}
	late, _ := protocol.NewInputTranscriptCommitted(7)
	late.TurnID = turn
	beforeRefresh := model.history.main.generation
	next, read = model.projectRuntimeEvent(late)
	if read != nil || next.(Model).history.main.generation != beforeRefresh {
		t.Fatal("a late commit replaced the installed compaction boundary")
	}
	value, _, visible := model.lineStatus()
	if !visible || value.Window == nil || *value.Window.Total.Tokens != tokens || !value.Effort.Pending || value.Effort.Active.TurnID() != turn {
		t.Fatal("compaction presentation replaced the installed window or parent capture")
	}
	if model.activeCompactionID != "" || model.hookTrust != nil || model.editor.composer.text != "draft to keep" ||
		!strings.Contains(model.compactionMessage(), "Conversation compacted") || !strings.Contains(model.compactionMessage(), "PostCompact cancelled") {
		t.Fatalf("final status did not preserve the saved compaction and its cancelled check: %s", model.compactionMessage())
	}
}
