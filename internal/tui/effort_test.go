package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type effortFixtureSession struct {
	contextFixtureSession
	choices  []domain.EffortChoice
	requests []protocol.RequestID
}

func (s *effortFixtureSession) QueryEffort(_ context.Context, id protocol.RequestID) (protocol.CommandResult, error) {
	s.requests = append(s.requests, id)
	cmd, _ := protocol.NewQueryEffortCommand(id)
	return protocol.NewAcceptedCommandResult(cmd, protocol.CommandDispositionQueried)
}
func (s *effortFixtureSession) SetEffort(_ context.Context, id protocol.RequestID, c domain.EffortChoice) (protocol.CommandResult, error) {
	s.requests = append(s.requests, id)
	s.choices = append(s.choices, c)
	cmd, _ := protocol.NewSetEffortCommand(id, c)
	return protocol.NewAcceptedCommandResult(cmd, protocol.CommandDispositionUpdated)
}

func effortAck(t *testing.T, m Model) Model {
	t.Helper()
	f := m.effort.feedback
	var cmd protocol.Command
	disposition := protocol.CommandDispositionUpdated
	if m.effort.pending[f.requestID].kind == protocol.CommandQueryEffort {
		cmd, _ = protocol.NewQueryEffortCommand(f.requestID)
		disposition = protocol.CommandDispositionQueried
	} else {
		cmd, _ = protocol.NewSetEffortCommand(f.requestID, domain.NewAutomaticEffortChoice())
	}
	result, _ := protocol.NewAcceptedCommandResult(cmd, disposition)
	item, _ := protocol.NewCommandResultItem(result)
	next, _, _ := m.projectControlItem(item)
	return next.(Model)
}
func effortEvent(t *testing.T, m Model, id protocol.RequestID, p protocol.EffortSnapshotPayload) Model {
	t.Helper()
	event, err := protocol.NewEffortSnapshot("01900000-0000-7000-8000-000000000001", "01900000-0000-7000-8000-000000000002", p)
	if err != nil {
		t.Fatal(err)
	}
	item, err := protocol.NewCorrelatedContextItem(id, event)
	if err != nil {
		t.Fatal(err)
	}
	next, _, _ := m.projectControlItem(item)
	return next.(Model)
}

func TestEffortSameRevisionOldOperationAndNewOverlayCannotRestoreFeedback(t *testing.T) {
	m := NewModel(testOperations{context.Background()}, "test", &effortFixtureSession{})
	m.editor.composer.replace(0, 0, "/effort status")
	m, _ = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	id := m.effort.feedback.requestID
	m = effortAck(t, m)
	old := testEffortSnapshot("idle")
	started := protocol.NewTurnStarted()
	started.SessionID = "01900000-0000-7000-8000-000000000001"
	started.ThreadID = "01900000-0000-7000-8000-000000000002"
	started.TurnID = "01900000-0000-7000-8000-000000000003"
	m = updateModel(t, m, RuntimeEventMsg{Event: started})
	draft := m.editor.composer
	question := &questionOverlay{}
	m.question = question
	m = effortEvent(t, m, id, old)
	if m.question != question || len(m.effort.notice) != 0 || !reflect.DeepEqual(draft, m.editor.composer) {
		t.Fatal("same revision stale operation restored feedback")
	}
}

func TestEffortWritesOutliveReplacedFeedback(t *testing.T) {
	m := NewModel(testOperations{context.Background()}, "test", &effortFixtureSession{})
	submit := func(text string) protocol.RequestID {
		m.restoreComposer(composerWithText(t, text))
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		return m.effort.feedback.requestID
	}
	first := submit("/effort low")
	second := submit("/effort high")
	m = effortAck(t, m)
	submit("/effort status")
	m = effortEvent(t, m, second, testEffortSnapshot("idle"))
	if !m.handoffBusy() || m.editor.composer.text != "/effort status" {
		t.Fatal("a later snapshot released another write or changed the new draft")
	}
	m = updateModel(t, m, effortFailedMsg{requestID: first, err: context.Canceled})
	if m.handoffBusy() || m.errorSummary != "" || m.effort.feedback == nil {
		t.Fatal("late delivery failure blocked handoff or replaced query feedback")
	}
}

func TestEffortNoticesKeepCaptureAndSelectionAtCommandTime(t *testing.T) {
	m := NewModel(testOperations{context.Background()}, "test", &effortFixtureSession{})
	p := testEffortSnapshot("turn")
	active, _ := protocol.NewTurnEffortActive(taskTestTurn, "finishing", protocol.EffortValuePayload{State: "explicit", Value: "high"}, 0, true)
	p.Active, p.Pending = &active, true
	m.activeTurnID = taskTestTurn
	for _, step := range []struct{ command, source string }{{"auto", "auto"}, {"reset", "startup"}} {
		m.restoreComposer(composerWithText(t, "/effort "+step.command))
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		m = effortAck(t, m)
		p.Source = step.source
		p.SelectionRevision++
		m = effortEvent(t, m, m.effort.feedback.requestID, p)
		if len(m.effort.notice) != 2 || !strings.Contains(m.effort.notice[0], "At selection · next omitted · "+step.source) ||
			!strings.Contains(m.effort.notice[1], "process only") || !strings.Contains(m.effort.notice[1], "Captured: high") || !strings.Contains(m.effort.notice[1], "pending") {
			t.Fatal(m.effort.notice)
		}
		narrow := updateModel(t, m, tea.WindowSizeMsg{Width: 40, Height: 8})
		if !strings.Contains(narrow.View(), "next omitted · "+step.source) {
			t.Fatal("one-line feedback lost the selected value or its source", narrow.View())
		}
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
		if len(m.effort.notice) > 0 {
			t.Fatal("editing did not dismiss the command notice")
		}
	}
}

func TestEffortDuplicateAndConflictingRevisionCannotChangeDraft(t *testing.T) {
	m := NewModel(testOperations{context.Background()}, "test", &effortFixtureSession{})
	m.editor.composer.replace(0, 0, "/effort status")
	m, _ = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	id := m.effort.feedback.requestID
	m = effortAck(t, m)
	m = effortAck(t, m)
	p := testEffortSnapshot("idle")
	m = effortEvent(t, m, id, p)
	if len(m.editor.composer.history.entries) != 1 || len(m.effort.notice) != 2 || !strings.HasPrefix(m.effort.notice[0], "At query") {
		t.Fatal("duplicate receipt consumed feedback twice")
	}
	m.editor.composer.replace(0, 0, "new draft")
	draft := m.editor.composer
	m = effortEvent(t, m, id, p)
	if !reflect.DeepEqual(draft, m.editor.composer) || len(m.editor.composer.history.entries) != 1 {
		t.Fatal("duplicate snapshot cleared a later draft")
	}
	selected := *m.effort.selection
	p.Selected = protocol.EffortValuePayload{State: "explicit", Value: "low"}
	p.Source = "runtime"
	if m.effort.recordSelection(p) || *m.effort.selection != selected {
		t.Fatal("contradictory same-revision selection replaced authority")
	}
	p.SelectionRevision++
	notice := strings.Join(m.effort.notice, "\n")
	m = effortEvent(t, m, id, p)
	if strings.Join(m.effort.notice, "\n") != notice || m.effort.selection.selected.Value != "low" || !reflect.DeepEqual(draft, m.editor.composer) {
		t.Fatal("newer non-local selection restored feedback or lost authority")
	}
}
