package tui

import (
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestHelpReadsOnlyTheMountedCatalog(t *testing.T) {
	modelOnly := completionSkillEntry(t, "research", "Research")
	modelOnly.Metadata.UserInvocable = false
	shadowed := completionSkillEntry(t, "research", "User research")
	shadowed.Source.Scope = "user"
	shadowed.Metadata.Source = shadowed.Source
	shadowed.Status = "shadowed"
	m := completionModel(t, "/help").WithSkills([]domain.SkillListEntry{modelOnly, shadowed})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if view := m.View(); !strings.Contains(view, "/help") || strings.Contains(view, "/plan") || strings.Contains(view, "/resume") {
		t.Fatalf("basic host advertised unsupported commands: %s", view)
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if !strings.Contains(m.View(), "No callable skills") {
		t.Fatal("empty catalog lost its skills page")
	}
	skill := completionSkillEntry(t, "help", "User help")
	m = completionModel(t, "/help").WithSkills([]domain.SkillListEntry{skill, skill})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	for _, expected := range []string{"List unavailable", "List unavailable", "[General]"} {
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if !strings.Contains(m.View(), expected) {
			t.Fatalf("unavailable catalog did not stay isolated: %s", m.View())
		}
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.help.surface == helpPanel || m.editor.composer.text != "" {
		t.Fatal("catalog failure prevented leaving help")
	}
}

func TestHelpNavigationPreservesSelectionAndEscapesMetadata(t *testing.T) {
	m, session := workModeModel(taskTestThread)
	help := completionSkillEntry(t, "help", "\x1b[31m\u202e"+strings.Repeat("中文", 128))
	help.Metadata.DisableModelInvocation = true
	shell, host := resumeTestShell(m.WithSkills([]domain.SkillListEntry{help, completionSkillEntry(t, "review-security", "Review")}))
	shell = pickerKey(resumeType(shell, "/help"), tea.KeyEnter)
	shell = pickerKey(shell, tea.KeyTab)
	for _, step := range []struct {
		key      tea.KeyType
		selected string
	}{{tea.KeyEnd, "/usage"}, {tea.KeyUp, "/tasks"}} {
		shell = pickerKey(shell, step.key)
		next, cmd := shell.Update(tea.KeyMsg{Type: tea.KeyEnter})
		shell = next.(StartupModel)
		if view := shell.View(); cmd != nil || shell.chat.tasks.open || shell.chat.focus() != focusHelp ||
			!strings.Contains(view, "> "+step.selected+" ") || !strings.Contains(view, "/status") ||
			!strings.Contains(view, "/plan") || !strings.Contains(view, "/resume") {
			t.Fatalf("read-only command list lost %s or ran an action: %s", step.selected, view)
		}
	}
	shell = pickerKey(shell, tea.KeyRight)
	if view := shell.View(); !strings.Contains(view, "> $help [args]") || !strings.Contains(view, help.Source.ID()) ||
		!strings.Contains(view, `\u001b[31m\u202e`) || strings.ContainsAny(view, "\x1b\u202e") {
		t.Fatalf("unsafe or misleading skill entry: %q", view)
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 28, Height: 10}, {Width: 1, Height: 1}, {Width: 80, Height: 24}} {
		shell = pickerUpdate(shell, size)
		view := shell.View()
		taskViewBounds(t, view, size.Width, size.Height)
		if size.Width == 28 && !strings.Contains(view, "/review-security") {
			t.Fatalf("argument hint displaced the skill name: %s", view)
		}
		if size.Width == 1 {
			shell = pickerKey(shell, tea.KeyEnd)
		}
	}
	if !strings.Contains(shell.View(), "> $help") {
		t.Fatal("invisible navigation lost the selected skill")
	}
	next, cmd := shell.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	shell = next.(StartupModel)
	if cmd != nil || shell.chat.tasks.open || !strings.Contains(shell.View(), "> /tasks") || len(session.requests)+len(host.requests) > 0 {
		t.Fatal("switching tabs reset the selection or executed a command")
	}
}

func TestPromptSearchHelpAndDispatch(t *testing.T) {
	m := updateModel(t, completionModel(t, ""), tea.WindowSizeMsg{Width: 28, Height: 10})
	question := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")}
	ctrlR := tea.KeyMsg{Type: tea.KeyCtrlR}
	m.queue.inputs = make([]inputPreview, domain.MaxPendingInputs)
	m = updateModel(t, m, question)
	if view := m.View(); !strings.Contains(view, "Search inputs") || strings.Contains(view, "Ctrl+D") {
		t.Fatal(view)
	}
	m = updateModel(t, m, ctrlR)
	if m.help.surface != helpClosed || m.focus() != focusPromptSearch {
		t.Fatal("full queue or shortcuts blocked search")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	m.queue.inputs = []inputPreview{{state: protocol.InputReturned, text: "first"}, {state: protocol.InputReturned, text: "second"}}
	m = updateModel(t, m, question)
	if view := m.View(); m.quitRequested || !strings.Contains(view, "Take returned") {
		t.Fatal(view)
	}
	m = updateModel(t, m, ctrlR)
	if m.editor.composer.text != "first" || len(m.queue.inputs) != 1 {
		t.Fatal("failed to take only the first returned input")
	}
	m = updateModel(t, updateModel(t, m, ctrlR), ctrlR)
	if m.editor.composer.text != "second\nfirst" || m.focus() != focusPromptSearch {
		t.Fatal("failed to resume search after both returns")
	}

	m = completionModel(t, "/help")
	m.handoffEnabled = true
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m = updateModel(t, updateModel(t, m, enter), tea.KeyMsg{Type: tea.KeyDown})
	pos := m.help.positions
	m = updateModel(t, m, ctrlR)
	if m.focus() != focusHelp || m.help.positions != pos || !strings.Contains(m.View(), "Else search inputs") {
		t.Fatal(m.View())
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m.editor.composer.history.appendEntry(historyEntry{text: "/new", intent: domain.InputSkillLiteral}, false)
	m.editor.composer.history.add("more\\")
	m.editor.composer.history.add("/new title")
	for query, want := range map[string]string{"/new": "Enter submit", "more": "Enter newline", "title": "Enter create"} {
		found := searchPrompts(t, m, query)
		if query == "/new" {
			found = updateModel(t, found, ctrlR)
		}
		found = updateModel(t, found, enter)
		if query == "title" {
			found = updateModel(t, found, tea.KeyMsg{Type: tea.KeyLeft})
		}
		if !strings.Contains(found.View(), want) {
			t.Fatal(found.View())
		}
		if query == "/new" {
			active := found
			active.activeTurnID = taskTestTurn
			if !strings.Contains(active.View(), "Enter queue") {
				t.Fatal(active.View())
			}
		}
		found = updateModel(t, found, enter)
		if (found.handoffIntent != nil) != (query == "title") || query == "more" && found.editor.composer.text != "more\n" {
			t.Fatal("Enter action differed from hint", query)
		}
	}
}
