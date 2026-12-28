package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestCompletionLocalDispatchAndInvalidArguments(t *testing.T) {
	s := &cacheFixtureSession{}
	m := NewModel(testOperations{context.Background()}, "test", s)
	m.editor.composer = composerWithText(t, "/cache")
	m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || m.queue.pending == nil || len(s.submits) != 0 {
		t.Fatal("local command escaped its dispatch owner")
	}
	cmd()
	if len(s.queries) != 1 {
		t.Fatal("cache was not queried exactly once")
	}
	for _, command := range []string{"/context bad", "/cache bad", "/skills bad", "/hooks bad", "/plugins bad", "/usa @src", "/cha @src", "/di @src"} {
		m := completionModel(t, command)
		m.editor.composer.moveTo(strings.IndexByte(command, ' '))
		m.prepareCompletion(true)
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd != nil || !strings.Contains(m.errorSummary, "does not accept arguments") || m.editor.composer.text != command {
			t.Fatalf("argument validation lost: %s %s", command, m.errorSummary)
		}
	}
}

func TestInteractiveCommandsPreserveCollidingSkills(t *testing.T) {
	files, session := &fileQueryFixture{}, &rewindInputSession{}
	local := completionSkillEntry(t, "help", "Local help")
	plugin := local
	plugin.Name, plugin.Metadata.Name = "qa:help", "qa:help"
	plugin.Source = domain.SkillSource{Scope: "plugin", Directory: "qa", Kind: "claude"}
	plugin.Metadata.Source = plugin.Source
	qualified := plugin
	qualified.Name, qualified.Metadata.Name = "qa:diff", "qa:diff"
	modelSkill := plugin
	modelSkill.Name, modelSkill.Metadata.Name = "qa:model", "qa:model"
	ps := plugin
	ps.Name, ps.Metadata.Name = "qa:ps", "qa:ps"
	skills := []domain.SkillListEntry{
		local, plugin, completionSkillEntry(t, "changes", "Skill"), completionSkillEntry(t, "status", "Inspect"), completionSkillEntry(t, "usage", "Usage"),
		completionSkillEntry(t, "diff", "Local diff"), qualified, completionSkillEntry(t, "model", "Other model"), modelSkill, completionSkillEntry(t, "mcp", "Local MCP"),
		ps, completionSkillEntry(t, "ps", "Local ps"),
	}
	for len(skills) < domain.MaxSkills {
		skills = append(skills, completionSkillEntry(t, fmt.Sprintf("other-%d", len(skills)), "Other"))
	}
	base := NewModel(testOperations{context.Background()}, "test", session).WithFileQueries(files).WithSkills(skills)
	for prefix, expected := range map[string]string{
		"/mc": "/mcp ", "$mc": "$mcp ",
		"/hel": "/help ", "/ps": "/ps ", "$ps": "$ps ", "/qa:ps": "/qa:ps ", "$hel": "$help ", "/qa:hel": "/qa:help ", "/cha": "/changes ", "$cha": "$changes ",
		"/mo": "/model ", "$mo": "$model ", "/qa:mo": "/qa:model ",
		"/di": "/diff ", "$di": "$diff ", "/qa:di": "/qa:diff ", "$other-255": "$other-255 ",
	} {
		m := updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(prefix)})
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if cmd != nil || m.help.surface == helpPanel || m.editor.composer.text != expected {
			t.Fatalf("Tab on %q produced %q", prefix, m.editor.composer.text)
		}
	}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	invalid := []string{"/mcp @src", "/help @src", "/status @src", "/changes @src", "/diff @src"}
	if commandsSupported() {
		invalid = append(invalid, "/ps @src")
	}
	for _, command := range invalid {
		m := updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(command)})
		m = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 4})
		m, cmd := updateModelWithCommand(t, m, enter)
		if cmd != nil || len(files.queries) != 0 || m.editor.composer.text != command ||
			!strings.Contains(m.errorSummary, "does not accept arguments") || !strings.Contains(m.View(), "invalid_command") {
			t.Fatalf("%s entered file discovery or lost the validation error: %s", command, m.View())
		}
	}
	m := updateModel(t, base, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/skills")})
	m = updateModel(t, m, enter)
	panel := m
	choices := []string{"$help ", "/qa:help ", "$changes ", "$status ", "$usage ", "$diff ", "/qa:diff ", "$model ", "/qa:model ", "$mcp ", "/qa:ps "}
	if commandsSupported() {
		choices = append(choices, "$ps ")
	}
	for _, invocation := range choices {
		choice := updateModel(t, panel, enter)
		if !strings.Contains(panel.View(), "> "+invocation) || choice.directory.skillsOpen || choice.editor.composer.text != invocation {
			t.Fatalf("display and insertion must agree on %q: %s", invocation, panel.View())
		}
		panel = updateModel(t, panel, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = updateModel(t, m, enter)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@src/main.go")})
	m, cmd := updateModelWithCommand(t, m, enter)
	if cmd == nil || len(files.queries) != 1 {
		t.Fatal("explicit skill lost file discovery or submission")
	}
	_ = testAdmissionMessage(m, cmd)
	if session.last.Text() != "$help @src/main.go" || len(session.last.FileReferences()) != 1 {
		t.Fatal("explicit skill lost its file reference")
	}
}

func TestFreshCompletionKeepsTheVisibleChoiceAndSkill(t *testing.T) {
	chat := resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}).WithSkills([]domain.SkillListEntry{
		completionSkillEntry(t, "clear", "Skill"), completionSkillEntry(t, "new-feature", "Feature"),
	})
	shell, host := resumeTestShell(chat)
	for prefix, expected := range map[string]string{"/cle": "/clear ", "$cle": "$clear "} {
		found := pickerKey(resumeType(shell, prefix), tea.KeyTab)
		if found.chat.editor.composer.text != expected || len(host.requests) != 0 {
			t.Fatal(found.View())
		}
	}
	shell = pickerKey(resumeType(shell, "/ne"), tea.KeyDown)
	shell = resumeType(shell, "w")
	if !strings.Contains(shell.View(), "> /new ") {
		t.Fatal(shell.View())
	}
	shell = pickerKey(pickerKey(shell, tea.KeyDown), tea.KeyEnter)
	if shell.chat.editor.composer.text != "/new-feature " || len(host.requests) != 0 {
		t.Fatal("a selected skill executed the fresh command")
	}
}

func TestHelpAcceptsTheVisibleChoiceAndConsumesOnlySuccess(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m := completionModel(t, "unsent draft")
	m.editor.composer.history.add("/hel")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	m = updateModel(t, m, enter)
	if !strings.Contains(m.View(), "[General]") || m.editor.composer.history.browsing {
		t.Fatal("help completion did not open and end history navigation")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, cmd := updateModelWithCommand(t, m, enter)
	if cmd != nil || m.editor.composer.text != "" || m.help.surface == helpPanel ||
		len(m.editor.composer.history.entries) != 1 || m.editor.composer.history.entries[0].text != "/hel" {
		t.Fatal("closing help restored the draft, submitted the prefix or changed history")
	}
	m = m.WithSkills([]domain.SkillListEntry{completionSkillEntry(t, "helper", "Manual help")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/help")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m, cmd = updateModelWithCommand(t, m, enter)
	if cmd != nil || m.help.surface == helpPanel || m.editor.composer.text != "/helper " {
		t.Fatal("exact command displaced the selected Skill")
	}
	m = completionModel(t, "keep")
	m.editor.composer.history.add("/hel bad")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
	m.editor.composer.moveTo(len("/hel"))
	m.prepareCompletion(true)
	m, cmd = updateModelWithCommand(t, m, enter)
	if cmd != nil || m.errorSummary != "invalid_command: /help does not accept arguments" ||
		m.editor.composer.text != "/hel bad" || m.editor.composer.cursor != len("/hel") || m.editor.completion.rows != 0 {
		t.Fatal("validation changed the original selection or leaked arguments")
	}
	if m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown}); m.editor.composer.text != "keep" {
		t.Fatal("failed completion lost the saved draft")
	}
}

func TestVisiblePanelChoicePrecedesHandoff(t *testing.T) {
	for _, tc := range []struct {
		original, selected, page, restored string
		cursor                             int
	}{
		{"/resume", "/help", "[General]", "", 0},
		{"/branch", "/usage", "[Usage]", "/branch", 1},
		{"/clear", "/model", "[Current model]", "", 0},
	} {
		shell, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
		shell = resumeType(shell, tc.original)
		shell = pickerKey(pickerKey(shell, tea.KeyHome), tea.KeyRight)
		marker := "> " + tc.selected + " "
		if tc.selected == "/usage" {
			// /branch 是首项，一次上移应循环到末项 /usage。
			shell = pickerKey(shell, tea.KeyUp)
		} else {
			for range len(shell.chat.editor.completion.matches) {
				if strings.Contains(shell.View(), marker) {
					break
				}
				shell = pickerKey(shell, tea.KeyDown)
			}
		}
		if !strings.Contains(shell.View(), marker) {
			t.Fatalf("%s was not visibly selected: %s", tc.selected, shell.View())
		}
		next, cmd := shell.Update(tea.KeyMsg{Type: tea.KeyEnter})
		shell = next.(StartupModel)
		if len(host.requests) != 0 || !strings.Contains(shell.View(), tc.page) || (cmd == nil) != (tc.selected == "/help") {
			t.Fatalf("%s overrode the visible %s or dispatched the wrong action: %s", tc.original, tc.selected, shell.View())
		}
		shell = pickerKey(shell, tea.KeyEsc)
		if shell.chat.editor.composer.text != tc.restored || shell.chat.editor.composer.cursor != tc.cursor || shell.chat.editor.completion.rows != 0 {
			t.Fatalf("closing %s lost the intended draft or left stale candidates", tc.selected)
		}
	}
}

func TestChangesPreservesPrefixAndContinuation(t *testing.T) {
	m := completionModel(t, "/cha").WithTranscriptQueries(resumeThreadA, &reviewQueries{}).WithTurnReview("")
	m, _ = browserKey(t, m, tea.KeyEnter)
	if !m.history.review.open {
		t.Fatal("visible change review candidate was ignored")
	}
	m, _ = browserKey(t, m, tea.KeyEsc)
	if m.editor.composer.text != "/cha" || m.editor.composer.cursor != 4 || m.editor.completion.rows != 0 {
		t.Fatal("review lost the prefix or reopened completion")
	}
	m.restoreComposer(newComposer())
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/changes \\"), Paste: true})
	m, _ = browserKey(t, m, tea.KeyEnter)
	if m.editor.composer.text != "/changes \n" || m.history.review.open {
		t.Fatal("paste or line continuation triggered review")
	}
}

func TestHelpAcceptsWhitespaceAfterContinuation(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m := updateModel(t, completionModel(t, "/help \\"), enter)
	if m.editor.composer.text != "/help \n" || m.help.surface == helpPanel {
		t.Fatal("continuation opened help")
	}
	m = updateModel(t, m, enter)
	if m.help.surface != helpPanel || m.editor.composer.text != "" {
		t.Fatal("whitespace was rejected as a help argument")
	}
}

func TestContextCompletionRespectsLaterSelection(t *testing.T) {
	m := NewModel(testOperations{context.Background()}, "test", &contextFixtureSession{})
	prefix := updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/co")})
	prefix, _ = browserKey(t, prefix, tea.KeyDown)
	prefix, _ = browserKey(t, prefix, tea.KeyEnter)
	if prefix.queue.pendingContext != protocol.CommandQueryContext {
		t.Fatal("context prefix was not selected")
	}
	prefix, _ = browserKey(t, prefix, tea.KeyEsc)
	if prefix.editor.composer.text != "/co" || prefix.editor.candidateRows() != 0 {
		t.Fatal("rollback would automatically select compact")
	}
	prefix, _ = browserKey(t, prefix, tea.KeyTab)
	if prefix.editor.candidateRows() == 0 || prefix.editor.composer.text != "/co" {
		t.Fatal("Tab did not reopen the original prefix")
	}

	// compact 的说明也命中 context，输入完整名称前它会持续高亮。
	for _, r := range "/context" {
		m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	opened, _ := browserKey(t, m, tea.KeyEnter)
	if opened.queue.pendingContext != protocol.CommandQueryContext {
		t.Fatal("typing /context would dispatch a different command")
	}
	m, _ = browserKey(t, m, tea.KeyDown)
	m, _ = browserKey(t, m, tea.KeyEnter)
	if m.queue.pendingContext != protocol.CommandCompactContext {
		t.Fatal("explicit choice after /context was overridden")
	}
}

func TestStatusCompletionRespectsVisibleChoiceAndLiteralText(t *testing.T) {
	m, session := workModeModel(taskTestThread)
	files := &fileQueryFixture{}
	m = m.WithSkills([]domain.SkillListEntry{
		completionSkillEntry(t, "status", "Inspect"), completionSkillEntry(t, "status-report", "Report"),
		completionSkillEntry(t, "usage", "Inspect"), completionSkillEntry(t, "model", "Choose"),
	}).WithFileQueries(files)
	m.editor.composer = composerWithText(t, "/sta")
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("tus")})
	opened, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || opened.focus() != focusStatus || opened.editor.composer.text != "" {
		t.Fatal("an exact status command retained a previous fuzzy selection")
	}
	changed := updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	changed, cmd = updateModelWithCommand(t, changed, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || changed.editor.composer.text != "/status-report " || changed.focus() == focusStatus {
		t.Fatal("explicit selection of the neighboring skill was ignored")
	}
	m.restoreComposer(composerWithText(t, "/usa"))
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.editor.composer.text != "/usage " || m.focus() == focusStatus {
		t.Fatal("Tab dispatched a command or hid a colliding skill")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("@src")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(files.queries) != 0 || m.editor.composer.text != "/usage @src" || !strings.HasPrefix(m.errorSummary, "invalid_command:") {
		t.Fatal("local arguments entered file discovery or escaped validation")
	}
	for i, draft := range []string{"$usage @src", "$model @lib"} {
		m.restoreComposer(composerWithText(t, draft))
		m.prepareCompletion(true)
		if len(files.queries) != i+1 {
			t.Fatal("explicit skill lost file references", draft)
		}
	}
	m.restoreComposer(newComposer())
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/Status"), Paste: true})
	m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	cmd()
	if len(session.submits) != 1 || session.submits[0] != "/Status" {
		t.Fatal("suppressed completion changed literal text")
	}
	for _, hide := range []tea.Msg{tea.KeyMsg{Type: tea.KeyEsc}, tea.WindowSizeMsg{Width: 16, Height: 2}} {
		hidden := updateModel(t, completionModel(t, "/mo"), hide)
		hidden, cmd := updateModelWithCommand(t, hidden, tea.KeyMsg{Type: tea.KeyEnter})
		if cmd == nil || hidden.focus() == focusStatus || hidden.handoffIntent != nil || hidden.editor.completion.rows != 0 {
			t.Fatal("a hidden model candidate captured Enter", hidden.View())
		}
	}
}

func TestDiffCompletionKeepsOriginalDraftAndSelection(t *testing.T) {
	m, session := workModeModel(resumeThreadA)
	m = m.WithWorkspaceDiffQueries(&diffFixture{}).WithSkills([]domain.SkillListEntry{completionSkillEntry(t, "diff-tool", "Inspect")})
	m.editor.composer = composerWithText(t, "keep")
	m.editor.composer.history.add("/di")
	m, _ = browserKey(t, m, tea.KeyUp)
	prefix, read := browserKey(t, m, tea.KeyEnter)
	prefix, _ = browserKey(t, prefix, tea.KeyEsc)
	if read == nil || prefix.editor.composer.text != "/di" || prefix.editor.composer.cursor != 3 || prefix.editor.completion.rows != 0 {
		t.Fatal("diff changed the original candidate draft")
	}
	prefix, _ = browserKey(t, prefix, tea.KeyDown)
	if prefix.editor.composer.text != "keep" {
		t.Fatal("diff ended history browsing on a prefix")
	}
	m, _ = browserKey(t, m, tea.KeyDown)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ff")})
	exact, _ := browserKey(t, m, tea.KeyEnter)
	if !exact.diff.open || exact.editor.composer.text != "" || exact.editor.composer.history.browsing {
		t.Fatal("exact diff was not selected or consumed")
	}
	m, _ = browserKey(t, m, tea.KeyDown)
	m, cmd := browserKey(t, m, tea.KeyEnter)
	if cmd != nil || m.editor.composer.text != "/diff-tool " {
		t.Fatal("diff overrode a deliberate skill selection")
	}
	m.restoreComposer(newComposer())
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/Diff"), Paste: true})
	m, cmd = browserKey(t, m, tea.KeyEnter)
	cmd()
	if len(session.submits) != 1 || session.submits[0] != "/Diff" {
		t.Fatal("suppressed diff candidate ran on paste")
	}
	m = completionModel(t, "/di"+strings.Repeat(" ", protocol.MaxInputBytes-3))
	m.editor.composer.moveTo(3)
	m, cmd = browserKey(t, m, tea.KeyEnter)
	if cmd != nil || !strings.Contains(m.errorSummary, "exceeds") || m.editor.composer.cursor != 3 ||
		len(m.editor.composer.text) != protocol.MaxInputBytes || m.editor.completion.rows == 0 || m.editor.completion.selectedCandidate().id.name != "diff" {
		t.Fatal("oversized completion was not refused atomically")
	}
}
