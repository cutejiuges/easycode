package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/provider"
	"easycode/internal/provider/openai"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func clearProviderEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{"EASYCODE_PROVIDER", "EASYCODE_BASE_URL", "EASYCODE_API_KEY", "EASYCODE_MODEL"} {
		t.Setenv(name, "")
	}
}

func TestChatResourcesShutdownTimeoutEscalatesAndClosesDependencies(t *testing.T) {
	t.Parallel()
	streamStarted := make(chan struct{})
	release := make(chan struct{})
	conversation := &orderedConversation{release: release, started: streamStarted}
	journal := &orderedManagedJournal{}
	runtimeInstance := orderedAppRuntime(t, journal, conversation)
	chat := chatRuntime.NewChatSession(runtimeInstance)
	if err := chat.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = chat.Shutdown(context.Background()) })
	events, err := chat.Submit(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	<-events
	<-streamStarted
	var releaseOnce sync.Once
	providerResource := &orderedProviderResource{
		Provider: fixtureProvider(t),
		force:    func() { releaseOnce.Do(func() { close(release) }) },
	}
	resources := &chatResources{provider: providerResource, writer: journal, session: chat}
	var mcpClosed atomic.Int32
	resources.closeMCP = func() error { mcpClosed.Add(1); return nil }
	type lifetimeKey struct{}
	parent, stop := context.WithTimeout(context.WithValue(t.Context(), lifetimeKey{}, 42), time.Minute)
	defer stop()
	operations := resources.startOperations(parent)
	entered, releaseCall := make(chan struct{}), make(chan struct{})
	callDone := make(chan error, 1)
	go func() {
		callDone <- operations.RunOperation(func(ctx context.Context, _ context.CancelFunc) {
			if _, ok := ctx.Deadline(); !ok || ctx.Value(lifetimeKey{}) != 42 {
				t.Error("lost lifetime")
			}
			close(entered)
			<-ctx.Done()
			<-releaseCall
		})
	}()
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	closeDone := make(chan error, 1)
	go func() { closeDone <- resources.close(ctx) }()
	cancel()
	<-chat.Done()
	if mcpClosed.Load() != 0 || journal.closeCalls.Load() != 0 {
		t.Error("released writer during live call")
	}
	close(releaseCall)
	if err := <-callDone; err != nil {
		t.Error(err)
	}
	if err := <-closeDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("close timeout error = %v", err)
	}
	if mcpClosed.Load() != 1 || journal.closeCalls.Load() != 1 || providerResource.closeCalls.Load() != 1 {
		t.Fatalf("dependencies not closed after escalation: journal=%d provider=%d", journal.closeCalls.Load(), providerResource.closeCalls.Load())
	}
	for range events {
	}
}

func TestStreamEscalationClosesProviderBeforeLoopAndJournal(t *testing.T) {
	for _, mode := range []string{"parent", "shutdown", "broken single output"} {
		t.Run(mode, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			closing, finish := make(chan struct{}), make(chan struct{})
			providerErr := errors.New("provider close failed")
			provider := &orderedProviderResource{Provider: fixtureProvider(t), closeErr: providerErr, force: func() {
				close(closing)
				<-finish
				close(release)
			}}
			finalErr := errors.New("final journal failure")
			journal := &orderedManagedJournal{closeErr: finalErr, writing: make(chan struct{}), persist: make(chan struct{})}
			chat := orderedAppRuntime(t, journal, &orderedConversation{started: started, release: release})
			r := &chatResources{provider: provider, writer: journal, runtime: chat, identity: session.Identity{
				SessionID: runtimeSessionIDForApp, ThreadID: runtimeThreadIDForApp,
			}}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result := make(chan Outcome, 1)
			output := &appWriteCloser{}
			if mode == "broken single output" {
				r.session = chatRuntime.NewChatSession(chat)
				go func() {
					result <- runSingle(ctx, Options{Mode: headless.ModeJSON, Prompt: "hello", Output: &failStartedOutput{started: started}}, r, 0)
				}()
			} else {
				input, writer := io.Pipe()
				defer writer.Close()
				go func() { result <- runStreamJSON(ctx, Options{Input: input, Output: output}, r, 0) }()
				_, err := io.WriteString(writer, `{"version":1,"type":"input.submit","request_id":"one","text":"hello"}`+"\n")
				requireNoError(t, err)
				<-started
				if mode == "parent" {
					cancel()
				} else {
					_, err = io.WriteString(writer, `{"version":1,"type":"session.shutdown","request_id":"end"}`+"\n")
					requireNoError(t, err)
				}
			}
			select {
			case <-closing:
			case <-time.After(3 * time.Second):
				t.Fatal("no escalation while runner blocked")
			}
			other := make(chan error, 1)
			go func() { other <- r.close(context.Background()) }()
			if journal.closeCalls.Load() != 0 || mode != "parent" && ctx.Err() != nil {
				t.Fatal("lost journal ownership or relied on parent cancellation")
			}
			close(finish)
			select {
			case <-journal.writing:
			case <-time.After(3 * time.Second):
				t.Fatal("missing failure terminal")
			}
			select {
			case <-other:
				t.Fatal("released journal before final write")
			default:
			}
			close(journal.persist)
			out := <-result
			err := <-other
			if out.Class != ExitRuntimeFailure || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, finalErr) || !errors.Is(err, providerErr) || err != r.close(context.Background()) ||
				provider.closeCalls.Load() != 1 || journal.closeCalls.Load() != 1 {
				t.Fatalf("shutdown: %#v, %v", out, err)
			}
			if mode == "broken single output" && out.Report != ReportOutputUnavailable || mode == "shutdown" && strings.Count(output.String(), `"type":"control.response"`) != 2 {
				t.Fatalf("lost delivery state: %#v %s", out, output)
			}
		})
	}
}

func TestHeadlessFailureSurvivesCleanupCancellation(t *testing.T) {
	journal := &orderedManagedJournal{closeErr: context.Canceled}
	r := &chatResources{writer: journal}
	out := r.startupFailed(fault.New(fault.CodeInvalidConfiguration, "installation failed"))
	if out.Failure.Code != fault.CodeInvalidConfiguration || out.Report != ReportPending || !errors.Is(r.closeErr, context.Canceled) {
		t.Fatalf("startup cause or cleanup lost: %#v, %v", out, r.closeErr)
	}
	failure := fault.Summary{Code: fault.CodeProviderRequest, Message: "provider request failed"}
	completed := outcomeFromHeadless(headless.ModeJSON, headless.Result{Completed: true}, r.closeErr)
	if completed.Report != ReportDiagnosticOnly || completed.ExitCode() != 1 {
		t.Fatalf("completed output reopened on cleanup: %#v", completed)
	}
	reported := outcomeFromHeadless(headless.ModeJSON, headless.Result{Reported: true, Failure: failure}, r.closeErr)
	if reported.Report != ReportComplete || reported.Failure != failure || reported.ExitCode() != 1 {
		t.Fatalf("reported failure replaced: %#v", reported)
	}
}

type failedCloseInput struct{ io.Reader }

func (failedCloseInput) Close() error { return errors.New("private detail") }

func TestStreamCleanupPreservesDeliveryOnInputCloseFailure(t *testing.T) {
	for _, input := range []string{"", "{malformed}\n"} {
		journal := &orderedManagedJournal{}
		r := &chatResources{writer: journal, runtime: orderedAppRuntime(t, journal, &orderedConversation{}),
			identity: session.Identity{SessionID: runtimeSessionIDForApp, ThreadID: runtimeThreadIDForApp}}
		output := &appWriteCloser{}
		out := runStreamJSON(context.Background(), Options{
			Input: failedCloseInput{strings.NewReader(input)}, Output: output,
		}, r, shutdownTimeout)
		if out.Class != ExitRuntimeFailure || r.closeErr == nil || strings.Contains(r.closeErr.Error(), "private") {
			t.Fatalf("unsafe or missing cleanup failure: %#v, %v", out, r.closeErr)
		}
		frames := strings.Count(output.String(), `"type":"error"`)
		if input == "" && (out.Report != ReportPending || frames != 0) ||
			input != "" && (out.Report != ReportComplete || frames != 1 || out.Failure.Code != fault.CodeStreamProtocol) {
			t.Fatalf("delivery changed: %#v, frames=%d", out, frames)
		}
	}
}

type failStartedOutput struct {
	started <-chan struct{}
}

func (output *failStartedOutput) Write(data []byte) (int, error) {
	if strings.Contains(string(data), "turn.started") {
		<-output.started
		return 0, io.ErrClosedPipe
	}
	return len(data), nil
}

const (
	runtimeSessionIDForApp = domain.SessionID("00000000-0020-7000-8000-000000000020")
	runtimeThreadIDForApp  = domain.ThreadID("00000000-0021-7000-8000-000000000021")
	runtimeTurnIDForApp    = domain.TurnID("00000000-0022-7000-8000-000000000022")
)

type orderedManagedJournal struct {
	onAppend         func(context.Context, session.EventKind)
	writing, persist chan struct{}
	closeErr         error
	closeCalls       atomic.Int32
}

func (journal *orderedManagedJournal) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	if journal.onAppend != nil {
		journal.onAppend(ctx, drafts[0].EventKind())
	}
	if journal.writing != nil && drafts[0].EventKind() == session.EventTurnFailed {
		close(journal.writing)
		<-journal.persist
	}
	return make([]session.Record, len(drafts)), nil
}

func (*orderedManagedJournal) Poisoned() bool { return false }

func (journal *orderedManagedJournal) Close(context.Context) error {
	journal.closeCalls.Add(1)
	return journal.closeErr
}

type orderedConversation struct {
	*openai.Conversation
	add     func(string)
	release <-chan struct{}
	started chan<- struct{}
}

func bindOrderedConversation(t *testing.T, c *orderedConversation) chatRuntime.BoundConversation {
	t.Helper()
	raw, err := fixtureProvider(t).NewConversation(runtimeThreadIDForApp)
	if err != nil {
		t.Fatal(err)
	}
	c.Conversation = raw.(*openai.Conversation)
	bound, err := chatRuntime.BindConversation(c, domain.DefaultCachePolicy(), contextplan.AutoCompactionPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	return bound
}

func (conversation *orderedConversation) Stream(ctx context.Context, _ provider.TurnInput) (provider.StreamEvents, error) {
	if conversation.add != nil {
		conversation.add("provider:stream")
	}
	if conversation.started != nil {
		close(conversation.started)
	}
	stream := make(chan provider.StreamEvent, 1)
	go func() {
		<-ctx.Done()
		if conversation.release != nil {
			<-conversation.release
		}
		event, err := provider.NewCancelledStreamEvent(context.Canceled)
		if err == nil {
			stream <- event
		}
		close(stream)
	}()
	return func(yield func(provider.StreamEvent) bool) {
		for event := range stream {
			if !yield(event) {
				return
			}
		}
	}, nil
}

type orderedProviderResource struct {
	*openai.Provider
	force      func()
	closeErr   error
	closeCalls atomic.Int32
}

func (resource *orderedProviderResource) Close() error {
	resource.closeCalls.Add(1)
	if resource.force != nil {
		resource.force()
	}
	return resource.closeErr
}

func mustIdleAppRuntime(t *testing.T, journal chatRuntime.Journal) *chatRuntime.Runtime {
	t.Helper()
	return orderedAppRuntime(t, journal, &orderedConversation{})
}

func orderedAppRuntime(t *testing.T, journal chatRuntime.Journal, conversation *orderedConversation) *chatRuntime.Runtime {
	t.Helper()
	runtimeInstance, err := chatRuntime.New(bindOrderedConversation(t, conversation), chatRuntime.Config{
		SessionID: runtimeSessionIDForApp, ThreadID: runtimeThreadIDForApp, Journal: journal,
		ProviderWire:        domain.ProviderOpenAI.Wire(),
		InitialTaskProgress: domain.NewNoTaskProgress(),
		GenerateTurnID:      func() (domain.TurnID, error) { return runtimeTurnIDForApp, nil },
		ContextProfile:      mustAppContextProfile(t), ProjectInstructions: mustEmptyAppProjectInstructions(t),
		ToolBinding:    mustAppToolBinding(t),
		ContextBudget:  contextplan.DisabledBudget(),
		ContextPlanner: contextplan.NewPlanner(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return runtimeInstance
}

func mustAppContextProfile(t *testing.T) contextplan.ProviderProfile {
	t.Helper()
	profile, err := contextplan.NewProviderProfile(domain.ProviderOpenAI, "gpt-test")
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

type appReadExecutor struct{}

func (appReadExecutor) Execute(context.Context, tool.ReadInvocation) tool.ReadExecution {
	return tool.ReadExecution{}
}

type appGlobExecutor struct{}

func (appGlobExecutor) Execute(context.Context, tool.GlobInvocation, tool.TextOutputCapture) tool.SearchExecution {
	return tool.SearchExecution{}
}

type appGrepExecutor struct{}

func (appGrepExecutor) Execute(context.Context, tool.GrepInvocation, tool.TextOutputCapture) tool.SearchExecution {
	return tool.SearchExecution{}
}

func mustAppToolCatalog(t *testing.T) tool.CatalogSnapshot {
	t.Helper()
	return mustAppToolBinding(t).Catalog()
}

func mustAppToolBinding(t *testing.T) tool.Binding {
	t.Helper()
	binding, err := tool.NewBinding(tool.Components{
		Read:         appReadExecutor{},
		Glob:         appGlobExecutor{},
		Grep:         appGrepExecutor{},
		PreparePatch: catalogPatchPreparer{},
		Patch:        catalogPatchExecutor{},
		PrepareWrite: catalogWritePreparer{},
		Write:        catalogWriteExecutor{},
		PrepareExec:  catalogExecFixture{},
		Exec:         catalogExecFixture{},
		Policy:       tool.NewApprovalPolicy(),
		ReadArtifact: catalogArtifactExecutor{},
		Skill:        catalogSkillExecutor{},
		Question:     catalogQuestionFixture{},
		Task:         catalogTaskFixture{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return binding
}

func mustEmptyAppProjectInstructions(t *testing.T) domain.ProjectInstructionsSnapshot {
	t.Helper()
	snapshot, err := domain.NewEmptyProjectInstructionsSnapshot(32 << 10)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func writeAppConfig(t *testing.T, directory string, family domain.ProviderFamily, baseURL string) string {
	t.Helper()
	path := filepath.Join(directory, "config.json")
	writeAppConfigAt(t, path, family, baseURL)
	return path
}

func writeAppConfigAt(t *testing.T, path string, family domain.ProviderFamily, baseURL string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create configuration directory: %v", err)
	}
	model := "gpt-test"
	if family == domain.ProviderAnthropic {
		model = "claude-test"
	}
	content := `{"provider":"` + string(family) + `","base_url":"` + baseURL + `","api_key":"file-secret","model":"` + model + `"}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write configuration: %v", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatalf("chmod configuration: %v", err)
	}
}

// catalogPatchPreparer 只用于验证目录装配，测试不会通过它访问文件系统。
type catalogPatchPreparer struct{}

func (catalogPatchPreparer) Prepare(context.Context, tool.PatchInvocation) (tool.PatchCandidate, error) {
	return tool.PatchCandidate{}, nil
}

type catalogPatchExecutor struct{}

func (catalogPatchExecutor) Execute(context.Context, tool.PatchCandidate) tool.InvocationResult {
	return tool.InvocationResult{}
}

// catalogWritePreparer 只用于验证目录装配，测试不会通过它访问文件系统。
type catalogWritePreparer struct{}

func (catalogWritePreparer) Prepare(context.Context, tool.WriteInvocation, tool.ReadObservation) (tool.WriteCandidate, error) {
	return tool.WriteCandidate{}, nil
}

type catalogWriteExecutor struct{}

func (catalogWriteExecutor) Execute(context.Context, tool.WriteCandidate) tool.InvocationResult {
	return tool.InvocationResult{}
}

func openChatResources(
	ctx context.Context,
	applicationConfig config.Config,
	dataRoot string,
	resumeThreadID string,
	creationCWD string,
) (*chatResources, error) {
	return openChatResourcesWithSelection(
		ctx, applicationConfig, dataPaths{sessionRoot: dataRoot}, resumeThreadID, false, creationCWD,
	)
}

func openChatResourcesWithSelection(
	ctx context.Context,
	applicationConfig config.Config,
	paths dataPaths,
	resumeThreadID string,
	continueSession bool,
	creationCWD string,
) (*chatResources, error) {
	return openChatResourcesWithHooks(
		ctx, ctx, headless.ModeInteractive, &applicationConfig, paths, resumeThreadID, continueSession, creationCWD, chatResourceHooks{},
	)
}

func openSessionService(dataRoot string) (*sessionService, error) {
	repository, err := session.OpenOrCreateRepository(dataRoot)
	if err != nil {
		return nil, err
	}
	return newSessionService(repository), nil
}

// 只有测试中独立打开的服务直接持有仓库。
func (service *sessionService) close() error {
	if service == nil || service.repository == nil {
		return nil
	}
	return service.repository.Close()
}
