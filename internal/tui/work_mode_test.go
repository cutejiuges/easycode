package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

type workModeFixture struct {
	fakeChatSession
	requests []protocol.Command
}

func (s *workModeFixture) SetWorkMode(ctx context.Context, id protocol.RequestID, mode domain.WorkMode) (protocol.CommandResult, error) {
	if err := ctx.Err(); err != nil {
		return protocol.CommandResult{}, err
	}
	command, err := protocol.NewSetWorkModeCommand(id, mode)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	s.requests = append(s.requests, command)
	return protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionUpdated)
}

func workModeModel(thread domain.ThreadID) (Model, *workModeFixture) {
	session := &workModeFixture{}
	return NewModel(testOperations{context.Background()}, "test", session).WithTaskProgressScope(domain.SessionID(thread), thread), session
}

func workModeItem(t *testing.T, id protocol.RequestID, thread domain.ThreadID, mode domain.WorkMode) protocol.ControlItem {
	t.Helper()
	event, err := protocol.NewWorkModeSnapshot(domain.SessionID(thread), thread, mode)
	if err != nil {
		t.Fatal(err)
	}
	item, err := protocol.NewCorrelatedContextItem(id, event)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestPlanCommandCompletionUsesOneLocalDecision(t *testing.T) {
	model, session := workModeModel(resumeThreadA)
	files := &fileQueryFixture{results: make(chan domain.FileSearchSnapshot, 1)}
	model = model.WithSkills([]domain.SkillListEntry{completionSkillEntry(t, "plan", "Planning skill")}).WithFileQueries(files)
	model.editor.composer = composerWithText(t, "/pla")
	model, cmd := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyTab})
	if cmd != nil || model.editor.composer.text != "/plan " || model.workMode.pending != nil || model.skillInvocationText("plan") != "$plan " {
		t.Fatal("Tab changed mode or selected the colliding Skill")
	}
	model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || model.workMode.mode != domain.WorkModeDefault || model.editor.composer.text != "/plan " {
		t.Fatal("submission cleared the draft or changed the mode ahead of confirmation")
	}
	if message := cmd(); message != nil || len(session.requests) != 1 || session.requests[0].WorkMode() != domain.WorkModePlan {
		t.Fatal("local command did not submit exactly one explicit Plan request")
	}
	accepted, _ := protocol.NewAcceptedCommandResult(session.requests[0], protocol.CommandDispositionUpdated)
	item, _ := protocol.NewCommandResultItem(accepted)
	model = updateModel(t, model, item)
	if model.workMode.mode != domain.WorkModeDefault || model.workMode.pending == nil {
		t.Fatal("command result was treated as authoritative mode")
	}
	id := session.requests[0].RequestID()
	model = updateModel(t, model, workModeItem(t, id, resumeThreadB, domain.WorkModePlan))
	if model.workMode.pending == nil || model.workMode.mode != domain.WorkModeDefault {
		t.Fatal("another thread's confirmation took effect")
	}
	model = updateModel(t, model, workModeItem(t, id, resumeThreadA, domain.WorkModePlan))
	if model.workMode.pending != nil || model.editor.composer.text != "" || len(model.editor.composer.history.entries) != 0 ||
		len(session.submits) != 0 || !strings.Contains(model.View(), "Plan mode · read-only") {
		t.Fatal("confirmation did not consume just the local command")
	}

	for _, draft := range []string{"/plan @src", "/plan\noff"} {
		model.editor.composer = composerWithText(t, draft)
		model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || len(files.queries) != 0 || model.workMode.pending != nil ||
			model.editor.composer.text != draft || !strings.HasPrefix(model.errorSummary, "invalid_command:") {
			t.Fatalf("invalid Plan command was not local: %q", draft)
		}
	}
	model.editor.composer = composerWithText(t, "$plan @src")
	model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || len(files.queries) != 1 || model.workMode.pending != nil {
		t.Fatal("same-name Skill did not retain file and submit routing")
	}
	cmd()
	if !reflect.DeepEqual(session.submits, []string{"$plan @src"}) {
		t.Fatal("same-name Skill text did not reach normal admission")
	}
}

func TestPlanPendingFreezesDraftAndCancelsOnlyMode(t *testing.T) {
	model, session := workModeModel(resumeThreadA)
	model.handoffEnabled = true
	model.workMode.mode = domain.WorkModePlan
	model.editor.composer = composerWithText(t, "/pla off")
	model.editor.composer.history.add("previous user input")
	model.editor.composer.moveTo(len("/pla"))
	before := model.editor.composer
	model, cmd := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || model.workMode.pending == nil {
		t.Fatal("completion did not send the local request")
	}
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 30, Height: 7})
	if !strings.Contains(model.View(), "Plan · Esc: cancel mode change") {
		t.Fatal("mode cancellation was hidden", model.View())
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/resume"), Paste: true})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlC})
	if model.handoffIntent != nil || model.workMode.pending == nil || model.interruptNext || model.quitRequested {
		t.Fatal("a pending control allowed another action")
	}
	model = updateModel(t, model, cmd())
	if len(session.requests) != 0 || model.workMode.pending != nil ||
		model.workMode.mode != domain.WorkModePlan || model.editor.composer.text != before.text ||
		model.editor.composer.cursor != before.cursor || model.editor.composer.width != 30 ||
		!reflect.DeepEqual(model.editor.composer.history, before.history) {
		t.Fatal("early cancellation lost the pre-completion draft or changed mode")
	}

	model.restoreComposer(composerWithText(t, "/plan off"))
	retry := model.editor.composer
	model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || cmd() != nil || len(session.requests) != 1 {
		t.Fatal("busy operation fixture could not send a mode request")
	}
	rejected, _ := protocol.NewRejectedCommandResult(session.requests[0], protocol.ControlErrorSessionBusy)
	item, _ := protocol.NewCommandResultItem(rejected)
	model = updateModel(t, model, item)
	if model.workMode.pending != nil || model.workMode.mode != domain.WorkModePlan ||
		model.editor.composer.text != retry.text || model.editor.composer.cursor != retry.cursor || !strings.HasPrefix(model.errorSummary, "session_busy:") {
		t.Fatal("owner rejection consumed the draft or replaced the mode")
	}

	model.editor.composer = composerWithText(t, "new draft")
	model.editor.composer.moveTo(3)
	model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyShiftTab})
	if cmd == nil || cmd() != nil || len(session.requests) != 2 {
		t.Fatal("Shift+Tab did not send the target")
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	model = updateModel(t, model, workModeItem(t, session.requests[1].RequestID(), resumeThreadA, domain.WorkModeDefault))
	if model.workMode.mode != domain.WorkModeDefault || model.workMode.pending != nil || model.interruptNext || session.interrupts != 0 ||
		model.editor.composer.text != "new draft" || model.editor.composer.cursor != 3 || !strings.Contains(model.View(), "Default") {
		t.Fatal("late confirmation did not keep the exact editable draft")
	}
	model, cmd = updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("mode cancellation blocked the next normal input")
	}
	model = updateModel(t, model, testAdmissionMessage(model, cmd))
	// 接纳先于 TurnID 到达。此时模式请求不能截获针对本次启动的停止操作。
	stopping, action := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyShiftTab})
	if action != nil || stopping.workMode.pending != nil || strings.Contains(model.View(), "Shift+Tab: switch mode") {
		t.Fatal("mode switch competed with a starting turn")
	}
	stopping = updateModel(t, stopping, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/plan"), Paste: true})
	stopping, action = updateModelWithCommand(t, stopping, tea.KeyMsg{Type: tea.KeyEnter})
	if action != nil || stopping.workMode.pending != nil || stopping.editor.composer.text != "/plan" {
		t.Fatal("busy /plan submitted a control or consumed the draft")
	}
	stopping = updateModel(t, stopping, tea.KeyMsg{Type: tea.KeyCtrlC})
	if stopping.turnStop == nil || stopping.quitRequested {
		t.Fatal("mode switch swallowed the stop for the accepted input")
	}
	started := protocol.NewTurnStarted()
	started.TurnID = "01900000-0000-7000-8000-000000000010"
	model = updateModel(t, model, RuntimeEventMsg{Event: started})
	if model.turnStop != nil || model.interruptNext || session.interrupts != 0 || !reflect.DeepEqual(session.submits, []string{"new draft"}) {
		t.Fatal("the next turn inherited mode cancellation")
	}
}

func TestStatusRowYieldsToControlsAndInput(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m, _ := workModeModel(resumeThreadA)
	m.editor.composer = composerWithText(t, "检查任务")
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 88, Height: 24})
	p := protocol.StatusUpdatePayload{Model: strings.Repeat("model-", 40), WorkMode: domain.WorkModeDefault, Effort: testEffortSnapshot("idle")}
	m.statusLine = statusLineView{enabled: true, current: &p}
	if !strings.Contains(m.View(), "Default · Shift+Tab: switch mode") {
		t.Fatal(m.View())
	}
	candidate := m
	candidate.editor.composer = composerWithText(t, "/pla")
	candidate.prepareCompletion(true)
	if candidate.editor.candidateRows() == 0 || strings.Contains(candidate.View(), "Shift+Tab: switch mode") {
		t.Fatal(candidate.View())
	}
	event, _ := statusObservation(t, "test", resumeThreadA).ContextEvent()
	observed, err := protocol.DecodeStatusSnapshot(event)
	if err != nil {
		t.Fatal(err)
	}
	narrow := updateModel(t, m, tea.WindowSizeMsg{Width: 40, Height: 12})
	if !strings.Contains(narrow.View(), "Default · Shift+Tab: switch mode") {
		t.Fatal("ordinary status displaced an available action", narrow.View())
	}
	p.Window = observed.Window
	if !strings.Contains(narrow.View(), "over limit") || strings.Contains(narrow.View(), "Shift+Tab") {
		t.Fatal("mode hint displaced pressure warning", narrow.View())
	}
	m.workMode.mode, m.activeTurnID = observed.WorkMode, taskTestTurn
	p.WorkMode, p.Window, p.Effort = observed.WorkMode, observed.Window, observed.Effort
	m.queue.inputs = []inputPreview{{text: "first"}}
	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 28, Height: 10}, {Width: 20, Height: 5}, {Width: 1, Height: 1}, {Width: 88, Height: 24}} {
		m = updateModel(t, m, size)
		got := m.View()
		taskViewBounds(t, got, size.Width, size.Height)
		if strings.Contains(got, "Shift+Tab") || strings.Contains(got, "model-") || (size.Width > 1 && !strings.Contains(got, "over limit")) ||
			(size.Width >= 40 && !strings.Contains(got, "high · next low")) || (size.Width == 28 && !strings.Contains(got, "[queued] first")) ||
			(size.Width == 1 && got != "|\n") || m.editor.composer.text != "检查任务" {
			t.Fatal("layout lost an action, warning or draft", size, got)
		}
	}
}

func TestPlanFocusAndConversationGeneration(t *testing.T) {
	model, _ := workModeModel(resumeThreadA)
	model.workMode.mode = domain.WorkModePlan
	model = updateModel(t, model, RuntimeEventMsg{Event: questionUIEvent(t, 2)})
	model.question.current = 1
	model, cmd := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyShiftTab})
	if cmd != nil || model.question.current != 0 || model.workMode.pending != nil || !strings.Contains(model.View(), "Question") {
		t.Fatal("mode control took a question key or displaced its view")
	}

	old, _ := workModeModel(resumeThreadA)
	old.workMode.mode = domain.WorkModePlan
	old.history.browser.thread = resumeThreadA
	shell, _ := resumeTestShell(old)
	generation := shell.generation
	shell = resumeDirect(shell, resumeThreadB)
	shell = pickerUpdate(shell, PickerResult{Request: shell.request, Stage: PickerCancelled})
	if shell.chat.workMode.mode != domain.WorkModePlan || !strings.Contains(shell.View(), "Plan mode · read-only") {
		t.Fatal("cancelled handoff lost Plan")
	}
	fresh, _ := workModeModel(resumeThreadA)
	shell.mount(fresh, true)
	if !strings.Contains(shell.View(), "Default") {
		t.Fatal("newly attached conversation did not expose Default before submission")
	}
	shell = pickerKey(shell, tea.KeyShiftTab)
	id := shell.chat.workMode.pending.id
	shell = pickerUpdate(shell, scopedChatMessage{generation: generation, value: workModeItem(t, id, resumeThreadA, domain.WorkModePlan)})
	if shell.chat.workMode.mode != domain.WorkModeDefault || shell.chat.workMode.pending == nil {
		t.Fatal("old host confirmation took effect")
	}
	shell = pickerUpdate(shell, scopedChatMessage{generation: shell.generation, value: eventStreamClosedMsg{}})
	if shell.chat.workMode.pending != nil {
		t.Fatal("control stream closure left mode admission pending")
	}
}
