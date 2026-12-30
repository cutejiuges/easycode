package tui

import (
	"context"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

func TestIdenticalHistoryRecallPreservesRewindDraftIntent(t *testing.T) {
	model := NewModel(testOperations{context.Background()}, "test", &fakeChatSession{})
	model.handoffEnabled = true
	model.editor.composer.history.add("other committed prompt")
	model.editor.composer.history.add("/rewind")
	if err := model.editor.installRewindDraft(RewindDraft{Text: "/rewind"}); err != nil {
		t.Fatal(err)
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	model, submit := updateModelWithCommand(t, model, tea.KeyMsg{Type: tea.KeyEnter})
	if submit != nil || model.queue.pending != nil || model.handoffIntent != nil || model.editor.recalledSend != rewindBack ||
		model.editor.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("identical history text lost its send guard or original intent")
	}

	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyEsc})
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyUp})
	if model.editor.composer.text != "other committed prompt" || model.editor.composer.rewind != (recalledDraft{}) {
		t.Fatal("selecting different history kept the historical draft intent")
	}
	fromSearch := updateModel(t, searchPrompts(t, model, "rewind"), tea.KeyMsg{Type: tea.KeyTab})
	if !strings.Contains(fromSearch.View(), "Enter review") {
		t.Fatal("missing unchanged input confirmation hint")
	}
	fromSearch = updateModel(t, fromSearch, tea.KeyMsg{Type: tea.KeyEnter})
	if fromSearch.editor.recalledSend != rewindBack || fromSearch.editor.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("search bypassed the saved draft's confirmation")
	}
	model = updateModel(t, model, tea.KeyMsg{Type: tea.KeyDown})
	if model.editor.composer.text != "/rewind" || !model.editor.composer.rewind.unedited || model.editor.composer.rewind.intent != domain.InputSkillLiteral {
		t.Fatal("returning to identical text did not restore its original intent")
	}
}

func TestRecallPreservesCollidingFreshInput(t *testing.T) {
	for _, head := range []string{"/new", "/diff", "/model"} {
		for _, skill := range []bool{true, false} {
			session := &rewindInputSession{}
			old := domain.SemanticMessage{Role: domain.SemanticUser, Text: head + " before", HasSkill: !skill}
			last := old
			last.HasSkill = skill
			history := func(message domain.SemanticMessage) domain.SemanticHistoryView {
				return domain.SemanticHistoryView{Turns: []domain.SemanticTurn{{Messages: []domain.SemanticMessage{message}}}}
			}
			base := NewModel(testOperations{context.Background()}, "test", session).WithInputHistory(history(old))
			m := base.WithInputHistory(history(last))
			if base.editor.composer.history.entries[0].intent != historicalInputIntent(old.HasSkill) {
				t.Fatal("loading history changed the previous snapshot")
			}
			m.handoffEnabled = true
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyUp})
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" edit")})
			changed := m
			m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil || len(m.editor.composer.history.entries) != 1 || m.handoffIntent != nil {
				t.Fatal("history entry became a command")
			}
			_ = testAdmissionMessage(m, cmd)
			want := domain.InputSkillLiteral
			if skill {
				want = domain.InputSkillRequired
			}
			if session.last.SkillIntent() != want || session.last.Text() != head+" before edit" {
				t.Fatal("the most recent original intent was not preserved")
			}
			if err := changed.editor.composer.replace(0, len(head), "/clear"); err != nil {
				t.Fatal(err)
			}
			changed = updateModel(t, changed, tea.KeyMsg{Type: tea.KeyEnter})
			if changed.handoffIntent == nil || changed.handoffIntent.operation != PickerFresh {
				t.Fatal("editing the first word did not restore normal dispatch")
			}
		}
	}
}

func TestPromptSearchWindowAndQuery(t *testing.T) {
	m := completionModel(t, "draft").WithTranscriptQueries(resumeThreadA, nil)
	m = m.WithInputHistory(domain.SemanticHistoryView{Turns: []domain.SemanticTurn{{Messages: []domain.SemanticMessage{
		{Role: domain.SemanticUser, Text: "Check 支付"},
		{Role: domain.SemanticAssistant, Text: "Check 支付 reply"},
		{Role: domain.SemanticUser, Text: "first\r\ncheck 支付"},
		{Role: domain.SemanticUser, Text: "Check 支付"},
	}}}})
	m.editor.openPromptSearch()
	s := &m.editor.search
	s.edit(tea.KeyMsg{Type: tea.KeyBackspace})
	s.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("CHECK")})
	s.edit(tea.KeyMsg{Type: tea.KeySpace})
	s.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("支付👩‍💻")})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(s.matches) != 0 || m.focus() != focusPromptSearch || m.editor.composer.text != "draft" {
		t.Fatal("old match survived a miss")
	}
	s.edit(tea.KeyMsg{Type: tea.KeyCtrlH})
	if len(s.matches) != 2 || s.matches[0].entry != 2 || s.matches[1].offset != len("first\n") {
		t.Fatal("wrong order, de-duplication or multiline match", s.matches)
	}
	s.move(1)
	s.move(1)
	old := m
	s.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("bad\x1b"), Paste: true})
	if s.selected != 1 || s.query != "CHECK 支付" || s.failure == "" {
		t.Fatal("invalid paste moved the selection")
	}
	s.move(-1)
	s.edit(tea.KeyMsg{Type: tea.KeyCtrlU})
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.focus() != focusPromptSearch || len(s.matches) != 0 || s.failure != "" || old.editor.search.selected != 1 || len(m.editor.composer.history.entries) != 3 {
		t.Fatal("query reset changed the previous snapshot or ordinary recall")
	}
	prefix := strings.Repeat("中", 253)
	s.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(prefix + "\r\n\t"), Paste: true})
	s.edit(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 20, Height: 5})
	if s.query != prefix+"   " || !strings.Contains(m.View(), "256 characters") {
		t.Fatal("query limit must count code points")
	}
	rebound := old.WithTranscriptQueries("", nil).WithTranscriptQueries(taskTestThread, nil)
	if rebound.focus() == focusPromptSearch || len(rebound.editor.composer.history.entries) != 0 {
		t.Fatal("detaching and reattaching the transcript retained the previous thread's inputs")
	}
}

func searchPrompts(t *testing.T, m Model, query string) Model {
	t.Helper()
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	if m.focus() != focusPromptSearch {
		t.Fatal("input search did not open")
	}
	return updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(query)})
}

func TestPromptSearchLateCommit(t *testing.T) {
	m := completionModel(t, "/review").WithTaskProgressScope(taskTestSession, taskTestThread)
	m.activeTurnID = taskTestTurn
	input, _ := domain.NewUserInput("01900000-0000-7000-8000-000000000005", "/review")
	entry := m.directory.skills[0]
	skill, _ := domain.NewSkillAttachment(entry.Source, entry.Name, strings.Repeat("a", 64), "", "Review changes")
	input, err := input.WithSkillAttachment(skill)
	if err != nil {
		t.Fatal(err)
	}
	event, err := protocol.NewUserInputCommitted(input)
	if err != nil {
		t.Fatal(err)
	}
	event.SessionID, event.ThreadID, event.TurnID = taskTestSession, taskTestThread, taskTestTurn
	confirmation := RuntimeEventMsg{Event: event}
	h := &m.editor.composer.history
	h.admit(m.editor.composer, "first")
	h.admit(m.editor.composer, input.ID())
	m.confirmPromptIntent(protocol.UserInputCommittedPayload{InputID: "first"})
	m = searchPrompts(t, m, "review")
	before := m
	m = updateModel(t, m, confirmation)
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m.editor.composer.rewind.intent != domain.InputSkillDefault || before.editor.composer.history.entries[0].intent != domain.InputSkillDefault {
		t.Fatal("late commit replaced another admission or the open snapshot")
	}
	m = updateModel(t, searchPrompts(t, m, "review"), tea.KeyMsg{Type: tea.KeyEnter})
	if m.editor.composer.rewind.intent != domain.InputSkillRequired {
		t.Fatal("new search lost the confirmed skill")
	}
	pending := updateModel(t, updateModel(t, before, tea.KeyMsg{Type: tea.KeyEsc}), tea.KeyMsg{Type: tea.KeyEnter})
	if pending.queue.pending == nil {
		t.Fatal("missing pending editor snapshot")
	}
	failure := submissionFailedMsg{kind: protocol.CommandSubmitConversationalInput, generation: pending.queue.submissionGeneration, err: context.Canceled}
	other := pending.WithTaskProgressScope(taskTestSession, resumeThreadA)
	if other = updateModel(t, other, failure); len(other.editor.composer.history.entries) != 0 {
		t.Fatal("admission failure restored another thread's history")
	}
	pending = updateModel(t, pending, confirmation)
	pending.queue.inputs = []inputPreview{{id: "plan", implementation: true}}
	pending.rememberCommittedPlanInput(protocol.UserInputCommittedPayload{InputID: "plan", Text: "implement"})
	pending = updateModel(t, pending, failure)
	entries := pending.editor.composer.history.entries
	if pending.queue.pending != nil || len(entries) != 2 || entries[0].intent != domain.InputSkillRequired || entries[1].text != "implement" {
		t.Fatal("admission failure rolled back the committed skill or plan")
	}
}

func TestPromptSearchPlanEviction(t *testing.T) {
	m := completionModel(t, "  draft\nmore ")
	c := &m.editor.composer
	c.cursor = 3
	c.history.admit(composer{text: "/old"}, "old")
	for i := range 99 {
		c.history.add(string(rune('一' + i)))
	}
	for range 100 {
		c.recall(-1)
	}
	m = searchPrompts(t, m, "old")
	m.queue.inputs = []inputPreview{{id: "plan", implementation: true}}
	m.rememberCommittedPlanInput(protocol.UserInputCommittedPayload{InputID: "plan", Text: "implement"})
	if c.history.confirmIntent("old", domain.InputSkillLiteral) || len(c.history.entries) != 100 || c.history.entries[99].text != "implement" ||
		m.editor.search.entries[0].text != "/old" || len(m.editor.search.matches) != 1 {
		t.Fatal("commit did not advance only the live window")
	}
	m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	for range 101 {
		c.recall(1)
	}
	if c.text != "  draft\nmore " || c.cursor != 3 || c.history.browsing {
		t.Fatal("eviction lost the draft or its caret")
	}
}

func TestPromptSearchRestoreAndDispatch(t *testing.T) {
	session := &rewindInputSession{}
	base := NewModel(testOperations{context.Background()}, "test", session).WithInputHistory(domain.SemanticHistoryView{Turns: []domain.SemanticTurn{{Messages: []domain.SemanticMessage{
		{Role: domain.SemanticUser, Text: "/compact @src/x"},
		{Role: domain.SemanticUser, Text: "/model", HasSkill: true},
		{Role: domain.SemanticUser, Text: "  first\nsecond  \n"},
	}}}})
	base.editor.composer.history.add("/effort help")
	for _, entry := range base.editor.composer.history.entries {
		m := searchPrompts(t, base, strings.Fields(entry.text)[0])
		m, cmd := updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		c := m.editor.composer
		if cmd != nil || c.text != entry.text || c.cursor != len(c.text) || m.editor.candidateRows() != 0 || m.queue.pending != nil || m.focus() != focusComposer {
			t.Fatalf("search did not just restore %q", entry.text)
		}
		if entry.intent == domain.InputSkillDefault {
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if len(m.effort.notice) == 0 || m.editor.composer.text != "" {
				t.Fatal("local command lost its meaning")
			}
		} else if strings.HasPrefix(entry.text, "/") {
			m = updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" edit")})
			m, cmd = updateModelWithCommand(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil {
				t.Fatal("historical input became a command")
			}
			_ = testAdmissionMessage(m, cmd)
			if session.last.Text() != entry.text+" edit" || session.last.SkillIntent() != entry.intent || len(session.last.FileReferences()) != 0 {
				t.Fatal("argument edit changed intent or attached a file")
			}
		}
	}
}
