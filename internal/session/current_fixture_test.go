package session

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

const testServiceID domain.ServiceID = "95bd8950c21c1294c6c0408521381453bde62be1df02df429f79791abb319f37"

func TestCurrentFixtureCanonicalBytesStayStable(t *testing.T) {
	fixture := bytes.TrimSuffix(readCurrentFixture(t, "root.jsonl"), []byte{'\n'})
	lines := bytes.Split(fixture, []byte{'\n'})
	wantKinds := []EventKind{
		EventSessionMeta,
		EventThreadMeta,
		EventTurnStarted,
		EventTurnFailed,
		EventTurnStarted,
		EventTurnInputsCommitted, EventProviderNativeCommit,
		EventProviderNativeCommit,
		EventSampleUsage,
		EventTurnCompleted,
	}
	if len(lines) != len(wantKinds) {
		t.Fatalf("current fixture line count = %d, want %d", len(lines), len(wantKinds))
	}
	for index, line := range lines {
		record, err := DecodeRecord(line)
		if err != nil {
			t.Fatalf("decode current line %d: %v", index+1, err)
		}
		if record.EventKind != wantKinds[index] {
			t.Fatalf("current line %d kind = %q, want %q", index+1, record.EventKind, wantKinds[index])
		}
		sealed, encoded, err := EncodeRecord(record)
		if err != nil {
			t.Fatalf("encode current line %d: %v", index+1, err)
		}
		if !bytes.Equal(encoded, line) || sealed.Checksum != record.Checksum {
			t.Fatalf("current line %d canonical bytes or checksum changed\n got: %s\nwant: %s", index+1, encoded, line)
		}
	}
}

func TestAsyncCompletionCanEndAnInterruptedTurnOfAnotherOwner(t *testing.T) {
	lines := bytes.Split(readCurrentFixture(t, "async_context.jsonl"), []byte{'\n'})
	// 同一实例中先开始新回合，再收到前一回合的第二个后台结束。
	previous := decodeFixtureRecord(t, lines[4])
	next := decodeFixtureRecord(t, lines[21])
	var prefix []byte
	// 略去独立的手动压缩与后台任务，仅取后续 turn_started。
	for i, line := range append(lines[:17:17], lines[21]) {
		if i == 13 {
			continue
		}
		record := decodeFixtureRecord(t, line)
		if record.TurnID == next.TurnID {
			record.Payload = previous.Payload
		}
		if i > 13 {
			record.Sequence = uint64(i)
			record.BatchID = record.Sequence - uint64(record.BatchIndex)
		}
		_, data, err := EncodeRecord(record)
		requireNoError(t, err)
		prefix = append(append(prefix, data...), '\n')
	}
	finish := decodeFixtureRecord(t, lines[13])
	finish.Sequence, finish.BatchID = 18, 18
	_, data, err := EncodeRecord(finish)
	requireNoError(t, err)
	for _, closed := range []bool{false, true} {
		content := prefix
		if closed {
			content = append(append(content, data...), '\n')
		}
		repo, lease := installCurrentFixture(t, content)
		loaded := loadFixtureJournal(t, context.Background(), lease)
		plan, err := NewReplayPlanner().Plan(t.Context(), loaded)
		requireNoError(t, err)
		tail, hasTail := plan.TurnRecovery().(InterruptedTail)
		if !hasTail || tail.Sequence != 17 || tail.TurnID == finish.TurnID || (len(plan.independent.runs) != 0) == closed {
			t.Fatal("physical EOF changed turn recovery")
		}
		recovery, err := plan.InterruptedHookRuns(true)
		requireNoError(t, err)
		if !closed {
			if len(recovery) != 1 || recovery[0].TurnID() != finish.TurnID || !bytes.Contains(recovery[0].PayloadBytes(), []byte("outcome_uncertain")) {
				t.Fatal("lost pending owner")
			}
			loaded.Records[16].Payload = next.Payload
			if _, err := NewReplayPlanner().Plan(t.Context(), loaded); err == nil {
				t.Fatal("another activation took over an unsettled run")
			}
		} else if len(recovery) != 0 {
			t.Fatal("settled twice")
		} else {
			f := replayFixture{t: t, records: loaded.Records, next: loaded.NextSequence}
			f.appendInitialInputs(next.TurnID)
			f.appendBatch(mustDraft(t, EventTurnFailed, next.TurnID, TurnFailedPayload{Code: "user_cancelled"}))
			history := f.loaded()
			history.historical = &historicalSnapshot{turnStarts: map[uint64]int64{17: 1}}
			view, err := NewReplayPlanner().Plan(t.Context(), history)
			requireNoError(t, err)
			if cuts, _ := view.HistoricalCuts(); len(cuts) != 0 || !view.HasBlockedHookCuts() {
				t.Fatal("late settlement reopened an invalid historical cut")
			}
		}
		requireNoError(t, lease.Close())
		requireNoError(t, repo.Close())
	}
}

func TestCurrentFixtureContinuesWithoutRewrite(t *testing.T) {
	prefix := readCurrentFixture(t, "root.jsonl")
	repository, lease := installCurrentFixture(t, prefix)
	loaded := loadFixtureJournal(t, context.Background(), lease)
	writer, err := StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	requireNoError(t, err)
	records, err := writer.AppendBatch(context.Background(), []RecordDraft{
		mustDraft(t, EventTurnStarted, domain.TurnID("00000000-0007-7000-8000-000000000008"), TurnStartedPayload{}),
	})
	requireNoError(t, err)
	if len(records) != 1 || records[0].Sequence != 11 {
		t.Fatalf("continued records = %#v", records)
	}
	if err := writer.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	path, err := repository.JournalPath(testThreadID)
	requireNoError(t, err)
	content := readSessionFixtureFile(t, path)
	if len(content) <= len(prefix) || !bytes.Equal(content[:len(prefix)], prefix) {
		t.Fatal("continuing the current fixture rewrote its historical prefix")
	}
	if err := repository.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCurrentFixtureRejectsUnsupportedShapeReadOnly(t *testing.T) {
	baseline := readCurrentFixture(t, "root.jsonl")
	invalidFields := readCurrentFixture(t, "invalid_version_fields.jsonl")
	fixtures := map[string][]byte{
		"unexpected version":     append([]byte(`{"schema_version":1,`), baseline[1:]...),
		"version fields in tail": append(append([]byte(nil), baseline...), invalidFields...),
	}
	for name, content := range fixtures {
		name, content := name, content
		t.Run(name, func(t *testing.T) {
			repository, lease := installCurrentFixture(t, content)
			loaded, loadErr := NewLoader().Load(context.Background(), lease)
			if loadErr == nil {
				_, loadErr = NewReplayPlanner().Plan(t.Context(), loaded)
			}
			if loadErr == nil || (!strings.Contains(loadErr.Error(), "unsupported") &&
				!strings.Contains(loadErr.Error(), "unknown")) {
				t.Fatalf("unsupported fixture error = %v", loadErr)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertJournalBytes(t, repository, content)
			if err := repository.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func installCurrentFixture(t *testing.T, content []byte) (*Repository, *JournalLease) {
	t.Helper()
	repository := openFixtureRepository(t, filepath.Join(t.TempDir(), "sessions"))
	lease, err := repository.Create(context.Background(), testThreadID)
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	path, err := repository.JournalPath(testThreadID)
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	lease, err = repository.Open(context.Background(), testThreadID)
	if err != nil {
		_ = repository.Close()
		t.Fatal(err)
	}
	return repository, lease
}

func readCurrentFixture(t *testing.T, name string) []byte {
	t.Helper()
	content := readSessionFixtureFile(t, filepath.Join("testdata", "current", name))
	return content
}

func openFixtureRepository(t *testing.T, root string) *Repository {
	t.Helper()
	repository, err := OpenOrCreateRepository(root)
	requireNoError(t, err)
	return repository
}

func loadFixtureJournal(t *testing.T, ctx context.Context, lease *JournalLease) LoadResult {
	t.Helper()
	loaded, err := NewLoader().Load(ctx, lease)
	requireNoError(t, err)
	return loaded
}

func readSessionFixtureFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	requireNoError(t, err)
	return content
}

func decodeFixtureRecord(t *testing.T, content []byte) Record {
	t.Helper()
	record, err := DecodeRecord(content)
	requireNoError(t, err)
	return record
}

func requireNoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func withResultChecksum(t *testing.T, record Record) []byte {
	t.Helper()
	checksum, err := recordChecksum(record)
	requireNoError(t, err)
	record.Checksum = checksum
	encoded, err := codec.MarshalStable(record)
	requireNoError(t, err)
	return encoded
}

func TestGrepResultShapeAndReadyBindingBeforeRepair(t *testing.T) {
	lines := bytes.Split(readCurrentFixture(t, "results_no_output.jsonl"), []byte{'\n'})
	for _, kind := range []string{"count-in-content", "path-suffix", "empty-content", "empty-count"} {
		t.Run(kind, func(t *testing.T) {
			rec := decodeFixtureRecord(t, lines[14])
			p, err := DecodeToolCallResultPayload(rec)
			requireNoError(t, err)
			m := p.GrepMetadata
			if kind == "empty-content" {
				source, err := DecodeToolCallReadyPayload(decodeFixtureRecord(t, lines[8]))
				requireNoError(t, err)
				inv, err := source.Domain()
				requireNoError(t, err)
				mixed := p
				mixed.WriteMetadata = &WriteResultMetadataPayload{}
				if _, err = mixed.Domain(inv); err == nil {
					t.Fatal("direct mixed union accepted")
				}
			}
			switch kind {
			case "count-in-content":
				m.Matches[0].Count = 1
			case "path-suffix":
				m.Matches[0].RelativePath = "main.go"
			default:
				p.Preview = "No matches"
				p.Budget, err = tool.NewResultBudgetMetadata(tool.SafetyResultBytes, len(p.Preview), p.Budget.Reason())
				requireNoError(t, err)
				m.Matches = []GrepMatchPayload{}
				m.MatchingLines = 0
				if kind == "empty-count" {
					m.Mode = tool.GrepOutputCount
				}
			}
			loaded, err := loadResultPrefix(t, lines[:14], rec, p)
			if kind == "count-in-content" || kind == "path-suffix" {
				if err == nil {
					t.Fatal("invalid grep result line accepted")
				}
				return
			}
			requireNoError(t, err)
			plan, full := NewReplayPlanner().Plan(t.Context(), loaded)
			_, meta := NewReplayPlanner().PlanMetadata(t.Context(), loaded)
			mismatch := kind == "empty-count"
			if (full != nil) != mismatch || (meta != nil) != mismatch {
				t.Fatalf("mode binding: %v / %v", full, meta)
			}
			if full == nil && plan.Tools[1].Result.Budget() != p.Budget {
				t.Fatal("replay changed the frozen allowance")
			}
		})
	}
}

func TestInvalidToolResultFactsBeforeRepair(t *testing.T) {
	for _, test := range []struct {
		name, fixture string
		index         int
		rejectOnLoad  bool
	}{
		{"lost-truncation", "artifact_complete_tail", 10, true},
		{"output-before-start", "artifact_complete_tail", 10, false},
		{"absolute-read-path", "results_no_output", 15, true},
		{"matches-on-recovery", "results_no_output", 13, false},
		{"inflated-recovery", "rewrite_recovery", 16, false},
		{"altered-post-base", "post_hook_result", 11, false},
		{"altered-mcp-base", "mcp", 10, false},
		{"mcp-unsent-response", "mcp", 10, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			lines := bytes.Split(readCurrentFixture(t, test.fixture+".jsonl"), []byte{'\n'})
			rec := decodeFixtureRecord(t, lines[test.index])
			p, err := DecodeToolCallResultPayload(rec)
			requireNoError(t, err)
			prefix := lines[:test.index]
			switch test.name {
			case "lost-truncation":
				p.ExecMetadata.Truncated = false
			case "output-before-start":
				// 在原 started 的位置放置取消结果，保留原有的流统计与保存引用。
				prefix = prefix[:len(prefix)-1]
				rec = decodeFixtureRecord(t, lines[len(prefix)])
				rec.EventKind = EventToolCallResult
				p.Status, p.Code = tool.ResultCancelled, "cancelled_before_execution"
				p.ExecMetadata.Cancelled = true
			case "absolute-read-path":
				p.ReadMetadata.RelativePath = "/workspace/main.go"
			case "matches-on-recovery":
				p.Status, p.Code = tool.ResultOutcomeUncertain, "outcome_uncertain"
				p.Budget, err = tool.NewResultBudgetMetadata(tool.SafetyResultBytes, len(p.Preview), tool.BudgetRecovery)
			case "inflated-recovery":
				p.Budget, err = tool.NewResultBudgetMetadata(tool.SafetyResultBytes+1, len(p.Preview), tool.BudgetRecovery)
			case "mcp-unsent-response":
				prefix = prefix[:8]
				rec = decodeFixtureRecord(t, lines[8])
				rec.EventKind = EventToolCallResult
				p.Status, p.Code = tool.ResultError, "mcp_tool_error"
				p.MCPMetadata.Bytes, p.MCPMetadata.Representation = 0, ""
			case "altered-post-base", "altered-mcp-base":
				p.Budget, err = tool.NewResultBudgetMetadata(p.Budget.Allowance()-1, len(p.Preview), p.Budget.Reason())
			}
			requireNoError(t, err)
			loaded, err := loadResultPrefix(t, prefix, rec, p)
			if test.rejectOnLoad {
				if err == nil {
					t.Fatal("invalid result line accepted")
				}
				return
			}
			requireNoError(t, err)
			_, full := NewReplayPlanner().Plan(t.Context(), loaded)
			_, meta := NewReplayPlanner().PlanMetadata(t.Context(), loaded)
			if full == nil || meta == nil {
				t.Fatalf("invalid result accepted: %v / %v", full, meta)
			}
		})
	}
}

func loadResultPrefix(t *testing.T, prefix [][]byte, rec Record, p ToolCallResultPayload) (LoadResult, error) {
	t.Helper()
	body, err := codec.MarshalStable(p)
	requireNoError(t, err)
	rec.Payload = body
	content := append(bytes.Join(prefix, []byte{'\n'}), '\n')
	content = append(content, withResultChecksum(t, rec)...)
	content = append(content, '\n', '{')
	repo, lease := installCurrentFixture(t, content)
	t.Cleanup(func() {
		defer repo.Close()
		defer lease.Close()
		assertJournalBytes(t, repo, content)
	})
	loaded, err := NewLoader().Load(t.Context(), lease)
	if err == nil && !loaded.NeedsRepair() {
		t.Fatal("missing torn tail")
	}
	return loaded, err
}
