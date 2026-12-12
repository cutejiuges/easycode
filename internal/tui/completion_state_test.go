package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestCompletionLocalDispatchAndInvalidArguments(t *testing.T) {
	s := &cacheFixtureSession{}
	m := NewModel(context.Background(), "test", s)
	m.composer = composerWithText(t, "/cache")
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || m.pending == nil || len(s.submits) != 0 {
		t.Fatal("local command escaped its dispatch owner")
	}
	cmd()
	if len(s.queries) != 1 {
		t.Fatal("cache was not queried exactly once")
	}
	for _, command := range []string{"/context bad", "/cache bad", "/skills bad", "/hooks bad", "/plugins bad", "/status @src", "/usa @src"} {
		m := completionModel(t, command)
		m.composer.moveTo(strings.IndexByte(command, ' '))
		m.prepareCompletion()
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m.errorSummary, "does not accept arguments") || m.composer.text != command {
			t.Fatalf("argument validation lost: %s %s", command, m.errorSummary)
		}
	}
}

func TestStatusCompletionRespectsVisibleChoiceAndLiteralText(t *testing.T) {
	shell, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	shell = resumeType(shell, "/branch")
	for _, key := range []tea.KeyType{tea.KeyHome, tea.KeyRight, tea.KeyUp} {
		shell = pickerKey(shell, key)
	}
	if !strings.Contains(shell.View(), "> /usage ") {
		t.Fatal("usage is not selected", shell.View())
	}
	shell = pickerKey(shell, tea.KeyEnter)
	if len(host.requests) != 0 || !strings.Contains(shell.View(), "[Usage]") {
		t.Fatal("the original branch command overrode the visible usage candidate")
	}
	shell = pickerKey(shell, tea.KeyEsc)
	if shell.chat.composer.text != "/branch" || shell.chat.composer.cursor != 1 || shell.chat.completion.rows != 0 {
		t.Fatal("opening usage changed the original command or cursor")
	}

	m, session := workModeModel(taskTestThread)
	files := &fileQueryFixture{}
	m = m.WithSkills([]domain.SkillListEntry{
		completionSkillEntry(t, "status", "Inspect"), completionSkillEntry(t, "status-report", "Report"),
		completionSkillEntry(t, "usage", "Inspect"),
	}).WithFileQueries(files)
	m.composer = composerWithText(t, "/sta")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("tus")})
	opened, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || opened.focus() != focusStatus || opened.composer.text != "" {
		t.Fatal("an exact status command retained a previous fuzzy selection")
	}
	changed := updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	changed, cmd = updateModelWithCommand(t, changed, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || changed.composer.text != "/status-report " || changed.focus() == focusStatus {
		t.Fatal("explicit selection of the neighboring skill was ignored")
	}
	m.restoreComposer(composerWithText(t, "/usa"))
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.composer.text != "/usage " || m.focus() == focusStatus || m.skillInvocationText("status") != "$status " || m.skillInvocationText("usage") != "$usage " {
		t.Fatal("Tab dispatched a command or hid a colliding skill")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@src")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(files.queries) != 0 || m.composer.text != "/usage @src" || !strings.HasPrefix(m.errorSummary, "invalid_command:") {
		t.Fatal("local arguments entered file discovery or escaped validation")
	}
	m.restoreComposer(composerWithText(t, "$usage @src"))
	m.prepareCompletion()
	if len(files.queries) != 1 {
		t.Fatal("explicit skill lost file references")
	}
	m.restoreComposer(newComposer())
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/Status"), Paste: true})
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	cmd()
	if len(session.submits) != 1 || session.submits[0] != "/Status" {
		t.Fatal("suppressed completion changed literal text")
	}
}
