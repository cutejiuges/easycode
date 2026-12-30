package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

type fakeHookSession struct {
	fakeChatSession
	entries   []domain.HookListEntry
	reads     int
	decisions []protocol.HookTrustDecision
}

func (s *fakeHookSession) HookEntries() []domain.HookListEntry {
	s.reads++
	return append([]domain.HookListEntry(nil), s.entries...)
}
func (s *fakeHookSession) ResolveHookTrust(_ context.Context, _ domain.TurnID, _ protocol.HookTrustRequestedPayload, d protocol.HookTrustDecision) error {
	s.decisions = append(s.decisions, d)
	return nil
}
func hookUIEntries(t *testing.T) []domain.HookListEntry {
	t.Helper()
	d, err := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackNone, strings.Repeat("a", 64), "check", 7, "cat >/dev/null\nprintf '{}'", 5)
	if err != nil {
		t.Fatal(err)
	}
	return []domain.HookListEntry{{Declaration: d, State: "untrusted", Code: domain.HookOK}}
}
func hookUIRequest(t *testing.T, model Model) protocol.Event {
	t.Helper()
	p := protocol.HookTrustRequestedPayload{RequestID: "01900000-0000-7000-8000-000000000011", Target: testHookTarget(t, "01900000-0000-7000-8000-000000000012", domain.HookPatch), PlanDigest: strings.Repeat("b", 64), Declaration: hookUIEntries(t)[0].Declaration}
	e, err := protocol.NewHookTrustRequested(p)
	if err != nil {
		t.Fatal(err)
	}
	e.TurnID = model.activeTurnID
	return e
}
func hookUIRequestForEvent(t *testing.T, model Model, event domain.HookEvent) protocol.Event {
	t.Helper()
	e := hookUIRequest(t, model)
	if event == domain.HookPreToolUse {
		return e
	}
	p, _ := protocol.DecodeHookTrustRequested(e)
	d := p.Declaration
	var err error
	p.Declaration, err = domain.NewHookDeclaration(d.Reference.Source, event, domain.HookFeedbackModel, d.Reference.Revision, d.Reference.ID, testToolHookMatcher(t, d), d.Command, 5)
	if err != nil {
		t.Fatal(err)
	}
	e, err = protocol.NewHookTrustRequested(p)
	if err != nil {
		t.Fatal(err)
	}
	e.TurnID = model.activeTurnID
	return e
}
func TestAgentObserverReview(t *testing.T) {
	for _, e := range []domain.HookEvent{domain.HookSubagentStart, domain.HookSubagentStop} {
		scope, err := domain.NewObservationHookScope(e, "Review")
		if err != nil {
			t.Fatal(err)
		}
		d, err := domain.NewHookCommand(domain.HookReference{Event: e, Source: domain.HookSourceUser, Feedback: domain.HookFeedbackNone, ID: "agent", Revision: domain.HookDigest(nil), TimeoutSeconds: 1}, scope, "true")
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(hookDisclosure(d), " ")
		if !strings.Contains(text, "child thread") || strings.Contains(text, "final status") != (e == domain.HookSubagentStop) || domain.HookFeedbackModel.ValidFor(e) || domain.HookFeedbackModel.ValidMode(e, true) {
			t.Fatalf("invalid disclosure: %s", text)
		}
	}
}
func TestHookTrustDefaultDenyInputIsolationAndCancellation(t *testing.T) {
	for _, event := range []domain.HookEvent{domain.HookPreToolUse, domain.HookPostToolUse} {
		t.Run(string(event), func(t *testing.T) { testHookTrustDefaultDenyInputIsolationAndCancellation(t, event) })
	}
}
func testHookTrustDefaultDenyInputIsolationAndCancellation(t *testing.T, event domain.HookEvent) {
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyEsc} {
		s := &fakeHookSession{entries: hookUIEntries(t)}
		m := NewModel(testOperations{context.Background()}, "test", s)
		m.activeTurnID = "01900000-0000-7000-8000-000000000001"
		m.editor.composer.replace(0, 0, "keep draft")
		m = updateModel(t, m, RuntimeEventMsg{Event: hookUIRequestForEvent(t, m, event)})
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/hooks")})
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true})
		if m.editor.composer.text != "keep draft" || m.hookTrust.trust || m.hookTrust.submitted || m.hooks.open {
			t.Fatal("overlay key escaped")
		}
		updated, cmd := m.Update(tea.KeyMsg{Type: key})
		m = updated.(Model)
		if cmd == nil {
			t.Fatal("no deny command")
		}
		cmd()
		if len(s.decisions) != 1 || s.decisions[0] != protocol.HookTrustDeny {
			t.Fatal("default granted")
		}
		updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		m = updated.(Model)
		if cmd == nil || m.turnStop == nil {
			t.Fatal("submitted overlay swallowed cancel")
		}
		cmd()
		if s.interrupts != 1 || m.hookTrust == nil {
			t.Fatal("cleanup ownership lost")
		}
		old := m.hookTrust.request
		m = updateModel(t, m, hookTrustFailedMsg{request: old.RequestID, turn: m.activeTurnID, target: old.Target, err: context.Canceled})
		if !m.hookTrust.submitted || strings.Contains(m.View(), "Trust for this session") {
			t.Fatal("late response reopened a cancelling review")
		}
		m = updateModel(t, m, hookTrustFailedMsg{request: "stale", turn: m.activeTurnID})
		if m.hookTrust.request != old {
			t.Fatal("stale response changed overlay")
		}
	}
}

func TestHookAndQuestionOverlaysRemainMutuallyExclusive(t *testing.T) {
	for _, first := range []string{"question", "hook"} {
		t.Run(first, func(t *testing.T) {
			session := &fakeHookSession{entries: hookUIEntries(t)}
			model := NewModel(testOperations{context.Background()}, "test", session)
			model.activeTurnID = "01900000-0000-7000-8000-000000000003"
			model.editor.composer.replace(0, 0, "preserve draft")
			question := questionUIEvent(t, 1)
			hook := hookUIRequest(t, model)
			one, two := question, hook
			if first == "hook" {
				one, two = hook, question
			}
			model = updateModel(t, model, RuntimeEventMsg{Event: one})
			updated, cmd := model.Update(RuntimeEventMsg{Event: two})
			model = updated.(Model)
			if cmd == nil || (model.question != nil) == (model.hookTrust != nil) || model.editor.composer.text != "preserve draft" {
				t.Fatal("overlapping question and hook overlays accepted")
			}
		})
	}
}

// testToolHookMatcher 保证原工具声明测试不混入回合检查范围。
func testToolHookMatcher(t *testing.T, d domain.HookDeclaration) domain.HookMatcher {
	t.Helper()
	m, ok := d.Scope.ToolMatcher()
	if !ok {
		t.Fatal("expected tool hook scope")
	}
	return m
}

// testHookTarget 创建严格的真实工具目标，避免测试复用旧身份形状。
func testHookTarget(t *testing.T, id string, cap domain.HookCapability) domain.HookTarget {
	t.Helper()
	target, err := domain.NewToolHookTarget(id, cap)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

type reviewingHooks struct {
	fakeHookSession
	view  protocol.HookView
	calls int
}

func (h *reviewingHooks) HookView() protocol.HookView {
	v := h.view
	v.Entries = h.HookEntries()
	return v
}
func (h *reviewingHooks) ManageHooks(_ context.Context, c protocol.Command) (protocol.HookReceipt, error) {
	h.calls++
	t := c.HookControl()
	if t.Action == protocol.HookReload {
		h.view.Version.Generation++
	}
	for i, e := range h.entries {
		if t.Action == protocol.HookReviewTrust && e.Declaration.Reference == t.Reference {
			h.entries[i].State = "trusted"
			h.view.Version.Generation++
		}
	}
	return protocol.HookReceipt{RequestID: c.RequestID(), Expected: t.Expected}, nil
}

func TestClosedBusyHooksReleaseSourceAndHandoff(t *testing.T) {
	h := &reviewingHooks{view: protocol.HookView{Busy: true, Version: protocol.HookGeneration{Activation: domain.HookDigest(nil), Generation: 1}}}
	m := NewModel(testOperations{context.Background()}, "test", h)
	m.handoffEnabled = true
	m.creation.returnPath = "Return to source"
	m.creation.wrap(80)
	m.editor.composer.replace(0, 0, "/hooks")
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m = updateModel(t, m, enter)
	if !m.hooks.open || !m.hooks.busy {
		t.Fatal("busy snapshot not installed")
	}
	tick := hookRefreshMsg{m.hooks.epoch}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	h.view.Busy = false
	if _, cmd := updateModelWithCommand(t, m, tick); cmd != nil || h.reads != 1 {
		t.Fatal("closed browser continued polling")
	}
	if got := updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlG}); got.handoffNotice != m.creation.returnPath {
		t.Error("closed browser blocked source details")
	}
	m.editor.composer.replace(0, len(m.editor.composer.text), "/resume")
	if got := updateModel(t, m, enter); got.handoffIntent == nil {
		t.Error("closed browser blocked handoff", got.errorSummary)
	}
	m.queue.inputs = []inputPreview{{state: protocol.InputReturned}}
	if got := updateModel(t, m, enter); got.handoffIntent != nil || len(got.queue.inputs) != 1 {
		t.Fatal("handoff discarded a returned input")
	}
}

func TestEmptyHookReloadWaitsForMatchingReceipt(t *testing.T) {
	h := &reviewingHooks{}
	h.view.Version = protocol.HookGeneration{Activation: domain.HookDigest(nil), Generation: 1}
	m := NewModel(testOperations{context.Background()}, "test", h)
	m.editor.composer.replace(0, 0, "/hooks")
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	reload := func() tea.Cmd {
		m = updateModel(t, m, enter)
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
		var cmd tea.Cmd
		m, cmd = updateModelWithCommand(t, m, enter)
		if cmd == nil || !m.controlBusy() {
			t.Fatal("reload did not reserve an operation")
		}
		return cmd
	}
	cancelled := reload()
	old := hookRefreshMsg{m.hooks.epoch}
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	m = updateModel(t, m, esc)
	stale := cancelled().(hookResultMsg)
	m = updateModel(t, m, stale)
	if h.calls != 0 || m.hooks.pending != nil || !strings.Contains(m.View(), "No changes applied") {
		t.Fatal("cancelled operation reached the host or lost its receipt")
	}
	m = updateModel(t, m, esc)
	m.queue.inputs = []inputPreview{{state: protocol.InputReturned}}
	accepted := reload()
	if _, cmd := updateModelWithCommand(t, m, old); cmd != nil {
		t.Fatal("old browser restarted polling")
	}
	result := accepted().(hookResultMsg)
	m = updateModel(t, m, esc)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	m = updateModel(t, m, stale)
	if !m.hooks.open || m.hooks.pending == nil || h.reads != 3 {
		t.Fatal("stale receipt or cancellation ended the new request")
	}
	m, cmd := updateModelWithCommand(t, m, result)
	if cmd != nil || h.calls != 1 || h.reads != 4 || m.hooks.pending != nil || m.hooks.version.Generation != 2 || !strings.Contains(m.View(), "Hooks reloaded.") {
		t.Fatal("late successful reload did not settle exactly once")
	}
}

func TestNarrowReviewAndLateRunStayBoundToTheDeclaration(t *testing.T) {
	h := &reviewingHooks{}
	h.view.Version = protocol.HookGeneration{Activation: domain.HookDigest(nil), Generation: 1}
	d := hookUIEntries(t)[0].Declaration
	for _, id := range []string{"first", "second", "last"} {
		r := d.Reference
		r.ID, r.Async = id, true
		v, err := domain.NewHookCommand(r, d.Scope, strings.Repeat("日志", 75)+"\ncommand-end")
		if err != nil {
			t.Fatal(err)
		}
		h.entries = append(h.entries, domain.HookListEntry{Declaration: v, State: "untrusted", Code: domain.HookOK})
	}
	m := NewModel(testOperations{context.Background()}, "test", h)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 28, Height: 10})
	m.editor.composer.replace(0, 0, "/hooks")
	m.editor.composer.cursor = 3
	next, _ := m.openHooks("")
	m = next.(Model)
	key := func(k tea.KeyType) tea.Cmd {
		var cmd tea.Cmd
		m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: k})
		return cmd
	}
	review := func() { m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")}) }
	key(tea.KeyEnter)
	write, err := domain.NewHookDeclaration(d.Reference.Source, d.Reference.Event, d.Reference.Feedback, d.Reference.Revision, "write", domain.HookMatchWrite, "true", 5)
	if err != nil {
		t.Fatal(err)
	}
	h.entries = append([]domain.HookListEntry{{Declaration: write, State: "untrusted"}}, h.entries...)
	m = updateModel(t, m, hookRefreshMsg{m.hooks.epoch})
	if m.hooks.selected != 1 || m.hooks.rows()[1].label != "fs.patch|fs.write|process.exec (3)" {
		t.Fatal("refresh changed the selected scope")
	}
	key(tea.KeyEnter)
	h.entries = h.entries[1:]
	m = updateModel(t, m, hookRefreshMsg{m.hooks.epoch})
	key(tea.KeyPgDown)
	key(tea.KeyUp)
	if !strings.Contains(m.View(), "> project · second") {
		t.Fatal(m.View())
	}
	key(tea.KeyEnter)
	for range 12 {
		key(tea.KeyPgDown)
	}
	if !strings.Contains(m.View(), "command-end") {
		t.Fatal("full command not reachable", m.View())
	}
	review()
	key(tea.KeyEnter)
	if !strings.Contains(m.View(), "command-end") {
		t.Fatal("cancelled review lost the reading position")
	}
	review()
	key(tea.KeyTab)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 20, Height: 6})
	if !strings.Contains(m.View(), "> Trust this session") {
		t.Fatal("selected action clipped", m.View())
	}
	key(tea.KeyEsc)
	review()
	key(tea.KeyTab)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 8, Height: 2})
	if key(tea.KeyEnter) != nil || h.calls != 0 {
		t.Fatal("hidden selection confirmed")
	}
	key(tea.KeyEsc)
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 28, Height: 10})
	review()
	key(tea.KeyTab)
	key(tea.KeyPgDown)
	removed := m.hooks
	removed.install(protocol.HookView{Version: removed.version, Entries: h.entries[:1]})
	if removed.detail || removed.action != "" {
		t.Fatal("review survived removal of its target")
	}
	commit := key(tea.KeyEnter)
	if commit == nil {
		t.Fatal("missing review")
	}
	result := commit().(hookResultMsg)
	old := result
	old.receipt.Expected.Generation++
	m = updateModel(t, m, old)
	if m.hooks.entries[1].State != "untrusted" {
		t.Fatal("stale receipt changed state")
	}
	m = updateModel(t, m, result)
	if h.calls != 1 || m.hooks.entries[1].State != "trusted" || m.hooks.entries[0].State != "untrusted" {
		t.Fatal("review affected wrong declaration")
	}
	if !strings.Contains(m.View(), "Updated for this session.") {
		t.Fatal("scrolled review hid the result", m.View())
	}
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 84, Height: 24})
	key(tea.KeyEnter)
	h.entries[1].Activity = domain.HookActivitySummary{RunID: "run-2", Phase: "pending", Code: domain.HookOK}
	m = updateModel(t, m, hookRefreshMsg{m.hooks.epoch})
	if !strings.Contains(m.View(), "run-2") || !strings.Contains(m.View(), "Workspace files may have changed") {
		t.Fatal(m.View())
	}
	h.entries = append(h.entries[:1], h.entries[2:]...)
	h.view.Version.Generation++
	m = updateModel(t, m, hookRefreshMsg{m.hooks.epoch})
	review()
	if m.hooks.detail || m.hooks.action != "" || h.calls != 1 {
		t.Fatal("replacement received old selection")
	}
	for range 3 {
		key(tea.KeyEsc)
	}
	if m.hooks.open || m.editor.composer.text != "/hooks" || m.editor.composer.cursor != 3 || len(h.submits) != 0 {
		t.Fatal("navigation changed the draft or started a turn")
	}
}

func TestPluginHookSummaryAndBrokenSourceCannotActAsSkills(t *testing.T) {
	h := &reviewingHooks{}
	h.view.Version = protocol.HookGeneration{Activation: domain.HookDigest(nil), Generation: 1}
	entry := hookUIEntries(t)[0]
	r := entry.Declaration.Reference
	r.Source, r.PluginID = domain.HookSourcePlugin, "checks"
	var err error
	entry.Declaration, err = domain.NewHookCommand(r, entry.Declaration.Scope, "printf private-command")
	if err != nil {
		t.Fatal(err)
	}
	r.Event, r.ID = domain.HookPostToolUse, "after"
	after, err := domain.NewHookCommand(r, entry.Declaration.Scope, "true")
	if err != nil {
		t.Fatal(err)
	}
	h.entries = []domain.HookListEntry{entry, {Declaration: after, State: "untrusted"}, {State: "invalid", Code: domain.HookConfigInvalid, Declaration: domain.HookDeclaration{Reference: domain.HookReference{Source: domain.HookSourceUser}}}}
	p := domain.PluginListEntry{ID: "checks", Argument: 1, Format: "easycode", HookBinding: true, Hooks: 1, Status: domain.PluginAvailable}
	m := NewModel(testOperations{context.Background()}, "test", h).WithPlugins([]domain.PluginListEntry{p}).WithHooks(h.entries)
	m.directory.plugins.open = true
	m.editor.composer.replace(0, 0, "keep")
	key := func(k tea.KeyType) { m = updateModel(t, m, tea.KeyMsg{Type: k}) }
	typeKey := func(s string) { m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	key(tea.KeyEnter)
	key(tea.KeyEnter)
	if v := m.View(); !strings.Contains(v, "PreToolUse") || !strings.Contains(v, "/hooks") || strings.Contains(v, "private-command") || m.editor.composer.text != "keep" {
		t.Fatal(v)
	}
	key(tea.KeyDown)
	typeKey("h")
	key(tea.KeyEnter)
	if !strings.Contains(m.View(), "private-command") {
		t.Fatal(m.View())
	}
	typeKey("d")
	if m.hooks.action != protocol.HookDisable {
		t.Fatal("plugin hook did not enter confirmation")
	}
	key(tea.KeyEsc)
	if !m.hooks.detail || m.directory.plugins.open || m.hooks.action != "" {
		t.Fatal("confirmation escaped the plugin detail")
	}
	key(tea.KeyEsc)
	removeFirst := func() {
		h.entries = h.entries[1:]
		h.view.Version.Generation++
		m = updateModel(t, m, hookRefreshMsg{m.hooks.epoch})
		key(tea.KeyEsc)
	}
	removeFirst()
	if !m.directory.plugins.detail || !m.directory.plugins.open || !strings.Contains(m.View(), "> PostToolUse") {
		t.Fatal("plugin navigation lost the surviving event")
	}
	typeKey("h")
	removeFirst()
	if strings.Contains(m.View(), "h: view /hooks") || !strings.Contains(m.View(), "0 hooks") {
		t.Fatal("empty plugin kept a dead shortcut")
	}
	key(tea.KeyEsc)
	key(tea.KeyEsc)
	next, _ := m.openHooks("")
	m = next.(Model)
	key(tea.KeyEnter)
	typeKey("v")
	typeKey("d")
	typeKey("r")
	if v := m.View(); !strings.Contains(v, "hook_config_invalid") || strings.Contains(v, "Command:") || h.calls > 0 || m.hooks.action != "" || m.hooks.pending != nil {
		t.Fatal(v)
	}
}
