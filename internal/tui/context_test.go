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
	panel := inspectionView{contextPanel: &protocol.ContextSnapshotPayload{ContextMetricsPayload: metrics, Effort: testEffortSnapshot("idle")}}
	lines := strings.Join(panel.contextPanelLines(88), "\n")
	if !strings.Contains(lines, "Input limit 90,000 tokens · 73% used") || !strings.Contains(lines, "Auto compact: eligible at 65600 tokens") {
		t.Fatal(lines)
	}
	window := protocol.NewStatusWindowPayload(metrics)
	m, _ := workModeModel(resumeThreadA)
	m.statusLine.enabled = true
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	before := m.View()
	m.statusLine.current = &protocol.StatusUpdatePayload{WorkMode: m.workMode.mode, Model: "demo", Window: &window, Effort: panel.contextPanel.Effort}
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
	model.inspection.contextPanel = &protocol.ContextSnapshotPayload{}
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
