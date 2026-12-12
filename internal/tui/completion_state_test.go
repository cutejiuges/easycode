package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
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
	for _, command := range []string{"/context bad", "/cache bad", "/skills bad", "/hooks bad", "/plugins bad"} {
		m := completionModel(t, command)
		m.composer.moveTo(strings.IndexByte(command, ' '))
		m.prepareCompletion()
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m.errorSummary, "does not accept arguments") || m.composer.text != command {
			t.Fatalf("argument validation lost: %s %s", command, m.errorSummary)
		}
	}
}

func TestHelpReservesOnlyTheInteractiveSlash(t *testing.T) {
	files, session := &fileQueryFixture{}, &rewindInputSession{}
	local := completionSkillEntry(t, "help", "Local help")
	plugin := local
	plugin.Name, plugin.Metadata.Name = "qa:help", "qa:help"
	plugin.Source = domain.SkillSource{Scope: "plugin", Directory: "qa", Kind: "claude"}
	plugin.Metadata.Source = plugin.Source
	base := NewModel(context.Background(), "test", session).WithFileQueries(files).WithSkills([]domain.SkillListEntry{local, plugin})
	for prefix, expected := range map[string]string{"/hel": "/help ", "$hel": "$help ", "/qa:hel": "/qa:help "} {
		m := updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(prefix)})
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if cmd != nil || m.help.surface == helpPanel || m.composer.text != expected {
			t.Fatalf("Tab on %q produced %q", prefix, m.composer.text)
		}
	}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m := updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help @src")})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 4})
	m, cmd := updateModelWithCommand(t, m, enter)
	if cmd != nil || len(files.queries) != 0 || !strings.Contains(m.View(), "invalid_command") || m.composer.text != "/help @src" {
		t.Fatal("local argument reached file discovery or escaped validation")
	}
	m = updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/skills")})
	m = updateModel(t, m, enter)
	if view := m.View(); !strings.Contains(view, "> $help ") || !strings.Contains(view, "/qa:help ") {
		t.Fatalf("incorrect invocation names: %s", view)
	}
	m = updateModel(t, m, enter)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@src/main.go")})
	m, cmd = updateModelWithCommand(t, m, enter)
	if cmd == nil || len(files.queries) != 1 {
		t.Fatal("explicit skill lost file discovery or submission")
	}
	_ = testAdmissionMessage(m, cmd)
	if session.last.Text() != "$help @src/main.go" || len(session.last.FileReferences()) != 1 {
		t.Fatal("explicit skill lost its file reference")
	}
}

func TestHelpAcceptsTheVisibleChoiceAndConsumesOnlySuccess(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m := completionModel(t, "unsent draft")
	m.composer.history.add("/hel")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	m = updateModel(t, m, enter)
	if !strings.Contains(m.View(), "[General]") || m.composer.history.browsing {
		t.Fatal("help completion did not open and end history navigation")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, cmd := updateModelWithCommand(t, m, enter)
	if cmd != nil || m.composer.text != "" || m.help.surface == helpPanel ||
		len(m.composer.history.entries) != 1 || m.composer.history.entries[0] != "/hel" {
		t.Fatal("closing help restored the draft, submitted the prefix or changed history")
	}
	m = m.WithSkills([]domain.SkillListEntry{completionSkillEntry(t, "helper", "Manual help")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m, cmd = updateModelWithCommand(t, m, enter)
	if cmd != nil || m.help.surface == helpPanel || m.composer.text != "/helper " {
		t.Fatal("exact command displaced the selected Skill")
	}
	m = completionModel(t, "keep")
	m.composer.history.add("/hel bad")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	m.composer.moveTo(len("/hel"))
	m.prepareCompletion()
	m, cmd = updateModelWithCommand(t, m, enter)
	if cmd != nil || m.errorSummary != "invalid_command: /help does not accept arguments" ||
		m.composer.text != "/hel bad" || m.composer.cursor != len("/hel") || m.completion.rows != 0 {
		t.Fatal("validation changed the original selection or leaked arguments")
	}
	if m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown}); m.composer.text != "keep" {
		t.Fatal("failed completion lost the saved draft")
	}
}

func TestSelectedHelpPrecedesHandoff(t *testing.T) {
	shell, host := resumeTestShell(completionModel(t, ""))
	shell = resumeType(shell, "/resume")
	shell = pickerKey(pickerKey(shell, tea.KeyHome), tea.KeyRight)
	for range len(shell.chat.completion.matches) {
		if strings.Contains(shell.View(), "> /help ") {
			break
		}
		shell = pickerKey(shell, tea.KeyDown)
	}
	shell = pickerKey(shell, tea.KeyEnter)
	if len(host.requests) != 0 || shell.chat.help.surface != helpPanel || shell.chat.composer.text != "" {
		t.Fatal("original resume command bypassed the highlighted help entry")
	}
}

func TestHelpPreservesLiteralAndRecalledInput(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m := updateModel(t, completionModel(t, "/help \\"), enter)
	if m.composer.text != "/help \n" || m.help.surface == helpPanel {
		t.Fatal("continuation opened help")
	}
	m = updateModel(t, m, enter)
	if m.help.surface != helpPanel || m.composer.text != "" {
		t.Fatal("whitespace was rejected as a help argument")
	}
	for _, intent := range []domain.InputSkillIntent{domain.InputSkillLiteral, domain.InputSkillRequired} {
		session := &rewindInputSession{}
		m := NewModel(context.Background(), "test", session)
		if err := m.installRewindDraft(RewindDraft{Text: "/help", HasSkill: intent == domain.InputSkillRequired}); err != nil {
			t.Fatal(err)
		}
		m = updateModel(t, m, enter)
		if m.focus() != focusRecalledSend || m.pending != nil {
			t.Fatal("help bypassed the original send confirmation")
		}
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" arg")})
		_, submit := updateModelWithCommand(t, m, enter)
		if submit == nil || submit() != nil || session.last.Text() != "/help arg" || session.last.SkillIntent() != intent {
			t.Fatalf("editing recalled arguments lost input intent %v", intent)
		}
	}
}
