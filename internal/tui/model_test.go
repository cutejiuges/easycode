package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type testOperations struct{ parent context.Context }

func (s testOperations) RunOperation(call func(context.Context, context.CancelFunc)) error {
	ctx, cancel := context.WithCancel(s.parent)
	defer cancel()
	call(ctx, cancel)
	return nil
}

type fakeChatSession struct {
	mu                  sync.Mutex
	submits             []string
	events              chan protocol.Event
	outputs             chan protocol.ControlItem
	submitErr           error
	queued              bool
	interrupts          int
	lastInterruptedTurn domain.TurnID
	contexts            []context.Context
	approvals           []capturedApproval
}

type capturedApproval struct {
	turnID   domain.TurnID
	request  protocol.ToolApprovalRequestedPayload
	decision protocol.ApprovalDecision
	feedback string
}

func (session *fakeChatSession) Outputs() <-chan protocol.ControlItem {
	if session.outputs == nil {
		session.outputs = make(chan protocol.ControlItem, 64)
	}
	return session.outputs
}
func (session *fakeChatSession) Append(ctx context.Context, draft domain.InputDraft) (protocol.CommandResult, error) {
	text := draft.Text()
	session.mu.Lock()
	session.contexts = append(session.contexts, ctx)
	session.submits = append(session.submits, text)
	err := session.submitErr
	session.mu.Unlock()
	if err != nil {
		return protocol.CommandResult{}, err
	}
	command, _ := protocol.NewSubmitConversationalInputCommand("ui-input", text)
	disposition := protocol.CommandDispositionStarting
	if session.queued {
		disposition = protocol.CommandDispositionQueued
	}
	result, _ := protocol.NewAcceptedInputResult(command, disposition, "01900000-0000-7000-8000-000000000001")
	item, _ := protocol.NewCommandResultItem(result)
	session.outputs <- item
	if session.events != nil {
		session.sendEvent(protocol.NewTurnStarted())
		input, _ := domain.NewUserInput(result.EntryID(), text)
		event, _ := protocol.NewUserInputCommitted(input)
		session.sendEvent(event)
		for len(session.events) > 0 {
			session.sendEvent(<-session.events)
		}
	}
	return result, nil
}
func (session *fakeChatSession) Retract(ctx context.Context, ids []domain.InputID) (protocol.CommandResult, error) {
	command, err := protocol.NewRetractInputsCommand("ui-retract", ids)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	result, err := protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionRetracted)
	if err != nil {
		return result, err
	}
	item, _ := protocol.NewCommandResultItem(result)
	session.outputs <- item
	for _, id := range ids {
		status, _ := protocol.NewInputStatus("ui-input", id, protocol.InputReturned, "", protocol.InputReasonRetracted)
		item, _ := protocol.NewInputStatusItem(status)
		session.outputs <- item
	}
	return result, nil
}
func (session *fakeChatSession) sendEvent(event protocol.Event) {
	event.SessionID = "01900000-0000-7000-8000-000000000011"
	event.ThreadID = "01900000-0000-7000-8000-000000000012"
	event.TurnID = "018f1d8a-7b5c-7def-8234-456789abcdef"
	item, err := protocol.NewCorrelatedTurnItem("ui-input", event)
	if err != nil {
		panic(err)
	}
	session.outputs <- item
}

func testAdmissionMessage(model Model, command tea.Cmd) tea.Msg {
	message := command()
	if message != nil {
		return message
	}
	return waitForControl(model.outputs)()
}

func (session *fakeChatSession) InterruptTurn(turnID domain.TurnID) {
	session.mu.Lock()
	session.interrupts++
	session.lastInterruptedTurn = turnID
	session.mu.Unlock()
}

func (session *fakeChatSession) ResolveApproval(_ context.Context, turnID domain.TurnID, request protocol.ToolApprovalRequestedPayload, decision protocol.ApprovalDecision, feedback string) error {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.approvals = append(session.approvals, capturedApproval{turnID: turnID, request: request, decision: decision, feedback: feedback})
	return nil
}

func TestCreateOnlyApprovalReview(t *testing.T) {
	p, err := protocol.NewWriteCreateApprovalPresentation(strings.Repeat("+新行\n", 30)+"+末尾\n\\ No newline at end of file\n", 230, 31, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.WriteCreate.Source = "apply_patch"
	o := approvalOverlay{selected: 1, request: protocol.ToolApprovalRequestedPayload{Presentation: &p, Reason: "Create only. Never overwrite existing files.", RelativePath: strings.Repeat("很长", 12) + "末端.cpp", Capability: "fs.write", Decisions: []protocol.ApprovalDecision{protocol.ApprovalAllowOnce, protocol.ApprovalDeny}}}
	m := snapshotIdleModel(t)
	m.approval = &o
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 42, Height: 18})
	first := m.View()
	if !strings.Contains(first, "末端.cpp") || !strings.Contains(first, "> No") || strings.Contains(first, "session") || strings.Contains(first, "┌") || !strings.Contains(first, "EasyCode") {
		t.Fatal(first)
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 30, Height: 18})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if o.submitted || !strings.Contains(m.View(), "Approval disabled") {
		t.Fatal("tiny approval accepted")
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 42, Height: 18})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 52, Height: 19})
	if !strings.Contains(m.View(), "No newline at end of file") {
		t.Fatal(m.View())
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if decision, _ := o.confirm(); decision != protocol.ApprovalAllowOnce {
		t.Fatal("wrong approval")
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("duplicate approval")
	}
}

func TestInlineFileApprovalNeedsVisibleSelection(t *testing.T) {
	chat := snapshotIdleModel(t)
	chat.history.appendDelta(protocol.AssistantTextDeltaPayload{Text: "recent answer"})
	chat.editor.composer = composerWithText(t, "draft")
	ev := mustApprovalRequested(t)
	chat = updateModel(t, chat, RuntimeEventMsg{Event: ev})
	shell, _ := resumeTestShell(chat)
	shell = shell.WithTerminalFrames(true)
	writer := shell.ModelPageOutput(&strings.Builder{})
	shell = pickerUpdate(shell, tea.WindowSizeMsg{Width: 78, Height: 22})
	if v := shell.View(); !strings.Contains(v, "recent answer") || !strings.Contains(v, "> No") || strings.Contains(v, "draft") {
		t.Fatal(v)
	}
	if _, err := writer.Write([]byte(shell.View())); err != nil {
		t.Fatal(err)
	}
	shell = pickerKey(shell, tea.KeyUp)
	shell = pickerKey(shell, tea.KeyEnter)
	if shell.chat.approval.submitted {
		t.Fatal("early Enter accepted")
	}
	shell = pickerKey(shell, tea.KeyDown)
	if _, err := writer.Write([]byte(shell.View())); err != nil {
		t.Fatal(err)
	}
	shell = pickerKey(shell, tea.KeyEnter)
	if !shell.chat.approval.submitted {
		t.Fatal(shell.View())
	}
	m := updateModel(t, *shell.chat, approvalDeniedMsg(t, ev.TurnID))
	m = updateModel(t, m, RuntimeEventMsg{Event: ev})
	if next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || next.(Model).approval != nil || next.(Model).editor.composer.text != "draft" {
		t.Fatal("replayed request or repeated Enter escaped approval")
	}
}

func TestApprovalFeedbackEscapeAndResolutionLifecycle(t *testing.T) {
	session := &fakeChatSession{}
	model := NewModel(testOperations{context.Background()}, "test", session)
	event := mustApprovalRequested(t)
	model = updateModel(t, model, RuntimeEventMsg{Event: event})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyTab})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("请保留旧名")})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	if model.approval == nil || model.approval.editing || session.interrupts != 0 {
		t.Fatal("首次 Esc 未只退出反馈编辑")
	}
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(Model)
	_ = command()
	if len(session.approvals) != 1 || session.approvals[0].decision != protocol.ApprovalDeny || session.approvals[0].feedback != "请保留旧名" {
		t.Fatalf("deny approval = %#v", session.approvals)
	}
	model = updateModel(t, model, approvalDeniedMsg(t, event.TurnID))
	if model.approval != nil {
		t.Fatal("resolved event did not close overlay")
	}
}

func TestApprovalOwnsKeysOverSkillsUntilTurnCleanup(t *testing.T) {
	session := &fakeChatSession{}
	model := NewModel(testOperations{context.Background()}, "test", session).WithSkills([]domain.SkillListEntry{
		completionSkillEntry(t, "first", "First skill"),
		completionSkillEntry(t, "second", "Second skill"),
	})
	model.directory.skillsOpen = true
	model.directory.skillSelection = 1
	model.editor.composer = composerWithText(t, "keep draft")
	event := mustApprovalRequested(t)
	model.activeTurnID = event.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: event})
	if !strings.Contains(model.View(), "--- a/src/main.go") {
		t.Fatal("Skills hid the pending approval")
	}
	model, stop := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if stop == nil || model.turnStop == nil || model.approval.submitted || !strings.Contains(model.View(), "Stopping") {
		t.Fatal("approval did not enter cancellation")
	}
	stop()
	for _, key := range []tea.KeyType{tea.KeyCtrlC, tea.KeyEsc, tea.KeyEnter} {
		model, stop = updateModelWithCommand(t, model, tea.KeyMsg{Type: key})
		if stop != nil {
			t.Fatal("approval accepted another action during cancellation", key)
		}
	}
	if session.interrupts != 1 || session.lastInterruptedTurn != event.TurnID || len(session.approvals) != 0 {
		t.Fatal("approval did not cancel the displayed turn exactly once")
	}
	completed := mustRuntimeCompleted(t)
	completed.TurnID = event.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: completed})
	if model.approval != nil || !strings.Contains(model.View(), "> /second") || model.editor.composer.text != "keep draft" {
		t.Fatal("turn cleanup lost the Skills position or draft")
	}
}

func TestHelpYieldsToApprovalAndTargetsActiveWork(t *testing.T) {
	s := &contextFixtureSession{}
	m := NewModel(testOperations{context.Background()}, "test", s)
	event := mustApprovalRequested(t)
	m.activeTurnID = event.TurnID
	m.editor.composer = composerWithText(t, "/help")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m = updateModel(t, m, RuntimeEventMsg{Event: event})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if view := m.View(); m.focus() != focusApproval || !strings.Contains(view, "Feedback (") || strings.Contains(view, "EasyCode Help") {
		t.Fatal("Tab did not open approval feedback over help")
	}
	m = updateModel(t, m, approvalDeniedMsg(t, event.TurnID))
	if !strings.Contains(m.View(), "[Commands]") {
		t.Fatal("approval consumed help navigation or lost the original page")
	}
	stop := tea.KeyMsg{Type: tea.KeyCtrlC}
	m, cmd := updateModelWithCommand(t, m, stop)
	if cmd == nil || m.help.surface == helpPanel || m.turnStop == nil {
		t.Fatal("help swallowed an active stop")
	}
	cmd()
	if _, again := updateModelWithCommand(t, m, stop); again != nil || s.interrupts != 1 || s.lastInterruptedTurn != event.TurnID {
		t.Fatal("interrupted the wrong turn or delivered duplicate cancellation")
	}

	m = NewModel(testOperations{context.Background()}, "test", s)
	m.prepareCompaction("01900000-0000-7000-8000-000000000009", domain.ManualCompactionScope())
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if m.help.surface != helpShortcuts {
		t.Fatal("manual compaction prevented reading shortcuts")
	}
	m, cmd = updateModelWithCommand(t, m, stop)
	if cmd == nil || m.help.surface == helpShortcuts || m.quitRequested {
		t.Fatal("shortcuts swallowed compaction cancellation")
	}
	cmd()
	if s.cancelled != m.activeCompactionID || s.interrupts != 1 {
		t.Fatal("did not cancel the active compaction by identity")
	}
}

func TestShortcutToggleOnlyInterceptsAnEmptySingleKey(t *testing.T) {
	m := completionModel(t, "")
	question := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}
	guide := updateModel(t, m, question)
	closed := updateModel(t, guide, question)
	if guide.help.surface != helpShortcuts || closed.help.surface == helpShortcuts || closed.editor.composer.text != "" {
		t.Fatal("toggling shortcuts should leave the composer empty")
	}
	paste := tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("?")}
	for _, key := range []tea.KeyMsg{paste, {Type: tea.KeyRunes, Runes: []rune("?text")}} {
		edited := updateModel(t, guide, key)
		if edited.help.surface == helpShortcuts || edited.editor.composer.text != string(key.Runes) {
			t.Fatal("closing shortcuts lost literal text")
		}
	}
	typed := updateModel(t, updateModel(t, m, paste), question)
	if typed.editor.composer.text != "??" {
		t.Fatal("literal or nonempty question mark was intercepted")
	}
	typed = updateModel(t, typed, tea.KeyMsg{Type: tea.KeyBackspace})
	if typed.editor.composer.text != "?" || typed.help.surface == helpShortcuts {
		t.Fatal("a deletion toggled shortcuts")
	}
}

const (
	eventApprovalRequestID    = "018f1d8a-7b5c-7def-8123-456789abcdef"
	eventApprovalInvocationID = "018f1d8a-7b5c-7def-8abc-456789abcdef"
)

func mustApprovalRequested(t *testing.T) protocol.Event {
	t.Helper()
	event, err := protocol.NewToolApprovalRequested(protocol.ToolApprovalRequestedPayload{
		RequestID: eventApprovalRequestID, InvocationID: eventApprovalInvocationID,
		ProviderCallID: "call-patch", Capability: "fs.patch", Reason: "Patch modifies an existing workspace file.",
		RelativePath: "src/main.go", Fingerprint: strings.Repeat("a", 64),
		Presentation: &protocol.ApprovalPresentation{Kind: protocol.PresentationPatch, Patch: &protocol.PatchApprovalPresentation{Diff: "--- a/src/main.go\n+++ b/src/main.go\n-old\n+new\n"}},
		Decisions:    []protocol.ApprovalDecision{protocol.ApprovalAllowOnce, protocol.ApprovalAllowSession, protocol.ApprovalDeny},
	})
	if err != nil {
		t.Fatal(err)
	}
	event.TurnID, err = domain.ParseTurnID("018f1d8a-7b5c-7def-8234-456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func approvalDeniedMsg(t *testing.T, turnID domain.TurnID) RuntimeEventMsg {
	t.Helper()
	resolved, err := protocol.NewToolApprovalResolved(protocol.ToolApprovalResolvedPayload{
		RequestID: eventApprovalRequestID, InvocationID: eventApprovalInvocationID,
		Fingerprint: strings.Repeat("a", 64), Decision: protocol.ApprovalDeny,
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved.TurnID = turnID
	return RuntimeEventMsg{Event: resolved}
}

func TestModelSubmitsAndProjectsOrderedDeltas(t *testing.T) {
	session := &fakeChatSession{}
	type contextKey struct{}
	submitContext := context.WithValue(context.Background(), contextKey{}, "operation")
	model := NewModel(testOperations{submitContext}, "test", session)
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hello")})
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(Model)
	if command == nil || model.state != stateSubmitting || len(model.history.transcript) != 0 {
		t.Fatalf("submit state: %#v", model)
	}
	ready := testAdmissionMessage(model, command)
	model, command = updateModelWithCommand(t, model, ready)
	if command == nil {
		t.Fatal("missing event wait command")
	}

	model = testCommitAcceptedInput(t, model)
	first, _ := protocol.NewAssistantTextDelta("hel")
	second, _ := protocol.NewAssistantTextDelta("lo")
	model = updateModel(t, model, RuntimeEventMsg{Event: first})
	model = updateModel(t, model, RuntimeEventMsg{Event: second})
	model = updateModel(t, model, RuntimeEventMsg{Event: mustRuntimeCompleted(t)})
	if model.state != stateIdle || model.outputs == nil {
		t.Fatal("terminal closed the long-lived control consumer")
	}

	if len(model.history.transcript) != 2 || model.history.transcript[1].text != "hello" {
		t.Fatalf("transcript: %#v", model.history.transcript)
	}
	if len(session.submits) != 1 || session.submits[0] != "hello" {
		t.Fatalf("submits: %#v", session.submits)
	}
	if len(session.contexts) != 1 || session.contexts[0].Value(contextKey{}) != "operation" || session.contexts[0].Err() != context.Canceled {
		t.Fatalf("submit contexts: %#v", session.contexts)
	}
}

func mustRuntimeCompleted(t *testing.T) protocol.Event {
	t.Helper()
	usage, err := domain.NewSampleUsage(
		domain.KnownUsageMetric(8),
		domain.KnownUsageMetric(2),
		domain.UnknownUsageMetric(),
		domain.KnownUsageMetric(5),
		domain.NotApplicableUsageMetric(),
	)
	if err != nil {
		t.Fatal(err)
	}
	event, err := protocol.NewTurnCompleted(usage)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func TestModelQueuesInterruptUntilSubmitIsReady(t *testing.T) {
	session := &fakeChatSession{events: make(chan protocol.Event, 1)}
	session.events <- protocol.NewTurnStarted()
	model := NewModel(testOperations{context.Background()}, "test", session)
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hello")})
	updated, submitCommand := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(Model)

	admission := testAdmissionMessage(model, submitCommand)
	updated, interruptCommand := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	model = updated.(Model)
	if interruptCommand != nil || !model.interruptNext {
		t.Fatalf("interrupt was not queued: %#v", model)
	}

	model = updateModel(t, model, admission)
	if model.interruptNext || model.activeRequest != "ui-input" || model.turnStop == nil {
		t.Fatal("unbound stop after admission")
	}
	item := <-model.outputs
	next, interruptCommand, _ := model.projectControlItem(item)
	model = next.(Model)
	if interruptCommand == nil {
		t.Fatal("turn start did not deliver pending stop")
	}
	interruptCommand()

	if session.interrupts != 1 || model.interruptNext {
		t.Fatalf("queued interrupt result: interrupts=%d model=%#v", session.interrupts, model)
	}
}

func TestStopBetweenAdmissionAndTurnStart(t *testing.T) {
	session := &fakeChatSession{events: make(chan protocol.Event)}
	m := NewModel(testOperations{context.Background()}, "test", session)
	m.editor.composer = composerWithText(t, "hello")
	m, submit := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, testAdmissionMessage(m, submit))
	if strings.Contains(m.View(), "edit queued") {
		t.Error("starting input offered for retraction")
	}
	for _, key := range []tea.KeyType{tea.KeyCtrlC, tea.KeyEsc} {
		stopped, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: key})
		if cmd != nil || stopped.quitRequested || stopped.queue.retracting != nil {
			t.Errorf("%v quit or retracted a starting input", key)
		}
		m = stopped
	}
	next, interrupt, _ := m.projectControlItem(<-session.outputs)
	if interrupt == nil {
		t.Fatal("lost stop before the matching start")
	}
	interrupt()
	if session.interrupts != 1 || session.lastInterruptedTurn != next.(Model).activeTurnID {
		t.Fatal("stop did not target the accepted turn")
	}
}

func updateModel(t *testing.T, model Model, message tea.Msg) Model {
	t.Helper()
	updated, _ := model.Update(message)
	return updated.(Model)
}

func updateModelWithCommand(t *testing.T, model Model, message tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	updated, command := model.Update(message)
	return updated.(Model), command
}

func testCommitAcceptedInput(t *testing.T, model Model) Model {
	t.Helper()
	input := model.queue.inputs[0]
	event := protocol.NewTurnStarted()
	event.TurnID = "018f1d8a-7b5c-7def-8234-456789abcdef"
	model = updateModel(t, model, RuntimeEventMsg{Event: event})
	value, err := domain.NewUserInput(input.id, input.text)
	if err != nil {
		t.Fatal(err)
	}
	event, err = protocol.NewUserInputCommitted(value)
	if err != nil {
		t.Fatal(err)
	}
	event.TurnID = model.activeTurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: event})
	status, _ := protocol.NewInputStatus("ui-input", input.id, protocol.InputCommitted, model.activeTurnID, "")
	item, _ := protocol.NewInputStatusItem(status)
	return updateModel(t, model, item)
}

func startPatchTurn(t *testing.T, m Model) Model {
	t.Helper()
	m = m.WithTaskProgressScope(taskTestSession, taskTestThread)
	ref := protocol.PlanReviewRef{SessionID: taskTestSession, ThreadID: taskTestThread, Sample: domain.AssistantSampleReference{TurnID: mustApprovalRequested(t).TurnID}}
	return updateModel(t, m, planReviewTurnItem(t, "run", ref, protocol.NewTurnStarted()))
}

func patchDraftMessage(t *testing.T, m Model, p protocol.PatchDraftUpdatedPayload) RuntimeEventMsg {
	t.Helper()
	event, err := protocol.NewPatchDraftUpdated(p)
	if err != nil {
		t.Fatal(err)
	}
	event.SessionID, event.ThreadID, event.TurnID = m.scope.sessionID, m.scope.threadID, m.activeTurnID
	return RuntimeEventMsg{Event: event}
}

func TestPatchDraftRejectsUnknownOwnershipAndMissingSettlement(t *testing.T) {
	m := startPatchTurn(t, completionModel(t, ""))
	p := protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, Lines: []protocol.PatchDraftLine{}}
	msg := patchDraftMessage(t, m, p)
	badTime, badScope := msg, msg
	badTime.Event.Timestamp = time.Time{}
	badScope.Event.CompactionID = domain.CompactionID(resumeThreadB)
	for _, bad := range []RuntimeEventMsg{badTime, badScope} {
		next := updateModel(t, m, bad)
		if !strings.Contains(next.errorSummary, "stream_protocol_error") || next.history.patch.stream.Pending() {
			t.Fatal(next.View())
		}
	}
	m = updateModel(t, m, msg)
	failed, _ := protocol.NewTurnFailed("failed", "unavailable", false)
	for _, terminal := range []protocol.Event{mustRuntimeCompleted(t), failed} {
		terminal.TurnID = m.activeTurnID
		next := updateModel(t, m, RuntimeEventMsg{Event: terminal})
		if next.history.patch.stream.Pending() || !strings.Contains(next.errorSummary, "stream_protocol_error") || strings.Contains(next.View(), "Draft") {
			t.Fatal(next.View())
		}
	}
	switched := updateModel(t, m.WithTaskProgressScope(taskTestSession, resumeThreadA), msg)
	switched = updateModel(t, switched, patchDraftMessage(t, switched, p))
	if switched.history.patch.stream.Pending() || strings.Contains(switched.View(), "Draft") {
		t.Fatal("draft entered another scope")
	}
	closed := updateModel(t, m, eventStreamClosedMsg{})
	item, _ := protocol.NewCorrelatedTurnItem("run", msg.Event)
	for _, late := range []tea.Msg{msg, item} {
		next, cmd := updateModelWithCommand(t, closed, late)
		if cmd != nil || next.history.patch.stream.Pending() || strings.Contains(next.View(), "Draft") {
			t.Fatal("late draft revived a closed stream")
		}
	}
}

func TestPatchDraftStopPreservesInputAndPartialAnswer(t *testing.T) {
	for _, withAnswer := range []bool{false, true} {
		m := startPatchTurn(t, completionModel(t, "editing"))
		input, _ := domain.NewUserInput("01900000-0000-7000-8000-000000000001", "accepted")
		event, _ := protocol.NewUserInputCommitted(input)
		event.TurnID = m.activeTurnID
		m = updateModel(t, m, RuntimeEventMsg{Event: event})
		text, _ := protocol.NewAssistantTextDelta("part")
		if withAnswer {
			m = updateModel(t, m, RuntimeEventMsg{Event: text})
		}
		p := protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, Lines: []protocol.PatchDraftLine{}}
		m = updateModel(t, m, patchDraftMessage(t, m, p))
		if withAnswer {
			m = updateModel(t, m, RuntimeEventMsg{Event: text})
		}
		m.queue.inputs = []inputPreview{{id: input.ID(), text: "queued"}}
		m, retract := browserKey(t, m, tea.KeyEsc)
		if m.turnStop != nil || retract == nil || !strings.Contains(m.View(), "Draft") {
			t.Fatal("queue retraction cancelled a draft")
		}
		m = updateModel(t, m, testAdmissionMessage(m, retract))
		m = updateModel(t, m, <-m.outputs)
		m, _ = browserKey(t, m, tea.KeyCtrlC)
		p.ReceivedBytes++
		m = updateModel(t, m, patchDraftMessage(t, m, p))
		if m.history.patch.preview != nil || !strings.Contains(m.View(), "Cancelling") {
			t.Fatal(m.View())
		}
		m = updateModel(t, m, interruptFailed{m.activeTurnID})
		if strings.Contains(m.View(), "Draft") {
			t.Fatal("interrupt failure restored a stale draft")
		}
		p.ReceivedBytes++
		m = updateModel(t, m, patchDraftMessage(t, m, p))
		if !strings.Contains(m.View(), "Draft") || !strings.Contains(m.errorSummary, "interrupt unavailable") {
			t.Fatal(m.View())
		}
		m, _ = browserKey(t, m, tea.KeyCtrlC)
		failed, _ := protocol.NewTurnSampleFailed("cancelled", "stopped", true, protocol.NewUncommittedSampleResolution(0))
		failed.TurnID = m.activeTurnID
		m = updateModel(t, m, RuntimeEventMsg{Event: failed})
		v := m.View()
		if !strings.Contains(v, "accepted") || strings.Contains(v, "Draft") || strings.Contains(v, "unfinished") != withAnswer ||
			strings.Contains(v, "partpart") != withAnswer || m.editor.composer.text != "queued\nediting" || len(m.session.(*fakeChatSession).submits) != 0 {
			t.Fatal(v)
		}
	}
}

func TestOrderedTurnScopeAndSingleSubscription(t *testing.T) {
	session := &watchingSession{}
	ref := protocol.PlanReviewRef{SessionID: domain.SessionID(resumeThreadA), ThreadID: resumeThreadA, Sample: domain.AssistantSampleReference{TurnID: domain.TurnID(resumeThreadB)}}
	m := NewModel(testOperations{context.Background()}, "test", session).WithTaskProgressScope(ref.SessionID, ref.ThreadID)
	init := m.Init()().(tea.BatchMsg)
	if len(init) != 2 || init[1]() != nil {
		t.Fatal("expected one registration alongside the ordered consumer")
	}
	m, wait := updateModelWithCommand(t, m, init[0]())
	deliver := func(item protocol.ControlItem) {
		t.Helper()
		session.outputs <- item
		if wait == nil {
			t.Fatal("lost ordered consumer")
		}
		next := wait()
		if _, ok := next.(protocol.ControlItem); !ok {
			t.Fatal("expected just one control wait")
		}
		m, wait = updateModelWithCommand(t, m, next)
	}
	failed, err := protocol.NewTurnFailed("turn_failed", "before start", false)
	if err != nil {
		t.Fatal(err)
	}
	m.activeRequest, m.turnStop = "start", &operationHandle{}
	p := testEffortSnapshot("turn")
	starting, _ := protocol.NewStartingEffortActive("start", "finishing", p.Selected, 0, true)
	p.Active = &starting
	deliver(statusUpdate(t, m, p, nil))
	deliver(planReviewTurnItem(t, "start", ref, failed))
	if m.turnStop != nil || m.activeRequest != "" || !strings.Contains(m.errorSummary, "before start") || m.statusLine.current == nil {
		t.Fatal("lost failure before turn start")
	}
	deliver(planReviewTurnItem(t, "run", ref, protocol.NewTurnStarted()))
	if m.statusLine.current != nil {
		t.Fatal("previous capture survived another turn")
	}
	first, _ := protocol.NewAssistantTextDelta("第一")
	last, _ := protocol.NewAssistantTextDelta("段")
	deliver(planReviewTurnItem(t, "run", ref, first))
	deliver(planReviewTurnItem(t, "old", ref, first))
	draft := patchDraftMessage(t, m, protocol.PatchDraftUpdatedPayload{Stage: protocol.PatchDraftGenerating, Lines: []protocol.PatchDraftLine{}})
	deliver(planReviewTurnItem(t, "old", ref, draft.Event))
	if m.history.patch.stream.Pending() {
		t.Fatal("stale request installed a patch draft")
	}
	deliver(planReviewTurnItem(t, "run", ref, draft.Event))
	input, _ := protocol.NewInputTranscriptCommitted(1)
	deliver(planReviewTurnItem(t, "run", ref, input))
	if !strings.Contains(m.View(), "Draft 1 · Generating · 0 B") {
		t.Fatal(m.View())
	}
	deliver(planReviewTurnItem(t, "run", ref, last))
	if m.history.assistantItem < 0 || m.history.transcript[m.history.assistantItem].text != "第一段" {
		t.Fatal("ordered text lost or included stale output")
	}
	commit, _ := protocol.NewSampleTranscriptCommitted(2, 0, domain.EmptySamplePresentation(2))
	deliver(planReviewTurnItem(t, "run", ref, commit))
	deliver(planReviewTurnItem(t, "run", ref, draft.Event))
	if m.history.patch.stream.Pending() || m.history.sampleIndex != 1 {
		t.Fatal("sample commit retained a draft or advanced the cursor incorrectly")
	}
	approval := mustExecApproval(t)
	deliver(planReviewTurnItem(t, "run", ref, readyCommand(t, approval)))
	deliver(planReviewTurnItem(t, "run", ref, approval))
	running, _ := protocol.NewTurnEffortActive(ref.Sample.TurnID, "running", p.Selected, 0, false)
	p.Active = &running
	deliver(statusUpdate(t, m, p, nil))
	if m.focus() != focusApproval || m.statusLine.current == nil {
		t.Fatal("status lost the active capture or displaced approval")
	}
	generation := m.effort.operationGeneration
	stop := &operationHandle{}
	m.planReview.starting, m.turnStop = "old", stop
	foreign := ref
	foreign.Sample.TurnID = domain.TurnID(resumeThreadA)
	deliver(planReviewTurnItem(t, "old", foreign, failed))
	if m.approval == nil || m.activeTurnID != ref.Sample.TurnID || m.effort.operationGeneration != generation || m.turnStop != stop || m.activeRequest != "run" || m.planReview.starting != "old" {
		t.Fatal("foreign terminal cleared the current wait")
	}
	m.planReview.starting, m.turnStop = "", nil
	deliver(planReviewTurnItem(t, "run", ref, mustRuntimeCompleted(t)))
	if m.approval != nil || m.activeTurnID.Valid() || m.statusLine.current == nil {
		t.Fatal("matching terminal did not release approval")
	}
	deliver(planReviewTurnItem(t, "next", foreign, protocol.NewTurnStarted()))
	deliver(planReviewTurnItem(t, "run", ref, last))
	deliver(planReviewTurnItem(t, "run", ref, draft.Event))
	if m.activeRequest != "next" || m.activeTurnID != foreign.Sample.TurnID || m.history.assistantItem >= 0 {
		t.Fatal("previous text entered next turn")
	}
	deliver(planReviewTurnItem(t, "next", foreign, draft.Event))
	if !strings.Contains(m.View(), "Draft 1") {
		t.Fatal("new turn did not restart draft numbering")
	}
	second, _ := protocol.NewSampleTranscriptCommitted(3, 0, domain.EmptySamplePresentation(1))
	deliver(planReviewTurnItem(t, "next", foreign, second))
	deliver(planReviewTurnItem(t, "next", foreign, mustRuntimeCompleted(t)))
	if m.statusLine.current != nil {
		t.Fatal("coalesced turn resurrected an older capture")
	}
	close(session.outputs)
	m, wait = updateModelWithCommand(t, m, wait())
	if m.outputs != nil || wait != nil || m.initialStatusWatch() != nil {
		t.Fatal("resubscribed to a closed stream")
	}
}
