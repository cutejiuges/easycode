//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/provider/openai"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tui"
)

func startBranchGateSource(t *testing.T, ctx context.Context) (*chatResources, tui.Model, string) {
	t.Helper()
	paths, cwd, cfg := pickerFixture(t)
	environment := &chatEnvironment{}
	t.Cleanup(func() { _ = environment.close() })
	source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, cwd, chatResourceHooks{
		interactiveApprovals: true, environment: environment,
	})
	t.Cleanup(func() { _ = source.close(context.Background()) })
	model, err := assembleChatModel(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	return source, model, cwd
}

func TestBranchPublicationRejectsSourceLossAtAdmission(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	sourceCtx, stopSource := context.WithCancel(ctx)
	defer stopSource()
	source, _, _ := startBranchGateSource(t, sourceCtx)
	owner := newPickerOwner(nil, nil)
	owner.initial = source
	entered := make(chan struct{})
	admitted := make(chan bool, 1)
	const target domain.ThreadID = "01900000-0000-7000-8000-000000000101"
	owner.create = func(ctx, _ context.Context, request tui.PickerRequest, _ *chatResources, selection creationSelection, admit creationAdmission) pickerExecution {
		close(entered)
		select {
		case <-sourceCtx.Done():
		case <-ctx.Done():
		}
		admitted <- admit(session.Identity{SessionID: source.identity.SessionID, ThreadID: target}, selection.target)
		return pickerExecution{result: tui.PickerResult{Request: request, Error: "branch source lost"}}
	}
	owner.Start(ctx)
	defer func() {
		owner.Stop()
		_ = owner.Wait()
	}()
	submitPickerRequest(t, owner, tui.PickerRequest{ID: 1, Operation: tui.PickerBranch, Source: source.identity.ThreadID})
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("branch did not reach the publication barrier")
	}
	stopSource()
	select {
	case allowed := <-admitted:
		if allowed {
			t.Fatal("branch publication admitted after source cancellation")
		}
	case <-ctx.Done():
		t.Fatal("publication gate did not complete")
	}
	if err := owner.Wait(); err == nil || owner.lastCreation.notice.Message() != "" {
		t.Fatalf("source loss did not prevent publication: %v, %#v", err, owner.lastCreation)
	}
}

func TestRewindPickerTransfersOrReleasesItsSourcePermit(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	source, _, cwd := startBranchGateSource(t, ctx)
	rewind := newRewindPickerExecutor(cwd)
	replay := source.service.plan
	source.service.plan = expireReplay
	expired, _ := rewind(ctx, tui.PickerRequest{Operation: tui.PickerRewind, Source: source.identity.ThreadID}, source)
	source.service.plan = replay
	if expired.Fatal || expired.Error != pickerFailure(context.DeadlineExceeded) || source.writer.Poisoned() {
		t.Fatal("rewind timeout poisoned source", expired.Error)
	}
	owner := newPickerOwner(nil, nil)
	owner.initial = source
	selected := tui.RewindSelection{
		TurnID: "01900000-0000-7000-8000-000000000102", InputID: "01900000-0000-7000-8000-000000000103",
	}
	browseEntered := make(chan struct{})
	confirmEntered := make(chan bool, 1)
	confirmRelease := make(chan struct{})
	owner.rewind = func(ctx context.Context, request tui.PickerRequest, _ *chatResources) (tui.PickerResult, map[tui.RewindSelection]rewindCandidate) {
		if request.ID == 1 {
			close(browseEntered)
			<-ctx.Done()
		}
		return tui.PickerResult{
			Request: request, RewindEntries: []tui.RewindEntry{{RewindSelection: selected, Number: 2, Summary: "prompt"}},
		}, map[tui.RewindSelection]rewindCandidate{selected: {}}
	}
	owner.create = func(ctx, _ context.Context, request tui.PickerRequest, _ *chatResources, candidate creationSelection, _ creationAdmission) pickerExecution {
		if request.BrowseID != 0 {
			confirmEntered <- candidate.rewind != nil
			select {
			case <-ctx.Done():
			case <-confirmRelease:
			}
		}
		return pickerExecution{result: tui.PickerResult{Request: request, Error: "injected branch preparation failure"}}
	}
	owner.Start(ctx)
	defer func() {
		owner.Stop()
		if err := owner.Wait(); err != nil {
			t.Error(err)
		}
	}()
	browse := tui.PickerRequest{ID: 1, Operation: tui.PickerRewind, Source: source.identity.ThreadID}
	submitPickerRequest(t, owner, browse)
	select {
	case <-browseEntered:
	case <-ctx.Done():
		t.Fatal("rewind did not enter source read")
	}
	owner.CancelResume(browse)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); result.Request != browse || len(result.RewindEntries) != 0 {
		t.Fatalf("cancelled browse leaked a late list: %+v", result)
	}

	browse.ID = 2
	submitPickerRequest(t, owner, browse)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCompleted); result.Request != browse || len(result.RewindEntries) != 1 {
		t.Fatalf("browse did not offer the historical choice: %+v", result)
	}
	latest := tui.PickerRequest{ID: 3, Operation: tui.PickerBranch, Source: source.identity.ThreadID}
	confirm := latest
	confirm.BrowseID = 1
	confirm.RewindSelection = selected
	if owner.Submit(confirm) || owner.Submit(latest) {
		t.Fatal("stale confirmation or unrelated branch changed the active browse")
	}
	confirm.BrowseID = browse.ID
	submitPickerRequest(t, owner, confirm)
	select {
	case received := <-confirmEntered:
		if !received {
			t.Fatal("historical branch lost its selection")
		}
	case <-ctx.Done():
		t.Fatal("confirmation did not reuse the held source permit")
	}
	duplicate := confirm
	duplicate.ID++
	if owner.Submit(duplicate) {
		t.Fatal("historical selection admitted a second confirmation")
	}
	close(confirmRelease)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); result.Request != confirm {
		t.Fatalf("historical failure did not settle its confirmation ID: %+v", result)
	}

	browse.ID = 4
	submitPickerRequest(t, owner, browse)
	_ = awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	confirm.ID, confirm.BrowseID = 5, 1
	if owner.Submit(confirm) {
		t.Fatal("stale confirmation unexpectedly admitted")
	}
	owner.CancelResume(browse)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); result.Request != browse {
		t.Fatalf("accepting a rejected confirmation stranded the browse permit: %+v", result)
	}
	latest.ID = 6
	submitPickerRequest(t, owner, latest)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); result.Request != latest || !strings.Contains(result.Error, "injected branch preparation failure") {
		t.Fatalf("ordinary branch did not independently obtain its source permit: %+v", result)
	}
}

func TestRewindProjectionMismatchKeepsSourceWritable(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	paths, cwd, cfg := pickerFixture(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(activeReasoningFixture(cfg.Provider.Family, int(calls.Add(1)), false))
	}))
	defer server.Close()
	cfg.Provider.BaseURL = server.URL
	owner, source, _ := startBranchFixture(t, ctx, cfg, paths, cwd)
	appEffortTurn(t, source, "retained prompt", false)
	waitCompactionIdle(t, source)
	appEffortTurn(t, source, "selected prompt", false)
	waitCompactionIdle(t, source)
	path, err := source.service.repository.JournalPath(source.identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	journal := readPickerJournal(t, path)

	browse := tui.PickerRequest{ID: 1, Operation: tui.PickerRewind, Source: source.identity.ThreadID}
	submitPickerRequest(t, owner, browse)
	list := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if len(list.RewindEntries) != 1 || list.RewindEntries[0].Summary != "selected prompt" {
		t.Fatalf("unexpected historical evidence: %+v", list)
	}
	entry := list.RewindEntries[0]
	queries := source.transcriptQueries
	queries.mu.Lock()
	var changed bool
	for i := 0; i < queries.nodes.len(); i++ {
		if node := queries.nodes.at(i); node.item.InputID == entry.InputID {
			node.item.Text = "changed projection"
			changed = true
			break
		}
	}
	queries.mu.Unlock()
	if !changed {
		t.Fatal("source transcript did not contain the selected prompt")
	}
	confirm := tui.PickerRequest{ID: 2, Operation: tui.PickerBranch, Source: browse.Source, BrowseID: browse.ID, RewindSelection: entry.RewindSelection}
	submitPickerRequest(t, owner, confirm)
	failed := awaitPickerStage(t, ctx, owner, tui.PickerCancelled)
	if failed.CreationPublication != tui.CreationNotPublished || !strings.Contains(failed.Error, "reopen rewind") ||
		calls.Load() != 2 || !bytes.Equal(journal, readPickerJournal(t, path)) {
		t.Fatalf("stale source projection changed the durable outcome: %+v", failed)
	}
	confirmTitle(t, ctx, source.session, "rename-after-projection-mismatch", "Source remains writable")
}

func TestBranchTerminalCancellationPreservesAdmittedOutcome(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		command     string
		publication session.Publication
		message     string
	}{
		{"published", "/branch Trial", session.Published, "Use the original configuration to resume thread "},
		{"uncertain", "/branch Trial", session.PublicationUncertain, "publication durability is uncertain for "},
		{"fresh", "/new Trial", session.PublicationUncertain, "New session publication durability is uncertain for "},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
			defer stop()
			source, chat, cwd := startBranchGateSource(t, ctx)
			owner := newPickerOwner(nil, nil)
			owner.initial = source
			admitted := make(chan bool, 1)
			const target domain.ThreadID = "01900000-0000-7000-8000-000000000102"
			owner.create = func(ctx, _ context.Context, request tui.PickerRequest, _ *chatResources, selection creationSelection, admit creationAdmission) pickerExecution {
				sessionID := source.identity.SessionID
				if request.Operation == tui.PickerFresh {
					sessionID = domain.SessionID(target)
				}
				admitted <- admit(session.Identity{SessionID: sessionID, ThreadID: target}, selection.target)
				<-ctx.Done()
				return pickerExecution{publication: scenario.publication, result: tui.PickerResult{Request: request}}
			}
			input, user := io.Pipe()
			defer input.Close()
			defer user.Close()
			runCtx, stopTerminal := context.WithCancel(ctx)
			defer stopTerminal()
			model := tui.NewChatShell(owner, tui.PickerConfig{Family: domain.ProviderOpenAI, Wire: "responses", Model: "gpt-test", CWD: cwd}, chat)
			done := make(chan Outcome, 1)
			go func() {
				done <- runPickerTerminal(runCtx, stopTerminal, Options{Input: input, Output: io.Discard}, owner, model)
			}()
			defer func() {
				stopTerminal()
				_ = owner.Wait()
			}()
			go func() { _, _ = io.WriteString(user, scenario.command+"\r") }()
			select {
			case allowed := <-admitted:
				if !allowed {
					t.Fatal("healthy branch failed to enter publication")
				}
			case <-ctx.Done():
				t.Fatal("terminal did not submit branch")
			}
			stopTerminal()
			select {
			case outcome := <-done:
				notice := outcome.CreationNotice.Message()
				if outcome.ExitCode() != 130 || outcome.Report != ReportComplete || !strings.Contains(notice, scenario.message+string(target)) {
					t.Fatalf("terminal cancellation omitted its branch result: %#v, %q", outcome, notice)
				}
				withFailure := interactiveCleanupOutcome(outcome, errors.New("injected cleanup failure"))
				if withFailure.ExitCode() != 1 || withFailure.CreationNotice.Message() != notice {
					t.Fatalf("environment cleanup lost the branch result: %#v", withFailure)
				}
			case <-ctx.Done():
				t.Fatal("terminal failed to release the branch owner")
			}
		})
	}
}

func TestFreshPublicationSurvivesMismatchedCandidate(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	source, _, _ := startBranchGateSource(t, ctx)
	owner := newPickerOwner(nil, nil)
	owner.initial = source
	id, err := session.GenerateRootIdentity()
	if err != nil {
		t.Fatal(err)
	}
	candidate := &pickerJournal{}
	owner.create = func(_, _ context.Context, r tui.PickerRequest, _ *chatResources, selection creationSelection, admit creationAdmission) pickerExecution {
		if r.ID == 2 {
			return pickerExecution{result: tui.PickerResult{Request: r, Error: "retry refused"}}
		}
		wrong := session.Identity{SessionID: source.identity.SessionID, ThreadID: id.ThreadID}
		other := *selection.target
		if admit(wrong, selection.target) || admit(id, &other) || !admit(id, selection.target) || admit(id, selection.target) {
			t.Error("incorrect admission binding")
		}
		return pickerExecution{publication: session.Published, result: tui.PickerResult{Request: r},
			resources: &chatResources{writer: candidate, identity: wrong, sharedRoots: true}}
	}
	owner.Start(ctx)
	defer func() {
		owner.Stop()
		if err := owner.Wait(); err != nil {
			t.Error(err)
		}
	}()
	request := tui.PickerRequest{ID: 1, Operation: tui.PickerFresh, Source: source.identity.ThreadID}
	submitPickerRequest(t, owner, request)
	result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled)
	if result.CreatedSessionID != id.SessionID || result.CreatedThreadID != id.ThreadID || result.CreationPublication != tui.CreationPublished || owner.Accept(1) || candidate.closes.Load() != 1 {
		t.Fatal("candidate mismatch lost the publication or leaked resources")
	}
	// 失败回执在途时按下 Esc，不得二次结算或抢占下一次请求。
	owner.CancelResume(request)
	request.ID++
	submitPickerRequest(t, owner, request)
	retry := awaitPickerStage(t, ctx, owner, tui.PickerCancelled)
	if retry.Request != request || retry.CreatedThreadID != "" || retry.Error != "retry refused" {
		t.Fatal("late cancellation or previous publication leaked into the retry")
	}
	confirmTitle(t, ctx, source.session, "resume-source", "Still active")
}

func replacePickerBinding(t *testing.T, original []byte, cwd, model string, service domain.ServiceID) []byte {
	t.Helper()
	first, rest, _ := bytes.Cut(original, []byte("\n"))
	record, err := session.DecodeRecord(first)
	requireNoError(t, err)
	metadata, err := session.DecodeSessionMetaPayload(record)
	requireNoError(t, err)
	metadata.CreationCWD, metadata.Model, metadata.ServiceID = cwd, model, service
	draft, err := session.NewSessionMetaDraft(metadata)
	requireNoError(t, err)
	record.Payload = draft.PayloadBytes()
	_, changed, err := session.EncodeRecord(record)
	requireNoError(t, err)
	return append(append(changed, '\n'), rest...)
}

func TestBranchRevalidatesActiveSourceBinding(t *testing.T) {
	ctx := t.Context()
	for _, mode := range []string{"review", "service", "model", "directory"} {
		t.Run(mode, func(t *testing.T) {
			source, _, cwd := startBranchGateSource(t, ctx)
			writer := source.writer.(*session.JournalWriter)
			repo := source.service.repository
			path, err := repo.JournalPath(source.identity.ThreadID)
			requireNoError(t, err)
			original := readPickerJournal(t, path)
			active := rootConfig(source.binding, source.target.Provider.Model, source.creationCWD)
			replacement := active
			switch mode {
			case "directory":
				replacement.CreationCWD = cwd[:len(cwd)-1] + "X"
			case "model":
				replacement.Model = strings.ToUpper(active.Model)
			default:
				replacement.ServiceID = (config.Provider{BaseURL: "https://changed.invalid"}).ServiceID()
			}
			changed := replacePickerBinding(t, original, replacement.CreationCWD, replacement.Model, replacement.ServiceID)
			if len(original) != len(changed) || bytes.Equal(original, changed) {
				t.Fatal("expected a same-length binding change")
			}
			if mode == "review" {
				_, _, err = source.branchSnapshot(ctx, filepath.Join(cwd, "other"), (*session.JournalWriter).ReadTransferSnapshot)
				if !errors.Is(err, errResumeDirectory) || writer.Poisoned() {
					t.Fatal("cross-directory rejection disabled source", err)
				}
			}
			writeAppTestFile(t, path, changed, 0600)
			if mode == "review" {
				_, _, err = source.branchSnapshot(ctx, cwd, (*session.JournalWriter).ReadTransferSnapshot)
			} else {
				target, idErr := domain.GenerateThreadID()
				requireNoError(t, idErr)
				_, _, err = repo.PrepareBranch(ctx, writer, target, "", active)
			}
			if !session.IsBranchSourceUnsafe(err) || !writer.Poisoned() || !bytes.Equal(readPickerJournal(t, path), changed) {
				t.Fatal("changed active source binding did not stop writes", err)
			}
		})
	}
}

func TestContinueRevalidatesSelectedWorkspaceBeforeRepair(t *testing.T) {
	ctx := context.Background()
	paths, cwd, cfg := pickerFixture(t)
	target := newPickerFixtureThread(t, ctx, paths, cwd, cfg)
	repo, err := session.NewRepository(paths.sessionRoot)
	requireNoError(t, err)
	path, err := repo.JournalPath(target)
	requireNoError(t, err)
	original := readPickerJournal(t, path)
	for _, mismatch := range []string{"directory", "service"} {
		t.Run(mismatch, func(t *testing.T) {
			directory, service := cwd, cfg.Provider.ServiceID()
			if mismatch == "directory" {
				directory = filepath.Join(cwd, "different")
			} else {
				service = (config.Provider{BaseURL: "https://changed.invalid"}).ServiceID()
			}
			replacement := append(replacePickerBinding(t, original, directory, cfg.Provider.Model, service), '{')
			env := &chatEnvironment{}
			owner := newPickerOwner(newPickerOperations(paths, cwd, nil, env), &cfg)
			owner.Start(t.Context())
			defer func() { owner.Stop(); requireNoError(t, owner.Wait()); requireNoError(t, env.close()) }()
			request := selectStartupFixture(t, owner, target)
			resources, err := openChatResourcesWithHooks(ctx, ctx, headless.ModeInteractive, &cfg, paths, "", true, cwd, chatResourceHooks{
				afterContinueSelection: func(selected domain.ThreadID) {
					if selected != target {
						t.Fatalf("continue selected %s instead of %s", selected, target)
					}
					writeAppTestFile(t, path, replacement, 0600)
				},
			})
			if resources != nil {
				_ = resources.close(ctx)
				t.Fatal("continue resumed a journal whose binding changed after selection")
			}
			if fault.Project(err).Code != fault.CodeSessionIncompatible || !bytes.Equal(readPickerJournal(t, path), replacement) {
				t.Fatalf("continue repaired changed journal or lost mismatch: %v", err)
			}
			submitPickerRequest(t, owner, request)
			rejected := awaitPickerStage(t, t.Context(), owner, tui.PickerCompleted)
			if mismatch == "directory" && rejected.Error != "Session directory changed. Refresh and select again." ||
				mismatch == "service" && !strings.Contains(rejected.Error, string(fault.CodeSessionIncompatible)) ||
				!bytes.Equal(readPickerJournal(t, path), replacement) {
				t.Fatal("startup picker repaired a changed journal", rejected.Error)
			}
			// 拒绝未产生副作用，原选择仍可重试。
			writeAppTestFile(t, path, original, 0600)
			request.ID++
			submitPickerRequest(t, owner, request)
			awaitPickerStage(t, t.Context(), owner, tui.PickerPrepared)
		})
	}
}

func TestBranchInvalidProviderEvidenceClosesSourceWritesBeforePublication(t *testing.T) {
	ctx := context.Background()
	fixture := readAppTestFile(t, "../session/testdata/current/question_openai_complete.jsonl")
	invalid := corruptThinkingFact(t, fixture,
		`"reasoning_output":{"state":"unknown"}`, `"reasoning_output":{"state":"known","value":0}`)
	root, path, thread := installPreviewFixture(t, invalid)
	service, err := openSessionService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer service.close()
	lease, err := service.repository.Open(ctx, thread)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := session.NewLoader().Load(ctx, lease)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	source, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	defer source.Close(ctx)
	instance, err := openai.New(openai.Config{BaseURL: "https://example.invalid", Model: "gpt-test", APIKey: secret.New("fixture-key")})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	target, err := domain.GenerateThreadID()
	if err != nil {
		t.Fatal(err)
	}
	binding := testSessionProvider(instance, "responses")
	creation := &journalCreation{
		branchSource: source, origin: currentBranch(rootConfig(binding, "gpt-test", "/fixture/project")),
		target: session.Identity{SessionID: loaded.Identity.SessionID, ThreadID: target},
		admit: func(session.Identity) bool {
			t.Error("invalid provider evidence reached publication")
			return false
		},
	}
	replay := service.plan
	service.plan = expireReplay
	_, err = service.createStaged(ctx, binding, "gpt-test", "", creation, func(context.Context) error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) || source.Poisoned() || session.IsBranchSourceUnsafe(err) {
		t.Fatal("branch timeout poisoned source", err)
	}
	service.plan = replay
	_, err = service.createStaged(ctx, binding, "gpt-test", "", creation, func(context.Context) error { return nil })
	if !session.IsBranchSourceUnsafe(err) || !source.Poisoned() || !bytes.Equal(readPickerJournal(t, path), invalid) {
		t.Fatalf("branch did not preserve bytes and stop the corrupt source: %v", err)
	}
}
