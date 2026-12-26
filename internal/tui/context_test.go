package tui

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func TestCommittedInputPressureUsesOrdinaryBudget(t *testing.T) {
	threshold, used := uint64(65600), uint64(66000)
	metrics := protocol.ContextMetricsPayload{
		WindowConfigured: true, Window: 100000, ReservedOutput: 8000, SafetyMargin: 2000,
		Total:               protocol.ContextEstimatePayload{Tokens: &used, State: domain.TokenEstimateEstimated, Method: "test"},
		AutoCompactionState: "eligible", AutoCompactionThreshold: &threshold, BudgetState: "within_limit",
	}
	payload := protocol.ContextSnapshotPayload{ContextMetricsPayload: metrics, Effort: testEffortSnapshot("idle")}
	var panel inspectionView
	panel.openContext(payload, nil, false, 88)
	lines := strings.Join(panel.contextPanel.lines, "\n")
	if !strings.Contains(lines, "Input limit 90,000 tokens · 73% used") || !strings.Contains(lines, "Auto compact: eligible at 65600 tokens") {
		t.Fatal(lines)
	}
	window := protocol.NewStatusWindowPayload(metrics)
	m, _ := workModeModel(resumeThreadA)
	m.statusLine.enabled = true
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	before := m.View()
	m.statusLine.current = &protocol.StatusUpdatePayload{WorkMode: m.workMode.mode, Model: "demo", Window: &window, Effort: payload.Effort}
	if got := m.View(); !strings.Contains(before, "Ctx …") || renderedChatRows(before) != renderedChatRows(got) ||
		!strings.Contains(got, "OpenAI / demo · next omitted") || !strings.Contains(got, "Ctx ~66k/90k · 73% used") {
		t.Fatal("unexpected status during initial load", before, got)
	}
	for tokens, want := range map[uint64]string{0: "0% used", 1: "<1% used", 89100: "99% used", 89999: ">99% used", 90000: "at limit", 90001: "over limit"} {
		used = tokens
		if got := m.View(); !strings.Contains(got, " · "+want) {
			t.Fatalf("%d tokens: got %q, want %q", used, got, want)
		}
	}
	window.Window, used = math.MaxUint64, math.MaxUint64-10001
	if got := m.View(); !strings.Contains(got, ">99% used") {
		t.Fatal("large capacity overflowed", got)
	}
	window.Window, window.Total.Tokens = 100000, nil
	if !strings.Contains(m.View(), "Ctx unknown · limit 90k") {
		t.Fatal(m.View())
	}
	window = protocol.StatusWindowPayload{BudgetState: "not_enforced"}
	if !strings.Contains(m.View(), "Ctx unknown · limit unset") {
		t.Fatal(m.View())
	}
	used, window.Total.Tokens = 32000, &used
	if !strings.Contains(m.View(), "Ctx ~32k · limit unset") || strings.Contains(m.View(), "%") {
		t.Fatal(m.View())
	}
}

type contextFixtureSession struct {
	fakeChatSession
	instructions string
	cancelled    domain.CompactionID
	paths        []string
	truncated    bool
	reads        int
}

func (session *contextFixtureSession) ProjectInstructionSources() ([]string, bool) {
	session.reads++
	return append([]string(nil), session.paths...), session.truncated
}

func contextFixtureItem(t *testing.T, id protocol.RequestID) protocol.ControlItem {
	t.Helper()
	policy, _ := protocol.NewCachePolicyPayload(domain.DefaultCachePolicy())
	metrics := protocol.ContextMetricsPayload{
		CachePolicy: policy, Scope: "committed", Activity: "idle", Model: "test", AutoCompactionState: "disabled", AutoCompactionReason: "disabled",
		BudgetState: "not_enforced", Total: protocol.ContextEstimatePayload{Method: "test", State: domain.TokenEstimateUnknown},
	}
	for _, kind := range []string{"provider_profile", "tool_catalog", "committed_history", "current_input"} {
		metrics.Sources = append(metrics.Sources, protocol.ContextSourcePayload{Kind: kind, Revision: "test", Estimate: metrics.Total})
	}
	snapshot, err := protocol.NewContextSnapshot(taskTestSession, taskTestThread, protocol.ContextSnapshotPayload{ContextMetricsPayload: metrics, Effort: testEffortSnapshot("idle")})
	if err != nil {
		t.Fatal(err)
	}
	item, err := protocol.NewCorrelatedContextItem(id, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func (session *contextFixtureSession) QueryContext(_ context.Context, requestID protocol.RequestID) (protocol.CommandResult, error) {
	command, _ := protocol.NewQueryContextCommand(requestID)
	result, err := protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionQueried)
	item, _ := protocol.NewCommandResultItem(result)
	session.outputs <- item
	return result, err
}
func (session *contextFixtureSession) CompactContext(_ context.Context, instructions string) (protocol.CommandResult, error) {
	session.instructions = instructions
	command, _ := protocol.NewCompactContextCommand("compact", instructions)
	result, err := protocol.NewAcceptedCompactionResult(command, "01900000-0000-7000-8000-000000000009")
	item, _ := protocol.NewCommandResultItem(result)
	session.outputs <- item
	return result, err
}
func (session *contextFixtureSession) CancelCompaction(_ context.Context, id domain.CompactionID) (protocol.CommandResult, error) {
	session.cancelled = id
	command, _ := protocol.NewCancelCompactionCommand("cancel", id)
	return protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionCancelling)
}

func TestContextSourcesBelongToAcceptedMount(t *testing.T) {
	start := func(host ChatSession) (Model, tea.Cmd) {
		m := NewModel(testOperations{context.Background()}, "test", host).WithTaskProgressScope(taskTestSession, taskTestThread)
		m.editor.composer = composerWithText(t, "/context")
		return browserKey(t, m, tea.KeyEnter)
	}
	if m, cmd := start(&fakeChatSession{}); cmd != nil || m.editor.composer.text != "/context" || m.errorSummary == "" {
		t.Fatalf("missing query capability: draft %q error %q cmd %t", m.editor.composer.text, m.errorSummary, cmd != nil)
	}
	old, current := &contextFixtureSession{}, &contextFixtureSession{paths: []string{"AGENTS.md", "lib/AGENTS.md"}}
	m, cmd := start(old)
	reply := contextFixtureItem(t, m.panelQuery.id)
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	sending := updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("next")})
	sending, submit := browserKey(t, sending, tea.KeyEnter)
	sending = updateModel(t, sending, reply)
	sending, _ = browserKey(t, sending, tea.KeyEsc)
	sending = updateModel(t, sending, submit())
	if old.reads != 0 || len(old.submits) != 0 || !sending.chatComposerEditable() || sending.editor.composer.text != "next" {
		t.Fatal("late snapshot prevented cancellation of the new draft")
	}
	cfg := PickerConfig{Profile: "work", Profiles: []ModelProfile{{Name: "work"}, {Name: "lab"}}}
	shell := NewChatShell(&resumeTestHost{}, cfg, m)
	stale := scopedChatMessage{generation: shell.generation, value: reply}
	m, cmd = start(current)
	m = updateModel(t, m, reply)
	m = updateModel(t, m, testAdmissionMessage(m, cmd))
	shell.mount(m, true)
	shell = pickerUpdate(shell, stale)
	if old.reads != 0 || current.reads != 0 || !shell.chat.panelQuery.accepted || shell.chat.panelQuery.id != reply.RequestID() {
		t.Fatal("early reply or prior mount settled the new query")
	}
	if entries := m.editor.composer.history.entries; len(entries) != 1 || entries[0].text != "/context " {
		t.Fatal("local recall lost the completed command")
	}
	shell = pickerKey(resumeType(shell, "/model"), tea.KeyEnter)
	shell = pickerUpdate(shell, scopedChatMessage{generation: shell.generation, value: reply})
	if shell.models.page != modelList || current.reads != 1 {
		t.Fatal("late context snapshot displaced model selection or failed to settle")
	}
	shell = pickerKey(shell, tea.KeyEsc)
	if shell.chat.focus() != focusContext || shell.chat.editor.composer.text != "/model" {
		t.Fatal("cancel did not restore the source panel and draft")
	}
	m = updateModel(t, *shell.chat, reply)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "2 files · complete\n  1. \"AGENTS.md\"\n  2. \"lib/AGENTS.md\"") || current.reads != 1 {
		t.Fatal(m.View())
	}
	m = updateModel(t, m, eventStreamClosedMsg{})
	if m.inspection.contextPanel != nil || strings.Contains(m.View(), "lib/AGENTS.md") {
		t.Fatal("closed control stream retained sources")
	}
}

func TestContextInstructionLayout(t *testing.T) {
	var panel inspectionView
	payload := protocol.ContextSnapshotPayload{Effort: testEffortSnapshot("idle")}
	for cut, summary := range map[bool]string{false: "0 files · none loaded", true: "0 files · truncated by byte limit"} {
		panel.openContext(payload, nil, cut, 80)
		if view := panel.renderContextPanel(80, 40); !strings.Contains(view, summary) || strings.Contains(view, "project instructions:") {
			t.Fatal(view)
		}
	}
	path := strings.Repeat("a", 22) + "  2. AGENTS.md/⸻中文\"\n\x1b\u202e/AGENTS.md"
	panel.openContext(payload, []string{path}, true, 28)
	for _, width := range []int{28, 7, 1, 80} {
		panel.navigate(tea.KeyEnd, width, 10)
		view := panel.renderContextPanel(width, 10)
		taskViewBounds(t, view, width, 10)
		switch width {
		case 28:
			if !strings.Contains(view, "\n  |    2. AGENTS.md/") || strings.ContainsAny(view, "\x1b\u202e") {
				t.Fatal(view)
			}
		case 80:
			if !strings.Contains(view, "1 file · truncated by byte limit") || !strings.Contains(view, `⸻中文\"\n\x1b\u202e/AGENTS.md"`) {
				t.Fatal(view)
			}
		}
	}
	panel.openContext(payload, []string{strings.Repeat("segment/", 256) + "AGENTS.md"}, true, 80)
	if view := panel.renderContextPanel(80, 12); !strings.Contains(view, "Project instructions ↓ · truncated") {
		t.Fatal(view)
	}
	panel.navigate(tea.KeyEnd, 80, 12)
	if view := panel.renderContextPanel(80, 12); !strings.Contains(view, "AGENTS.md") || !strings.Contains(view, "Project instructions · truncated") {
		t.Fatal(view)
	}
}

func TestTerminalRevokesUndeliveredStop(t *testing.T) {
	host := &contextFixtureSession{}
	m := NewModel(testOperations{context.Background()}, "test", host)
	m.activeTurnID = domain.TurnID(resumeThreadA)
	m, interrupt := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	finished := mustRuntimeCompleted(t)
	finished.TurnID = m.activeTurnID
	m = updateModel(t, m, RuntimeEventMsg{Event: finished})
	m.prepareCompaction(domain.CompactionID(resumeThreadB), domain.ManualCompactionScope())
	ops := m.operations
	m.operations = nil
	m, refused := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	m = updateModel(t, m, refused())
	if m.compaction.stop != nil || m.errorSummary == "" || strings.Contains(m.View(), "Cancelling compaction") {
		t.Fatal("refused stop left a misleading cleanup state")
	}
	m.operations = ops
	m, cancel := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	done, _ := protocol.NewCompactionFailed(domain.SessionID(resumeThreadA), resumeThreadA, m.activeCompactionID, protocol.CompactionFailedPayload{Scope: domain.ManualCompactionScope(), Code: protocol.CompactionFailureCancelled, Durable: true, UsageState: "unavailable"})
	next, _ := m.projectContextEvent(done)
	m = next.(Model)
	if m.activeTurnID.Valid() || m.activeCompactionID.Valid() || interrupt == nil || cancel == nil {
		t.Fatal("expected two terminal targets with undelivered stops")
	}
	interrupt()
	cancel()
	if host.interrupts != 0 || host.cancelled.Valid() {
		t.Fatalf("stop dispatched after terminal: turn=%d compaction=%s", host.interrupts, host.cancelled)
	}
}

func TestContextRejectionAndStaleCompletionPreserveDraft(t *testing.T) {
	model := NewModel(testOperations{context.Background()}, "test", &contextFixtureSession{})
	if err := model.editor.composer.replace(0, 0, "/compact keep failures"); err != nil {
		t.Fatal(err)
	}
	next, _ := model.Update(tea.KeyMsg{Type: tea.KeyLeft})
	model = next.(Model)
	draft := model.editor.composer
	next, _ = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = next.(Model)
	command, _ := protocol.NewCompactContextCommand("compact", "keep failures")
	result, _ := protocol.NewRejectedCommandResult(command, protocol.ControlErrorSessionBusy)
	next, _, _ = model.projectContextResult(result)
	model = next.(Model)
	if !reflect.DeepEqual(model.editor.composer, draft) || model.activeCompactionID != "" {
		t.Fatal("rejection lost draft or cursor")
	}
	model.activeCompactionID = "01900000-0000-7000-8000-000000000009"
	event, _ := protocol.NewCompactionFailed("01900000-0000-7000-8000-000000000001", "01900000-0000-7000-8000-000000000002", "01900000-0000-7000-8000-000000000008", protocol.CompactionFailedPayload{Scope: domain.ManualCompactionScope(), Code: protocol.CompactionFailureCancelled, Durable: true, UsageState: "unavailable"})
	next, _ = model.projectContextEvent(event)
	model = next.(Model)
	if !model.activeCompactionID.Valid() || !reflect.DeepEqual(model.editor.composer, draft) {
		t.Fatal("stale terminal changed current operation")
	}
	model.inspection.contextPanel = &contextPanel{}
	next, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	model = next.(Model)
	if model.inspection.contextPanel != nil || cmd != nil || !model.activeCompactionID.Valid() {
		t.Fatal("panel escape cancelled operation")
	}
}

func testEffortSnapshot(activity string) protocol.EffortSnapshotPayload {
	value := protocol.EffortValuePayload{State: "omitted"}
	result := protocol.EffortSnapshotPayload{Scope: "process", Family: domain.ProviderOpenAI, Startup: value, Selected: value, Source: "startup", Activity: activity, AllowedLevels: []domain.EffortLevel{"none", "minimal", "low", "medium", "high", "xhigh", "max"}}
	if activity != "idle" {
		active, _ := protocol.NewTurnEffortActive("01900000-0000-7000-8000-000000000001", "running", value, 0, false)
		result.Active = &active
	}
	return result
}
