//go:build darwin || linux

package session

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

func summaryBranchFixture(t *testing.T) (SummaryFork, RootJournalConfig) {
	t.Helper()
	record := decodeFixtureRecord(t, bytes.TrimSpace(readCurrentFixture(t, "summary_branch_anthropic.jsonl")))
	p, err := DecodeThreadSummaryForkedPayload(record)
	requireNoError(t, err)
	return SummaryFork{RootThreadID: p.RootThreadID, SourceProvider: p.SourceProvider, Origin: p.Origin,
			CompactionID: p.CompactionID, SummarySHA256: p.SummarySHA256, NativeSummary: p.NativeSummary},
		RootJournalConfig{Provider: p.Provider, ProviderWire: p.ProviderWire, ServiceID: p.ServiceID, Model: p.Model, CreationCWD: p.CreationCWD, CreatedAt: record.Timestamp}
}

func TestGeneratedSummaryForkUsesOnlyApprovedOrigin(t *testing.T) {
	ctx := t.Context()
	repo := openBranchTestRepository(t, securePathHooks{})
	fork, config := summaryBranchFixture(t)
	base := readCurrentFixture(t, "compaction_completed_openai.jsonl")
	prefix := bytes.Join(bytes.SplitAfterN(base, []byte{'\n'}, 9)[:8], nil)
	lease := installBranchJournal(t, repo, fork.RootThreadID, prefix)
	loaded := loadFixtureJournal(t, ctx, lease)
	file, err := lease.transfer()
	requireNoError(t, err)
	writer := startOwnedJournalWriter(file, loaded.Identity, loaded.NextSequence, loaded.committedBytes, func() time.Time { return config.CreatedAt }, journalRequestCapacity, nil)
	t.Cleanup(func() { _ = writer.Close(context.Background()) })
	snapshot := func() ReplayPlan {
		loaded, err := writer.ReadTransferSnapshot(ctx)
		requireNoError(t, err)
		return replayBoth(t, loaded)
	}
	before, err := snapshot().TransferTip()
	requireNoError(t, err)
	suffix := readCurrentFixture(t, "fork_summary_openai_suffix.jsonl")
	rows := bytes.Split(suffix, []byte{'\n'})
	start, err := DecodeForkSummaryStartedPayload(decodeFixtureRecord(t, rows[0]))
	requireNoError(t, err)
	end, err := DecodeForkSummaryFinishedPayload(decodeFixtureRecord(t, rows[1]))
	requireNoError(t, err)
	if !before.ForkSummaryNeeded() || !before.MatchesWindow(start.Source) {
		t.Fatal("source window does not match the transfer tip")
	}
	appendRecord := func(draft RecordDraft, err error) {
		requireNoError(t, err)
		_, err = writer.AppendBatch(ctx, []RecordDraft{draft})
		requireNoError(t, err)
	}
	appendRecord(NewForkSummaryStartedDraft(start.ID, start.Source, start.PreCompact))
	if pending, ok := snapshot().PendingForkSummary(); !ok || pending.ID != start.ID {
		t.Fatal("missing interrupted summary obligation")
	}
	appendRecord(NewForkSummaryFinishedDraft(end))
	after := snapshot()
	if len(after.Compactions) != 0 || len(after.NativeCommits) != 2 || len(after.SampleUsages) != 1 || after.HasRecoveryWork() ||
		!bytes.Equal(readBranchTestJournal(t, repo, fork.RootThreadID), bytes.Join([][]byte{prefix, suffix}, nil)) {
		t.Fatal("generation changed the source window, usage, or current journal encoding")
	}
	fork.Tip, err = after.GeneratedTransferTip(ctx, before, end.ID, end.SummarySHA256)
	requireNoError(t, err)
	requireNoError(t, fork.Preflight(testBranchID, config))
	stage, child, err := repo.PrepareSummaryFork(ctx, writer, testBranchID, config, fork)
	requireNoError(t, err)
	defer stage.Close()
	plan := replayBoth(t, child)
	if plan.ImportedSummary == nil || plan.hasCommittedInput || plan.Branch.SourceSequence != 0 || len(plan.NativeCommits) != 0 ||
		plan.Identity.SessionID != loaded.Identity.SessionID || plan.NextSequence != 2 || child.InitialRoot() {
		t.Fatal("summary acquired inherited history or started as a root")
	}
	requireNoError(t, stage.Sync(ctx))
	publication, err := stage.Publish()
	if err != nil || publication != Published || !bytes.Equal(readBranchTestJournal(t, repo, testBranchID), readCurrentFixture(t, "summary_branch_anthropic.jsonl")) {
		t.Fatalf("summary journal does not match authorized bytes: %v", err)
	}
	target, err := stage.TakeLease()
	requireNoError(t, err)
	childWriter := startBranchTestWriter(t, target, child)
	draft, err := NewThreadSummaryForkedDraft(fork.RootThreadID, *plan.ImportedSummary)
	requireNoError(t, err)
	if _, err := childWriter.AppendBatch(ctx, []RecordDraft{draft}); err == nil {
		t.Fatal("online append accepted a second origin")
	}
	appendBranchTitle(t, childWriter, "First local title", 2, testBranchID)
	renamed, err := childWriter.ReadTransferSnapshot(ctx)
	requireNoError(t, err)
	if _, err := replayBoth(t, renamed).TransferTip(); !IsBranchSourceEmpty(err) || renamed.InitialRoot() {
		t.Fatal("renamed origin granted an empty transfer or startup")
	}
	if _, _, err := repo.PrepareBranch(ctx, childWriter, testGrandchildID, "", config); !IsBranchSourceEmpty(err) {
		t.Fatal("empty summary became a branch source", err)
	}
	appendHistoricalFixtureTurn(t, childWriter, "input_only_anthropic.jsonl")
	if cuts, _ := readHistoricalCuts(t, childWriter); len(cuts) != 0 {
		t.Fatal("rewind exposed the imported origin as an input")
	}
	grand, history, err := repo.PrepareBranch(ctx, childWriter, testGrandchildID, "", config)
	requireNoError(t, err)
	defer grand.Close()
	descendant := replayBoth(t, history)
	if descendant.Branch.SourceSequence != 6 || descendant.Branch.ParentThreadID != testBranchID || descendant.SessionMetadata.RootThreadID != fork.RootThreadID ||
		descendant.ImportedSummary == nil || len(descendant.NativeCommits) != 1 {
		t.Fatal("native descendant lost the independent origin or its local cutoff")
	}

	checkImportedWindow(t, history)
	if _, _, err := repo.PrepareBranch(ctx, childWriter, fork.RootThreadID, "", config); err == nil || childWriter.Poisoned() {
		t.Fatal("branch reused a known ancestor", err)
	}
	appendBranchTitle(t, writer, "Newer local title", 11, fork.RootThreadID)
	if _, err := snapshot().GeneratedTransferTip(ctx, before, end.ID, end.SummarySHA256); !IsHistoricalCutStale(err) || writer.Poisoned() {
		t.Fatal("unrelated suffix did not invalidate confirmation", err)
	}
	// 等长重写一条校验仍合法的旧记录，新的完整快照本身看不出前缀被替换。
	first, _, _ := bytes.Cut(prefix, []byte{'\n'})
	replaced := decodeFixtureRecord(t, first)
	replaced.Timestamp = replaced.Timestamp.Add(time.Hour)
	changed := forgeCompactionRecord(t, replaced)
	path, err := repo.JournalPath(fork.RootThreadID)
	requireNoError(t, err)
	disk, err := os.OpenFile(path, os.O_WRONLY, 0)
	requireNoError(t, err)
	_, err = disk.WriteAt(changed, 0)
	requireNoError(t, err)
	requireNoError(t, disk.Close())
	if len(changed) != len(first) {
		t.Fatal("fixture length changed")
	}
	if _, err := snapshot().GeneratedTransferTip(ctx, before, end.ID, end.SummarySHA256); !IsBranchSourceUnsafe(err) || !writer.Poisoned() {
		t.Fatal("changed old prefix did not disable source", err)
	}
}

func TestForkSummaryRejectsMixedTerminalsAndCoveredSources(t *testing.T) {
	base := readCurrentFixture(t, "compaction_completed_openai.jsonl")
	fork, _ := summaryBranchFixture(t)
	loaded, err := loadJournalRange(t.Context(), bytes.NewReader(base), int64(len(base)), fork.RootThreadID, nil)
	requireNoError(t, err)
	suffix := bytes.Split(readCurrentFixture(t, "fork_summary_openai_suffix.jsonl"), []byte{'\n'})
	start := decodeFixtureRecord(t, suffix[0])
	terminal := decodeFixtureRecord(t, suffix[1])
	installed := loaded.Records[9]
	covered := start
	covered.Sequence, covered.BatchID = 11, 11
	loaded.Records = append(loaded.Records, covered)
	requireReplayRejection(t, loaded, "current checkpoint")
	loaded.Records = loaded.Records[:10]
	loaded.Records[9] = terminal
	requireReplayRejection(t, loaded, "does not match start")
	loaded.Records[8], loaded.Records[9] = start, installed
	requireReplayRejection(t, loaded, "completion does not match start")
	blocked, err := NewForkSummaryFinishedDraft(ForkSummaryFinishedPayload{ID: fork.CompactionID, Scope: domain.ManualCompactionScope(), Outcome: ForkSummaryFailed, Code: protocol.CompactionFailureBudget, UsageState: "unavailable"})
	requireNoError(t, err)
	loaded.Records[9] = terminal
	loaded.Records[9].Payload = blocked.PayloadBytes()
	requireReplayRejection(t, loaded, "pre-compact evidence")
	interrupted, err := NewInterruptedForkSummaryDraft(fork.CompactionID)
	requireNoError(t, err)
	loaded.Records[9].Payload = interrupted.PayloadBytes()
	if recovered := replayBoth(t, loaded); recovered.HasRecoveryWork() || recovered.ForkSummaries[0].Finished.Outcome != ForkSummaryInterrupted {
		t.Fatal("interrupted generation was revived")
	}
}

// 独立起点加第一条真实输入后，可以在原生后代继续生成。但不能认空白前驱或首次启动。
func checkImportedWindow(t *testing.T, history LoadResult) {
	t.Helper()
	first := history.Records[0]
	origin, err := DecodeThreadSummaryForkedPayload(first)
	requireNoError(t, err)
	id := Identity{SessionID: first.SessionID, ThreadID: first.ThreadID}
	planned := decodeFixtureRecord(t, bytes.Split(readCurrentFixture(t, "session_start_applied.jsonl"), []byte{'\n'})[3])
	planned.SessionID, planned.ThreadID = id.SessionID, id.ThreadID
	preview := func(n int, r Record) LoadResult {
		r.Sequence, r.BatchID = uint64(n+1), uint64(n+1)
		return finalLoadResult(id, append(history.Records[:n:n], r), id.ThreadID, RepairReport{})
	}
	requireReplayRejection(t, preview(3, planned), "startup follows")
	activation, err := DecodeTurnStartedPayload(history.Records[2])
	requireNoError(t, err)
	ref, err := domain.NewHookReference(domain.HookSourceUser, domain.HookSessionStart, domain.HookFeedbackNone, domain.HookDigest(nil), "observe", domain.HookDigest(nil), 5)
	requireNoError(t, err)
	ref.Async = true
	target, err := domain.NewSessionStartHookTarget(domain.SessionStartTarget{Source: domain.SessionStartStartup, TurnID: planned.TurnID})
	requireNoError(t, err)
	run, err := domain.NewIndependentHookIdentity(target, ref, activation.ActivationID, 0)
	requireNoError(t, err)
	async, err := NewHookRunStartedDraft(planned.TurnID, HookRunStarted{ActivationID: activation.ActivationID, Identity: run, Reference: ref})
	requireNoError(t, err)
	r, err := BuildRecord(id, async, 6, first.Timestamp, 6, 0, 1)
	requireNoError(t, err)
	requireReplayRejection(t, preview(5, r), "target was not committed")

	next := history.NextSequence
	for _, digest := range []string{origin.SummarySHA256, origin.SourceSHA256} {
		previous, err := provider.AfterImportedSummary(digest)
		requireNoError(t, err)
		source, err := provider.NewCompactionSource(origin.Provider, origin.ProviderWire, origin.Model, 1, 2, previous, domain.ContentFingerprint([]byte("fixture-window")))
		requireNoError(t, err)
		start, err := NewForkSummaryStartedDraft("019a39ab-0000-7000-8000-000000000006", source, NewNoPreCompactPlan())
		requireNoError(t, err)
		begin, err := BuildRecord(history.Identity, start, next, first.Timestamp, next, 0, 1)
		requireNoError(t, err)
		candidate := finalLoadResult(history.Identity, append(history.Records, begin), history.Identity.ThreadID, RepairReport{})
		if digest != origin.SummarySHA256 {
			requireReplayRejection(t, candidate, "source metadata")
		} else if _, ok := replayBoth(t, candidate).PendingForkSummary(); !ok {
			t.Fatal("native descendant lost the imported predecessor")
		}
	}
}

func TestSummaryRecordsRejectForgedEvidence(t *testing.T) {
	rows := bytes.Split(readCurrentFixture(t, "fork_summary_openai_suffix.jsonl"), []byte{'\n'})
	start := decodeFixtureRecord(t, rows[0])
	end := decodeFixtureRecord(t, rows[1])
	origin := decodeFixtureRecord(t, bytes.TrimSpace(readCurrentFixture(t, "summary_branch_anthropic.jsonl")))
	for _, tc := range []struct {
		record   Record
		from, to string
	}{
		{start, `"kind":"none"`, `"kind":"none","schema_version":1`},
		{end, `"provenance":{`, `"provenance":{"async_delivery":null,`},
		{end, `"outcome":"generated"`, `"outcome":"generated","code":""`},
		{origin, `"source_seq":10`, `"source_seq":10,"source_seq":10`},
		{origin, `"source_bytes":27821`, `"source_bytes":null`},
		{origin, `"source_provider":"openai"`, `"source_provider":"anthropic"`},
	} {
		r := tc.record
		r.Payload = bytes.Replace(r.Payload, []byte(tc.from), []byte(tc.to), 1)
		if _, err := DecodeRecord(forgeCompactionRecord(t, r)); err == nil {
			t.Fatalf("accepted invalid %s field %s", r.EventKind, tc.to)
		}
	}
	finished, err := DecodeForkSummaryFinishedPayload(end)
	requireNoError(t, err)
	finished.Provenance.Payload = bytes.Repeat([]byte(" "), domain.MaxCompactionUsageProvenanceBytes)
	finished.Provenance.Payload = append(finished.Provenance.Payload, []byte(`{"tokens":0}`)...)
	if _, err := NewForkSummaryFinishedDraft(finished); err == nil {
		t.Fatal("oversized provenance was accepted")
	}
}

func TestTransferTipChecksReviewedBytesAfterLegitimateAppend(t *testing.T) {
	ctx := t.Context()
	repo := openBranchTestRepository(t, securePathHooks{})
	source := openBranchTestSource(t, repo, readCurrentFixture(t, "root.jsonl"))
	loaded, err := source.ReadTransferSnapshot(ctx)
	requireNoError(t, err)
	tip, err := replayBoth(t, loaded).TransferTip()
	requireNoError(t, err)
	appendBranchTitle(t, source, "After review", loaded.NextSequence, loaded.Identity.ThreadID)
	if err := tip.Verify(ctx); !IsHistoricalCutStale(err) || source.Poisoned() {
		t.Fatal("a legitimate append must only expire the review", err)
	}
	// 追加仍是合法的，但旧见证范围内已有一个字节被替换。
	path, err := repo.JournalPath(loaded.Identity.ThreadID)
	requireNoError(t, err)
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	requireNoError(t, err)
	_, err = file.WriteAt([]byte{'!'}, tip.bytes-1)
	requireNoError(t, err)
	requireNoError(t, file.Close())
	if err := tip.Verify(ctx); !IsBranchSourceUnsafe(err) || !source.Poisoned() {
		t.Fatal("a later append masked damage to reviewed source bytes", err)
	}
}
