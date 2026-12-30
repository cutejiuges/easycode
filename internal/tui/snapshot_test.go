package tui

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"easycode/internal/domain"
	"easycode/internal/protocol"
)

func snapshotIdleModel(t *testing.T) Model {
	t.Helper()
	return NewModel(testOperations{context.Background()}, "test", &fakeChatSession{})
}

func snapshotStreamingModel(t *testing.T) Model {
	t.Helper()
	model := updateModel(t, snapshotIdleModel(t), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hello")})
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pending := updated.(Model)
	accepted := updateModel(t, pending, testAdmissionMessage(pending, cmd))
	return testCommitAcceptedInput(t, accepted)
}

func snapshotCompletedModel(t *testing.T) Model {
	t.Helper()
	model := snapshotStreamingModel(t)
	delta, err := protocol.NewAssistantTextDelta("hi")
	if err != nil {
		t.Fatalf("new delta: %v", err)
	}
	model = updateModel(t, model, RuntimeEventMsg{Event: delta})
	return updateModel(t, model, RuntimeEventMsg{Event: mustRuntimeCompleted(t)})
}

// 复用真实外壳，检查物理屏上的光标、短写和两类确认相互隔离。
func TestInlineFoldTargetsPaintedCallAndKeepsDraft(t *testing.T) {
	chat := snapshotIdleModel(t)
	chat.editor.composer = composerWithText(t, "keep draft")
	for i, id := range []string{"prior", "recent"} {
		a := protocol.ToolActivityPayload{Tool: protocol.ToolShell, InvocationID: id, Summary: "run", Status: "success", ExitKnown: true}
		chat.history.main.items = append(chat.history.main.items, transcriptMessage{cursor: protocol.TranscriptCursor{Sequence: 2, Item: uint64(i + 1)}, activity: &a, preview: id + " result", command: "run"})
	}
	chat.history.main.items[0].thinking = &protocol.TranscriptThinking{Cursor: protocol.TranscriptCursor{Sequence: 2}, Source: domain.ReasoningOpenAISummary, Text: "public summary"}
	m, _ := resumeTestShell(chat)
	m = m.WithTerminalFrames(true)
	out := m.ModelPageOutput(io.Discard)
	size := tea.WindowSizeMsg{Width: 80, Height: 22}
	m = pickerUpdate(m, size)
	m = pickerUpdate(m, mouseSwitched(true))
	paint := func() {
		t.Helper()
		if _, err := out.Write([]byte(m.View())); err != nil {
			t.Fatal(err)
		}
	}
	paint()
	down := tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 2, Y: m.terminal.frame.body.top + 1}
	up := down
	up.Action = tea.MouseActionRelease
	m = pickerUpdate(m, down)
	m = pickerUpdate(m, size)
	m = pickerUpdate(m, up)
	if strings.Contains(m.View(), "prior result") {
		t.Fatal("stale release changed a fold")
	}
	paint()
	m = pickerUpdate(m, down)
	m = pickerUpdate(m, up)
	if v := m.View(); !strings.Contains(v, "prior result") || m.chat.selectedFoldCursor().Item != 1 || strings.Contains(v, "recent result") || strings.Contains(v, "public summary") {
		t.Fatal(v)
	}
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	m = pickerKey(m, tea.KeyCtrlY)
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 54, Height: 20})
	if v := m.View(); !strings.Contains(v, "public summary") || m.chat.selectedFoldCursor() != chat.history.main.items[0].thinking.Cursor || !strings.Contains(v, "prior result") || m.chat.editor.composer.text != "keep draft" {
		t.Fatal(v)
	}
	m = pickerKey(m, tea.KeyCtrlY)
	if strings.Contains(m.View(), "public summary") {
		t.Fatal("summary did not collapse")
	}
}

func TestChatFrameAndEditor(t *testing.T) {
	m, _ := resumeTestShell(snapshotIdleModel(t))
	m = m.WithTerminalFrames(true)
	var buf bytes.Buffer
	out := m.ModelPageOutput(&buf)
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 28, Height: 10})
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune(strings.Repeat("a", 25) + "\n中é")})
	if len(m.chat.editor.composer.layout.rows) != 2 || m.terminal.frame.x != 5 {
		t.Fatal(m.View())
	}
	first := m.View()
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyLeft})
	if _, err := out.Write([]byte(first)); err != nil || m.terminal.exchange.shown.Load() != nil {
		t.Fatal("stale frame confirmed")
	}
	if _, err := out.Write([]byte(m.View())); err != nil || m.terminal.exchange.shown.Load() == nil || m.presentation.shown.Load() != 0 || strings.Contains(buf.String(), "easycode:") || !strings.HasSuffix(buf.String(), ";5H\x1b[?25h") {
		t.Fatal(buf.String())
	}
	// 未写出的几何不能接收滚轮。写出后也不能穿透到编辑区。
	m = pickerUpdate(m, mouseSwitched(true))
	m.chat.history.appendDelta(protocol.AssistantTextDeltaPayload{Text: strings.Repeat("row\n\n", 18)})
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 28, Height: 10})
	wheel := tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, X: 2, Y: m.terminal.frame.body.top}
	m = pickerUpdate(m, wheel)
	if m.chat.history.reading.detached {
		t.Fatal("wheel on unpublished geometry")
	}
	if _, err := out.Write([]byte(m.View())); err != nil {
		t.Fatal(err)
	}
	// 输出速度落后于流式更新时，未改变的命中区域和光标仍按实际写出的那一帧确认。
	paint := m.View()
	serial := m.terminal.frame.serial
	m = pickerUpdate(m, tea.FocusMsg{})
	if _, err := out.Write([]byte(paint)); err != nil {
		t.Fatal(err)
	}
	if frame := m.terminal.exchange.shown.Load(); frame == nil || frame.serial != serial {
		t.Fatal("missed a painted frame with stable geometry")
	}
	draft := m.chat.editor.composer.text
	editor := wheel
	editor.Y = m.terminal.frame.y
	m = pickerUpdate(m, editor)
	if m.chat.history.reading.detached {
		t.Fatal("wheel over editor")
	}
	m = pickerUpdate(m, wheel)
	if !m.chat.history.reading.detached || draft != m.chat.editor.composer.text {
		t.Fatal(m.View())
	}
	m = pickerUpdate(m, tea.BlurMsg{})
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	if m.chat.history.reading.paused || m.terminal.mouse.paused {
		t.Fatal("background selection changed")
	}
	if _, err := m.ModelPageOutput(shortTerminal{}).Write([]byte(m.View())); err != io.ErrShortWrite || m.terminal.exchange.shown.Load() != nil {
		t.Fatal("short write confirmed")
	}
	if _, err := out.Write([]byte(chatFramePrefix + "12")); err != io.ErrUnexpectedEOF {
		t.Fatal("incomplete marker")
	}
}

type shortTerminal struct{}

func (shortTerminal) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestPromptSearchPaintedSelection(t *testing.T) {
	chat := snapshotIdleModel(t)
	const match = "e\u0301"
	original := strings.Repeat("界", 1200) + "\n\x1b[2J\u202e" + match + " tail\n"
	chat.editor.composer.history.add(original)
	chat.editor.composer.history.add("later " + match)
	m, _ := resumeTestShell(chat)
	m = m.WithTerminalFrames(true)
	out := m.ModelPageOutput(io.Discard)
	paint := func(view string) {
		t.Helper()
		if _, err := out.Write([]byte(view)); err != nil {
			t.Fatal(err)
		}
	}
	checkBlocked := func() {
		t.Helper()
		m = pickerKey(pickerKey(m, tea.KeyEnter), tea.KeyTab)
		if m.chat.focus() != focusPromptSearch || m.chat.editor.composer.text != "" {
			t.Fatal("accepted an unpainted selection")
		}
	}
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	m = pickerUpdate(m, size)
	m = resumeType(pickerKey(m, tea.KeyCtrlR), "e")
	checkBlocked()
	paint(m.View())
	m = resumeType(pickerKey(m, tea.KeyCtrlU), "E")
	checkBlocked()
	m = resumeType(pickerKey(m, tea.KeyCtrlU), "\u0301")
	checkBlocked()
	old := m.View()
	m = pickerKey(m, tea.KeyUp)
	paint(old)
	checkBlocked()
	if view := m.chat.View(); !strings.Contains(view, "["+match+"]") || !strings.Contains(view, "Find > ◌\u0301") ||
		strings.ContainsAny(view, "\x1b\u202e") || !strings.Contains(view, "…") {
		t.Fatalf("unsafe or unmarked hit: %q", view)
	}
	paint(m.View())
	m = pickerUpdate(m, size)
	checkBlocked()
	paint(m.View())
	m = pickerUpdate(m, tea.BlurMsg{})
	checkBlocked()
	m = pickerUpdate(m, tea.FocusMsg{})
	checkBlocked()
	paint(m.View())
	send := func(msg tea.Msg) {
		m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: msg})
	}
	approval := mustApprovalRequested(t)
	send(RuntimeEventMsg{Event: approval})
	if m.chat.focus() != focusApproval || m.terminal.frame.caret {
		t.Fatal("approval did not cover the search")
	}
	send(approvalDeniedMsg(t, approval.TurnID))
	checkBlocked()
	paint(m.View())
	// 用同一个时刻模拟审批后的连续回车，避免依赖终端刷新速度。
	m.chat.approvalEnter = time.Unix(1, 0)
	repeated := m.chat.repeatedApprovalEnter(tea.KeyMsg{Type: tea.KeyEnter}, m.chat.approvalEnter)
	if !repeated || !strings.Contains(m.chat.View(), "Release Enter") {
		t.Fatal("search silently ignored Enter after approval")
	}
	m = pickerKey(m, tea.KeyDown)
	if strings.Contains(m.chat.View(), "Release Enter") {
		t.Fatal("approval notice survived a new selection")
	}
	m = pickerKey(m, tea.KeyUp)
	m = pickerUpdate(m, tea.WindowSizeMsg{})
	m = resumeType(pickerKey(m, tea.KeyDown), "x")
	checkBlocked()
	for _, size := range []tea.WindowSizeMsg{{Width: 1, Height: 1}, {Width: 28, Height: 10}} {
		m = pickerUpdate(m, size)
		taskViewBounds(t, m.chat.View(), size.Width, size.Height)
		if size.Width == 1 {
			paint(m.View())
			m = resumeType(pickerKey(m, tea.KeyDown), "x")
		}
		checkBlocked()
	}
	if _, err := m.ModelPageOutput(shortTerminal{}).Write([]byte(m.View())); err != io.ErrShortWrite {
		t.Fatal(err)
	}
	checkBlocked()
	view := m.View()
	delta, _ := protocol.NewAssistantTextDelta("more")
	send(RuntimeEventMsg{Event: delta})
	paint(view)
	if f := m.terminal.frame; !f.caret || f.y != 8 || f.controls {
		t.Fatal("search did not own the caret")
	}
	m = pickerKey(pickerKey(pickerKey(m, tea.KeyTab), tea.KeyEnter), tea.KeyTab)
	if m.chat.focus() != focusComposer || m.chat.editor.composer.text != original || m.chat.queue.pending != nil {
		t.Fatal("restored the wrong input or confirmed it twice")
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 1, Height: 1})
	paint(m.View())
	if m = pickerKey(m, tea.KeyEnter); m.chat.queue.pending != nil {
		t.Fatal("invisible composer allowed a repeated Enter")
	}
	m = pickerUpdate(m, size)
	paint(m.View())
	if m = pickerKey(m, tea.KeyEnter); m.chat.queue.pending == nil {
		t.Fatal("painted composer still blocked")
	}
}
