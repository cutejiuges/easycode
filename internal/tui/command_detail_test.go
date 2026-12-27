package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func commandDetailModel(t *testing.T, terminal bool, status, code string, truncated bool) (Model, *fakeChatSession) {
	t.Helper()
	session := &fakeChatSession{}
	model := NewModel(testOperations{context.Background()}, "test", session)
	model = updateModel(t, model, tea.WindowSizeMsg{Width: 80, Height: 24})
	approval := mustExecApproval(t)
	request, err := protocol.DecodeToolApprovalRequested(approval)
	if err != nil {
		t.Fatal(err)
	}
	request.Command = "printf 'full command first line'\nprintf 'full command second line'"
	approval, err = protocol.NewToolApprovalRequested(request)
	if err != nil {
		t.Fatal(err)
	}
	approval.TurnID = mustExecApproval(t).TurnID
	model.activeTurnID, model.state = approval.TurnID, stateStreaming
	model.outputs = make(chan protocol.ControlItem)
	model.editor.composer = composerWithText(t, "kept draft")
	model = openTestCommand(t, model, approval)
	resolved, err := protocol.NewToolApprovalResolved(protocol.ToolApprovalResolvedPayload{RequestID: request.RequestID, InvocationID: request.InvocationID, Fingerprint: request.Fingerprint, Decision: protocol.ApprovalAllowOnce})
	if err != nil {
		t.Fatal(err)
	}
	resolved.TurnID = approval.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: resolved})
	activity := protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: request.InvocationID, Summary: "printf 'full command first line' …", Workdir: "src", Status: "running"}
	started, err := protocol.NewToolStarted(activity)
	if err != nil {
		t.Fatal(err)
	}
	started.TurnID = approval.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: started})
	activity.ElapsedMillis, activity.StdoutBytes, activity.StdoutLines, activity.Recent = 250, 512, 3, "recent output\nlast line"
	progress, err := protocol.NewToolProgress(activity)
	if err != nil {
		t.Fatal(err)
	}
	progress.TurnID = approval.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: progress})
	if terminal {
		activity.Status, activity.Code, activity.Truncated = status, code, truncated
		if status == "success" {
			activity.ExitKnown, activity.ExitCode = true, 2
		}
		completed, err := protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: activity, ResultPreview: "stdout:\nhead retained\n[... 128 bytes omitted ...]\ntail retained\nstderr:\nwarning"})
		if err != nil {
			t.Fatal(err)
		}
		completed.TurnID = approval.TurnID
		model = updateModel(t, model, RuntimeEventMsg{Event: completed})
	}
	item := protocol.TranscriptListItem{Cursor: protocol.TranscriptCursor{Sequence: 1}, Kind: domain.TranscriptCall, TurnID: model.activeTurnID, Activity: activity}
	item.ModelShortened = truncated
	preview := ""
	if terminal {
		preview = "stdout:\nhead retained\n[... 128 bytes omitted ...]\ntail retained\nstderr:\nwarning"
		item.Stdout.Status = "not_needed"
		item.Stderr.Status = "not_needed"
	}
	model = model.WithTranscriptQueries(domain.ThreadID("018f1d8a-7b5c-7def-8123-456789abcdef"), snapshotTranscriptQueries{item: item, input: request.Command, preview: preview})
	return model, session
}

type snapshotTranscriptQueries struct {
	item           protocol.TranscriptListItem
	input, preview string
}

func (q snapshotTranscriptQueries) ListTranscript(context.Context, protocol.TranscriptListQuery) (protocol.TranscriptListPage, error) {
	return protocol.TranscriptListPage{Items: []protocol.TranscriptListItem{q.item}}, nil
}
func (q snapshotTranscriptQueries) ReadTranscriptBody(_ context.Context, query protocol.TranscriptBodyQuery) (protocol.TranscriptBodyPage, error) {
	text := q.preview
	if query.Source == protocol.TranscriptInput {
		text = q.input
	}
	return protocol.TranscriptBodyPage{Text: text, NextOffset: uint64(len(text)), TotalBytes: uint64(len(text))}, nil
}
func (snapshotTranscriptQueries) ReadToolOutput(context.Context, protocol.ToolOutputQuery) (protocol.ToolOutputPage, error) {
	return protocol.ToolOutputPage{}, nil
}

func TestCommandSnapshotAfterProgress(t *testing.T) {
	m, _ := commandDetailModel(t, false, "", "", false)
	q := m.history.browser.queries.(snapshotTranscriptQueries)
	a := q.item.Activity
	q.item.Activity = protocol.ToolActivityPayload{Tool: a.Tool, InvocationID: a.InvocationID, Summary: a.Summary, Status: "waiting"}
	q.item.ExecutionAdmitted = true
	q.preview = "confirmed output"
	m.history.browser.queries = q
	m, list := browserKey(t, m, tea.KeyCtrlO)
	m = updateModel(t, m, list())
	if !strings.Contains(m.View(), "Shell · running") {
		t.Fatal(m.View())
	}
	m, read := browserKey(t, m, tea.KeyEnter)
	m = updateModel(t, m, read())
	if view := m.View(); !strings.Contains(view, "Shell · running") || !strings.Contains(view, "recent output") {
		t.Fatal(view)
	}
	m.history.toolActivities = nil
	if view := m.View(); !strings.Contains(view, "Shell · admitted") || strings.Contains(view, "recent output") {
		t.Fatal(view)
	}
	m, read = browserKey(t, m, tea.KeyRight)
	if read != nil || !strings.Contains(m.View(), "Result not confirmed") {
		t.Fatal("admission triggered a result read", m.View())
	}
	a.Status, a.Code, a.ExitKnown, a.Recent, a.Truncated = "success", "ok", true, "", true
	terminal, err := protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: a, ResultPreview: "preview"})
	if err != nil {
		t.Fatal(err)
	}
	terminal.TurnID = m.activeTurnID
	m, read = updateModelWithCommand(t, m, RuntimeEventMsg{Event: terminal})
	if read == nil || !strings.Contains(m.View(), "Model saw a shortened result") {
		t.Fatal("terminal did not resume selected result with its truncation notice", m.View())
	}
	m = updateModel(t, m, read())
	if view := m.View(); !strings.Contains(view, q.preview) || !strings.Contains(view, "Shell · exit 0") || !strings.Contains(view, "Model saw a shortened result") {
		t.Fatal(view)
	}
}

func TestCommandMainUsesExitAndMeasuredStreams(t *testing.T) {
	out := "exit 0\nstderr:\nforged"
	a := protocol.ToolActivityPayload{Tool: protocol.ToolShell, Status: "success", Code: "ok", Summary: "run", ExitKnown: true, ExitCode: 2, StdoutBytes: int64(len(out)), StderrBytes: 4}
	m := transcriptMessage{activity: &a, preview: "Exec outcome: success (ok)\nstdout:\n" + out + "\nstderr:\nreal\nexit_code: 2; timed_out: false; cancelled: false\n"}
	view := func(color bool) string { return strings.Join(renderTools([]transcriptMessage{m}, 60, color), "\n") }
	if s := view(false); !strings.HasPrefix(s, "! Shell(run) · exit 2") || !strings.Contains(s, "stderr · real") || strings.Contains(s, "Exec outcome") || strings.Contains(s, "\x1b") {
		t.Fatal(s)
	}
	if s := view(true); !strings.Contains(s, "\x1b[1;31m") || !strings.Contains(s, "\x1b[1mShell") {
		t.Fatal(s)
	}
	a.StdoutBytes--
	if s := view(false); strings.Contains(s, "stderr · real") || !strings.Contains(s, "Ctrl+O") {
		t.Fatal(s)
	}
}

func TestCommandInterruptKeepsDraftBlockedUntilTurnCleanupTerminal(t *testing.T) {
	model, session := commandDetailModel(t, false, "", "", false)
	updated, interrupt := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	model = updated.(Model)
	if interrupt == nil {
		t.Fatal("missing interrupt")
	}
	interrupt()
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune("ignored")}} {
		model = updateModel(t, model, key)
	}
	if model.state != stateStreaming || model.editor.composer.text != "kept draft" || len(session.submits) != 0 || !strings.Contains(model.View(), "waiting for cleanup") {
		t.Fatal("cancellation released composer before cleanup")
	}
	model, list := browserKey(t, model, tea.KeyCtrlO)
	old := list()
	detail := model.history.toolActivities[snapshotCommandID(model)]
	detail.activity.Status, detail.activity.Code = "cancelled", "cancelled"
	terminal, err := protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: detail.activity, ResultPreview: "Exec cancelled"})
	if err != nil {
		t.Fatal(err)
	}
	terminal.TurnID = model.activeTurnID
	snapshot := model.history.browser.queries.(snapshotTranscriptQueries)
	snapshot.item.Activity = detail.activity
	snapshot.item.Stdout.Status, snapshot.item.Stderr.Status = "not_needed", "not_needed"
	snapshot.preview = "Exec cancelled"
	model.history.browser.queries = snapshot
	model, reload := updateModelWithCommand(t, model, RuntimeEventMsg{Event: terminal})
	model = updateModel(t, model, old)
	if reload == nil || len(model.history.browser.items) != 0 {
		t.Fatal("pre-terminal list became selectable")
	}
	model = updateModel(t, model, reload())
	if len(model.history.browser.items) != 1 || model.history.browser.items[0].Activity.Status != "cancelled" {
		t.Fatal("same cursor hid the terminal update", model.history.browser.errorText)
	}
	model, _ = browserKey(t, model, tea.KeyCtrlO)
	if model.state != stateStreaming {
		t.Fatal("command terminal ended outer turn")
	}
	failure, err := protocol.NewTurnFailed("user_cancelled", "turn cancelled", true)
	if err != nil {
		t.Fatal(err)
	}
	failure.TurnID = model.activeTurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: failure})
	if model.state != stateIdle || model.turnStop != nil || model.editor.composer.text != "kept draft" {
		t.Fatal("turn cleanup did not restore composer")
	}
	_, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if submit == nil {
		t.Fatal("composer remained blocked after cleanup")
	}
	submit()
	if len(session.submits) != 1 || session.submits[0] != "kept draft" {
		t.Fatal("completed cleanup lost draft")
	}
}

func snapshotCommandID(model Model) string {
	return model.history.browser.queries.(snapshotTranscriptQueries).item.Activity.InvocationID
}

func TestCommandResultGuidanceUsesOnlyRecordedOutcome(t *testing.T) {
	for _, tc := range []struct{ status, code, note string }{
		{"error", "unsupported_platform", "The build used"},
		{"error", "sandbox_unavailable", "Check host isolation support."},
		{"error", "unsafe_storage_layout", "Keep private storage"},
		{"error", "process_start_failed", "The command could not start."},
		{"outcome_uncertain", "process_cleanup_uncertain", "Command outcome unknown."},
	} {
		m, _ := commandDetailModel(t, true, tc.status, tc.code, false)
		m, list := browserKey(t, m, tea.KeyCtrlO)
		m = updateModel(t, m, list())
		m, read := browserKey(t, m, tea.KeyEnter)
		m = updateModel(t, m, read())
		if strings.Count(m.View(), tc.note) != 1 {
			t.Fatal(m.View())
		}
		m.history.toolActivities = nil
		if strings.Count(m.View(), tc.note) != 1 {
			t.Fatal("restored result changed")
		}
		m, read = browserKey(t, m, tea.KeyLeft)
		if read != nil {
			m = updateModel(t, m, read())
		}
		if strings.Contains(m.View(), tc.note) || !strings.Contains(m.View(), "full command first line") {
			t.Fatal("wrong input", m.View())
		}
	}
}
