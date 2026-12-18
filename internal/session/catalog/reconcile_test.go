//go:build darwin || linux

package catalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"easycode/internal/session"
)

func openReconcileFixture(t *testing.T) (*session.Repository, *Catalog, string) {
	t.Helper()
	dir := privateTempDir(t)
	repo, err := session.OpenOrCreateRepository(filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	for range 3 {
		createCatalogJournal(t, repo, dir)
	}
	path := filepath.Join(dir, "catalog.json")
	return repo, openTestCatalog(t, path), path
}

func TestRepeatedReconcileDoesNotLeaveBackgroundGoroutines(t *testing.T) {
	repository, instance, _ := openReconcileFixture(t)
	if _, err := instance.Reconcile(context.Background(), repository); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.Gosched()
	before := runtime.NumGoroutine()
	for range 10 {
		if _, err := instance.Reconcile(context.Background(), repository); err != nil {
			t.Fatal(err)
		}
	}
	runtime.GC()
	runtime.Gosched()
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("reconcile left background goroutines: before=%d after=%d", before, after)
	}
}

// cancelBetweenBatches 在同步回放的对照检查点触发真实请求的取消。
type cancelBetweenBatches struct {
	context.Context
	cancel     context.CancelFunc
	checks, at int
}

func (c *cancelBetweenBatches) Err() error {
	c.checks++
	if c.checks == c.at {
		c.cancel()
	}
	return c.Context.Err()
}

func TestCatalogCancellationDuringMetadataReplay(t *testing.T) {
	repo, instance, path := openReconcileFixture(t)
	replay := session.NewReplayPlanner().PlanMetadata
	expired, stop := context.WithDeadline(t.Context(), time.Time{})
	defer stop()
	_, err := instance.reconcile(t.Context(), repo, func(_ context.Context, l session.LoadResult) (session.ReplayMetadata, error) {
		return replay(expired, l)
	})
	if _, stat := os.Stat(path); !errors.Is(err, context.DeadlineExceeded) || !os.IsNotExist(stat) || instance.hasSnapshot {
		t.Fatal("published on timeout", err, stat)
	}
	if _, err = instance.Reconcile(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	snapshot := readCatalogFixture(t, path)
	before := slices.Clone(instance.entries)
	locations, err := repo.EnumerateJournals(t.Context())
	if err != nil || len(locations) != 3 {
		t.Fatal("missing test journals", err)
	}
	target := locations[1].ThreadID
	for _, location := range locations[:2] {
		appendCatalogTitle(t, repo, location.ThreadID, "unpublished")
	}
	journal, err := repo.JournalPath(target)
	if err != nil {
		t.Fatal(err)
	}
	original := readCatalogFixture(t, journal)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request := &cancelBetweenBatches{Context: ctx, cancel: cancel}
	calls := 0
	var replayErr error
	report, err := instance.reconcile(request, repo, func(ctx context.Context, l session.LoadResult) (session.ReplayMetadata, error) {
		calls++
		if l.Identity.ThreadID == target {
			// 同长对照在元数据语义校验处失败。真实请求在进入标题批次前取消，
			// 若错过这个检查点，就会读到内存中故意破坏的标题归属。
			probe := &cancelBetweenBatches{Context: t.Context()}
			bad := l
			bad.Records = slices.Clone(l.Records)
			bad.Records[0].ThreadID = ""
			if _, err := replay(probe, bad); err == nil {
				t.Fatal("invalid initial metadata accepted")
			}
			request.at = request.checks + probe.checks + 1
			l.Records[len(l.Records)-1].ThreadID = ""
		}
		result, e := replay(ctx, l)
		replayErr = e
		return result, e
	})
	if calls != 2 || !errors.Is(replayErr, context.Canceled) || !errors.Is(err, context.Canceled) || report != (ReconciliationReport{}) {
		t.Fatalf("replayed %d journals: %v, %v, %+v", calls, replayErr, err, report)
	}
	rows, err := instance.List(t.Context(), ListQuery{Scope: ListAllDirectories, Limit: 3})
	if err != nil || !slices.Equal(before, rows.Entries) {
		t.Fatal("partial catalog became visible", err)
	}
	assertFileContent(t, path, string(snapshot))
	assertFileContent(t, journal, string(original))
	lease, err := repo.Open(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	if err = lease.Close(); err != nil {
		t.Fatal(err)
	}
	var failure *JournalCloseError
	err = finishJournal(ctx, replayErr, os.ErrClosed)
	if !errors.As(err, &failure) || !errors.Is(err, os.ErrClosed) || !errors.Is(err, context.Canceled) {
		t.Fatal("lost cleanup or cancellation", err)
	}
}
