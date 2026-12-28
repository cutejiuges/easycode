package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func (s *fakeChatSession) QueryStatus(_ context.Context, id protocol.RequestID) (protocol.CommandResult, error) {
	command, _ := protocol.NewQueryStatusCommand(id)
	result, err := protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionQueried)
	item, _ := protocol.NewCommandResultItem(result)
	s.outputs <- item
	return result, err
}

type watchingSession struct {
	workModeFixture
	watches int
}

func (s *watchingSession) WatchStatus(_ context.Context, id protocol.RequestID) (protocol.CommandResult, error) {
	s.watches++
	command, _ := protocol.NewWatchStatusCommand(id)
	result, err := protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionWatching)
	item, _ := protocol.NewCommandResultItem(result)
	s.outputs <- item
	return result, err
}

func statusUpdate(t *testing.T, m Model, effort protocol.EffortSnapshotPayload, window *protocol.StatusWindowPayload) protocol.ControlItem {
	t.Helper()
	item, err := protocol.NewStatusUpdateItem(m.statusLine.id, m.scope.sessionID, m.scope.threadID, protocol.StatusUpdatePayload{
		Model: "demo", WorkMode: m.workMode.mode, Effort: effort, Window: window,
	})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestStatusWatchDoesNotRefreshQueriesOrConsumeInput(t *testing.T) {
	s := &watchingSession{}
	m := NewModel(testOperations{context.Background()}, "test", s).WithTaskProgressScope(taskTestSession, taskTestThread)
	id := m.statusLine.id
	first := statusUpdate(t, m, testEffortSnapshot("idle"), nil)
	m = updateModel(t, m, first)
	failed := updateModel(t, m, statusWatchFailed{id})
	failed = updateModel(t, failed, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("draft")})
	if !strings.Contains(m.View(), "Ctx …") || !strings.Contains(failed.View(), "Ctx unavailable") || failed.editor.composer.text != "draft" {
		t.Fatal("early observation or registration failure changed editor", m.View(), failed.View())
	}
	m = updateModel(t, m, testAdmissionMessage(m, m.initialStatusWatch()))
	watch, _ := protocol.NewWatchStatusCommand(id)
	rejected, _ := protocol.NewRejectedCommandResult(watch, protocol.ControlErrorDuplicateRequest)
	duplicate, _ := protocol.NewCommandResultItem(rejected)
	m = updateModel(t, m, duplicate)
	m = updateModel(t, m, statusWatchFailed{id})
	m = updateModel(t, m, first)
	if !strings.Contains(m.View(), "next omitted") || m.errorSummary != "" {
		t.Fatal("late rejection revoked the accepted observation", m.View())
	}
	m.restoreComposer(composerWithText(t, "/usage"))
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	m = updateModel(t, m, statusObservation(t, m.panelQuery.id, taskTestThread))
	frozen := m.View()
	p := testEffortSnapshot("idle")
	p.Selected, p.SelectionRevision, p.Source = protocol.EffortValuePayload{State: "explicit", Value: "none"}, 1, "runtime"
	m, wait := updateModelWithCommand(t, m, statusUpdate(t, m, p, nil))
	s.outputs <- first
	if m.View() != frozen || !strings.Contains(frozen, "[Usage]") || wait == nil {
		t.Fatal("observation changed the frozen panel or stopped consumption")
	}
	if old, ok := wait().(protocol.ControlItem); !ok || old.RequestID() != id {
		t.Fatal("observation triggered extra work")
	} else {
		m = updateModel(t, m, old)
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if !strings.Contains(m.View(), "next none") || s.watches != 1 || m.panelQuery.id != "" || len(s.submits) != 0 || len(m.effort.notice) != 0 {
		t.Fatal("stale selection or repeated watch", m.View())
	}
	bad, _ := first.ContextEvent()
	bad.Payload = []byte(`{"secret":"private"}`)
	unrelated, _ := protocol.NewCorrelatedContextItem("unrelated", bad)
	m = updateModel(t, m, unrelated)
	if m.errorSummary != "" || m.statusLine.current == nil {
		t.Fatal("unrelated invalid observation displaced valid status")
	}
	invalid, _ := protocol.NewCorrelatedContextItem(id, bad)
	m = updateModel(t, m, invalid)
	if m.statusLine.current != nil || !strings.Contains(m.View(), "stream_protocol_error") || strings.Contains(m.View(), "private") {
		t.Fatal("invalid matching observation was not isolated", m.View())
	}
}

func statusObservation(t *testing.T, id protocol.RequestID, thread domain.ThreadID) protocol.ControlItem {
	t.Helper()
	known, unknown := domain.KnownUsageMetric, domain.UnknownUsageMetric()
	usage := domain.ThreadUsage{UnavailableCompactions: 1}
	sample, _ := domain.NewSampleUsage(known(1200), known(3800), unknown, known(500), known(120))
	compaction, _ := domain.NewSampleUsage(known(400), known(1600), known(0), known(200), unknown)
	usage.Samples.Add(sample)
	usage.Compactions.Add(compaction)
	tokens := uint64(95000)
	effort := testEffortSnapshot("turn")
	active, _ := protocol.NewTurnEffortActive(taskTestTurn, "running", protocol.EffortValuePayload{State: "explicit", Value: "high"}, 0, true)
	effort.Active, effort.Pending, effort.SelectionRevision, effort.Source = &active, true, 1, "runtime"
	effort.Selected = protocol.EffortValuePayload{State: "explicit", Value: "low"}
	event, err := protocol.NewStatusSnapshot(taskTestSession, thread, protocol.StatusSnapshotPayload{
		Model: "private\x1b[2J", WorkMode: domain.WorkModePlan, Effort: effort, Usage: protocol.NewThreadUsagePayload(usage),
		Window: &protocol.StatusWindowPayload{
			Total:            protocol.ContextEstimatePayload{Method: "test", State: domain.TokenEstimateEstimated, Tokens: &tokens},
			WindowConfigured: true, Window: 100000, ReservedOutput: 8000, SafetyMargin: 2000, BudgetState: "over_limit",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	item, err := protocol.NewCorrelatedStatusItem(id, event)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestStatusOneSnapshotForBothPagesAndResize(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{}).WithTaskProgressScope(taskTestSession, taskTestThread).WithSessionTitle("分支\x1b[2J")
	m.profile = mountedProfile{name: "work", source: "command line", wire: "responses"}
	m.editor.composer = composerWithText(t, "/sta")
	m.history.reading.detached = true
	m.history.reading.anchor = transcriptAnchor{key: markdownViewKey{local: 8}, source: 4}
	m.history.reading.anchors = []transcriptAnchor{m.history.reading.anchor}
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	ack := testAdmissionMessage(m, cmd)
	item := statusObservation(t, m.panelQuery.id, taskTestThread)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyShiftTab})
	m = updateModel(t, m, item)
	m = updateModel(t, m, ack)
	m = updateModel(t, m, statusObservation(t, m.panelQuery.id, resumeThreadA))
	if !strings.Contains(m.View(), "[Usage]") || !strings.Contains(m.View(), "Loading") {
		t.Fatal("out-of-order data or foreign scope took over the query", m.View())
	}
	m = updateModel(t, m, item)
	taskViewBounds(t, m.View(), 80, 24)
	usage := strings.Join(strings.Fields(m.View()), " ")
	for _, want := range []string{"[Usage]", "This thread only", "Fork summaries", "Missing usage", "1,200", "Cache write unknown 0 -", "Cache read ratio unavailable 80.0% -", "- No observations"} {
		if !strings.Contains(usage, want) {
			t.Fatal(want, m.View())
		}
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if strings.ContainsAny(m.View(), "\x1b\u202e") || strings.Contains(m.View(), "private") {
		t.Fatal("unsafe title or raw model", m.View())
	}
	for _, want := range []string{"[Status]", "work (command line)", "Snapshot at open", "Captured    high", "low (runtime)", "cancellation requested", "95,000 / 100,000", "Input limit 90,000 tokens · over limit", "8,000 output", "2,000 safety"} {
		if !strings.Contains(m.View(), want) {
			t.Fatal(want, m.View())
		}
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 28, Height: 10})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	taskViewBounds(t, m.View(), 28, 10)
	if !strings.Contains(strings.ReplaceAll(m.View(), "\n", ""), string(taskTestThread)) {
		t.Fatal("wrapped ID lost", m.View())
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRight})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m.activeTurnID, m.state = taskTestTurn, stateStreaming
	if !strings.Contains(m.View(), "Tab ↔  ↑↓  Esc  Ctrl+C Stop") {
		t.Fatal("narrow panel hid navigation or the live cancel target", m.View())
	}
	for focus, event := range map[chatFocus]protocol.Event{
		focusQuestion: questionUIEvent(t, 2), focusApproval: mustApprovalRequested(t), focusHookTrust: hookUIRequest(t, m),
	} {
		event.TurnID = taskTestTurn
		blocked := updateModel(t, m, RuntimeEventMsg{Event: event})
		blocked = updateModel(t, blocked, tea.KeyMsg{Type: tea.KeyTab})
		if blocked.focus() != focus {
			t.Fatal("status hid a blocking interaction", focus)
		}
		completed := mustRuntimeCompleted(t)
		completed.TurnID = taskTestTurn
		back := updateModel(t, blocked, RuntimeEventMsg{Event: completed})
		if back.focus() != focusStatus || !strings.Contains(back.View(), "[Usage]") || back.statusPanel.scroll[usagePage] != 1 || back.editor.composer.text != "/sta" {
			t.Fatal("interaction stole navigation or lost panel", focus)
		}
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyCtrlT}, {Type: tea.KeyCtrlO}, {Type: tea.KeyCtrlR}, {Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune("paste\n"), Paste: true}} {
		m, cmd = updateModelWithCommand(t, m, key)
		if cmd != nil || m.editor.composer.text != "/sta" || m.statusPanel.scroll != [2]int{8, 1} {
			t.Fatal("modal input leaked or changed scroll")
		}
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 1, Height: 1})
	taskViewBounds(t, m.View(), 1, 1)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(m.View(), "[Usage]") || m.statusPanel.scroll != [2]int{} {
		t.Fatal("resize changed page or left stale scroll")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.editor.composer.text != "/sta" || m.editor.composer.cursor != 4 || m.editor.completion.rows != 0 || len(m.editor.composer.history.entries) != 0 || m.history.reading.anchor.key.local != 8 {
		t.Fatal("panel lost the prefix, reading position or completion suppression")
	}
	m.restoreComposer(composerWithText(t, "/model current"))
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	m = updateModel(t, m, statusObservation(t, m.panelQuery.id, taskTestThread))
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	view := m.View()
	if !strings.Contains(view, "work (command line)") || !strings.Contains(view, "responses") ||
		!strings.Contains(view, "Captured    high") || !strings.Contains(view, "low (runtime)") ||
		strings.Contains(view, "private") || strings.Contains(view, "Usage") || m.editor.composer.text != "" {
		t.Fatal("current model disagrees with status", view)
	}
}

func TestStatusCloseReopenAndRemountIgnoreEarlierQueries(t *testing.T) {
	s := &cacheFixtureSession{}
	fresh := NewModel(testOperations{context.Background()}, "test", s).WithTaskProgressScope(taskTestSession, taskTestThread)
	m := fresh
	m.editor.composer = composerWithText(t, "/cache")
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	cacheID := m.panelQuery.id
	if !m.panelQuery.accepted || cacheID == "" {
		t.Fatal("missing accepted cache query")
	}
	policy, _ := protocol.NewCachePolicyPayload(domain.DefaultCachePolicy())
	p := protocol.CacheSnapshotPayload{Scope: "process", Family: domain.ProviderOpenAI, Wire: domain.ProviderOpenAI.Wire(), Model: "test", Activity: "idle", Baseline: "fresh", Policy: policy, ChangeReason: "first_request", StableFingerprint: policy.Fingerprint, ContentFingerprint: policy.Fingerprint}
	for _, k := range []string{"provider_profile", "tool_catalog", "project_instructions", "skill_catalog", "committed_history", "current_input"} {
		p.Sources = append(p.Sources, protocol.CacheSourcePayload{Kind: k, Present: true, Revision: "test", Fingerprint: policy.Fingerprint})
	}
	e, err := protocol.NewCacheSnapshot(taskTestSession, taskTestThread, p)
	if err != nil {
		t.Fatal(err)
	}
	late, err := protocol.NewCorrelatedContextItem(cacheID, e)
	if err != nil {
		t.Fatal(err)
	}
	diff, _ := openDiff(t, m, &diffFixture{})
	diff, _ = browserKey(t, diff, tea.KeyEsc)
	if diff = updateModel(t, diff, late); diff.focus() != focusComposer || diff.panelQuery.id != "" {
		t.Fatal("workspace review left the previous cache query active")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = updateModel(t, m, late)
	if m.inspection.cachePanel != nil || m.panelQuery.id != "" || m.turnStop != nil || m.quitRequested {
		t.Fatal("late snapshot reopened cancelled panel")
	}
	m.restoreComposer(composerWithText(t, "/usage"))
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	old := testAdmissionMessage(m, cmd)
	snapshot := statusObservation(t, m.panelQuery.id, taskTestThread)
	if !strings.Contains(m.View(), "[Usage]") || m.editor.composer.text != "" {
		t.Fatal("usage did not consume a complete command")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/status"), Paste: true})
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	id := m.panelQuery.id
	for _, msg := range []tea.Msg{old, snapshot, panelQueryFailedMsg{id: snapshot.RequestID()}, panelQueryFailedMsg{id: cacheID}} {
		m = updateModel(t, m, msg)
	}
	if !strings.Contains(m.View(), "[Status]") || !strings.Contains(m.View(), "Loading") || m.panelQuery.id != id {
		t.Fatal("earlier panel displaced new query", m.View())
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = updateModel(t, m, panelQueryFailedMsg{id: id})
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	m.workMode.enabled = true
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 4})
	// Bubble Tea 按换行分割后只保留最后一屏，末尾空行也会挤走页签。
	if lines := strings.Split(m.View(), "\n"); len(lines) != 4 || lines[3] != "Default" {
		t.Fatal("work mode displaced panel header", lines)
	}
	if !strings.Contains(m.View(), "[Usage]") || !strings.Contains(m.View(), "unavailable") {
		t.Fatal("query failure was lost", m.View())
	}
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil || m.interruptNext || m.focus() == focusStatus || m.editor.composer.text != "" || len(m.editor.composer.history.entries) != 0 {
		t.Fatal("idle Ctrl+C affected the next turn")
	}
	shell, _ := resumeTestShell(fresh)
	shell = pickerKey(resumeType(shell, "/status"), tea.KeyEnter)
	id, generation := shell.chat.panelQuery.id, shell.generation
	shell.mount(fresh, true)
	shell = pickerKey(resumeType(shell, "/model"), tea.KeyEnter)
	shell = pickerUpdate(shell, scopedChatMessage{generation: generation, value: panelQueryFailedMsg{id: id}})
	if id != shell.chat.panelQuery.id || !strings.Contains(shell.View(), "Loading") {
		t.Fatal("old mount changed a new query with the same identity")
	}
	shell = pickerUpdate(shell, scopedChatMessage{generation: shell.generation, value: eventStreamClosedMsg{}})
	if shell.chat.focus() == focusStatus || shell.chat.panelQuery.id != "" || !strings.Contains(shell.View(), "Conversation control closed") {
		t.Fatal("control stream closure left a status query alive")
	}
}

func TestStatusPreservesReviewFocusAndCancelsOnlyLiveOperation(t *testing.T) {
	m, _, _, offer := readyPlanReview(t, "## Plan\n- Inspect")
	m.editor.composer = composerWithText(t, "/Status")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, offer)
	if m.planReview.open || m.focus() != focusStatus {
		t.Fatal("review displaced session status")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if !m.planReviewReady() || m.editor.composer.text != "/Status" {
		t.Fatal("review or original draft lost")
	}

	for _, panel := range []struct {
		open, retry string
		focus       chatFocus
	}{
		{"/sta", "/usage", focusStatus},
		{"/diff", "/diff", focusWorkspaceDiff},
	} {
		for _, auto := range []bool{false, true} {
			session := &contextFixtureSession{}
			m = NewModel(testOperations{context.Background()}, "test", session).WithTaskProgressScope(taskTestSession, taskTestThread).WithWorkspaceDiffQueries(&diffFixture{})
			m.activeTurnID = taskTestTurn
			m.editor.composer = composerWithText(t, panel.open)
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if m.focus() != panel.focus {
				t.Fatal(m.View())
			}
			m.activeTurnID = ""
			scope := domain.ManualCompactionScope()
			if auto {
				scope, _ = domain.NewAutoCompactionScope(taskTestCall, 0)
			}
			m.prepareCompaction(taskTestCall, scope)
			m.queue.inputs = []inputPreview{{id: implementationEntry, text: "keep"}}
			m, cancel := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
			if cancel == nil || m.focus() == panel.focus || m.compaction.stop == nil {
				t.Fatal("current operation did not enter cancellation")
			}
			cancel()
			if auto && (session.lastInterruptedTurn != taskTestCall || session.interrupts != 1 || session.cancelled != "") ||
				!auto && (session.cancelled != taskTestCall || session.interrupts != 0) {
				t.Fatal("wrong operation cancelled")
			}
			m.restoreComposer(composerWithText(t, panel.retry))
			m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if cmd != nil || m.focus() == panel.focus || m.editor.composer.text != panel.retry || len(m.queue.inputs) != 1 || m.queue.inputs[0].text != "keep" {
				t.Fatal("query bypassed cancellation cleanup or disturbed queue")
			}
		}
	}
}
