//go:build darwin || linux

package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

func TestAgentPublicationAndCrashRelease(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fail := true
	repo := openBranchTestRepository(t, securePathHooks{beforeJournalPublish: func(string) { cancel() }, syncJournalDirectory: func(dir *os.File) error {
		if fail {
			return io.ErrShortWrite
		}
		return dir.Sync()
	}})
	h := domain.ContentFingerprint(nil)
	cfg := AgentConfig{Service: testServiceID, Family: domain.ProviderOpenAI, Wire: domain.OpenAIResponsesWire, Model: "fixture", Output: 4096, Instructions: h, Tools: h, Project: h}
	link := domain.AgentLink{Child: testBranchID, Role: domain.Explore, Input: h, Config: cfg.Digest(), Allowance: 1024}
	inv, err := tool.GenerateInvocationID()
	requireNoError(t, err)
	draft, err := NewAgentStartedDraft(testTurnID, inv, link)
	requireNoError(t, err)
	o := AgentOrigin{Root: testThreadID, Parent: tool.ToolCallOrigin{SessionID: testSessionID, ThreadID: testThreadID, TurnID: testTurnID}, Call: "fixture", Invocation: inv, Started: 6, StartedDigest: domain.ContentFingerprint(draft.PayloadBytes()), Link: link, Config: cfg}
	// 目录探测期间取消，未接纳的创建不得遗留目录。
	stopped, stop := context.WithCancel(t.Context())
	defer stop()
	unopened := openBranchTestRepository(t, securePathHooks{beforeAgentMkdir: func(string) { stop() }})
	_, st, publishErr := unopened.PublishAgent(stopped, o, func() { t.Error("ordinary cancellation sealed the batch") })
	if _, statErr := os.Stat(filepath.Join(unopened.rootPath, "subagents")); !errors.Is(statErr, fs.ErrNotExist) || st != NotPublished || !errors.Is(publishErr, context.Canceled) {
		t.Errorf("created after cancellation: %v %v %v", statErr, st, publishErr)
	}

	// 暂存清理发现替换时，通知必须先于原租约释放。
	broken := openBranchTestRepository(t, securePathHooks{})
	var staged string
	broken.root.hooks.afterOpenJournal = func(name string) { staged = filepath.Join(broken.rootPath, name) }
	broken.root.hooks.syncJournalFile = func(*os.File) error {
		requireNoError(t, os.Rename(staged, staged+".moved"))
		requireNoError(t, os.WriteFile(staged, nil, 0o600))
		return io.ErrShortWrite
	}
	held := false
	_, st, publishErr = broken.PublishAgent(ctx, o, func() {
		f, err := os.Open(staged + ".moved")
		requireNoError(t, err)
		defer f.Close()
		held = held || IsJournalBusy(tryLockJournal(f))
	})
	if !held || st != PublicationUncertain || !IsStageCleanupFailure(publishErr) || !errors.Is(publishErr, io.ErrShortWrite) {
		t.Errorf("late cleanup failure: held=%v state=%v err=%v", held, st, publishErr)
	}

	// 创建和取租约之间若失去文件身份，也不能当作已清理的普通启动失败。
	broken.root.hooks.afterOpenJournal = func(name string) {
		staged = filepath.Join(broken.rootPath, name)
		requireNoError(t, os.Link(staged, staged+".alias"))
	}
	broken.root.hooks.syncJournalFile = nil
	notified := false
	_, st, publishErr = broken.PublishAgent(ctx, o, func() { notified = true })
	if !notified || st != PublicationUncertain || !IsStageCleanupFailure(publishErr) {
		t.Errorf("unconfirmed staging cleanup: notified=%v state=%v err=%v", notified, st, publishErr)
	}

	notified = false
	writer, state, err := repo.PublishAgent(ctx, o, func() {
		// 通知到达时尚未释放暂存租约。同一目标必须仍忙。
		other, openErr := repo.OpenAgent(t.Context(), link)
		if other != nil {
			_ = other.Close()
		}
		notified = IsJournalBusy(openErr)
	})
	if !errors.Is(err, io.ErrShortWrite) || state != PublicationUncertain || writer != nil || ctx.Err() == nil || !notified {
		t.Fatalf("wrong publication: %v %v", state, err)
	}
	fail = false
	ctx = t.Context()
	helper := startJournalLeaseHelperForThread(t, filepath.Join(repo.rootPath, "subagents"), link.Child)
	if _, err := repo.OpenAgent(ctx, link); !IsJournalBusy(err) {
		t.Fatal("private journal not held by owner", err)
	}
	helper.kill(t)
	if _, err := repo.Create(ctx, link.Child); !errors.Is(err, fs.ErrExist) {
		t.Fatal("regular namespace claimed child")
	}
	if _, state, err = repo.PublishAgent(ctx, o, func() {}); !errors.Is(err, fs.ErrExist) || state != PublicationUncertain {
		t.Fatal("reused private id", err)
	}
	lease, err := repo.OpenAgent(ctx, link)
	requireNoError(t, err)
	defer lease.Close()
	loaded, err := NewLoader().Load(ctx, lease)
	requireNoError(t, err)
	expected, err := NewAgentOriginDraft(o)
	requireNoError(t, err)
	if loaded.NextSequence != 2 || !bytes.Equal(loaded.Records[0].Payload, expected.PayloadBytes()) {
		t.Fatal("existing origin changed")
	}
	requireNoError(t, repo.ConfirmJournalDurability(ctx, lease))

	// 先让两方都看到缺失，再将创建者挡在父目录同步之前。另一方必须自行同步才能发布。
	var creators, syncs atomic.Int32
	both, release := make(chan struct{}), make(chan struct{})
	concurrent := openBranchTestRepository(t, securePathHooks{
		beforeAgentMkdir: func(name string) {
			if name == "subagents" {
				if creators.Add(1) == 2 {
					close(both)
				}
				<-both
			}
		},
		syncAgentParent: func(parent *os.File) error {
			if syncs.Add(1) == 1 {
				<-release
			}
			return parent.Sync()
		},
	})
	results := make(chan error, 2)
	for range 2 {
		origin := o
		origin.Link.Child, err = domain.GenerateThreadID()
		requireNoError(t, err)
		started, e := NewAgentStartedDraft(testTurnID, inv, origin.Link)
		requireNoError(t, e)
		origin.StartedDigest = domain.ContentFingerprint(started.PayloadBytes())
		go func() {
			w, _, e := concurrent.PublishAgent(ctx, origin, func() {})
			if w != nil {
				e = errors.Join(e, w.Close(ctx))
			}
			results <- e
		}()
	}
	first := <-results
	close(release)
	requireNoError(t, errors.Join(first, <-results))
	if syncs.Load() != 8 {
		t.Fatal("missing private directory sync", syncs.Load())
	}
	concurrent.root.hooks.syncAgentParent = func(*os.File) error { return io.ErrShortWrite }
	if _, st, e := concurrent.PublishAgent(ctx, o, func() {}); st != NotPublished || !errors.Is(e, io.ErrShortWrite) {
		t.Fatal(st, e)
	}
}

func TestPublicationRejectsReplacementAndDoesNotOverwrite(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name          string
		want          Publication
		replaceBefore bool
		replaceAfter  bool
		conflict      bool
	}{
		{name: "date directory replaced before rename", want: NotPublished, replaceBefore: true},
		{name: "date directory replaced after rename", want: PublicationUncertain, replaceAfter: true},
		{name: "existing canonical entry", want: NotPublished, conflict: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var directory string
			moveDirectory := func(string) {
				if err := os.Rename(directory, directory+"-moved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(directory, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			var hooks securePathHooks
			if tc.replaceBefore {
				hooks.beforeJournalPublish = moveDirectory
			} else if tc.replaceAfter {
				hooks.afterJournalRename = moveDirectory
			}
			repo := openBranchTestRepository(t, hooks)
			source := openBranchTestSource(t, repo, readCurrentFixture(t, "root.jsonl"))
			id, err := domain.GenerateThreadID()
			requireNoError(t, err)
			filename, err := repo.JournalPath(id)
			requireNoError(t, err)
			directory = filepath.Dir(filename)
			stage, _, err := repo.PrepareBranch(ctx, source, id, "Route check", branchFixtureBinding())
			requireNoError(t, err)
			t.Cleanup(func() { _ = stage.Close() })
			if tc.conflict {
				if err := os.WriteFile(filename, []byte("existing journal"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := stage.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			if outcome, err := stage.Publish(); err == nil || outcome != tc.want {
				t.Fatalf("publish = %v, %v; want %v", outcome, err, tc.want)
			}
			if lease, err := stage.TakeLease(); err == nil {
				_ = lease.Close()
				t.Fatal("failed or uncertain outcome transferred lease")
			}
			staging := stage.stagingName
			if err := stage.Close(); err != nil {
				t.Fatal(err)
			}
			originalDirectory := directory
			if tc.replaceBefore || tc.replaceAfter {
				originalDirectory += "-moved"
			}
			if _, err := os.Stat(filepath.Join(originalDirectory, staging)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("stage was not cleaned: %v", err)
			}
			if tc.conflict {
				if actual := readBranchTestJournal(t, repo, id); string(actual) != "existing journal" {
					t.Fatalf("conflicting object was modified: %q", actual)
				}
			} else if _, err := os.Stat(filename); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("replacement directory received a target: %v", err)
			}
			if tc.replaceAfter {
				held, err := os.ReadFile(filepath.Join(originalDirectory, filepath.Base(filename)))
				if err != nil || !bytes.HasPrefix(held, readCurrentFixture(t, "root.jsonl")) {
					t.Fatalf("possibly published bytes were deleted or changed: %v", err)
				}
			}
		})
	}
}

func TestBranchDirectorySyncFailureCanBeConfirmedOnExplicitResume(t *testing.T) {
	ctx := context.Background()
	failure := errors.New("fixture directory sync failure")
	fail := true
	repo := openBranchTestRepository(t, securePathHooks{syncJournalDirectory: func(directory *os.File) error {
		if fail {
			return failure
		}
		return directory.Sync()
	}})
	source := openBranchTestSource(t, repo, readCurrentFixture(t, "root.jsonl"))
	stage, _, err := repo.PrepareBranch(ctx, source, testBranchID, "Recoverable branch", branchFixtureBinding())
	requireNoError(t, err)
	t.Cleanup(func() { _ = stage.Close() })
	if err := stage.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if publication, err := stage.Publish(); publication != PublicationUncertain || !errors.Is(err, failure) {
		t.Fatalf("publish = %v, %v", publication, err)
	}
	if err := stage.Close(); err != nil {
		t.Fatal(err)
	}
	before := readBranchTestJournal(t, repo, testBranchID)
	lease, err := repo.Open(ctx, testBranchID)
	requireNoError(t, err)
	defer lease.Close()
	loaded := loadFixtureJournal(t, ctx, lease)
	if err := repo.ConfirmJournalDurability(ctx, lease); !errors.Is(err, failure) {
		t.Fatalf("confirmation incorrectly passed: %v", err)
	}
	if after := readBranchTestJournal(t, repo, testBranchID); !bytes.Equal(after, before) {
		t.Fatal("failed confirmation changed the journal")
	}
	fail = false
	if err := repo.ConfirmJournalDurability(ctx, lease); err != nil {
		t.Fatal(err)
	}
	writer := startBranchTestWriter(t, lease, loaded)
	appendBranchTitle(t, writer, "Confirmed later", 12, testBranchID)
}

func TestFreshRootPublishesOnlyCompleteBatches(t *testing.T) {
	ctx := context.Background()
	repo := openBranchTestRepository(t, securePathHooks{})
	config := RootJournalConfig{Provider: domain.ProviderOpenAI, ProviderWire: "responses", Model: "gpt-test", ServiceID: testServiceID, CreationCWD: t.TempDir()}
	for _, title := range []domain.SessionTitle{"invalid\nname", "", "Visible @title"} {
		id, err := GenerateRootIdentity()
		requireNoError(t, err)
		stage, _, err := repo.PrepareRoot(ctx, id, config, title)
		if lease, openErr := repo.Open(ctx, id.ThreadID); !errors.Is(openErr, fs.ErrNotExist) {
			t.Fatalf("premature publication: %v %v", lease, openErr)
		}
		if title.Validate() != nil && title != "" {
			if err == nil || stage != nil {
				t.Fatal("invalid title left a publishable root")
			}
			continue
		}
		requireNoError(t, err)
		t.Cleanup(func() { _ = stage.Close() })
		requireNoError(t, stage.Sync(ctx))
		state, err := stage.Publish()
		requireNoError(t, err)
		if state != Published {
			t.Fatal(state)
		}
		requireNoError(t, stage.Close())
		lease, err := repo.Open(ctx, id.ThreadID)
		requireNoError(t, err)
		loaded := loadFixtureJournal(t, ctx, lease)
		plan, err := NewReplayPlanner().Plan(t.Context(), loaded)
		requireNoError(t, err)
		next := uint64(3)
		if title != "" {
			next++
		}
		if plan.Identity != id || plan.Title != title || !plan.ThreadMetadata.Root || plan.Branch != nil || plan.NextSequence != next || len(plan.NativeCommits) != 0 || plan.SessionMetadata.CreationCWD != config.CreationCWD {
			t.Fatal("reopened the wrong initial state")
		}
		appendBranchTitle(t, startBranchTestWriter(t, lease, loaded), "Next", next, id.ThreadID)
	}
}

func TestBranchFailedStageSyncDoesNotPublish(t *testing.T) {
	ctx := context.Background()
	failure := errors.New("fixture file sync failure")
	repo := openBranchTestRepository(t, securePathHooks{syncJournalFile: func(*os.File) error { return failure }})
	source := openBranchTestSource(t, repo, readCurrentFixture(t, "root.jsonl"))
	stage, _, err := repo.PrepareBranch(ctx, source, testBranchID, "", branchFixtureBinding())
	requireNoError(t, err)
	t.Cleanup(func() { _ = stage.Close() })
	if err := stage.Sync(ctx); !errors.Is(err, failure) {
		t.Fatalf("stage sync error = %v", err)
	}
	if publication, err := stage.Publish(); publication != NotPublished || err == nil {
		t.Fatalf("unsynced stage publish = %v, %v", publication, err)
	}
	if err := stage.Close(); err != nil {
		t.Fatal(err)
	}
	if lease, err := repo.Open(ctx, testBranchID); !errors.Is(err, fs.ErrNotExist) {
		_ = lease.Close()
		t.Fatalf("failed file sync left canonical branch: %v", err)
	}
}

func TestBranchPrepareReportsUnsafeSourceAndUnconfirmedStageCleanup(t *testing.T) {
	ctx := context.Background()
	content := readCurrentFixture(t, "root.jsonl")
	repo := openBranchTestRepository(t, securePathHooks{})
	lease := installBranchJournal(t, repo, testThreadID, content)
	loaded := loadFixtureJournal(t, ctx, lease)
	file, err := lease.transfer()
	requireNoError(t, err)
	target, err := repo.JournalPath(testBranchID)
	requireNoError(t, err)
	var substituted string
	var stageErr error
	underlying := &branchShortReadFile{File: file, onRead: func() {
		dir := filepath.Dir(target)
		entries, err := os.ReadDir(dir)
		if err != nil {
			stageErr = err
			return
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".journal-stage-") {
				substituted = filepath.Join(dir, entry.Name())
				if err := os.Rename(substituted, substituted+"-moved"); err != nil {
					stageErr = err
					return
				}
				stageErr = os.WriteFile(substituted, []byte("foreign staging entry"), 0o600)
				return
			}
		}
		stageErr = fs.ErrNotExist
	}}
	writer := startOwnedJournalWriter(underlying, loaded.Identity, loaded.NextSequence, loaded.committedBytes, time.Now, journalRequestCapacity, nil)
	defer writer.Close(ctx)
	stage, _, err := repo.PrepareBranch(ctx, writer, testBranchID, "", branchFixtureBinding())
	if stageErr != nil || stage != nil || !IsBranchSourceUnsafe(err) || !IsStageCleanupFailure(err) || !writer.Poisoned() {
		t.Fatalf("prepare distinguishing source and cleanup error: stage=%v, error=%v, injection=%v", stage, err, stageErr)
	}
	if body, err := os.ReadFile(substituted); err != nil || string(body) != "foreign staging entry" {
		t.Fatalf("cleanup changed the substitute: %q, %v", body, err)
	}
	if after := readBranchTestJournal(t, repo, testThreadID); !bytes.Equal(after, content) {
		t.Fatal("branch stage changed source bytes")
	}
}

type branchShortReadFile struct {
	*os.File
	onRead func()
}

func (f *branchShortReadFile) ReadAt([]byte, int64) (int, error) {
	f.onRead()
	return 0, io.EOF
}

func TestSummaryPublicationVerifiesContentOnTheLeasedFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		want Publication
	}{{"before rename", NotPublished}, {"after rename", PublicationUncertain}} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want
			ctx := t.Context()
			var path string
			replace := func(string) {
				original := readSessionFixtureFile(t, path)
				record := decodeFixtureRecord(t, bytes.TrimSpace(original))
				record.Payload = bytes.Replace(record.Payload, []byte("answer-2"), []byte("answer-3"), 1)
				record.Payload = bytes.Replace(record.Payload, []byte(domain.ContentFingerprint([]byte("answer-2"))), []byte(domain.ContentFingerprint([]byte("answer-3"))), 1)
				modified := append(forgeCompactionRecord(t, record), '\n')
				if len(original) != len(modified) || bytes.Equal(original, modified) {
					t.Fatal("replacement was not an equal-size edit")
				}
				requireNoError(t, os.WriteFile(path, modified, 0600))
			}
			var hooks securePathHooks
			if want == NotPublished {
				hooks.beforeJournalPublish = replace
			} else {
				hooks.afterJournalRename = replace
			}
			repo := openBranchTestRepository(t, hooks)
			fork, config := summaryBranchFixture(t)
			lease := installBranchJournal(t, repo, fork.RootThreadID, readCurrentFixture(t, "compaction_completed_openai.jsonl"))
			source := startBranchTestWriter(t, lease, loadFixtureJournal(t, ctx, lease))
			loaded, err := source.ReadTransferSnapshot(ctx)
			requireNoError(t, err)
			fork.Tip, err = replayBoth(t, loaded).TransferTip()
			requireNoError(t, err)
			fork.Origin = SummaryFromCheckpoint
			fork.NativeSummary = bytes.Replace(fork.NativeSummary, []byte("Scope preserved."), []byte("answer-2"), 1)
			fork.SummarySHA256 = domain.ContentFingerprint([]byte("answer-2"))
			stage, _, err := repo.PrepareSummaryFork(ctx, source, testBranchID, config, fork)
			requireNoError(t, err)
			defer stage.Close()
			finalPath, err := repo.JournalPath(testBranchID)
			requireNoError(t, err)
			path = finalPath
			if want == NotPublished {
				path = filepath.Join(filepath.Dir(path), stage.stagingName)
			}
			requireNoError(t, stage.Sync(ctx))
			if outcome, err := stage.Publish(); err == nil || outcome != want || source.Poisoned() {
				t.Fatalf("changed summary publication = %v, %v", outcome, err)
			}
			if _, err := stage.TakeLease(); err == nil {
				t.Fatal("changed summary was activated")
			}
			requireNoError(t, stage.Close())
			if want == NotPublished {
				if _, err := os.Stat(finalPath); !errors.Is(err, fs.ErrNotExist) {
					t.Fatal("unpublished target left a canonical entry", err)
				}
				return
			}
			// 已全部重算的自洽文件可在重新打开后独立通过本地检查，不能由此前授权直接接管。
			saved, err := repo.Open(ctx, testBranchID)
			requireNoError(t, err)
			defer saved.Close()
			reopened := replayBoth(t, loadFixtureJournal(t, ctx, saved))
			if reopened.ImportedSummary.SummarySHA256 != domain.ContentFingerprint([]byte("answer-3")) {
				t.Fatal("uncertain journal was rewritten or deleted")
			}
		})
	}
}
