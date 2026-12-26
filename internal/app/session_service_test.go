package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/provider/openai"
	"easycode/internal/secret"
	"easycode/internal/session"
)

type fakeProviderFactory struct {
	*openai.Provider
	restoreErr     error
	omitProjection bool
	newCalls       atomic.Int32
	restoreCalls   atomic.Int32
	networkCalls   atomic.Int32
	restored       []provider.NativeCommitEnvelope
}

func fixtureServiceID() domain.ServiceID {
	return (config.Provider{BaseURL: "https://example.invalid"}).ServiceID()
}

func testSessionProvider(factory provider.Factory, wire string) sessionProvider {
	binding, _ := bindProvider(factory.Family())
	binding.wire = wire
	return binding.bindSession(factory, config.ProviderSettings{}, fixtureServiceID())
}

func fixtureProvider(t *testing.T) *openai.Provider {
	t.Helper()
	instance, err := openai.New(openai.Config{BaseURL: "https://example.invalid", Model: "gpt-test", APIKey: secret.New("fixture-key")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = instance.Close() })
	return instance
}

func (factory *fakeProviderFactory) localConversation(thread domain.ThreadID) (provider.Conversation, error) {
	c, err := factory.Provider.NewConversation(thread)
	if err != nil {
		return nil, err
	}
	base := &fakeAppConversation{c.(onlineChat), &factory.networkCalls}
	if factory.omitProjection {
		return base, nil
	}
	return struct {
		*fakeAppConversation
		provider.TranscriptProjector
	}{base, c.(provider.TranscriptProjector)}, nil
}

func (factory *fakeProviderFactory) NewConversation(threadID domain.ThreadID) (provider.Conversation, error) {
	factory.newCalls.Add(1)
	return factory.localConversation(threadID)
}

func (factory *fakeProviderFactory) RestoreConversation(_ context.Context, threadID domain.ThreadID, commits []provider.RestoreRecord) (provider.Conversation, provider.CheckpointReader, error) {
	factory.restoreCalls.Add(1)
	if factory.restoreErr != nil {
		return nil, nil, factory.restoreErr
	}
	factory.restored = make([]provider.NativeCommitEnvelope, len(commits))
	for index, commit := range commits {
		cloned, err := commit.Envelope()
		if err != nil {
			return nil, nil, err
		}
		factory.restored[index] = cloned
	}
	c, err := factory.localConversation(threadID)
	return c, nil, err
}

type onlineChat interface {
	provider.Conversation
	provider.UserInputEncoder
	provider.UserInputPreparer
	provider.ToolResultPreparer
}

type fakeAppConversation struct {
	onlineChat
	networkCalls *atomic.Int32
}

func (conversation *fakeAppConversation) Stream(context.Context, provider.TurnInput) (provider.StreamEvents, error) {
	conversation.networkCalls.Add(1)
	return nil, errors.New("unexpected network call")
}

func TestMissingProjectionPreventsPublication(t *testing.T) {
	s := newTestSessionService(t)
	defer s.close()
	f := &fakeProviderFactory{Provider: fixtureProvider(t), omitProjection: true}
	b := testSessionProvider(f, "responses")
	cwd := t.TempDir()
	if _, err := s.create(t.Context(), b, "gpt-test", cwd); err == nil || fault.Project(err).Code != fault.CodeInvalidConfiguration {
		t.Fatal(err)
	}
	id, err := session.GenerateRootIdentity()
	if err != nil {
		t.Fatal(err)
	}
	creation := &journalCreation{target: id, admit: func(session.Identity) bool { t.Fatal("unexpected publication"); return false }}
	if _, err := s.createStaged(t.Context(), b, "gpt-test", cwd, creation, func(context.Context) error { t.Fatal("unexpected environment check"); return nil }); err == nil || fault.Project(err).Code != fault.CodeInvalidConfiguration {
		t.Fatal(err)
	}
	journals, err := s.repository.EnumerateJournals(t.Context())
	if err != nil || len(journals) != 0 || f.newCalls.Load() != 2 || f.networkCalls.Load() != 0 {
		t.Fatal("invalid admission created a journal or contacted the provider", err)
	}
}

func TestSessionServiceOwnershipFailuresReleaseTheCurrentOwner(t *testing.T) {
	check := func(t *testing.T, service *sessionService, identity session.Identity, factory *fakeProviderFactory, want fault.Code, restores int32) {
		t.Helper()
		binding, err := bindProvider(factory.Family())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.resume(t.Context(), binding.bindSession(factory, config.ProviderSettings{}, fixtureServiceID()), "gpt-test", identity.ThreadID); !errors.Is(err, &fault.Error{Code: want}) {
			t.Fatalf("resume error = %v, want %s", err, want)
		}
		if factory.restoreCalls.Load() != restores || factory.networkCalls.Load() != 0 {
			t.Fatalf("provider calls restore/network = %d/%d, want %d/0", factory.restoreCalls.Load(), factory.networkCalls.Load(), restores)
		}
		assertSessionLeaseAvailable(t, service, identity.ThreadID)
	}
	t.Run("replay planner", func(t *testing.T) {
		service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
		defer service.close()
		service.plan = func(context.Context, session.LoadResult) (session.ReplayPlan, error) {
			return session.ReplayPlan{}, errors.New("fixture replay failure")
		}
		factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
		check(t, service, identity, factory, fault.CodeSessionCorruption, 0)
	})

	t.Run("mismatched thread", func(t *testing.T) {
		service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
		defer service.close()
		differentThread, err := domain.GenerateThreadID()
		if err != nil {
			t.Fatal(err)
		}
		planner := session.NewReplayPlanner()
		service.plan = func(ctx context.Context, loaded session.LoadResult) (session.ReplayPlan, error) {
			plan, err := planner.Plan(ctx, loaded)
			plan.Identity.ThreadID = differentThread
			return plan, err
		}
		factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
		check(t, service, identity, factory, fault.CodeSessionIncompatible, 0)
	})

	t.Run("mismatched wire", func(t *testing.T) {
		service, identity := createClosedTestSession(t, domain.ProviderOpenAI, domain.AnthropicMessagesWire, "gpt-test")
		defer service.close()
		factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
		check(t, service, identity, factory, fault.CodeSessionIncompatible, 0)
		if preview, cleanupFailed, err := previewSession(context.Background(), service.repository.RootPath(), identity.ThreadID, defaultPreviewDependencies()); err == nil || err.Error() != "stored history source is unsupported" || cleanupFailed || len(preview.Messages) != 0 {
			t.Fatalf("preview mismatch = %#v, %t, %v", preview, cleanupFailed, err)
		}
		assertSessionLeaseAvailable(t, service, identity.ThreadID)
	})

	t.Run("provider restore", func(t *testing.T) {
		service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
		defer service.close()
		factory := &fakeProviderFactory{
			Provider: fixtureProvider(t), restoreErr: errors.New("fixture restore failure"),
		}
		check(t, service, identity, factory, fault.CodeSessionCorruption, 1)
	})

	t.Run("writer start", func(t *testing.T) {
		service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
		defer service.close()
		service.start = func(*session.JournalLease, session.Identity, uint64) (journalStartResult, error) {
			return journalStartResult{}, errors.New("fixture writer start failure")
		}
		factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
		check(t, service, identity, factory, fault.CodeSessionWrite, 1)
	})
}

func expireReplay(ctx context.Context, loaded session.LoadResult) (session.ReplayPlan, error) {
	expired, cancel := context.WithDeadline(ctx, time.Time{})
	defer cancel()
	return session.NewReplayPlanner().Plan(expired, loaded)
}

func TestSessionServiceInChatRevalidatesBeforeRepair(t *testing.T) {
	service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
	defer service.close()
	path, durable, torn := installTornSessionTail(t, service, identity)
	_, plan := loadAppPlan(t, service, identity.ThreadID)
	factory := &fakeProviderFactory{Provider: fixtureProvider(t)}

	service.expectedResumeCWD = t.TempDir()
	if _, err := service.resume(context.Background(), testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID); !errors.Is(err, errResumeDirectory) {
		t.Fatalf("wrong directory = %v", err)
	}
	assertSessionLeaseAvailable(t, service, identity.ThreadID)
	assertRecoveryFileBytes(t, path, torn)

	service.expectedResumeCWD = plan.SessionMetadata.CreationCWD
	other := testSessionProvider(factory, "responses")
	other.serviceID = (config.Provider{BaseURL: "https://example.invalid/team-b"}).ServiceID()
	if _, err := service.resume(t.Context(), other, "gpt-test", identity.ThreadID); fault.Project(err).Code != fault.CodeSessionIncompatible {
		t.Fatal("wrong service was not rejected before repair", err)
	}
	assertSessionLeaseAvailable(t, service, identity.ThreadID)
	assertRecoveryFileBytes(t, path, torn)
	if _, err := service.resume(context.Background(), testSessionProvider(factory, "responses"), "other-model", identity.ThreadID); !errors.Is(err, &fault.Error{Code: fault.CodeSessionIncompatible}) || errors.Is(err, errResumeDirectory) {
		t.Fatalf("wrong model = %v", err)
	}
	assertSessionLeaseAvailable(t, service, identity.ThreadID)
	assertRecoveryFileBytes(t, path, torn)
	if factory.restoreCalls.Load() != 0 || factory.networkCalls.Load() != 0 {
		t.Fatal("incompatible recovery ran a Provider")
	}

	replay := service.plan
	service.plan = expireReplay
	if _, err := service.resume(t.Context(), testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, &fault.Error{Code: fault.CodeSessionCorruption}) || factory.restoreCalls.Load() != 0 {
		t.Fatal("replay timeout misclassified", err)
	}
	assertSessionLeaseAvailable(t, service, identity.ThreadID)
	assertRecoveryFileBytes(t, path, torn)
	service.plan = func(ctx context.Context, loaded session.LoadResult) (session.ReplayPlan, error) {
		result, err := replay(ctx, loaded)
		if move := os.Rename(path, path+".moved"); move != nil {
			t.Fatal(move)
		}
		return result, err
	}
	if _, err := service.resume(context.Background(), testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID); !errors.Is(err, &fault.Error{Code: fault.CodeSessionWrite}) {
		t.Fatalf("unconfirmed root = %v", err)
	}
	assertRecoveryFileBytes(t, path+".moved", torn)
	if err := os.Rename(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	service.plan = replay

	// 启动恢复允许使用原有跨目录入口。
	service.expectedResumeCWD = ""
	resumed, err := service.resume(context.Background(), testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if !resumed.repair.Repaired {
		t.Fatal("startup recovery did not repair the validated tail")
	}
	if err := resumed.writer.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertRecoveryFileBytes(t, path, durable)
}

func TestSessionServiceRecoveryRecordsOnlyConfirmedRepair(t *testing.T) {
	service, identity := createClosedTestSession(t, domain.ProviderOpenAI, "responses", "gpt-test")
	defer service.close()
	path, durable, torn := installTornSessionTail(t, service, identity)
	_, plan := loadAppPlan(t, service, identity.ThreadID)
	service.expectedResumeCWD = plan.SessionMetadata.CreationCWD
	factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
	replay, start := service.plan, service.start

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.recovery = &recoveryAttempt{}
	// 回放通过后正式条目消失，不能通过原句柄修复已移走的根日志。
	service.plan = func(ctx context.Context, loaded session.LoadResult) (session.ReplayPlan, error) {
		result, err := replay(ctx, loaded)
		cancel()
		return result, err
	}
	if _, err := service.resume(ctx, testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled before repair = %v", err)
	}
	if service.recovery.committed || service.recovery.uncertain || service.recovery.cleanupErr != nil {
		t.Fatalf("cancelled repair result = %+v", service.recovery)
	}
	assertRecoveryFileBytes(t, path, torn)
	assertSessionLeaseAvailable(t, service, identity.ThreadID)

	repairedCtx, cancelAfterRepair := context.WithCancel(context.Background())
	defer cancelAfterRepair()
	service.recovery = &recoveryAttempt{}
	service.plan = replay
	service.start = func(lease *session.JournalLease, identity session.Identity, seq uint64) (journalStartResult, error) {
		result, err := start(lease, identity, seq)
		cancelAfterRepair()
		return result, err
	}
	if _, err := service.resume(repairedCtx, testSessionProvider(factory, "responses"), "gpt-test", identity.ThreadID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled after repair = %v", err)
	}
	if !service.recovery.committed || service.recovery.uncertain || service.recovery.cleanupErr != nil {
		t.Fatalf("completed repair result = %+v", service.recovery)
	}
	assertRecoveryFileBytes(t, path, durable)
	assertSessionLeaseAvailable(t, service, identity.ThreadID)
}

func installTornSessionTail(t *testing.T, service *sessionService, identity session.Identity) (path string, durable, torn []byte) {
	t.Helper()
	path, err := service.repository.JournalPath(identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	durable, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	torn = append(bytes.Clone(durable), `{"incomplete":`...)
	writeAppTestFile(t, path, torn, 0o600)
	return path, durable, torn
}

func assertRecoveryFileBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	if result, err := os.ReadFile(path); err != nil || !bytes.Equal(result, want) {
		t.Fatalf("%s bytes = %d, want %d, read error = %v", path, len(result), len(want), err)
	}
}

func TestSessionServiceInterruptedCompensationFailureDoesNotBecomeUsable(t *testing.T) {
	t.Parallel()
	testInterruptedWriteFailure(t, errors.New("fixture sync failure"))
}

func TestSessionServiceInterruptedAppendFailureReleasesLease(t *testing.T) {
	testInterruptedWriteFailure(t, errors.New("fixture append failure"))
}

func testInterruptedWriteFailure(t *testing.T, failure error) {
	t.Helper()
	service := newTestSessionService(t)
	defer service.close()
	created, err := service.create(
		context.Background(), testSessionProvider(&fakeProviderFactory{Provider: fixtureProvider(t)}, "responses"), "gpt-test", t.TempDir(),
	)
	if err != nil {
		t.Fatal(err)
	}
	turnID, err := domain.GenerateTurnID()
	if err != nil {
		t.Fatal(err)
	}
	startedDraft, err := session.NewTurnStartedDraft(turnID, string(turnID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := created.writer.AppendBatch(context.Background(), []session.RecordDraft{startedDraft}); err != nil {
		t.Fatal(err)
	}
	if err := created.writer.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	factory := &fakeProviderFactory{Provider: fixtureProvider(t)}
	path, durable, torn := installTornSessionTail(t, service, created.identity)
	other := testSessionProvider(factory, "responses")
	other.serviceID = (config.Provider{BaseURL: "https://example.invalid/other"}).ServiceID()
	if _, err := service.resume(t.Context(), other, "gpt-test", created.identity.ThreadID); fault.Project(err).Code != fault.CodeSessionIncompatible || factory.restoreCalls.Load() != 0 {
		t.Fatal("wrong service reached interrupted turn recovery", err)
	}
	assertRecoveryFileBytes(t, path, torn)
	assertSessionLeaseAvailable(t, service, created.identity.ThreadID)
	// 独立验证原有的补偿写入失败，不能把尾修的成功记到该断言里。
	writeAppTestFile(t, path, durable, 0600)
	assertRecoveryWriteStops(t, service, testSessionProvider(factory, "responses"), "gpt-test", created.identity.ThreadID, session.EventTurnFailed, failure)
	if factory.networkCalls.Load() != 0 {
		t.Fatal("failed recovery contacted the provider")
	}
}

func assertRecoveryWriteStops(t *testing.T, service *sessionService, provider sessionProvider, model string, thread domain.ThreadID, want session.EventKind, failure error) {
	t.Helper()
	candidate := *service
	candidate.recovery = &recoveryAttempt{}
	failing := &failingManagedJournal{appendErr: failure}
	candidate.start = func(*session.JournalLease, session.Identity, uint64) (journalStartResult, error) {
		return journalStartResult{writer: failing}, nil
	}
	failed, err := candidate.resume(t.Context(), provider, model, thread)
	if !errors.Is(err, &fault.Error{Code: fault.CodeSessionWrite}) || !errors.Is(err, failure) || failed.writer != nil || failed.pendingTurn != nil {
		t.Fatalf("failed recovery returned a usable session or lost its cause: %v", err)
	}
	if !candidate.recovery.fatal() || candidate.recovery.committed || failing.appendCalls.Load() != 1 || failing.closeCalls.Load() != 1 || failing.kind != want {
		t.Fatalf("expected only one failed %s append and one close, got %s", want, failing.kind)
	}
	assertSessionLeaseAvailable(t, service, thread)
}

type failingManagedJournal struct {
	kind        session.EventKind
	appendCalls atomic.Int32
	closeCalls  atomic.Int32
	appendErr   error
}

func (journal *failingManagedJournal) AppendBatch(_ context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	journal.appendCalls.Add(1)
	if len(drafts) == 1 {
		journal.kind = drafts[0].EventKind()
	}
	return nil, journal.appendErr
}

func (*failingManagedJournal) Poisoned() bool { return true }

func (journal *failingManagedJournal) Close(context.Context) error {
	journal.closeCalls.Add(1)
	return nil
}

func newTestSessionService(t *testing.T) *sessionService {
	t.Helper()
	return mustOpenSessionService(t, filepath.Join(t.TempDir(), "sessions"))
}

func mustOpenSessionService(t *testing.T, root string) *sessionService {
	t.Helper()
	service, err := openSessionService(root)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func createClosedTestSession(
	t *testing.T,
	family domain.ProviderFamily,
	wire string,
	model string,
) (*sessionService, session.Identity) {
	t.Helper()
	service := newTestSessionService(t)
	identity, err := session.GenerateRootIdentity()
	if err != nil {
		t.Fatal(err)
	}
	writer, _, err := session.CreateRootJournal(t.Context(), service.repository, identity, session.RootJournalConfig{ServiceID: fixtureServiceID(), Provider: family, ProviderWire: wire, Model: model, CreationCWD: t.TempDir(), CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	return service, identity
}

func assertSessionLeaseAvailable(t *testing.T, service *sessionService, threadID domain.ThreadID) {
	t.Helper()
	lease, err := service.repository.Open(context.Background(), threadID)
	if err != nil {
		t.Fatalf("journal lease was not released: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func loadAppPlan(t *testing.T, service *sessionService, threadID domain.ThreadID) (session.LoadResult, session.ReplayPlan) {
	t.Helper()
	lease, err := service.repository.Open(t.Context(), threadID)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := session.NewLoader().Load(t.Context(), lease)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	plan, err := session.NewReplayPlanner().Plan(t.Context(), loaded)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, plan
}
