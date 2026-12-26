//go:build darwin || linux

package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/session"
)

func catalogPage(ctx context.Context, instance *Catalog, limit int) (ListResult, error) {
	view, err := instance.Snapshot(ctx)
	if err != nil {
		return ListResult{}, err
	}
	matches, err := view.Match(ctx, ListQuery{Scope: ListAllDirectories}, "")
	if err != nil {
		return ListResult{}, err
	}
	return matches.Page(ctx, 0, limit)
}

func TestDiscoveryMatchesBeforePaging(t *testing.T) {
	dir := t.TempDir()
	rows := make([]Entry, 204)
	for i := range rows {
		rows[i] = catalogTestEntry(t, dir, domain.ProviderOpenAI, "responses", "gpt-.*", time.Unix(10, 1).UTC())
	}
	slices.SortFunc(rows, compareEntry)
	rows[0].CreationCWD = filepath.Join(dir, "nested")
	source := rows[1].ThreadID
	rows[203].Model = "other"
	rows[202].Title = "Payment"
	rows[202].SessionID = rows[2].SessionID
	rows[202].ParentThreadID = parentThreadID(rows[2].ThreadID)
	view := DiscoverySnapshot{entries: rows}
	query := ListQuery{Scope: ListCurrentDirectory, CreationCWD: dir, ExcludeThreadID: source, Search: "payment"}
	hits, err := view.Match(t.Context(), query, rows[202].ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	single, err := hits.Page(t.Context(), 0, 1)
	if err != nil || single.Total != 1 || single.ScopeCount != 202 || single.HasMore || single.Entries[0] != rows[202] {
		t.Fatal("deep title not found", err)
	}
	for _, term := range []string{string(rows[2].ThreadID), string(testServiceID), "Payment " + string(rows[202].ThreadID), "gpt-.+"} {
		query.Search = term
		set, err := view.Match(t.Context(), query, rows[202].ThreadID)
		if err != nil || set.Preferred() != -1 {
			t.Fatal("matched lineage, adjacent title or pattern", err)
		}
	}
	query.Search = "responses gpt-.*"
	hits, err = view.Match(t.Context(), query, rows[202].ThreadID)
	if err != nil || hits.Preferred() != 200 {
		t.Fatal("selection lost", err)
	}
	first, err := hits.Page(t.Context(), 0, 200)
	if err != nil || !first.HasMore || !slices.Equal(first.Entries, rows[2:202]) {
		t.Fatal("wrong first page", err)
	}
	last, err := hits.Page(t.Context(), 200, 200)
	if err != nil || last.HasMore || last.Total != 201 || !slices.Equal(last.Entries, rows[202:203]) {
		t.Fatal("wrong continuation", err)
	}
	if _, err = hits.Page(t.Context(), 201, 1); err == nil {
		t.Fatal("past end accepted")
	}
	// 连续命中后排除源线程，横跨缺口的页与定位仍按匹配序号寻址。
	mixed, err := view.Match(t.Context(), ListQuery{Scope: ListAllDirectories, ExcludeThreadID: source}, rows[2].ThreadID)
	if err != nil || mixed.Preferred() != 1 {
		t.Fatal("selection after source exclusion", err)
	}
	pair, err := mixed.Page(t.Context(), 0, 2)
	if err != nil || !slices.Equal(pair.Entries, []Entry{rows[0], rows[2]}) {
		t.Fatal("page crossed an excluded thread", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	partial, err := view.Match(&cancelBetweenBatches{Context: ctx, cancel: cancel, at: 100}, query, "")
	if !errors.Is(err, context.Canceled) || partial.Len() != 0 {
		t.Fatal("partial results after cancellation", err)
	}
}

func TestListBusyProcessCannotRepairUntilRelease(t *testing.T) {
	dir := privateTempDir(t)
	root := filepath.Join(dir, "sessions")
	repository, err := session.OpenOrCreateRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repository.Close() }()
	first := createCatalogJournal(t, repository, dir)
	instance := openTestCatalog(t, filepath.Join(dir, "catalog.json"))
	defer func() { _ = instance.Close() }()
	if _, err := instance.Reconcile(context.Background(), repository); err != nil {
		t.Fatal(err)
	}
	second := createCatalogJournal(t, repository, dir)
	paths := make([]string, 0, 2)
	committed := make([][]byte, 0, 2)
	for _, id := range []domain.ThreadID{first, second} {
		path, err := repository.JournalPath(id)
		if err != nil {
			t.Fatal(err)
		}
		content := readCatalogFixture(t, path)
		paths = append(paths, path)
		committed = append(committed, content)
		if err := os.WriteFile(path, append(append([]byte(nil), content...), []byte(`{"incomplete":`)...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	one := startCatalogProcessHelper(t, catalogJournalHelperEnv, "", root, string(first))
	two := startCatalogProcessHelper(t, catalogJournalHelperEnv, "", root, string(second))
	report, err := instance.Reconcile(context.Background(), repository)
	if err != nil || report.Busy != 2 || !report.BusyUnindexed {
		t.Fatalf("report=%+v %v", report, err)
	}
	result, err := catalogPage(context.Background(), instance, 20)
	if err != nil || len(result.Entries) != 1 || result.Entries[0].ThreadID != first || result.Entries[0].LastSequence != 2 {
		t.Fatalf("busy=%+v %v", result, err)
	}
	for i, path := range paths {
		got, err := os.ReadFile(path)
		want := append(append([]byte(nil), committed[i]...), []byte(`{"incomplete":`)...)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("busy journal repaired")
		}
	}
	one.stop(t)
	two.kill(t)
	report, err = instance.Reconcile(context.Background(), repository)
	if err != nil || report.Busy != 0 || report.Valid != 2 {
		t.Fatalf("release=%+v %v", report, err)
	}
	result, err = catalogPage(context.Background(), instance, 20)
	if err != nil || len(result.Entries) != 2 {
		t.Fatalf("release list=%+v %v", result, err)
	}
	for i, path := range paths {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, append(append([]byte(nil), committed[i]...), []byte(`{"incomplete":`)...)) {
			t.Fatal("read-only catalog modified journal")
		}
	}
}

func TestCatalogTitleSnapshotUpdatesListAndLatestCompatible(t *testing.T) {
	ctx := context.Background()
	dir := privateTempDir(t)
	root := filepath.Join(dir, "sessions")
	repository, err := session.OpenOrCreateRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	instance := openTestCatalog(t, filepath.Join(dir, "catalog.json"))
	older := createCatalogJournal(t, repository, dir)
	observed := appendCatalogTitle(t, repository, older, "Observed title")
	newer := createCatalogJournal(t, repository, dir)
	selector := Selector{CreationCWD: dir, ProviderFamily: domain.ProviderOpenAI, ProviderWire: "responses", Model: "gpt-test", ServiceID: testServiceID}
	if _, err := instance.Reconcile(ctx, repository); err != nil {
		t.Fatal(err)
	}
	first, err := catalogPage(ctx, instance, 2)
	if err != nil || len(first.Entries) != 2 || first.Entries[0].ThreadID != newer || first.Entries[1].ThreadID != older {
		t.Fatalf("initial list = %+v, %v", first, err)
	}
	assertCatalogTitle(t, first.Entries[1], "Observed title", observed)
	frozen, err := instance.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	committed := appendCatalogTitle(t, repository, older, "Newly committed title")

	// 按协调的两个阶段交错操作，模拟读完释放 lease 后、快照发布前的改名。
	if err := instance.publish(ctx, first.Entries); err != nil {
		t.Fatal(err)
	}
	stale, err := catalogPage(ctx, instance, 2)
	if err != nil || !slices.Equal(stale.Entries, first.Entries) {
		t.Fatalf("observed snapshot = %+v, %v", stale, err)
	}
	latest, found, err := instance.LatestCompatible(ctx, selector)
	if err != nil || !found || latest.ThreadID != newer {
		t.Fatalf("latest compatible snapshot = %+v, %v, %v", latest, found, err)
	}
	if _, err := instance.Reconcile(ctx, repository); err != nil {
		t.Fatal(err)
	}
	updated, err := catalogPage(ctx, instance, 2)
	if err != nil || len(updated.Entries) != 2 || updated.Entries[0].ThreadID != older {
		t.Fatalf("refreshed list = %+v, %v", updated, err)
	}
	assertCatalogTitle(t, updated.Entries[0], "Newly committed title", committed)
	latest, found, err = instance.LatestCompatible(ctx, selector)
	if err != nil || !found || latest != updated.Entries[0] {
		t.Fatalf("latest compatible after rename = %+v, %v, %v", latest, found, err)
	}
	if err := instance.Close(); err != nil {
		t.Fatal(err)
	}
	old, err := frozen.Match(ctx, ListQuery{Scope: ListAllDirectories, Search: "observed"}, older)
	if err != nil || old.Preferred() != 0 {
		t.Fatal("lost frozen selection", err)
	}
	copyPage, err := old.Page(ctx, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	copyPage.Entries[0].Title = "Altered"
	if original, ok := old.At(0); !ok || original != first.Entries[1] {
		t.Fatal("published values mutated")
	}
}

func TestCatalogRebuildsUnusableSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := privateTempDir(t)
	root := filepath.Join(dir, "sessions")
	repository, err := session.OpenOrCreateRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repository.Close()
	untitled := createCatalogJournal(t, repository, dir)
	named := createCatalogJournal(t, repository, dir)
	committed := appendCatalogTitle(t, repository, named, "解析 👩‍💻")
	paths := make(map[string][]byte, 2)
	for _, thread := range []domain.ThreadID{untitled, named} {
		path, err := repository.JournalPath(thread)
		if err != nil {
			t.Fatal(err)
		}
		pathBytes := readCatalogFixture(t, path)
		paths[path] = pathBytes
	}
	snapshotPath := filepath.Join(dir, "catalog.json")
	instance := openTestCatalog(t, snapshotPath)
	if _, err := instance.Reconcile(ctx, repository); err != nil {
		t.Fatal(err)
	}
	valid := readCatalogFixture(t, snapshotPath)
	for _, scenario := range []struct {
		name, title, missingField string
		missing, trailing         bool
	}{
		{name: "missing title field", missingField: "title"},
		{name: "missing service binding", missingField: "service_id"},
		{name: "wrong title type", title: "0"},
		{name: "null title", title: "null"},
		{name: "missing snapshot", missing: true},
		{name: "trailing value", trailing: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if err := instance.Close(); err != nil {
				t.Fatal(err)
			}
			if scenario.missing {
				if err := os.Remove(snapshotPath); err != nil {
					t.Fatal(err)
				}
			} else if scenario.trailing {
				if err := os.WriteFile(snapshotPath, append(bytes.Clone(valid), '0'), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				var rows []map[string]json.RawMessage
				if err := json.Unmarshal(valid, &rows); err != nil || len(rows) != 2 {
					t.Fatalf("source snapshot rows = %d, %v", len(rows), err)
				}
				if scenario.missingField != "" {
					delete(rows[0], scenario.missingField)
				} else {
					rows[0]["title"] = json.RawMessage(scenario.title)
				}
				corrupt, err := json.Marshal(rows)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(snapshotPath, corrupt, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := instance.Open(ctx); err != nil {
				t.Fatal(err)
			}
			if scenario.trailing {
				assertFileContent(t, snapshotPath, string(valid)+"0")
			}
			before, err := catalogPage(ctx, instance, 2)
			if err != nil || len(before.Entries) != 0 {
				t.Fatalf("unusable snapshot was visible: %+v, %v", before, err)
			}
			if _, err := instance.Reconcile(ctx, repository); err != nil {
				t.Fatal(err)
			}
			result, err := catalogPage(ctx, instance, 2)
			if err != nil || len(result.Entries) != 2 || result.Entries[0].ThreadID != named || result.Entries[1].ThreadID != untitled {
				t.Fatalf("rebuilt list = %+v, %v", result, err)
			}
			assertCatalogTitle(t, result.Entries[0], "解析 👩‍💻", committed)
			if result.Entries[0].Model != "gpt-test" || result.Entries[1].Title != "" || result.Entries[1].LastSequence != 2 {
				t.Fatalf("rebuilt metadata = %+v", result.Entries)
			}
			assertFileContent(t, snapshotPath, string(valid))
		})
		if t.Failed() {
			return
		}
	}
	for path, want := range paths {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("catalog rebuild changed journal: %v", err)
		}
	}
}

func TestCatalogSelectsEffectiveServiceAfterTransfer(t *testing.T) {
	dir := privateTempDir(t)
	repo, err := session.OpenOrCreateRepository(filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	for _, name := range []string{"root", "branch_lineage", "summary_branch_anthropic"} {
		data := readCatalogFixture(t, "../testdata/current/"+name+".jsonl")
		lines := bytes.Split(bytes.TrimSpace(data), []byte{'\n'})
		last, err := session.DecodeRecord(lines[len(lines)-1])
		if err != nil {
			t.Fatal(err)
		}
		path, err := repo.JournalPath(last.ThreadID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	instance := openTestCatalog(t, filepath.Join(dir, "catalog.json"))
	if _, err := instance.Reconcile(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	selector := Selector{CreationCWD: "/workspace/easycode", ProviderFamily: domain.ProviderOpenAI, ProviderWire: "responses", Model: "fixture-model"}
	otherService := domain.ServiceID(domain.ContentFingerprint([]byte("https://other.invalid")))
	for _, id := range []domain.ServiceID{testServiceID, otherService} {
		selector.ServiceID = id
		entry, found, err := instance.LatestCompatible(t.Context(), selector)
		if err != nil || !found || (entry.ParentThreadID == "") != (id == testServiceID) {
			t.Fatalf("wrong effective service for branch or root: %v", err)
		}
	}
	selector = Selector{CreationCWD: "/fixture/workspace", ProviderFamily: domain.ProviderAnthropic, ProviderWire: "messages", Model: "fixture-target", ServiceID: otherService}
	summary, found, err := instance.LatestCompatible(t.Context(), selector)
	if err != nil || !found || summary.LastSequence != 1 || summary.Title != "Summary branch" || summary.ParentThreadID != "019a39ab-0000-7000-8000-000000000002" {
		t.Fatalf("summary branch missing without its parent: %v", err)
	}
	appendCatalogTitle(t, repo, summary.ThreadID, "New name")
	if err := instance.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "catalog.json")); err != nil {
		t.Fatal(err)
	}
	if err := instance.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := instance.Reconcile(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	after, found, err := instance.LatestCompatible(t.Context(), selector)
	if err != nil || !found || after.Title != "New name" || after.CreatedAt != summary.CreatedAt || after.LastSequence != 2 || after.ParentThreadID != summary.ParentThreadID {
		t.Fatalf("summary branch was not rebuilt after rename: %v", err)
	}
	if bytes.Contains(readCatalogFixture(t, filepath.Join(dir, "catalog.json")), []byte("Scope preserved.")) {
		t.Fatal("imported text leaked into the catalog")
	}
}

func appendCatalogTitle(t *testing.T, repository *session.Repository, thread domain.ThreadID, title domain.SessionTitle) session.Record {
	t.Helper()
	ctx := context.Background()
	draft, err := session.NewSessionTitleUpdatedDraft(title)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := repository.Open(ctx, thread)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := session.NewLoader().Load(ctx, lease)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	records, err := writer.AppendBatch(ctx, []session.RecordDraft{draft})
	closeErr := writer.Close(ctx)
	if err != nil || closeErr != nil {
		t.Fatalf("write title: %v; close: %v", err, closeErr)
	}
	return records[0]
}

func assertCatalogTitle(t *testing.T, entry Entry, title domain.SessionTitle, record session.Record) {
	t.Helper()
	if entry.Title != title || entry.ThreadID != record.ThreadID || entry.LastSequence != record.Sequence ||
		entry.LastChecksum != record.Checksum || !entry.UpdatedAt.Equal(record.Timestamp) {
		t.Fatalf("title or ordering evidence does not match record: %+v", entry)
	}
}
