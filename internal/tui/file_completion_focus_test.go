package tui

import (
	"context"
	"reflect"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestFileCompletionExclusiveFocusStreamingPasteAndNewline(t *testing.T) {
	setters := map[string]func(*Model){"question": func(m *Model) { m.question = &questionOverlay{} }, "trust": func(m *Model) { m.hookTrust = &hookTrustOverlay{} }, "hooks": func(m *Model) { m.hooks.open = true }, "skills": func(m *Model) { m.directory.skillsOpen = true }, "plugins": func(m *Model) { m.directory.plugins.open = true }, "approval": func(m *Model) { m.approval = &approvalOverlay{} }, "cache": func(m *Model) { m.inspection.cachePanel = &protocol.CacheSnapshotPayload{} }, "context": func(m *Model) { m.inspection.contextPanel = &contextPanel{} }, "transcript": func(m *Model) { m.history.detailOpen = true }, "pending": func(m *Model) { c := m.editor.composer; m.queue.pending = &c }, "retract": func(m *Model) { m.queue.retracting = &inputRetraction{} }, "cancel": func(m *Model) { m.turnStop = &operationHandle{} }}
	for name, set := range setters {
		t.Run(name, func(t *testing.T) {
			m, f := fileCompletionModel(t, "prefix @a")
			id := m.editor.files.identity
			before := m.editor.composer
			set(&m)
			m.prepareCompletion(true)
			if m.editor.files.rows != 0 || len(f.cancels) != 1 || !reflect.DeepEqual(before, m.editor.composer) {
				t.Fatal("exclusive focus failed to cancel names without editing")
			}
			m.question = nil
			m.hookTrust = nil
			m.hooks.open = false
			m.directory.skillsOpen = false
			m.directory.plugins.open = false
			m.approval = nil
			m.inspection.cachePanel = nil
			m.inspection.contextPanel = nil
			m.history.detailOpen = false
			m.queue.pending = nil
			m.queue.retracting = nil
			m.turnStop = nil
			m = fileReply(t, m, id, 1, []string{"a"}, domain.FileSearchComplete, domain.FileDiscoveryReport{})
			if m.editor.files.rows != 0 {
				t.Fatal("modal stale result reopened")
			}
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
			if m.editor.files.rows == 0 || m.editor.files.session == id.SessionGeneration || m.editor.composer.text != before.text {
				t.Fatal("explicit reopen failed")
			}
		})
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyCtrlJ}, {Type: tea.KeyEnter, Alt: true}} {
		m, f := fileCompletionModel(t, "@a")
		m = updateModel(t, m, key)
		if m.editor.composer.text != "@a\n" || m.queue.pending != nil || m.editor.files.rows != 0 || len(f.cancels) != 1 {
			t.Fatal("newline accepted file or retained session")
		}
	}
	m, f := fileCompletionModel(t, "")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@pasted"), Paste: true})
	if len(f.queries) != 0 || m.editor.files.rows != 0 {
		t.Fatal("paste started discovery")
	}
	m, f = fileCompletionModel(t, "@a")
	before := m.editor.files.identity
	m.activeTurnID = "01900000-0000-7000-8000-000000000010"
	delta, _ := protocol.NewAssistantTextDelta("output")
	delta.TurnID = m.activeTurnID
	m = updateModel(t, m, RuntimeEventMsg{Event: delta})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 28, Height: 10})
	if len(f.queries) != 1 || m.editor.files.identity != before {
		t.Fatal("stream or resize queried again")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.turnStop != nil || m.editor.files.rows != 0 {
		t.Fatal("first Escape stopped turn")
	}
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.turnStop == nil || cmd == nil {
		t.Fatal("second Escape did not stop turn")
	}
}

func TestPromptSearchRetiresFileAndPanelQueries(t *testing.T) {
	m, f := fileCompletionModel(t, "@old")
	id := m.editor.files.identity
	m.editor.composer.history.add("inspect @new")
	m = searchPrompts(t, m, "@new")
	m = fileReply(t, m, id, 1, []string{"old"}, domain.FileSearchComplete, domain.FileDiscoveryReport{})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m.prepareCompletion(true)
	if m.editor.composer.text != "inspect @new" || m.editor.candidateRows() != 0 || len(f.cancels) != 1 || len(f.queries) != 1 {
		t.Fatal("file result escaped into the restored draft or restarted discovery")
	}

	m = NewModel(testOperations{context.Background()}, "test", &contextFixtureSession{}).WithTaskProgressScope(taskTestSession, taskTestThread)
	m.editor.composer = composerWithText(t, "/context")
	m, command := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, testAdmissionMessage(m, command))
	late := contextFixtureItem(t, m.panelQuery.id)
	m = updateModel(t, searchPrompts(t, m, "context"), late)
	if m.effort.selection == nil || m.inspection.contextPanel != nil || m.panelQuery.id != "" || m.focus() != focusPromptSearch {
		t.Fatal("context result took focus or lost the current setting")
	}
}

func TestFileCompletionInvalidSubmitAndLateEffortDoNotTouchNewDraft(t *testing.T) {
	for _, text := range []string{"inspect @../outside", `inspect @"unterminated`, "@a @b @c @d @e @f @g @h @i"} {
		m, _ := fileCompletionModel(t, text)
		before := m.editor.composer
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || m.queue.pending != nil || !reflect.DeepEqual(before, m.editor.composer) || len(m.session.(*fakeChatSession).submits) != 0 || m.errorSummary == "" {
			t.Fatal("invalid draft reached host or changed editor", text)
		}
	}
	s := &effortFixtureSession{}
	f := &fileQueryFixture{results: make(chan domain.FileSearchSnapshot)}
	m := NewModel(testOperations{context.Background()}, "test", s).WithFileQueries(f)
	m.editor.composer.replace(0, 0, "/effort low")
	m, _ = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	id := m.effort.feedback.requestID
	m = effortAck(t, m)
	m.restoreComposer(composerWithText(t, "@a"))
	if !m.handoffBusy() {
		t.Fatal("editing released an accepted effort change before its snapshot")
	}
	m.prepareCompletion(true)
	m = fileReply(t, m, m.editor.files.identity, 1, []string{"a b"}, domain.FileSearchComplete, domain.FileDiscoveryReport{})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	before := m.editor.composer
	p := testEffortSnapshot("idle")
	p.Selected = protocol.EffortValuePayload{State: "explicit", Value: "low"}
	p.Source = "runtime"
	p.SelectionRevision = 1
	m = effortEvent(t, m, id, p)
	m.prepareCompletion(true)
	if m.handoffBusy() || !reflect.DeepEqual(before, m.editor.composer) || len(m.effort.notice) != 0 || m.editor.files.rows != 0 || m.effort.selection.selected.Value != "low" {
		t.Fatal("late effort feedback cleared file draft or reopened focus")
	}
}
