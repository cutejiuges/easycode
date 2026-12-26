package tui

import (
	"context"
	"io"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	tea "github.com/charmbracelet/bubbletea"
)

const (
	resumeThreadA domain.ThreadID = "01900000-0000-7000-8000-000000000001"
	resumeThreadB domain.ThreadID = "01900000-0000-7000-8000-000000000002"
)

type resumeTestHost struct {
	pickerTestHost
	cancelRequests []PickerRequest
	accepted       []uint64
}

type compactingResumeSession struct {
	sessionTitleFixture
	compactionSession
	cancelled domain.CompactionID
}

func (s *compactingResumeSession) CancelCompaction(_ context.Context, id domain.CompactionID) (protocol.CommandResult, error) {
	s.cancelled = id
	command, err := protocol.NewCancelCompactionCommand("test-cancel", id)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return protocol.NewAcceptedCommandResult(command, protocol.CommandDispositionCancelling)
}

func (h *resumeTestHost) Accept(id uint64) bool {
	h.accepted = append(h.accepted, id)
	return true
}

func (h *resumeTestHost) CancelResume(request PickerRequest) {
	h.cancelRequests = append(h.cancelRequests, request)
}

func resumeChatFixture(thread domain.ThreadID, page protocol.TranscriptListPage) Model {
	return NewModel(testOperations{context.Background()}, "test", &fakeChatSession{}).
		WithTaskProgressScope(domain.SessionID(thread), thread).
		WithTranscriptQueries(thread, &mainTestQueries{page: page})
}

func resumeCandidate(t *testing.T, thread domain.ThreadID, text string) Model {
	t.Helper()
	var page protocol.TranscriptListPage
	if text != "" {
		page.Items = []protocol.TranscriptListItem{{
			Cursor: protocol.TranscriptCursor{Sequence: 1}, Kind: domain.TranscriptAssistant, TurnID: domain.TurnID(thread), Text: text,
		}}
	}
	model, err := resumeChatFixture(thread, page).LoadInitialTranscript(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func resumeTestShell(chat Model) (StartupModel, *resumeTestHost) {
	host := &resumeTestHost{}
	return NewChatShell(host, PickerConfig{Family: domain.ProviderOpenAI, Wire: "responses", Model: "gpt", CWD: "/here"}, chat), host
}

func resumeType(model StartupModel, text string) StartupModel {
	return pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

func resumeDirect(model StartupModel, thread domain.ThreadID) StartupModel {
	return pickerKey(resumeType(model, "/resume "+string(thread)), tea.KeyEnter)
}

func TestInChatResumePreservesCompletedDraftAndPortOnFailure(t *testing.T) {
	s := &watchingSession{}
	chat := NewModel(testOperations{context.Background()}, "test", s).WithTaskProgressScope(domain.SessionID(resumeThreadA), resumeThreadA)
	chat = updateModel(t, chat, testAdmissionMessage(chat, chat.initialStatusWatch()))
	chat = updateModel(t, chat, statusUpdate(t, chat, testEffortSnapshot("idle"), nil))
	model, host := resumeTestShell(chat.WithTranscriptQueries(resumeThreadA, &mainTestQueries{}))
	model = resumeType(model, "/res")
	model = pickerKey(model, tea.KeyEnter)
	if len(host.requests) != 1 || model.phase != shellOpening || model.request.Source != resumeThreadA || model.request.Operation != PickerOpen {
		t.Fatal("Enter did not submit exactly one local chooser request")
	}
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 53, Height: 19})
	model = pickerKey(model, tea.KeyEsc)
	if len(host.cancelRequests) != 1 || model.phase != shellCancelling {
		t.Fatal("cancel returned before the host finished")
	}
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, Error: "Resume cancelled"})
	if model.phase != shellChat || model.chat.editor.composer.text != "/res" || model.chat.editor.composer.cursor != 4 || model.chat.editor.composer.width != 53 || model.chat.editor.completion.rows != 0 {
		t.Fatal("cancel did not restore the original pre-completion draft")
	}
	if !strings.Contains(model.View(), "Resume cancelled") || len(s.submits) != 0 {
		t.Fatal("local request reached chat or lost the cancellation notice")
	}
	model.chat.editor.composer.clear()
	model = resumeDirect(model, resumeThreadB)
	request := model.request
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerCancelled, Error: "session_busy: target is active"})
	if model.chat.editor.composer.text != "/resume "+string(resumeThreadB) || !strings.Contains(model.View(), "target is active") || host.stopped ||
		s.watches != 1 || model.chat.statusLine.current != chat.statusLine.current {
		t.Fatal("failed formal recovery changed the source or lost the draft")
	}
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerPrepared})
	if model.phase != shellChat || len(host.accepted) != 0 {
		t.Fatal("late result reopened a failed switch")
	}
	model.chat.editor.composer.clear()
	model = resumeDirect(model, resumeThreadB)
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerPrepared})
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, Error: "Completed target recovery changes were retained."})
	if model.phase != shellChat || !strings.Contains(model.chat.errorSummary, "retained") || !strings.Contains(model.chat.errorSummary, "history is invalid") || model.chat.editor.composer.text != "/resume "+string(resumeThreadB) {
		t.Fatal("rejected candidate lost the target recovery outcome or source draft", model.chat.errorSummary)
	}
}

func TestInChatCommandsKeepPreCompactCancellationInChat(t *testing.T) {
	session := &compactingResumeSession{}
	chat := NewModel(testOperations{context.Background()}, "test", session).WithTranscriptQueries(resumeThreadA, &mainTestQueries{})
	id := domain.CompactionID("01900000-0000-7000-8000-000000000023")
	chat.prepareCompaction(id, domain.ManualCompactionScope())
	chat.compaction.stage = compactionChecking
	model, host := resumeTestShell(chat)
	for _, draft := range []string{"/resume " + string(resumeThreadB), "/rename New title", "/branch New branch", "/clear Another task", "/rewind", "/model lab"} {
		model.chat.editor.composer.clear()
		model = resumeType(model, draft)
		updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
		model = updated.(StartupModel)
		if cmd != nil || model.phase != shellChat || len(host.requests) != 0 || model.chat.title.request != nil ||
			model.chat.editor.composer.text != draft || !strings.HasPrefix(model.chat.errorSummary, "session_busy:") {
			t.Fatalf("%q took over an active compaction or lost its draft", draft)
		}
	}
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	model = updated.(StartupModel)
	if cmd == nil || model.chat.compaction.stop == nil {
		t.Fatal("Ctrl+C did not reach the compaction owner")
	}
	cmd()
	if session.cancelled != id || len(host.cancelRequests) != 0 {
		t.Fatal("Ctrl+C did not cancel the current compaction exclusively")
	}
}

func TestBranchCompletionKeepsPreCompletionDraftAndPublication(t *testing.T) {
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	draft := `/bra  Review @src "v2"`
	model = resumeType(model, draft)
	model.chat.editor.composer.moveTo(len("/bra"))
	model = pickerKey(model, tea.KeyEnter)
	request := model.request
	if len(host.requests) != 1 || request.Operation != PickerBranch || request.Source != resumeThreadA ||
		request.ThreadID != "" || request.Title != `Review @src "v2"` || model.phase != shellRecovering {
		t.Fatalf("completion did not produce one literal branch request: %#v", host.requests)
	}
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 71, Height: 19})
	model = pickerKey(model, tea.KeyCtrlC)
	branch := resumeCandidate(t, resumeThreadB, "branch history").WithSessionTitle(request.Title)
	result := PickerResult{Request: request, Stage: PickerPrepared, Chat: &branch, CreatedThreadID: resumeThreadB, CreationPublication: CreationPublished}
	model = pickerUpdate(model, result)
	if len(host.cancelRequests) != 1 || len(host.accepted) != 0 || model.ReportedCreationRequestID() != 0 || model.phase != shellCancelling {
		t.Fatal("a late candidate was accepted or counted as a delivered result")
	}
	result.Stage = PickerCancelled
	model = pickerUpdate(model, result)
	if model.phase != shellChat || model.chat.history.browser.thread != resumeThreadA || model.chat.editor.composer.text != draft ||
		model.chat.editor.composer.cursor != len("/bra") || model.chat.editor.composer.width != 71 || model.ReportedCreationRequestID() != request.ID ||
		!strings.Contains(strings.ReplaceAll(model.View(), "\n", ""), "Open it with /resume "+string(resumeThreadB)) {
		t.Fatalf("cancel lost the source draft or the published branch: %s", model.View())
	}
	model.chat.sessionStartStatus = "SessionStart (startup) · Context saved (1) · Ctrl+O for details"
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 35, Height: 5})
	if !strings.Contains(model.View(), "Ctrl+G: branch details") {
		t.Fatal("previous SessionStart status hid the new branch notice on a narrow terminal")
	}
}

func TestFreshHandoffKeepsReturnPathAndSavedTarget(t *testing.T) {
	files := &fileQueryFixture{}
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}).WithFileQueries(files))
	model = pickerKey(resumeType(model, "/new Review @parser"), tea.KeyEnter)
	r := model.request
	if r.Operation != PickerFresh || r.Title != "Review @parser" || len(files.queries) != 0 || !strings.Contains(model.View(), "Creating new session") {
		t.Fatal("fresh command escaped local handling")
	}
	b := resumeCandidate(t, resumeThreadB, "").WithSessionTitle(r.Title)
	result := PickerResult{Request: r, Stage: PickerPrepared, Chat: &b, CreatedThreadID: resumeThreadB, CreatedSessionID: b.scope.sessionID, CreationPublication: CreationPublished}
	model = pickerUpdate(pickerKey(model, tea.KeyEnter), result)
	model = pickerKey(model, tea.KeyEsc)
	result.Stage = PickerActivated
	model = pickerUpdate(model, result)
	if len(host.requests) != 1 || len(host.accepted) != 1 || model.chat.resumed || model.chat.editor.composer.text != "" ||
		!strings.Contains(model.View(), "New session "+string(resumeThreadB)) || !strings.Contains(model.View(), "Session: Review @parser") {
		t.Fatal(model.View())
	}

	cross := *model.chat
	result.SourceCWD = "/other/\x1b[31mproject"
	cross.showReturnPath(result, cross.profile, ModelSelection{})
	if !strings.Contains(cross.creation.returnPath, "easycode --resume "+string(resumeThreadA)) ||
		strings.Contains(cross.creation.returnPath, "/other/") || !strings.Contains(cross.creation.sourceDirectory, "/other/") || strings.Contains(cross.creation.sourceDirectory, "\x1b") {
		t.Fatal("cross-directory return hint lost its safe local scope")
	}

	const threadC domain.ThreadID = "01900000-0000-7000-8000-000000000003"
	for _, explicit := range []bool{true, false} {
		named := *model.chat
		named.profile = mountedProfile{name: "lab", explicit: explicit}
		prefix := "easycode --profile "
		if explicit {
			prefix = "easycode --config <PATH> --profile "
		}
		named.showReturnPath(result, named.profile, ModelSelection{})
		if !strings.Contains(named.creation.returnPath, prefix+"lab --resume "+string(resumeThreadA)) {
			t.Fatal("a directory change dropped the active profile")
		}
		named.showReturnPath(result, mountedProfile{name: "work", explicit: explicit}, ModelSelection{Target: ModelProfile{Name: "lab", Model: "gpt", Effort: "low"}})
		saved := PickerResult{Request: PickerRequest{Source: resumeThreadB, Operation: PickerFresh}, CreatedThreadID: threadC, CreationPublication: CreationPublished}
		named.returnFromCreation(saved, composer{}, "Kept lab.", "review")
		named = updateModel(t, named, tea.WindowSizeMsg{Width: 31, Height: 5})
		named = updateModel(t, named, tea.KeyMsg{Type: tea.KeyCtrlG})
		var details string
		for range 8 {
			details += strings.ReplaceAll(named.View(), "\n", "")
			named = updateModel(t, named, tea.KeyMsg{Type: tea.KeyPgDown})
		}
		if !strings.Contains(details, prefix+"work --resume "+string(resumeThreadA)) ||
			!strings.Contains(details, prefix+"review --resume "+string(threadC)) ||
			!strings.Contains(details, "Using lab · gpt · Effort: low") {
			t.Fatal("return and saved commands confused source and destination", details)
		}
		saved.CreationPublication = CreationPublicationUncertain
		named.returnFromCreation(saved, composer{}, "", "review")
		if !strings.Contains(named.creation.saved, string(threadC)) || strings.Contains(named.creation.saved, "--resume") {
			t.Fatal("uncertain publication suggested a recovery command", named.creation.saved)
		}
	}
	model = resumeType(model, "/cle next")
	model.chat.editor.composer.moveTo(len("/cle"))
	model = pickerKey(model, tea.KeyEnter)
	c := resumeCandidate(t, threadC, "").WithSessionTitle("next")
	result = PickerResult{Request: model.request, Stage: PickerPrepared, Chat: &c, CreatedThreadID: threadC, CreatedSessionID: c.scope.sessionID, CreationPublication: CreationPublished}
	model.chat.queue.inputs = []inputPreview{{text: "late draft", state: protocol.InputReturned}}
	model = pickerUpdate(model, result)
	if len(host.cancelRequests) != 1 || len(host.accepted) != 1 {
		t.Fatal("returned input did not prevent adoption")
	}
	result.Stage = PickerCancelled
	model = pickerUpdate(model, result)
	if model.chat.editor.composer.text != "/cle next" || model.chat.editor.composer.cursor != len("/cle") || model.chat.queue.inputs[0].text != "late draft" {
		t.Fatal("cancelled switch lost the source editor or returned text")
	}
	model = pickerKey(model, tea.KeyCtrlG)
	if !strings.Contains(model.chat.handoffNotice, "/resume "+string(threadC)) {
		t.Fatal("saved session is hidden until returned input is discarded")
	}
	model = pickerKey(model, tea.KeyEsc)
	if len(model.chat.queue.inputs) != 1 || model.chat.queue.inputs[0].text != "late draft" {
		t.Fatal("checking the saved session discarded returned input")
	}
	model = pickerKey(model, tea.KeyCtrlD)
	model.chat.editor.composer.clear()
	model = pickerKey(resumeType(model, "/clear"), tea.KeyEnter)
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, Error: "Not available"})
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 32, Height: 5})
	if !strings.Contains(model.View(), "Ctrl+G") {
		t.Fatal(model.View())
	}
	model = pickerKey(model, tea.KeyCtrlG)
	var details string
	for range 12 {
		details += strings.ReplaceAll(model.View(), "\n", "")
		model = pickerKey(model, tea.KeyPgDown)
	}
	model = pickerKey(model, tea.KeyEsc)
	if !strings.Contains(details, "/resume "+string(resumeThreadA)) || !strings.Contains(details, "/resume "+string(threadC)) ||
		model.chat.editor.composer.text != "/clear" || model.chat.history.browser.thread != resumeThreadB {
		t.Fatalf("unreachable creation details: %s", details)
	}
	// 最后一帧可能只显示半个 ID，退出后已无法打开详情。
	model = pickerKey(model, tea.KeyEnter)
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 18, Height: 2})
	model = pickerUpdate(model, PickerResult{Request: model.request, Fatal: true, Error: "Cleanup failed",
		CreatedThreadID: "01900000-0000-7000-8000-000000000004", CreationPublication: CreationPublished})
	if model.ExitCode() != 1 || model.ReportedCreationRequestID() != result.Request.ID {
		t.Fatalf("truncated final frame suppressed the CLI recovery command: %s", model.View())
	}
}

func TestModelDisclosureResetsOnResizeAndPendingApproval(t *testing.T) {
	host, files := &resumeTestHost{}, &fileQueryFixture{}
	lab := ModelProfile{Name: "lab", Default: true, Provider: "openai", Model: "gpt", Effort: "low", Window: "64000", Transport: "sse"}
	work := lab
	work.Name, work.Default = "work", false
	cfg := PickerConfig{Profile: "work", Profiles: []ModelProfile{lab, work}, Wire: "responses"}
	m := NewChatShell(host, cfg, resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}).WithFileQueries(files))
	var screen strings.Builder
	output := m.ModelPageOutput(&screen)
	show := func(frame string) string {
		t.Helper()
		screen.Reset()
		if n, err := output.Write([]byte(frame)); err != nil || n != len(frame) || strings.Contains(screen.String(), modelPagePrefix) {
			t.Fatal("model display frame was not delivered cleanly", err)
		}
		return screen.String()
	}
	for _, invalid := range []string{"/model @src", "/model LAB", "/model lab work"} {
		m = pickerKey(resumeType(m, invalid), tea.KeyEnter)
		if m.chat.editor.composer.text != invalid || !strings.Contains(m.View(), "invalid_command") ||
			len(files.queries) != 0 || len(host.requests) != 0 || len(m.chat.session.(*fakeChatSession).submits) != 0 {
			t.Fatal("invalid model escaped local dispatch", m.View())
		}
		m.chat.editor.composer.clear()
	}
	m = pickerKey(resumeType(m, "/model"), tea.KeyEnter)
	if len(host.requests) != 0 || !strings.Contains(m.View(), "> work  (current)") || !strings.Contains(m.View(), "lab  (file default)") {
		t.Fatal("listing resolved a target or confused names", m.View())
	}
	m = pickerKey(pickerKey(m, tea.KeyUp), tea.KeyEnter)
	selection := ModelSelection{Target: lab, SourceOrigin: "https://local [aaaa]", Origin: "https://local [bbbb]", Wire: "responses", MayTransfer: true}
	m = pickerUpdate(m, PickerResult{Request: m.request, Selection: selection})
	page := show(m.View())
	m = pickerKey(m, tea.KeyEnter)
	m = pickerUpdate(m, PickerResult{Request: m.request, Stage: PickerCancelled})
	if len(host.cancelRequests) != 1 || !strings.Contains(m.View(), "Kept work") || m.chat.editor.composer.text != "/model" {
		t.Fatal("default Enter did not cancel", m.View())
	}
	m.chat.editor.composer.clear()
	m = resumeType(m, "/mo lab")
	m.chat.editor.composer.moveTo(len("/mo"))
	m = pickerKey(m, tea.KeyEnter)
	selected := m.request
	m = pickerUpdate(m, PickerResult{Request: selected, Selection: selection})
	if selected.Profile != "lab" || show(m.View()) != page || !strings.Contains(page, "64000") || !strings.Contains(page, "stop background work") {
		t.Fatal("direct choice differed from list", m.View())
	}
	m = pickerKey(pickerKey(pickerKey(m, tea.KeyTab), tea.KeyTab), tea.KeyEnter)
	if m.request.Operation != PickerReviewTransfer || m.request.ModelSelectionID != selected.ID {
		t.Fatal("review was not bound to the selected target")
	}
	selection.SourceSeq, selection.TargetThread = 14, resumeThreadB
	review := PickerResult{Request: m.request, Selection: selection}
	m = pickerUpdate(m, review)
	previous := m.View()
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 28, Height: 9})
	show(previous)
	m = pickerKey(pickerKey(m, tea.KeyEnd), tea.KeyTab)
	if !strings.Contains(m.View(), "> Cancel") || !strings.Contains(m.View(), "Read more") {
		t.Fatal("skipped disclosure accepted a choice", m.View())
	}
	show(m.View())
	m = pickerKey(m, tea.KeyPgDown)
	// 同一帧内连续按翻页键不会实际展示中间的披露内容。
	pending := m.View()
	reader, failed := io.Pipe()
	_ = reader.Close()
	_, err := m.ModelPageOutput(failed).Write([]byte(pending))
	_ = failed.Close()
	if err == nil {
		t.Fatal("failed terminal write succeeded")
	}
	show("unrelated output")
	for range 30 {
		m = pickerKey(m, tea.KeyPgDown)
	}
	if m = pickerKey(m, tea.KeyTab); m.View() != pending {
		t.Fatal("a burst of keys skipped an unrendered disclosure")
	}
	for i := 0; i < 30 && strings.Contains(show(m.View()), "Read more"); i++ {
		m = pickerKey(m, tea.KeyPgDown)
	}
	m = pickerKey(m, tea.KeyTab)
	if !strings.Contains(m.View(), "> Authorize") {
		t.Fatal("could not review on a narrow screen", m.View())
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 100, Height: 32})
	show(m.View())
	m = pickerUpdate(m, tea.KeyMsg{Type: tea.KeyTab, Paste: true})
	if !strings.Contains(m.View(), "> Cancel") || !strings.Contains(m.View(), string(resumeThreadB)) {
		t.Fatal("resize retained authorization or paste moved focus", m.View())
	}
	m = pickerKey(m, tea.KeyTab)
	m = pickerUpdate(m, scopedChatMessage{generation: m.generation, value: RuntimeEventMsg{Event: mustApprovalRequested(t)}})
	m = pickerKey(pickerKey(m, tea.KeyTab), tea.KeyEnter)
	m = pickerUpdate(m, PickerResult{Request: review.Request, Stage: PickerCancelled})
	m = pickerUpdate(m, review)
	m = pickerKey(pickerKey(m, tea.KeyTab), tea.KeyEnter)
	if m.chat.focus() != focusHandoffNotice || m.chat.approval.submitted {
		t.Fatal("queued model keys reached the approval after cleanup")
	}
	m = pickerKey(m, tea.KeyEsc)
	if len(host.requests) != 3 || len(host.cancelRequests) != 2 || m.chat.focus() != focusApproval ||
		m.chat.editor.composer.text != "/mo lab" || m.chat.editor.composer.cursor != len("/mo") || m.phase != shellChat {
		t.Fatal("stale disclosure consumed the approval or lost the source draft", m.View())
	}
}

func TestModelSummaryRequiresBothDisplayedChoices(t *testing.T) {
	host := &resumeTestHost{}
	target := ModelProfile{Name: "lab", Provider: "anthropic", Model: "test", Window: "not configured"}
	cfg := PickerConfig{Profile: "work", Profiles: []ModelProfile{target, {Name: "work"}}, Family: domain.ProviderOpenAI, Wire: "responses", Model: "test"}
	m := NewChatShell(host, cfg, resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 85, Height: 20})
	m = pickerKey(resumeType(m, "/model lab"), tea.KeyEnter)
	s := ModelSelection{Target: target, SourceOrigin: "https://local [a]", Origin: "https://local [a]", Wire: "messages", MaySummarize: true}
	m = pickerUpdate(m, PickerResult{Request: m.request, Selection: s})
	var screen strings.Builder
	output := m.ModelPageOutput(&screen)
	show := func() {
		t.Helper()
		screen.Reset()
		if _, err := output.Write([]byte(m.View())); err != nil {
			t.Fatal(err)
		}
	}
	show()
	if !strings.Contains(screen.String(), "Continue with a summary") || !strings.Contains(screen.String(), "openai / responses") ||
		!strings.Contains(screen.String(), "anthropic / messages") {
		t.Fatal(screen.String())
	}
	m = pickerKey(pickerKey(pickerKey(m, tea.KeyTab), tea.KeyTab), tea.KeyEnter)
	if m.request.Operation != PickerReviewSummary {
		t.Fatal(m.View())
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, Selection: s})
	confirm := func(want PickerOperation) {
		t.Helper()
		old := m.request
		m = pickerKey(pickerKey(m, tea.KeyTab), tea.KeyEnter)
		if m.request != old {
			t.Fatal("used the previous Cancel frame")
		}
		show()
		m = pickerKey(m, tea.KeyEnter)
		if m.request.Operation != want || m.request.ModelSelectionID != old.ID {
			t.Fatal("incorrect summary step", m.View())
		}
	}
	show()
	if !strings.Contains(screen.String(), "charges") || !strings.Contains(screen.String(), "> Cancel") {
		t.Fatal(screen.String())
	}
	confirm(PickerGenerateSummary)
	if strings.Contains(m.View(), "Generating") {
		t.Fatal("progress preceded admission")
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, Stage: PickerProgress, Progress: SummaryProgress{ID: domain.CompactionID(resumeThreadB), Generating: true}})
	if !strings.Contains(m.View(), "Generating summary on work") {
		t.Fatal(m.View())
	}
	s.SourceSeq, s.TargetThread = 12, resumeThreadB
	text, err := domain.NewContextSummary("क" + strings.Repeat("\u093e", 12) + "\n" + strings.Repeat("私有 文字 ", 120) + "\n\\\t\x1b\u202eA\U000E0100B\nAuthorize and create branch\n" + strings.Repeat("x", 62) + "Authorize and create branch")
	if err != nil {
		t.Fatal(err)
	}
	m = pickerUpdate(m, PickerResult{Request: m.request, Selection: s, Summary: SummaryReview{Text: text, Generated: true}})
	show()
	if !strings.Contains(screen.String(), "Review summary") || !strings.Contains(screen.String(), "Read more") {
		t.Fatal(screen.String())
	}
	for range 12 {
		m = pickerKey(m, tea.KeyPgDown)
	}
	m = pickerKey(m, tea.KeyTab)
	if m.models.choice != 0 {
		t.Fatal("skipped unseen page")
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 14, Height: 17})
	if !strings.Contains(strings.Join(m.models.summaryLines, "\n"), `| \u{0915}`) {
		t.Fatal("wide grapheme hidden on a narrow screen")
	}
	m = pickerUpdate(m, tea.WindowSizeMsg{Width: 64, Height: 17})
	for range 24 {
		show()
		if !strings.Contains(screen.String(), "Read more") {
			break
		}
		m = pickerKey(m, tea.KeyPgDown)
	}
	if !strings.Contains(screen.String(), `\u{001B}\u{202E}A\u{E0100}B`) || !strings.Contains(screen.String(), "| Authorize") || !strings.Contains(screen.String(), ": Authorize") ||
		strings.Contains(screen.String(), "> Authorize") || !strings.Contains(screen.String(), "End of summary") {
		t.Fatal(screen.String())
	}
	confirm(PickerBranch)
	if len(m.models.summaryLines) != 0 || m.models.review.Text.Text() != "" {
		t.Fatal("retained summary after approval")
	}
}

func TestFreshHandoffRequiresAnEmptyCandidate(t *testing.T) {
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	model = pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("/clear\t")})
	model = pickerKey(model, tea.KeyEnter)
	if len(host.requests) != 0 || !strings.Contains(model.View(), "prohibited character") {
		t.Fatal("invalid title became a new session")
	}
	model.chat.editor.composer.clear()
	model = pickerKey(resumeType(model, "/clear"), tea.KeyEnter)
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, Error: "Workspace unavailable"})
	model = pickerKey(model, tea.KeyEnter)
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, Error: "Storage unavailable"})
	if view := model.View(); strings.Contains(view, "Workspace unavailable") || !strings.Contains(view, "Storage unavailable") {
		t.Fatalf("a failed retry kept the earlier failure: %s", view)
	}
	model = pickerKey(model, tea.KeyEnter)
	for i, dirty := range []Model{resumeCandidate(t, resumeThreadB, "unexpected"), resumeCandidate(t, resumeThreadB, "").WithSessionTitle("wrong")} {
		pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerPrepared, Chat: &dirty, CreatedThreadID: resumeThreadB, CreatedSessionID: dirty.scope.sessionID, CreationPublication: CreationPublished})
		if len(host.accepted) != 0 || len(host.cancelRequests) != i+1 {
			t.Fatal("fresh candidate with historical content or unexpected title was accepted")
		}
	}
	empty := resumeCandidate(t, resumeThreadB, "")
	result := PickerResult{Request: model.request, Stage: PickerPrepared, Chat: &empty, CreatedThreadID: resumeThreadB, CreatedSessionID: empty.scope.sessionID, CreationPublication: CreationPublished}
	model = pickerUpdate(model, result)
	result.Stage = PickerActivated
	model = pickerUpdate(model, result)
	if len(host.accepted) != 1 || model.phase != shellChat || model.chat.history.browser.thread != resumeThreadB || model.chat.title.value != "" {
		t.Fatal("untitled fresh session did not activate")
	}
}

func TestBranchAliasPreservesLiteralTitleAndMountsValidatedTarget(t *testing.T) {
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	model = pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("/branch\t")})
	model = pickerKey(model, tea.KeyEnter)
	if model.chat.editor.composer.text != "/branch\t" || len(host.requests) != 0 || !strings.Contains(model.View(), "prohibited character") {
		t.Fatal("pasted control character was accepted as an omitted title")
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter, Alt: true}, {Type: tea.KeyCtrlJ}} {
		model.chat.editor.composer.clear()
		model = pickerUpdate(resumeType(model, `/fork dir\`), key)
		if !strings.HasSuffix(model.chat.editor.composer.text, "\n") || len(host.requests) != 0 {
			t.Fatal("an explicit editing key created a branch")
		}
	}
	model.chat.editor.composer.clear()
	model = pickerKey(resumeType(model, `/fork dir\`), tea.KeyEnter)
	request := model.request
	if request.Operation != PickerBranch || request.Title != `dir\` || len(host.requests) != 1 {
		t.Fatalf("alias lost the final backslash: %#v", request)
	}
	branch := resumeCandidate(t, resumeThreadB, "branch history").WithSessionTitle(request.Title)
	result := PickerResult{Request: request, Stage: PickerPrepared, Chat: &branch, CreatedThreadID: resumeThreadB, CreationPublication: CreationPublished}
	model = pickerUpdate(model, result)
	model = pickerKey(model, tea.KeyEsc)
	model = pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("during handoff")})
	if len(host.accepted) != 1 || len(host.cancelRequests) != 0 || model.phase != shellRetiring || model.ReportedCreationRequestID() != 0 {
		t.Fatal("input crossed the accepted handoff or its report was premature")
	}
	result.Stage = PickerActivated
	model = pickerUpdate(model, result)
	if model.phase != shellChat || model.chat.editor.composer.text != "" || model.ReportedCreationRequestID() != request.ID ||
		!strings.Contains(model.View(), "branch history") || !strings.Contains(model.View(), "Session: dir\\") {
		t.Fatalf("branch activation did not mount the prepared target: %s", model.View())
	}
}

func TestInChatResumeHandoffScopesNestedMessagesAndKeepsInputDisabled(t *testing.T) {
	model, host := resumeTestShell(resumeCandidate(t, resumeThreadA, "old A"))
	oldGeneration := model.generation
	oldClose := scopeChatCommand(oldGeneration, func() tea.Msg { return eventStreamClosedMsg{} })()
	oldBatch := scopeChatCommand(oldGeneration, tea.Batch(
		tea.Batch(func() tea.Msg { return mainTranscriptReply{generation: model.chat.history.main.generation} }, tea.Quit), tea.Quit,
	))()
	_, commands := model.Update(oldBatch)
	nested := commands().(tea.BatchMsg)[0]()
	model = resumeDirect(model, resumeThreadB)
	b := resumeCandidate(t, resumeThreadB, "").WithSessionTitle("Named B")
	request := model.request
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerPrepared, Chat: &b})
	before := model.chat.width
	resized, cmd := model.Update(tea.WindowSizeMsg{Width: 93, Height: 29})
	model = resized.(StartupModel)
	if cmd != nil || model.chat.width != before {
		t.Fatal("resize reached the retiring source")
	}
	model = pickerKey(model, tea.KeyEsc)
	model = pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("old paste"), Paste: true})
	model = pickerKey(model, tea.KeyEnter)
	model = pickerUpdate(model, oldClose)
	if model.phase != shellRetiring || len(host.requests) != 1 || len(host.accepted) != 1 || host.stopped || !strings.Contains(model.View(), "closing previous session") {
		t.Fatal("input or early closure changed the accepted handoff")
	}
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerActivated, Chat: &b})
	if model.chat.width != 93 || model.chat.height != 29 || !strings.Contains(model.View(), string(resumeThreadB)) || !strings.Contains(model.View(), "Session: Named B") ||
		!strings.Contains(model.View(), "No visible history") || strings.Contains(model.View(), "old paste") {
		t.Fatalf("activation failed to render empty target before input: %s", model.View())
	}
	model = resumeDirect(model, resumeThreadA)
	a := resumeCandidate(t, resumeThreadA, "new A").WithSessionTitle("Named A")
	s := &watchingSession{}
	a.session, a.outputs = s, s.Outputs()
	a.bindStatusLine()
	request = model.request
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerPrepared, Chat: &a})
	if s.watches != 0 {
		t.Fatal("unmounted candidate registered a watch")
	}
	model = pickerUpdate(model, PickerResult{Request: request, Stage: PickerActivated, Chat: &a})
	model = pickerUpdate(model, scopedChatMessage{generation: oldGeneration, value: statusWatchFailed{a.statusLine.id}})
	ack := testAdmissionMessage(*model.chat, model.chat.initialStatusWatch())
	model = pickerUpdate(model, scopedChatMessage{generation: model.generation, value: ack})
	model = pickerUpdate(model, scopedChatMessage{generation: oldGeneration, value: statusUpdate(t, a, testEffortSnapshot("idle"), nil)})
	if s.watches != 1 || !model.chat.statusLine.accepted || model.chat.statusLine.current != nil {
		t.Fatal("old watch settled the new activation")
	}
	model = pickerUpdate(model, oldClose)
	model = pickerUpdate(model, nested)
	if host.stopped || !strings.Contains(model.View(), "new A") || !strings.Contains(model.View(), "Session: Named A") ||
		strings.Contains(model.View(), "old A") || strings.Contains(model.View(), "Named B") || model.chat.editor.composer.text != "" {
		t.Fatalf("an earlier activation affected the new instance of A: %s", model.View())
	}
}

func TestInChatChooserKeepsEmptyScopeAndSelectionAfterPreviewFailure(t *testing.T) {
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	model = pickerKey(resumeType(model, "/resume"), tea.KeyEnter)
	model = pickerUpdate(model, PickerResult{Request: model.request})
	if model.request.Source != resumeThreadA || model.request.All {
		t.Fatal("missing source exclusion")
	}
	model = pickerUpdate(model, PickerResult{Request: model.request})
	if !strings.Contains(model.View(), "No other sessions") || model.picker.anchor != "" {
		t.Fatal("empty scope showed the active conversation")
	}
	model = pickerKey(model, tea.KeyCtrlA)
	entry := SessionEntry{ThreadID: resumeThreadB, Title: "Review payment", CWD: "/different/project", Family: domain.ProviderAnthropic, Wire: "messages", Model: "claude"}
	if model.request.Source != resumeThreadA || !model.request.All {
		t.Fatal("missing all-directory exclusion")
	}
	page := PickerResult{Request: model.request, Total: 1, ScopeCount: 1, Entries: []SessionEntry{entry}}
	model = pickerUpdate(model, page)
	model = resumeType(model, "REVIEW")
	model = pickerKey(model, tea.KeySpace)
	model = resumeType(model, "PAYMENT")
	page.Request = model.request
	model = pickerUpdate(model, page)
	model = pickerKey(model, tea.KeyCtrlV)
	count := len(host.requests)
	model = pickerUpdate(model, PickerResult{Request: model.request, Error: "Session preview is unavailable"})
	model = pickerKey(model, tea.KeyEnter)
	model = pickerKey(model, tea.KeyEsc)
	if model.picker.anchor != resumeThreadB || model.picker.query != "REVIEW PAYMENT" || len(host.requests) != count {
		t.Fatal("preview error or keys lost selection or opened a recovery")
	}
}

func TestInChatDirectoryHintKeepsSourceAndModalInput(t *testing.T) {
	model, host := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	model = pickerUpdate(model, tea.WindowSizeMsg{Width: 30, Height: 4})
	model = resumeDirect(model, resumeThreadB)
	command := "easycode --resume " + string(resumeThreadB)
	model = pickerUpdate(model, PickerResult{Request: model.request, Stage: PickerCancelled, DirectoryMismatch: true,
		Error: "Use the original directory with compatible configuration.",
	})
	if model.phase != shellChat || model.chat.history.browser.thread != resumeThreadA || !strings.Contains(model.chat.handoffNotice, command) {
		t.Fatal("directory mismatch replaced the active source")
	}
	model = pickerKey(model, tea.KeyEnter)
	if len(host.requests) != 1 || len(model.chat.session.(*fakeChatSession).submits) != 0 {
		t.Fatal("notice keys went to the conversation")
	}
	model = pickerKey(model, tea.KeyEsc)
	draft := "/resume " + string(resumeThreadB)
	if model.chat.handoffNotice != "" || model.chat.editor.composer.text != draft || model.chat.editor.composer.cursor != len(draft) {
		t.Fatal("dismissal did not expose the restored draft")
	}
}

func TestResumeUsesNormalSubmitAndKeepsFileArgumentsLocal(t *testing.T) {
	source := resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{})
	files := &fileQueryFixture{results: make(chan domain.FileSearchSnapshot)}
	source = source.WithFileQueries(files)
	model, host := resumeTestShell(source)
	model = pickerUpdate(model, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/resume @src/ma"), Paste: true})
	if len(host.requests) != 0 || len(files.queries) != 0 || model.chat.editor.composer.text != "/resume @src/ma" {
		t.Fatal("paste opened a picker, file search or lost text")
	}
	model = pickerKey(model, tea.KeyEnter)
	if len(host.requests) != 0 || len(files.queries) != 0 || !strings.Contains(model.View(), "invalid_command") {
		t.Fatal("malformed resume argument escaped local validation")
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter, Alt: true}, {Type: tea.KeyCtrlJ}, {Type: tea.KeyEnter}} {
		model.chat.editor.composer.clear()
		text := "/resume"
		if !key.Alt && key.Type == tea.KeyEnter {
			text += " \\"
		}
		model = resumeType(model, text)
		model = pickerUpdate(model, key)
		if !strings.HasSuffix(model.chat.editor.composer.text, "\n") || len(host.requests) != 0 {
			t.Fatalf("multiline editing triggered resume: %q", model.chat.editor.composer.text)
		}
	}
	model.chat.editor.composer.clear()
	model = resumeType(model, "$resume @src/ma")
	if len(files.queries) != 1 || len(host.requests) != 0 {
		t.Fatal("resume-named skill lost normal file completion")
	}
}

func TestLoadInitialTranscriptRejectsInvalidPageBeforeAdoption(t *testing.T) {
	chat := resumeChatFixture(resumeThreadB, protocol.TranscriptListPage{
		NextBefore: protocol.TranscriptCursor{Sequence: 3},
	})
	if _, err := chat.LoadInitialTranscript(context.Background()); err == nil {
		t.Fatal("invalid page became an adoptable conversation")
	}
	chat = resumeChatFixture(resumeThreadB, protocol.TranscriptListPage{})
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := chat.LoadInitialTranscript(cancelled); err == nil {
		t.Fatal("cancelled history was adopted")
	}
	chat = chat.WithTaskProgressScope(domain.SessionID(resumeThreadA), resumeThreadA)
	if _, err := chat.LoadInitialTranscript(context.Background()); err == nil {
		t.Fatal("another conversation's identity became adoptable")
	}
}

func TestInChatResumeCancellationBindsLastAcceptedRequest(t *testing.T) {
	m, h := resumeTestShell(resumeChatFixture(resumeThreadA, protocol.TranscriptListPage{}))
	m = pickerKey(resumeType(m, "/resume"), tea.KeyEnter)
	m = pickerUpdate(m, PickerResult{Request: m.request})
	rows := pickerRows(52)[1:]
	m = pickerUpdate(m, PickerResult{Request: m.request, Entries: rows[:50], ScopeCount: 51, Total: 51, Selected: 49, HasMore: true})
	page := m.request
	m = pickerKey(m, tea.KeyTab)
	m = pickerKey(m, tea.KeyEsc)
	h.reject = true
	m = pickerKey(m, tea.KeyCtrlR)
	m = pickerKey(m, tea.KeyEsc)
	if page.List.Position != 50 || !h.cancelled || len(h.cancelRequests) != 1 || h.cancelRequests[0] != page {
		t.Fatal("lost last accepted request")
	}
	m = pickerUpdate(m, PickerResult{Request: page, Stage: PickerCancelled})
	h.reject = false
	m = pickerKey(m, tea.KeyEnter)
	m = pickerUpdate(m, PickerResult{Request: page, Error: "stale page"})
	if m.request.ID <= page.ID || m.phase != shellOpening || m.picker.window.total != 0 {
		t.Fatal("stale response affected reopened chooser", m.phase)
	}
}
