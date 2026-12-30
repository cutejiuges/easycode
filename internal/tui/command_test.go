package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"easycode/internal/protocol"
)

func mustExecApproval(t *testing.T) protocol.Event {
	t.Helper()
	event := mustApprovalRequested(t)
	payload, err := protocol.DecodeToolApprovalRequested(event)
	if err != nil {
		t.Fatal(err)
	}
	payload.Capability, payload.ProviderCallID = "process.exec", "call-exec"
	payload.Presentation, payload.Command = nil, "printf hello"
	payload.RelativePath, payload.TimeoutMillis = "src", 1000
	payload.Reason = "Foreground only; detached processes may continue running."
	payload.Decisions = []protocol.ApprovalDecision{protocol.ApprovalAllowOnce, protocol.ApprovalDeny, protocol.ApprovalAbort}
	result, err := protocol.NewToolApprovalRequested(payload)
	if err != nil {
		t.Fatal(err)
	}
	result.TurnID = event.TurnID
	return result
}

func readyCommand(t *testing.T, event protocol.Event) protocol.Event {
	t.Helper()
	p, err := protocol.DecodeToolApprovalRequested(event)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := protocol.NewToolReady(protocol.ToolActivityPayload{Tool: protocol.ToolShell, Status: "waiting", Summary: "ready", InvocationID: p.InvocationID})
	if err != nil {
		t.Fatal(err)
	}
	ready.TurnID = event.TurnID
	return ready
}

func openTestCommand(t *testing.T, model Model, event protocol.Event) Model {
	t.Helper()
	model.activeTurnID = event.TurnID
	model = updateModel(t, model, RuntimeEventMsg{Event: readyCommand(t, event)})
	return updateModel(t, model, RuntimeEventMsg{Event: event})
}

func TestExecApprovalDefaultNoAndExactDecisionRouting(t *testing.T) {
	for _, test := range []struct {
		name     string
		key      tea.KeyType
		decision protocol.ApprovalDecision
	}{
		{"deny", tea.KeyTab, protocol.ApprovalDeny},
		{"allow", tea.KeyUp, protocol.ApprovalAllowOnce},
		{"abort", tea.KeyDown, protocol.ApprovalAbort},
	} {
		t.Run(test.name, func(t *testing.T) {
			session := &fakeChatSession{}
			model := NewModel(testOperations{context.Background()}, "test", session)
			model.editor.composer = composerWithText(t, "keep draft")
			event := mustExecApproval(t)
			model = openTestCommand(t, model, event)
			if strings.Contains(model.View(), "CLI file may be read and run") != linuxCommandsSupported() {
				t.Fatal(model.View())
			}
			if model.approval == nil || model.approval.selected != 1 {
				t.Fatal("Exec must default to No")
			}
			model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ignored")})
			if model.editor.composer.text != "keep draft" {
				t.Fatal("modal changed composer")
			}
			model = updateModel(t, model, tea.KeyMsg{Type: test.key})
			updated, submit := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
			model = updated.(Model)
			if submit == nil {
				t.Fatal("missing approval submission")
			}
			submit()
			if len(session.approvals) != 1 || session.approvals[0].decision != test.decision || session.approvals[0].request.Command != "printf hello" {
				t.Fatalf("approval = %#v", session.approvals)
			}
			_, repeat := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if repeat != nil || len(session.submits) != 0 {
				t.Fatal("modal admitted duplicate approval or turn")
			}
		})
	}
}

func TestExecApprovalRejectsStaleResolution(t *testing.T) {
	model := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{})
	event := mustExecApproval(t)
	model = openTestCommand(t, model, event)
	for _, field := range []string{"turn", "invocation", "fingerprint"} {
		payload := protocol.ToolApprovalResolvedPayload{RequestID: eventApprovalRequestID, InvocationID: eventApprovalInvocationID, Fingerprint: strings.Repeat("a", 64), Decision: protocol.ApprovalDeny}
		if field == "invocation" {
			payload.InvocationID = eventApprovalRequestID
		}
		if field == "fingerprint" {
			payload.Fingerprint = strings.Repeat("b", 64)
		}
		resolved, err := protocol.NewToolApprovalResolved(payload)
		if err != nil {
			t.Fatal(err)
		}
		if field != "turn" {
			resolved.TurnID = event.TurnID
		}
		model = updateModel(t, model, RuntimeEventMsg{Event: resolved})
		if model.approval == nil || model.errorSummary == "" {
			t.Fatalf("stale %s closed current approval", field)
		}
	}
}

func TestExecApprovalKeepsPreviousDecision(t *testing.T) {
	model := snapshotIdleModel(t)
	a := mustExecApproval(t)
	req, _ := protocol.DecodeToolApprovalRequested(a)
	model.activeTurnID = a.TurnID
	push := func(ev protocol.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		ev.TurnID = a.TurnID
		model = updateModel(t, model, RuntimeEventMsg{Event: ev})
	}
	act := protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: req.InvocationID, Summary: req.Command, Status: "waiting"}
	stale := updateModel(t, model, RuntimeEventMsg{Event: a})
	if stale.approval != nil || stale.turnStop == nil {
		t.Fatal("offered approval without a waiting call")
	}
	push(protocol.NewToolReady(act))
	next := act
	next.InvocationID = "018f1d8a-7b5c-7def-8123-456789abcde2"
	push(protocol.NewToolReady(next))
	push(a, nil)
	push(a, nil)
	act.Status, act.Code = "denied", "approval_denied"
	push(protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: act, ResultPreview: "Exec stopped: approval_denied"}))
	push(protocol.NewToolApprovalResolved(protocol.ToolApprovalResolvedPayload{RequestID: req.RequestID, InvocationID: req.InvocationID, Fingerprint: req.Fingerprint, Decision: protocol.ApprovalDeny}))
	req.RequestID, req.InvocationID = "018f1d8a-7b5c-7def-8123-456789abcde1", next.InvocationID
	req.ProviderCallID = "call-exec-2"
	req.Reason = "Output limits: 16 MiB, 32 MiB, 256 MiB, 1 GiB."
	push(protocol.NewToolApprovalRequested(req))
	// 相同摘要的上一项回执不能改变本次请求。
	push(protocol.NewToolApprovalResolved(protocol.ToolApprovalResolvedPayload{RequestID: eventApprovalRequestID, InvocationID: eventApprovalInvocationID, Fingerprint: req.Fingerprint, Decision: protocol.ApprovalDeny}))
	if v := model.View(); model.turnStop != nil || !strings.Contains(v, "#2") || !strings.Contains(v, "Declined") || !strings.Contains(v, "#1") || model.approval.selected != 1 {
		t.Fatal(v)
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlG})
	if next, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || strings.Count(next.View(), req.Reason) != 1 {
		t.Fatal(next.View())
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyCtrlG})
	allowed := protocol.ToolApprovalResolvedPayload{RequestID: req.RequestID, InvocationID: req.InvocationID, Fingerprint: req.Fingerprint, Decision: protocol.ApprovalAllowOnce}
	push(protocol.NewToolApprovalResolved(allowed))
	next.Status = "running"
	push(protocol.NewToolStarted(next))
	next.Status, next.Code = "error", "sandbox_unavailable"
	push(protocol.NewToolTerminal(protocol.ToolTerminalPayload{ToolActivityPayload: next, ResultPreview: "Exec failed: sandbox_unavailable"}))
	req.RequestID, req.InvocationID = "018f1d8a-7b5c-7def-8123-456789abcde3", "018f1d8a-7b5c-7def-8123-456789abcde4"
	req.ProviderCallID = "call-exec-3"
	push(protocol.NewToolReady(protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: req.InvocationID, Summary: req.Command, Status: "waiting"}))
	push(protocol.NewToolApprovalRequested(req))
	push(protocol.NewToolApprovalResolved(allowed))
	if v := model.View(); !strings.Contains(v, "#3") || !strings.Contains(v, "Allowed once · Sandbox unavailable") || model.approval.selected != 1 || model.approval.submitted {
		t.Fatal(v)
	}
}

func TestCommandReviewTracksPathAndRewrite(t *testing.T) {
	model := snapshotIdleModel(t)
	a := mustExecApproval(t)
	req, _ := protocol.DecodeToolApprovalRequested(a)
	req.Command = "printf '中é'\n" + strings.Repeat("编译", 80)
	req.RelativePath = strings.Repeat("src/", 140) + "dest"
	req.InputRewrite, _ = protocol.NewPreInputProjection(protocol.PreInputSelected, 1, req.Fingerprint, "updated")
	a2, err := protocol.NewToolApprovalRequested(req)
	if err != nil {
		t.Fatal(err)
	}
	a2.TurnID = a.TurnID
	model = openTestCommand(t, model, a2)
	shell, _ := resumeTestShell(model)
	writer := shell.ModelPageOutput(&strings.Builder{})
	paint := func(w, h int) {
		t.Helper()
		shell = pickerUpdate(shell, tea.WindowSizeMsg{Width: w, Height: h})
		v := shell.View()
		for _, line := range strings.Split(shell.chat.View(), "\n") {
			if ansi.StringWidth(line) > w {
				t.Fatal(line)
			}
		}
		if _, err := writer.Write([]byte(v)); err != nil || len(strings.Split(strings.TrimSuffix(v, "\n"), "\n")) > h {
			t.Fatal(v, err)
		}
	}
	paint(31, 18)
	shell = pickerKey(shell, tea.KeyUp)
	shell = pickerKey(shell, tea.KeyEnter)
	if shell.chat.approval.submitted {
		t.Fatal("approved hidden rewrite")
	}
	paint(32, 18)
	if !strings.Contains(shell.View(), "PreToolUse") {
		t.Fatal(shell.View())
	}
	shell = pickerKey(shell, tea.KeyCtrlG)
	paint(32, 18)
	shell = pickerKey(shell, tea.KeyEnd)
	paint(39, 18)
	if !strings.Contains(shell.View(), "running.") || linuxCommandsSupported() && !strings.Contains(shell.View(), "installation directory") {
		t.Fatal(shell.View())
	}
	shell = pickerKey(shell, tea.KeyCtrlG)
	shell = pickerKey(shell, tea.KeyUp)
	paint(39, 18)
	shell = pickerKey(shell, tea.KeyEnter)
	if shell.chat.approval.submitted || !strings.Contains(shell.View(), "Review path") {
		t.Fatal(shell.View())
	}
	// 回到目录开头，逐页确认实际绘制过中段，才能放行原来的完整命令。
	shell = pickerKey(shell, tea.KeyCtrlG)
	shell = pickerKey(shell, tea.KeyHome)
	paint(39, 18)
	shell = pickerKey(shell, tea.KeyPgDown)
	paint(39, 18)
	shell = pickerKey(shell, tea.KeyCtrlG)
	paint(39, 18)
	shell = pickerKey(shell, tea.KeyEnter)
	if o := shell.chat.approval; !o.submitted || o.request.Command != req.Command || o.request.RelativePath != req.RelativePath {
		t.Fatal(shell.View())
	}
}

func TestCommandApprovalRequiresVisibleChoice(t *testing.T) {
	model := snapshotIdleModel(t)
	model = openTestCommand(t, model, mustExecApproval(t))
	shell, _ := resumeTestShell(model)
	shell = shell.WithTerminalFrames(false)
	var output strings.Builder
	writer := shell.ModelPageOutput(&output)
	show := func() {
		t.Helper()
		if _, err := writer.Write([]byte(shell.View())); err != nil || strings.Contains(output.String(), "easycode:") {
			t.Fatal(err)
		}
	}
	shell = pickerUpdate(shell, tea.WindowSizeMsg{Width: 40, Height: 12})
	show()
	shell = pickerKey(shell, tea.KeyUp)
	shell = pickerKey(shell, tea.KeyEnter)
	if shell.chat.approval.submitted {
		t.Fatal("accepted unpainted choice")
	}
	show()
	shell = pickerKey(shell, tea.KeyEnter)
	o := shell.chat.approval
	if !o.submitted {
		t.Fatal(shell.View())
	}
	first := o.delivery
	shell.chat.deliveredApproval(approvalDelivery{attempt: first})
	if o.selected != 1 || o.submitted || !strings.Contains(shell.View(), "Not sent") {
		t.Fatal(shell.View())
	}
	shell = pickerKey(shell, tea.KeyTab)
	shell = pickerUpdate(shell, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("é中"), Paste: true})
	shell = pickerUpdate(shell, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("x", 16<<10)), Paste: true})
	if o.feedback.text != "é中" {
		t.Fatal("partial paste")
	}
	shell = pickerKey(shell, tea.KeyBackspace)
	show()
	shell = pickerKey(shell, tea.KeyEnter)
	if !o.submitted || o.feedback.text != "é" {
		t.Fatal(shell.View())
	}
	shell.chat.deliveredApproval(approvalDelivery{attempt: first})
	shell.chat.deliveredApproval(approvalDelivery{attempt: o.delivery, sent: true})
	if !o.submitted || !strings.Contains(shell.View(), "unconfirmed") {
		t.Fatal(shell.View())
	}
	shell = pickerKey(shell, tea.KeyEsc)
	m := updateModel(t, *shell.chat, interruptFailed{o.turnID})
	m.deliveredApproval(approvalDelivery{attempt: first})
	if !o.submitted || m.turnStop != nil || !strings.Contains(m.View(), "Stop failed") {
		t.Fatal(m.View())
	}
	if next, stop := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); stop == nil || next.(Model).turnStop == nil {
		t.Fatal("stop retry was blocked")
	}
}
