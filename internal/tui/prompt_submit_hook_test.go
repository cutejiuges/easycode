package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestPromptSubmitHookReviewAndReturnedInput(t *testing.T) {
	const session = domain.SessionID("01900000-0000-7000-8000-000000000051")
	const thread = domain.ThreadID("01900000-0000-7000-8000-000000000052")
	const turn = domain.TurnID("01900000-0000-7000-8000-000000000053")
	const input = domain.InputID("01900000-0000-7000-8000-000000000054")
	const requestID protocol.RequestID = "submit-1"
	declaration, err := domain.NewUserPromptSubmitHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, domain.HookDigest(nil), "prompt-policy", "cat >/dev/null; exit 2", 5)
	if err != nil {
		t.Fatal(err)
	}
	target, err := domain.NewUserPromptSubmitHookTarget(domain.PromptSubmitTarget{TurnID: turn, InputID: input, SampleIndex: 0})
	if err != nil {
		t.Fatal(err)
	}
	review := protocol.HookTrustRequestedPayload{
		RequestID: "01900000-0000-7000-8000-000000000055", Target: target, Declaration: declaration, PlanDigest: domain.HookDigest([]byte("plan")),
	}
	reviewEvent, err := protocol.NewHookTrustRequested(review)
	if err != nil {
		t.Fatal(err)
	}
	scope := func(event protocol.Event) RuntimeEventMsg {
		event.SessionID, event.ThreadID, event.TurnID = session, thread, turn
		return RuntimeEventMsg{Event: event}
	}
	claimed, _ := protocol.NewInputStatus(requestID, input, protocol.InputClaimed, turn, "")
	claimedItem, _ := protocol.NewInputStatusItem(claimed)
	rejected, err := protocol.NewHookRejectedInputStatus(requestID, input, turn, domain.HookDenied, declaration.Reference.Source, declaration.Reference.ID)
	if err != nil {
		t.Fatal(err)
	}
	rejectedItem, _ := protocol.NewInputStatusItem(rejected)
	response, err := protocol.NewHookTrustResponse(session, thread, turn, review, protocol.HookTrustSession)
	if err != nil {
		t.Fatal(err)
	}
	resolution, err := protocol.NewHookTrustResolved(response)
	if err != nil {
		t.Fatal(err)
	}
	activity, err := protocol.NewHookActivity(protocol.HookActivityPayload{
		Target: target, Reference: declaration.Reference, PlanDigest: review.PlanDigest, State: protocol.HookActivityChecking, Code: domain.HookOK,
	})
	if err != nil {
		t.Fatal(err)
	}
	command, _ := protocol.NewSubmitConversationalInputCommand(requestID, "original prompt")
	accepted, _ := protocol.NewAcceptedInputResult(command, protocol.CommandDispositionStarting, input)
	acceptedItem, _ := protocol.NewCommandResultItem(accepted)
	newModel := func() (Model, *fakeHookSession) {
		host := &fakeHookSession{entries: []domain.HookListEntry{{Declaration: declaration, State: "untrusted", Code: domain.HookOK}}}
		model := NewModel(testOperations{context.Background()}, "test", host).WithHooks(host.entries)
		model = updateModel(t, model, tea.WindowSizeMsg{Width: 110, Height: 24})
		pending := composerWithText(t, "original prompt")
		model.queue.pending = &pending
		model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlR})
		model = updateModel(t, model, acceptedItem)
		model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlR})
		if model.editor.search.revision != 0 {
			t.Fatal("search opened before the accepted turn started")
		}
		model = updateModel(t, model, scope(protocol.NewTurnStarted()))
		if err := model.editor.composer.replace(0, 0, "another draft"); err != nil {
			t.Fatal(err)
		}
		model.editor.composer.cursor = 3
		return model, host
	}

	t.Run("return while searching", func(t *testing.T) {
		m, host := newModel()
		m.editor.composer.history.add("second prompt")
		m = searchPrompts(t, m, "prompt")
		m = updateModel(t, updateModel(t, m, claimedItem), scope(reviewEvent))
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
		if m.focus() != focusHookTrust || m.editor.search.selected != 0 {
			t.Fatal("trust review lost focus")
		}
		m = updateModel(t, updateModel(t, m, scope(resolution)), rejectedItem)
		for _, key := range []tea.KeyMsg{{Type: tea.KeyCtrlR}, {Type: tea.KeyCtrlB}, {Type: tea.KeyCtrlO}, {Type: tea.KeyCtrlD}, {Type: tea.KeyShiftTab}, {Type: tea.KeyCtrlJ}, {Type: tea.KeyEnter, Alt: true}, {Type: tea.KeyEnter, Paste: true}} {
			m = updateModel(t, m, key)
		}
		if m.focus() != focusPromptSearch || m.editor.search.selected != 1 || !strings.Contains(m.View(), "Returned") {
			t.Fatal("queue or chat controls intercepted search")
		}
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		if m.editor.composer.cursor != 3 || m.turnStop != nil || host.interrupts != 0 {
			t.Fatal("cancel changed the draft or stopped work")
		}
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
		if m.editor.composer.text != "original prompt\nanother draft" || m.focus() != focusComposer {
			t.Fatal("returned input was not recovered first")
		}
	})

	t.Run("private preview and explicit recall", func(t *testing.T) {
		model, host := newModel()
		model = updateModel(t, model, scope(reviewEvent))
		if model.hookTrust != nil {
			t.Fatal("unclaimed input opened a review")
		}
		model = updateModel(t, model, claimedItem)
		model = updateModel(t, model, scope(reviewEvent))
		view := model.View()
		for _, expected := range []string{"project · prompt-policy", "reads each submitted prompt as plain text", "approved implementation text", "Trust applies to later submissions", declaration.Command} {
			if !strings.Contains(view, expected) {
				t.Fatalf("review omitted %q: %s", expected, view)
			}
		}
		if strings.Contains(view, "original prompt") || model.hookTrust.trust {
			t.Fatalf("review disclosed input or preselected trust: %s", view)
		}
		model = updateModel(t, model, tea.WindowSizeMsg{Width: 19, Height: 5})
		model, selectCommand := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyUp})
		model, acceptCommand := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
		if selectCommand != nil || acceptCommand != nil || model.hookTrust.trust || !model.hookReviewUnavailable() {
			t.Fatal("narrow review allowed trust")
		}
		model = updateModel(t, model, tea.WindowSizeMsg{Width: 110, Height: 24})
		model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
		model, trustCommand := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
		if trustCommand == nil || trustCommand() != nil || len(host.decisions) != 1 || host.decisions[0] != protocol.HookTrustSession {
			t.Fatal("resized review did not authorize the selected declaration")
		}
		model = updateModel(t, model, scope(resolution))
		model = updateModel(t, model, scope(activity))
		if !strings.Contains(model.View(), "Checking submitted prompt · project:prompt-policy") {
			t.Fatal("checking is not visible")
		}
		model = updateModel(t, model, rejectedItem)
		model = updateModel(t, model, scope(activity))
		model = updateModel(t, model, scope(reviewEvent))
		if model.hookTrust != nil || model.promptHookActivity != nil || len(model.history.transcript) != 0 || model.editor.composer.text != "another draft" || model.editor.composer.cursor != 3 {
			t.Fatalf("late activity changed the returned input or its draft: %+v", model.queue.inputs)
		}
		if !strings.Contains(model.View(), "project:prompt-policy · hook_denied · original prompt") {
			t.Fatal("returned input omitted declaration or fixed diagnostic")
		}
		model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlR})
		if len(model.queue.inputs) != 0 || model.editor.composer.text != "original prompt\nanother draft" || len(model.editor.composer.history.entries) != 1 || model.editor.composer.history.entries[0].text != "original prompt" {
			t.Fatalf("recall lost either draft: %q", model.editor.composer.text)
		}
	})

	t.Run("cancel drops review immediately", func(t *testing.T) {
		model, host := newModel()
		model = updateModel(t, model, claimedItem)
		model = updateModel(t, model, scope(reviewEvent))
		model, cancelCommand := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
		if cancelCommand == nil || model.hookTrust != nil || model.turnStop == nil {
			t.Fatal("cancellation left the trust overlay active")
		}
		cancelCommand()
		model = updateModel(t, model, scope(resolution))
		model = updateModel(t, model, scope(activity))
		model = updateModel(t, model, scope(reviewEvent))
		if host.interrupts != 1 || model.hookTrust != nil || model.promptHookActivity != nil || model.hooks.entries[0].State != "untrusted" || model.editor.composer.text != "another draft" {
			t.Fatal("cancelled review changed trust or draft")
		}
	})

	t.Run("local hook browser skips submission", func(t *testing.T) {
		model, host := newModel()
		if err := model.editor.composer.replace(0, len(model.editor.composer.text), "/hooks"); err != nil {
			t.Fatal(err)
		}
		model, command := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
		if command != nil || len(host.submits) != 0 || !model.hooks.open || model.hookTrust != nil ||
			!strings.Contains(model.View(), "project:prompt-policy · UserPromptSubmit") {
			t.Fatal("local hook browser submitted a prompt or omitted the declaration")
		}
		model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
		if !strings.Contains(model.View(), "reads each submitted prompt as plain text") {
			t.Fatal("local hook browser omitted the disclosure detail")
		}
		model, command = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
		if command != nil || model.hooks.action != "" || strings.Contains(model.View(), "R: reload") {
			t.Fatal("static browser offered management")
		}
	})
}

func TestPromptSearchInterruptTargets(t *testing.T) {
	turn := domain.TurnID("01900000-0000-7000-8000-000000000008")
	const compact = domain.CompactionID("01900000-0000-7000-8000-000000000009")
	auto, err := domain.NewAutoCompactionScope(turn, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, work := range []string{"turn", "automatic", "manual"} {
		session := &contextFixtureSession{}
		m := NewModel(testOperations{context.Background()}, "test", session)
		if work == "manual" {
			m.prepareCompaction(compact, domain.ManualCompactionScope())
		} else {
			m.activeTurnID = turn
			if work == "automatic" {
				m.prepareCompaction(compact, auto)
			}
		}
		m = searchPrompts(t, m, "query")
		stop := tea.KeyMsg{Type: tea.KeyCtrlC}
		m, cmd := updateModelWithCommand(t, m, stop)
		if cmd == nil || m.focus() != focusComposer || m.quitRequested || m.interruptNext {
			t.Fatal("missing targeted stop", work)
		}
		cmd()
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
		if _, again := updateModelWithCommand(t, m, stop); again != nil || m.editor.search.revision != 0 {
			t.Fatal("duplicate cancellation or re-entry while stopping", work)
		}
		if work == "manual" {
			if session.cancelled != compact || session.interrupts != 0 {
				t.Fatal("wrong compaction")
			}
		} else if session.interrupts != 1 || session.lastInterruptedTurn != turn || session.cancelled.Valid() {
			t.Fatal("wrong turn", work)
		}
	}
}
