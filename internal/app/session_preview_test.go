package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tui"
)

func installPreviewFixture(t *testing.T, data []byte) (string, string, domain.ThreadID) {
	t.Helper()
	first, err := session.DecodeRecord(bytes.SplitN(data, []byte{'\n'}, 2)[0])
	requireNoError(t, err)
	root, path := installThreadFixture(t, data, first.ThreadID)
	return root, path, first.ThreadID
}

func installThreadFixture(t *testing.T, data []byte, thread domain.ThreadID) (string, string) {
	t.Helper()
	root := filepath.Join(privateAppTempDir(t), "sessions")
	repo, err := session.OpenOrCreateRepository(root)
	requireNoError(t, err)
	lease, err := repo.Create(context.Background(), thread)
	requireNoError(t, err)
	requireNoError(t, lease.Close())
	path, err := repo.JournalPath(thread)
	requireNoError(t, err)
	requireNoError(t, repo.Close())
	writeAppTestFile(t, path, data, 0600)
	return root, path
}

func TestPreviewDescriptorBoundPathReplacement(t *testing.T) {
	original := readAppTestFile(t, "../session/testdata/current/input_only_openai.jsonl")
	root, path, thread := installPreviewFixture(t, original)
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	writeAppTestFile(t, outside, []byte("private outside"), 0600)
	deps := defaultPreviewDependencies()
	deps.load = func(ctx context.Context, lease *session.JournalLease) (session.LoadResult, error) {
		if err := os.Rename(path, path+".held"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, path); err != nil {
			t.Fatal(err)
		}
		return session.NewLoader().Load(ctx, lease)
	}
	result, _, err := previewSession(context.Background(), root, thread, deps)
	if err == nil {
		for _, entry := range result.Messages {
			if strings.Contains(entry.Message.Text, "private outside") {
				t.Fatal("read replaced symlink")
			}
		}
	}
	untouched, _ := os.ReadFile(outside)
	if string(untouched) != "private outside" {
		t.Fatal("outside file modified")
	}
	held, _ := os.ReadFile(path + ".held")
	if !bytes.Equal(held, original) {
		t.Fatal("held journal modified")
	}
	result, _, err = previewSession(context.Background(), root, thread, defaultPreviewDependencies())
	if err == nil || len(result.Messages) != 0 {
		t.Fatal("symlink journal accepted")
	}
}

func TestPreviewTitleUsesJournalInsteadOfPickerSnapshot(t *testing.T) {
	ctx := context.Background()
	base := readAppTestFile(t, "../session/testdata/current/root.jsonl")
	updates := readAppTestFile(t, "../session/testdata/current/session_title_updates.jsonl")
	cut := bytes.IndexByte(updates, '\n') + 1
	root, path, thread := installPreviewFixture(t, append(append([]byte(nil), base...), updates[:cut]...))
	paths := dataPaths{sessionRoot: root, catalogPath: filepath.Join(filepath.Dir(root), "catalog.json")}
	owner := newPickerOwner(nil, nil)
	owner.cwd = t.TempDir()
	loads := 0
	owner.load = func(ctx context.Context) (catalogSnapshot, error) {
		loads++
		return loadSessionCatalog(ctx, paths, defaultSessionListDependencies())
	}
	var discovery pickerDiscovery
	var request tui.PickerRequest
	list := func(op tui.PickerOperation, all bool) tui.PickerResult {
		t.Helper()
		request = tui.PickerRequest{ID: request.ID + 1, Operation: op, All: all}
		if op == tui.PickerList {
			request.List.SnapshotID = discovery.snapshotID
		}
		var result tui.PickerResult
		discovery, result = owner.discover(ctx, request, discovery)
		if result.Error != "" {
			t.Fatal(result.Error)
		}
		return result
	}
	list(tui.PickerRefresh, false)
	if scoped := list(tui.PickerList, false); scoped.ScopeCount != 0 || len(scoped.Entries) != 0 {
		t.Fatal("current directory included an unrelated named session")
	}
	snapshot := list(tui.PickerList, true)
	if len(snapshot.Entries) != 1 || snapshot.Entries[0].Title != "复核 @src/parser" {
		t.Fatal("initial discovery", snapshot)
	}
	before, _, err := previewSession(ctx, root, thread, defaultPreviewDependencies())
	if err != nil || len(before.Messages) == 0 || before.Title != snapshot.Entries[0].Title {
		t.Fatalf("initial preview = %+v, %v", before, err)
	}
	content := append(append([]byte(nil), base...), updates...)
	writeAppTestFile(t, path, content, 0600)
	after, cleanupFailed, err := previewSession(ctx, root, thread, defaultPreviewDependencies())
	if err != nil || cleanupFailed || after.Title != "解析 👩‍💻" || len(after.Messages) != len(before.Messages) || after.Truncated != before.Truncated {
		t.Fatalf("updated preview = %+v, %v", after, err)
	}
	for i, message := range after.Messages {
		if message.Message.Text != before.Messages[i].Message.Text {
			t.Fatalf("title changed preview content: %+v", message)
		}
	}
	stillStale := list(tui.PickerList, true)
	if loads != 1 || len(stillStale.Entries) != 1 || stillStale.Entries[0].Title != "复核 @src/parser" {
		t.Fatal("preview changed discovery", stillStale)
	}
	list(tui.PickerRefresh, false)
	refreshed := list(tui.PickerList, true)
	if loads != 2 || len(refreshed.Entries) != 1 || refreshed.Entries[0].ThreadID != thread || refreshed.Entries[0].Title != after.Title {
		t.Fatal("refreshed discovery", refreshed)
	}
	// 已经生成预览后，租约关闭过程中发生的取消和关闭错误也必须同时可见。
	requestCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	deps := defaultPreviewDependencies()
	deps.closeLease = func(lease *session.JournalLease) error {
		cancel()
		return errors.Join(lease.Close(), os.ErrClosed)
	}
	rejected, failed, err := previewSession(requestCtx, root, thread, deps)
	if !failed || !errors.Is(err, os.ErrClosed) || !errors.Is(err, context.Canceled) || !reflect.DeepEqual(rejected, tui.SessionPreview{}) {
		t.Error("lost failure at preview publication", err)
	}
	refreshCtx, cancelRefresh := context.WithCancel(t.Context())
	defer cancelRefresh()
	listDeps := defaultSessionListDependencies()
	listDeps.closeRepository = func(repo *session.Repository) error {
		cancelRefresh()
		return errors.Join(repo.Close(), os.ErrClosed)
	}
	failedRefresh, err := loadSessionCatalog(refreshCtx, paths, listDeps)
	if !failedRefresh.cleanupFailed || !errors.Is(err, os.ErrClosed) || !errors.Is(err, context.Canceled) {
		t.Fatal("lost failure at catalog publication", err)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(unchanged, content) {
		t.Fatalf("discovery or preview changed journal: %v", err)
	}
}

// previewValidationBarrier 在真实样本验证成功后阻塞，避免依赖回放和读取的取消检查次数。
type previewValidationBarrier struct {
	provider.CompactionUsageValidator
	samples          provider.SampleUsageValidator
	entered, release chan struct{}
}

func (b *previewValidationBarrier) ValidateSampleUsage(commit provider.NativeCommitEnvelope, usage domain.SampleUsage) error {
	if err := b.samples.ValidateSampleUsage(commit, usage); err != nil {
		return err
	}
	select {
	case <-b.entered:
		return errors.New("unexpected second sample")
	default:
		close(b.entered)
		<-b.release
		return nil
	}
}

func (*previewValidationBarrier) ProjectStoredHistory(context.Context, provider.HistorySource, []provider.RestoreRecord, provider.StoredUsageCheck) (domain.SemanticHistoryView, error) {
	return domain.SemanticHistoryView{}, errors.New("unexpected projection")
}

func TestPreviewCancellationDuringNativeValidationReleasesLease(t *testing.T) {
	for _, fixture := range []string{"question_openai_complete.jsonl", "question_anthropic_complete.jsonl"} {
		t.Run(fixture, func(t *testing.T) {
			data := readAppTestFile(t, "../session/testdata/current/"+fixture)
			root, path, thread := installPreviewFixture(t, data)
			service := mustOpenSessionService(t, root)
			defer service.close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			barrier := &previewValidationBarrier{entered: make(chan struct{}), release: make(chan struct{})}
			deps := defaultPreviewDependencies()
			resolve := deps.history
			deps.history = func(family domain.ProviderFamily, wire string) (provider.StoredHistoryReader, error) {
				reader, err := resolve(family, wire)
				if err != nil {
					return nil, err
				}
				barrier.CompactionUsageValidator, barrier.samples = reader, reader
				return barrier, nil
			}
			type outcome struct {
				preview tui.SessionPreview
				cleanup bool
				err     error
			}
			done := make(chan outcome, 1)
			go func() { p, c, err := previewSession(ctx, root, thread, deps); done <- outcome{p, c, err} }()
			select {
			case <-barrier.entered:
			case first := <-done:
				t.Fatal("preview did not validate a sample", first.err)
			}
			// 释放屏障并等待唯一 worker 后再报告断言。
			lease, busyErr := service.repository.Open(t.Context(), thread)
			if lease != nil {
				_ = lease.Close()
			}
			cancel()
			select {
			case <-done:
				close(barrier.release)
				t.Fatal("cancel abandoned native validator")
			default:
			}
			close(barrier.release)
			result := <-done
			if !session.IsJournalBusy(busyErr) {
				t.Fatal("validation lost exclusive lease", busyErr)
			}
			if !errors.Is(result.err, context.Canceled) || result.cleanup || !reflect.DeepEqual(result.preview, tui.SessionPreview{}) {
				t.Fatal("cancel leaked successful preview", result.err)
			}
			assertSessionLeaseAvailable(t, service, thread)
			if !bytes.Equal(readAppTestFile(t, path), data) {
				t.Fatal("cancel changed journal")
			}
		})
	}
}

func TestPreviewCancellationStopsReplayBeforeCorruptSuffix(t *testing.T) {
	data := readAppTestFile(t, "../session/testdata/current/root.jsonl")
	root, path, thread := installPreviewFixture(t, data)
	service := mustOpenSessionService(t, root)
	defer service.close()
	source, err := service.create(t.Context(), testSessionProvider(&fakeProviderFactory{Provider: fixtureProvider(t)}, "responses"), "gpt-test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.writer.Close(t.Context())
	for _, borrow := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		deps := defaultPreviewDependencies()
		deps.history = func(domain.ProviderFamily, string) (provider.StoredHistoryReader, error) {
			t.Error("resolved history after cancellation")
			return nil, ctx.Err()
		}
		if borrow {
			deps.open = func(string) (*session.Repository, error) { return service.repository, nil }
			deps.closeRepository = keepBorrowedRepository
		} else {
			// 两次清理都实际完成，再注入关闭失败，确认内层错误不会被外层结果覆盖。
			closed := false
			deps.closeLease = func(lease *session.JournalLease) error {
				closed = true
				return errors.Join(lease.Close(), os.ErrClosed)
			}
			deps.closeRepository = func(repo *session.Repository) error {
				if !closed {
					t.Error("repository closed before lease")
				}
				return repo.Close()
			}
		}
		load := deps.load
		deps.load = func(ctx context.Context, lease *session.JournalLease) (session.LoadResult, error) {
			loaded, err := load(ctx, lease)
			if err != nil {
				return loaded, err
			}
			// 只破坏内存中的末批关联。后台回放会先报损坏，外层的取消检查无法掩盖它。
			loaded.Records[len(loaded.Records)-1].ThreadID = ""
			if _, err := session.NewReplayPlanner().Plan(ctx, loaded); err == nil {
				t.Fatal("invalid replay control accepted")
			}
			cancel()
			return loaded, nil
		}
		preview, cleanup, err := previewSession(ctx, root, thread, deps)
		cancel()
		wantFailure := !borrow
		if !errors.Is(err, context.Canceled) || cleanup != wantFailure || errors.Is(err, os.ErrClosed) != wantFailure || !reflect.DeepEqual(preview, tui.SessionPreview{}) {
			t.Fatalf("borrow=%t: %v, cleanup=%t", borrow, err, cleanup)
		}
		assertSessionLeaseAvailable(t, service, thread)
	}
	draft, err := session.NewSessionTitleUpdatedDraft("still writable")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = source.writer.AppendBatch(t.Context(), []session.RecordDraft{draft}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, readAppTestFile(t, path)) {
		t.Fatal("replay changed journal")
	}
}
