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
	"testing"

	"easycode/internal/domain"
)

const (
	testBranchID     domain.ThreadID = "00000000-0020-7000-8000-000000000020"
	testGrandchildID domain.ThreadID = "00000000-0021-7000-8000-000000000021"
)

func branchFixtureBinding() RootJournalConfig {
	return RootJournalConfig{
		Provider: domain.ProviderOpenAI, ProviderWire: domain.OpenAIResponsesWire, Model: "fixture-model",
		ServiceID: testServiceID, CreationCWD: "/workspace/easycode",
	}
}

func TestBranchLineageKeepsCanonicalRecordsAndRepairsOnlyCurrentTail(t *testing.T) {
	ctx := context.Background()
	content := readCurrentFixture(t, "branch_lineage.jsonl")
	root := readCurrentFixture(t, "root.jsonl")
	lines := bytes.Split(bytes.TrimSuffix(content, []byte{'\n'}), []byte{'\n'})
	for _, index := range []int{10, 12} {
		line := lines[index]
		record := decodeFixtureRecord(t, line)
		payload, err := DecodeThreadForkedPayload(record)
		if err != nil || payload.SourceSequence != uint64(index) {
			t.Fatalf("fork payload = %#v, %v", payload, err)
		}
		draft, err := NewThreadForkedDraft(record.ParentThreadID, payload)
		requireNoError(t, err)
		rebuilt, err := BuildRecord(Identity{record.SessionID, record.ThreadID}, draft, record.Sequence, record.Timestamp, record.BatchID, 0, 1)
		requireNoError(t, err)
		_, encoded, err := EncodeRecord(rebuilt)
		if err != nil || !bytes.Equal(line, encoded) {
			t.Fatalf("fork record canonical bytes changed: %v", err)
		}
	}
	if !bytes.HasPrefix(content, root) {
		t.Fatal("fixture does not embed the exact source bytes")
	}
	truncated := content[:len(content)-7]
	committed := bytes.Join(lines[:13], []byte{'\n'})
	committed = append(committed, '\n')
	repo := openBranchTestRepository(t, securePathHooks{})
	lease := installBranchJournal(t, repo, testGrandchildID, truncated)
	loader := NewLoader()
	loaded, err := loader.Load(ctx, lease)
	if err != nil || !loaded.NeedsRepair() {
		t.Fatalf("load current tail = %#v, %v", loaded.Repair, err)
	}
	plan := replayBoth(t, loaded)
	if plan.SessionMetadata.ServiceID != testServiceID || plan.ServiceID != domain.ServiceID(domain.ContentFingerprint([]byte("https://other.invalid"))) ||
		plan.Branch == nil || plan.Branch.ParentThreadID != testBranchID || plan.Branch.SourceSequence != 12 ||
		plan.Identity.SessionID != testSessionID || plan.Identity.ThreadID != testGrandchildID ||
		plan.SessionMetadata.RootThreadID != testThreadID || plan.Title != "Second branch" || len(plan.NativeCommits) != 2 {
		t.Fatalf("lineage plan identity = %#v, branch = %#v, title = %q", plan.Identity, plan.Branch, plan.Title)
	}
	wrong := loaded
	wrong.Records = cloneRecords(loaded.Records)
	wrong.Records[11].ThreadID = testThreadID
	requireReplayRejection(t, wrong, "outside its thread segment")
	wrong.Records[11] = loaded.Records[11]
	field := []byte(`"service_id":"` + string(testServiceID) + `",`)
	wrong.Records[0].Payload = bytes.Replace(loaded.Records[0].Payload, field, nil, 1)
	requireReplayRejection(t, wrong, "session metadata payload is invalid")
	wrong.Records[0].Payload = bytes.Replace(loaded.Records[0].Payload, []byte(testServiceID), bytes.ToUpper([]byte(testServiceID)), 1)
	requireReplayRejection(t, wrong, "session metadata payload is invalid")
	wrong.Records[0] = loaded.Records[0]
	for _, value := range []string{"", "unknown", "authorized_transfer"} {
		wrong.Records[12].Payload = bytes.Replace(loaded.Records[12].Payload, []byte("same_service"), []byte(value), 1)
		requireReplayRejection(t, wrong, "thread fork")
	}
	if err := repo.ConfirmJournalDurability(ctx, lease); err != nil {
		t.Fatal(err)
	}
	report, err := loader.Repair(ctx, lease, loaded)
	if err != nil || report.TruncatedFrom != int64(len(committed)) {
		t.Fatalf("repair = %#v, %v", report, err)
	}
	writer := startBranchTestWriter(t, lease, loaded)
	snapshot, err := writer.ReadTransferSnapshot(ctx)
	requireNoError(t, err)
	tip, err := replayBoth(t, snapshot).TransferTip()
	requireNoError(t, err)
	returnID, err := domain.GenerateThreadID()
	requireNoError(t, err)
	stage, back, err := repo.PrepareTransfer(ctx, writer, returnID, tip, testServiceID)
	requireNoError(t, err)
	if returned := replayBoth(t, back); returned.ServiceID != testServiceID || returned.Branch.SourceSequence != tip.Sequence() {
		t.Fatal("return transfer lost the reviewed branch tip")
	}
	requireNoError(t, stage.Close())
	appendBranchTitle(t, writer, "After repair", 14, testGrandchildID)
	if _, _, err := repo.PrepareTransfer(ctx, writer, returnID, tip, testServiceID); !IsHistoricalCutStale(err) || writer.Poisoned() {
		t.Fatalf("changed tip must invalidate review without poisoning the source: %v", err)
	}
	if err := writer.Close(ctx); err != nil {
		t.Fatal(err)
	}
	after := readBranchTestJournal(t, repo, testGrandchildID)
	if !bytes.HasPrefix(after, committed) || len(after) == len(committed) {
		t.Fatal("repair or continuation changed the inherited or completed branch bytes")
	}
}

func TestBranchLoaderRejectsUnprovedLineageWithoutRepair(t *testing.T) {
	ctx := context.Background()
	root := readCurrentFixture(t, "root.jsonl")
	markers := bytes.Split(bytes.TrimSuffix(readCurrentFixture(t, "branch_invalid_markers.jsonl"), []byte{'\n'}), []byte{'\n'})
	branch := readCurrentFixture(t, "branch_lineage.jsonl")
	modified := bytes.Replace(branch, []byte("}\n"), []byte("} \n"), 1)
	if _, err := DecodeRecord(bytes.SplitN(modified, []byte{'\n'}, 2)[0]); err != nil {
		t.Fatalf("the whitespace edit should retain a valid record checksum: %v", err)
	}
	withMarker := func(line []byte) []byte {
		return append(append(bytes.Clone(root), line...), []byte("\n{\"seq\":12")...)
	}
	cases := []struct {
		name   string
		data   []byte
		target domain.ThreadID
	}{
		{"wrong source sequence", withMarker(markers[0]), testBranchID},
		{"invalid singleton boundary", withMarker(markers[1]), testBranchID},
		{"unexpected payload field", withMarker(markers[2]), testBranchID},
		{"wrong current parent", withMarker(markers[3]), testBranchID},
		{"same checksum but changed ancestor bytes", modified, testGrandchildID},
		{"missing named branch boundary", append(bytes.Clone(root), []byte("{\"seq\":11")...), testBranchID},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := openBranchTestRepository(t, securePathHooks{})
			content := tc.data
			lease := installBranchJournal(t, repo, tc.target, content)
			loaded, err := NewLoader().Load(ctx, lease)
			if err == nil || loaded.NeedsRepair() {
				t.Fatalf("invalid lineage unexpectedly loadable: repair=%t, error=%v", loaded.NeedsRepair(), err)
			}
			if after := readBranchTestJournal(t, repo, tc.target); !bytes.Equal(content, after) {
				t.Fatal("invalid journal was modified")
			}
		})
	}
	// 两个标记的 checksum 和原始前缀摘要均正确，首个标记却按同服务声明更换了目标。
	badChain := append(bytes.Clone(root), bytes.Join(markers[4:], []byte{'\n'})...)
	badChain = append(badChain, []byte("\n{")...)
	repo := openBranchTestRepository(t, securePathHooks{})
	lease := installBranchJournal(t, repo, testGrandchildID, badChain)
	loaded := loadFixtureJournal(t, ctx, lease)
	requireReplayRejection(t, loaded, "service transition")
	if !bytes.Equal(readBranchTestJournal(t, repo, testGrandchildID), badChain) {
		t.Fatal("rejected service chain must preserve the damaged journal")
	}
}

func TestBranchReplayRetainsAncestorArtifactError(t *testing.T) {
	repo := openBranchTestRepository(t, securePathHooks{})
	content := readCurrentFixture(t, "branch_invalid_ancestor_artifact.jsonl")
	lease := installBranchJournal(t, repo, testGrandchildID, content)
	loaded, err := NewLoader().Load(context.Background(), lease)
	if err != nil {
		t.Fatalf("fixture must pass loader and prefix verification before semantic replay: %v", err)
	}
	_, replayErr := NewReplayPlanner().Plan(t.Context(), loaded)
	_, metadataErr := NewReplayPlanner().PlanMetadata(t.Context(), loaded)
	for _, err := range []error{replayErr, metadataErr} {
		if err == nil || !strings.Contains(err.Error(), "artifact page has no matching committed reference") {
			t.Fatalf("ancestor artifact corruption was lost: %v", err)
		}
	}
}

func TestPublicationUsesOneLeaseAndDoesNotDependOnParentProcess(t *testing.T) {
	ctx := context.Background()
	repo := openBranchTestRepository(t, securePathHooks{})
	root := readCurrentFixture(t, "root.jsonl")
	source := openBranchTestSource(t, repo, root)
	stage, loaded, err := repo.PrepareBranch(ctx, source, testBranchID, "", branchFixtureBinding())
	requireNoError(t, err)
	t.Cleanup(func() { _ = stage.Close() })
	locations, err := repo.EnumerateJournals(ctx)
	if err != nil || len(locations) != 1 || locations[0].ThreadID != testThreadID {
		t.Fatalf("staged candidate entered journal enumeration: %#v, %v", locations, err)
	}
	if lease, err := repo.Open(ctx, testBranchID); !errors.Is(err, fs.ErrNotExist) {
		_ = lease.Close()
		t.Fatalf("unpublished target opened: %v", err)
	}
	if err := stage.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if outcome, err := stage.Publish(); err != nil || outcome != Published {
		t.Fatalf("publish = %v, %v", outcome, err)
	}
	if lease, err := repo.Open(ctx, testBranchID); !IsJournalBusy(err) {
		_ = lease.Close()
		t.Fatalf("lease lost after publish: %v", err)
	}
	branch := readBranchTestJournal(t, repo, testBranchID)
	if !bytes.HasPrefix(branch, root) || len(branch) <= len(root) {
		t.Fatal("published journal does not preserve exact committed prefix")
	}
	if err := source.Close(ctx); err != nil {
		t.Fatal(err)
	}
	parent := startJournalLeaseHelperForThread(t, repo.RootPath(), testThreadID)
	lease, err := stage.TakeLease()
	requireNoError(t, err)
	writer := startBranchTestWriter(t, lease, loaded)
	appendBranchTitle(t, writer, "Renamed independently", 12, testBranchID)
	if err := writer.Close(ctx); err != nil {
		t.Fatal(err)
	}
	resumed, err := repo.Open(ctx, testBranchID)
	requireNoError(t, err)
	defer resumed.Close()
	branchLoaded := loadFixtureJournal(t, ctx, resumed)
	plan, err := NewReplayPlanner().Plan(t.Context(), branchLoaded)
	if err != nil || plan.Title != "Renamed independently" || plan.Identity.ThreadID != testBranchID {
		t.Fatalf("resume with ancestor busy: identity=%#v title=%q err=%v", plan.Identity, plan.Title, err)
	}
	if _, err := repo.Open(ctx, testThreadID); !IsJournalBusy(err) {
		t.Fatalf("parent process no longer owns lease: %v", err)
	}
	parent.kill(t)
	parentLease, err := repo.Open(ctx, testThreadID)
	requireNoError(t, err)
	defer parentLease.Close()
	if !bytes.Equal(root, readBranchTestJournal(t, repo, testThreadID)) ||
		!bytes.HasPrefix(readBranchTestJournal(t, repo, testBranchID), branch) {
		t.Fatal("parent or child committed bytes changed")
	}
}

func TestBranchCopySeparatesTargetFailureAndUnsafeSource(t *testing.T) {
	ctx := context.Background()
	repo := openBranchTestRepository(t, securePathHooks{})
	content := readCurrentFixture(t, "root.jsonl")
	source := openBranchTestSource(t, repo, content)
	if _, err := source.branchPrefix(ctx, shortBranchDestination{}, branchSelection{}); !errors.Is(err, io.ErrShortWrite) || source.Poisoned() {
		t.Fatalf("short target write must preserve source: poison=%t, error=%v", source.Poisoned(), err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	if _, err := source.branchPrefix(cancelled, cancelBranchDestination{cancel}, branchSelection{}); !errors.Is(err, context.Canceled) || source.Poisoned() {
		t.Fatalf("cancelled copy must preserve source: poison=%t, error=%v", source.Poisoned(), err)
	}
	filename, _ := repo.JournalPath(testThreadID)
	if err := os.Truncate(filename, int64(len(content)-1)); err != nil {
		t.Fatal(err)
	}
	if stage, _, err := repo.PrepareBranch(ctx, source, testBranchID, "", branchFixtureBinding()); !IsBranchSourceUnsafe(err) || !source.Poisoned() || stage != nil {
		t.Fatalf("invalid physical cut did not stop source: poison=%t, error=%v", source.Poisoned(), err)
	}
	if actual := readBranchTestJournal(t, repo, testThreadID); !bytes.Equal(actual, content[:len(content)-1]) {
		t.Fatal("branch attempt modified damaged source bytes")
	}
}

func TestTransferRechecksReviewedBytesEvenWhenChecksumsMatch(t *testing.T) {
	ctx := t.Context()
	repo := openBranchTestRepository(t, securePathHooks{})
	raw := readCurrentFixture(t, "root.jsonl")
	source := openBranchTestSource(t, repo, bytes.Replace(raw, []byte("}\n"), []byte("} \n"), 1))
	loaded, err := source.ReadTransferSnapshot(ctx)
	requireNoError(t, err)
	tip, err := replayBoth(t, loaded).TransferTip()
	requireNoError(t, err)
	// 暂存首读失败而再次读取成功时，不能以副本哈希一致反推源已损坏。
	staged, err := os.CreateTemp(t.TempDir(), "prefix")
	requireNoError(t, err)
	defer staged.Close()
	cut, err := source.branchPrefix(ctx, staged, tip.selection())
	requireNoError(t, err)
	if err := checkCopyValidationFailure(ctx, source, staged, cut, io.ErrUnexpectedEOF); !errors.Is(err, io.ErrUnexpectedEOF) || IsBranchSourceUnsafe(err) || source.Poisoned() {
		t.Fatal("staging read failure disabled the verified source", err)
	}
	cut.matchedTip = false
	failure := &os.PathError{Op: "read", Path: staged.Name(), Err: io.ErrUnexpectedEOF}
	if err := checkCopyValidationFailure(ctx, source, staged, cut, corrupt(failure)); !errors.Is(err, failure) || IsBranchSourceUnsafe(err) || source.Poisoned() {
		t.Fatal("ordinary branch staging read failure disabled the source", err)
	}
	filename, err := repo.JournalPath(testThreadID)
	requireNoError(t, err)
	// 空白位置改变，字节数、记录校验值与序号均不变。
	requireNoError(t, os.WriteFile(filename, append([]byte(" "), raw...), 0600))
	destination := domain.ServiceID(domain.ContentFingerprint([]byte("https://other.invalid")))
	if stage, _, err := repo.PrepareTransfer(ctx, source, testBranchID, tip, destination); !IsBranchSourceUnsafe(err) || !source.Poisoned() || stage != nil {
		t.Fatal("changed source bytes did not invalidate the transfer", err)
	}
}

func TestBranchReplayKeepsCorruptionBeforeLateCancellation(t *testing.T) {
	// 两份日志都只有元数据和一个独立批次。有效对照在 EOF 校验和成功出口各检查一次取消。
	lines := bytes.SplitAfterN(readCurrentFixture(t, "root.jsonl"), []byte{'\n'}, 3)
	prepare := func(ctx context.Context, tail RecordDraft) error {
		repo := openBranchTestRepository(t, securePathHooks{})
		source := openBranchTestSource(t, repo, bytes.Join(lines[:2], nil))
		_, err := source.AppendBatch(t.Context(), []RecordDraft{tail})
		requireNoError(t, err)
		_, _, err = repo.PrepareBranch(ctx, source, testBranchID, "", branchFixtureBinding())
		if source.Poisoned() != IsBranchSourceUnsafe(err) {
			t.Fatal("source health disagrees with the failed copy", err)
		}
		return err
	}
	control := &replayBoundary{Context: t.Context()}
	if err := prepare(control, mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{})); !IsBranchSourceEmpty(err) {
		t.Fatal("missing valid empty branch control", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	failed := mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "user_cancelled"})
	early := &replayBoundary{Context: t.Context(), at: control.checks - 2, stop: cancelled}
	if err := prepare(early, failed); !errors.Is(err, context.Canceled) || IsBranchSourceUnsafe(err) {
		t.Fatal("cancelled replay disabled the source before reading its last batch", err)
	}
	late := &replayBoundary{Context: t.Context(), at: control.checks - 1, stop: cancelled}
	if err := prepare(late, failed); !IsBranchSourceUnsafe(err) {
		t.Fatal("lost invalid turn boundary after replay", err)
	}
}

type shortBranchDestination struct{}

func (shortBranchDestination) Write([]byte) (int, error) { return 0, nil }

type cancelBranchDestination struct{ cancel context.CancelFunc }

func (v cancelBranchDestination) Write(bytes []byte) (int, error) { v.cancel(); return len(bytes), nil }

func openBranchTestRepository(t *testing.T, hooks securePathHooks) *Repository {
	t.Helper()
	repo, err := NewRepository(filepath.Join(t.TempDir(), "sessions"))
	requireNoError(t, err)
	repo.hooks = hooks
	if err := repo.OpenOrCreate(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

func openBranchTestSource(t *testing.T, repo *Repository, input []byte) *JournalWriter {
	t.Helper()
	lease := installBranchJournal(t, repo, testThreadID, input)
	loaded := loadFixtureJournal(t, context.Background(), lease)
	return startBranchTestWriter(t, lease, loaded)
}

func installBranchJournal(t *testing.T, repo *Repository, id domain.ThreadID, content []byte) *JournalLease {
	t.Helper()
	lease, err := repo.Create(context.Background(), id)
	requireNoError(t, err)
	t.Cleanup(func() { _ = lease.Close() })
	file, _, err := lease.beginIO()
	requireNoError(t, err)
	defer lease.endIO()
	if count, err := file.Write(content); err != nil || count != len(content) {
		t.Fatalf("write fixture = %d/%d, %v", count, len(content), err)
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
	return lease
}

func startBranchTestWriter(t *testing.T, lease *JournalLease, loaded LoadResult) *JournalWriter {
	t.Helper()
	writer, err := StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	requireNoError(t, err)
	t.Cleanup(func() { _ = writer.Close(context.Background()) })
	return writer
}

func readBranchTestJournal(t *testing.T, repo *Repository, thread domain.ThreadID) []byte {
	t.Helper()
	filename, err := repo.JournalPath(thread)
	requireNoError(t, err)
	data := readSessionFixtureFile(t, filename)
	return data
}

func appendBranchTitle(t *testing.T, writer *JournalWriter, title domain.SessionTitle, sequence uint64, thread domain.ThreadID) {
	t.Helper()
	draft, err := NewSessionTitleUpdatedDraft(title)
	requireNoError(t, err)
	records, err := writer.AppendBatch(context.Background(), []RecordDraft{draft})
	if err != nil || len(records) != 1 || records[0].Sequence != sequence || records[0].ThreadID != thread {
		t.Fatalf("append branch title at %s/%d: %v", thread, sequence, err)
	}
}
