package session

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
)

func TestLoaderRepairsTruncatedFinalLineIdempotently(t *testing.T) {
	t.Parallel()
	// 第二条记录跨越读缓冲，覆盖旧缓冲后第一条记录和修复边界都应完整。
	committed := encodeTestBatch(t, 1, []RecordDraft{
		mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}),
		mustDraft(t, EventProviderNativeCommit, testTurnID, NativeCommitPayload{
			Provider: domain.ProviderOpenAI, Wire: "responses", Payload: json.RawMessage(`{"text":"` + strings.Repeat("a", 70<<10) + `"}`),
		}),
	})
	content := append(append([]byte(nil), committed...), []byte(`{"seq":3,"timestamp"`)...)
	loader, repository := writeRawJournal(t, content)
	defer repository.Close()
	first, err := loader.Load(context.Background(), testThreadID)
	requireNoError(t, err)
	if !first.Repair.Repaired || first.Repair.Kind != RepairHalfLine ||
		first.Repair.RemovedBytes == 0 || len(first.Records) != 2 {
		t.Fatalf("first repair = %#v, records = %d", first.Repair, len(first.Records))
	}
	_, encoded, err := EncodeRecord(first.Records[0])
	requireNoError(t, err)
	if !bytes.HasPrefix(committed, encoded) {
		t.Fatal("refilling the read buffer changed a previously decoded record")
	}
	assertJournalBytes(t, repository, committed)
	second, err := loader.Load(context.Background(), testThreadID)
	requireNoError(t, err)
	if second.Repair.Repaired || len(second.Records) != 2 || second.NextSequence != 3 {
		t.Fatalf("second repair = %#v, next = %d", second.Repair, second.NextSequence)
	}
}

func TestLoaderRepairsWholeTrailingIncompleteBatch(t *testing.T) {
	t.Parallel()
	committed := encodeTestBatch(t, 1, []RecordDraft{mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{})})
	firstOfTwo := encodeTestRecord(t, 2, 2, 0, 2, mustDraft(
		t, EventProviderNativeCommit, testTurnID,
		NativeCommitPayload{Provider: domain.ProviderOpenAI, Wire: "responses", Payload: json.RawMessage(`{}`)},
	))
	content := append(append([]byte(nil), committed...), firstOfTwo...)
	content = append(content, '\n')
	loader, repository := writeRawJournal(t, content)
	defer repository.Close()
	result, err := loader.Load(context.Background(), testThreadID)
	requireNoError(t, err)
	if !result.Repair.Repaired || result.Repair.Kind != RepairIncompleteBatch || len(result.Records) != 1 {
		t.Fatalf("Load() = %#v", result)
	}
	assertJournalBytes(t, repository, committed)
}

func TestLoaderRejectsAmbiguousEnvelopeAndMiddleCorruption(t *testing.T) {
	t.Parallel()
	valid := bytes.TrimSuffix(encodeTestBatch(t, 1, []RecordDraft{
		mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}),
	}), []byte{'\n'})
	fixtures := map[string][]byte{
		"duplicate":     bytes.Replace(valid, []byte(`"seq":1`), []byte(`"seq":1,"seq":1`), 1),
		"unknown":       bytes.Replace(valid, []byte(`,"checksum"`), []byte(`,"future":true,"checksum"`), 1),
		"trailing":      append(append([]byte(nil), valid...), []byte(` {}`)...),
		"invalid UTF-8": {0xff},
	}
	for name, line := range fixtures {
		name, line := name, line
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			content := append(append([]byte(nil), line...), '\n')
			loader, repository := writeRawJournal(t, content)
			defer repository.Close()
			if _, err := loader.Load(context.Background(), testThreadID); err == nil || !strings.Contains(err.Error(), "corrupted") {
				t.Fatalf("Load() error = %v", err)
			}
		})
	}

	middle := append(encodeTestBatch(t, 1, []RecordDraft{
		mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}),
	}), []byte("{bad json}\n")...)
	middle = append(middle, encodeTestBatch(t, 2, []RecordDraft{
		mustDraft(t, EventTurnFailed, testTurnID, TurnFailedPayload{Code: "failed"}),
	})...)
	loader, repository := writeRawJournal(t, middle)
	defer repository.Close()
	if _, err := loader.Load(context.Background(), testThreadID); err == nil || !strings.Contains(err.Error(), "corrupted") {
		t.Fatalf("Load(middle corruption) error = %v", err)
	}
}

func TestLoaderRejectsChecksumSequenceAndIdentityDrift(t *testing.T) {
	t.Parallel()
	base := mustDecodedRecord(t, EventTurnStarted, TurnStartedPayload{})
	base.TurnID = testTurnID
	base.Sequence = 1
	base.BatchID = 1
	base.BatchIndex = 0
	base.BatchSize = 1
	base.Timestamp = time.Unix(0, 0).UTC()
	_, encoded, err := EncodeRecord(base)
	requireNoError(t, err)

	t.Run("checksum", func(t *testing.T) {
		line := bytes.Replace(encoded, []byte(`"payload":{`), []byte(`"payload":{"changed":true,`), 1)
		loader, repository := writeRawJournal(t, append(line, '\n'))
		defer repository.Close()
		if _, err := loader.Load(context.Background(), testThreadID); err == nil || !strings.Contains(err.Error(), "checksum") {
			t.Fatalf("Load() error = %v", err)
		}
	})

	for name, mutate := range map[string]func(*Record){
		"sequence": func(record *Record) { record.Sequence, record.BatchID = 2, 2 },
		"thread": func(record *Record) {
			record.ThreadID = domain.ThreadID("00000000-0003-7000-8000-000000000004")
		},
		"session": func(record *Record) {
			record.SessionID = domain.SessionID("00000000-0004-7000-8000-000000000005")
		},
	} {
		name, mutate := name, mutate
		t.Run(name, func(t *testing.T) {
			record := base
			mutate(&record)
			_, line, encodeErr := EncodeRecord(record)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			content := append([]byte(nil), encoded...)
			content = append(content, '\n')
			if name == "session" {
				lineRecord := record
				lineRecord.Sequence, lineRecord.BatchID = 2, 2
				_, line, encodeErr = EncodeRecord(lineRecord)
				if encodeErr != nil {
					t.Fatal(encodeErr)
				}
				content = append(content, line...)
				content = append(content, '\n')
			} else {
				content = append([]byte(nil), line...)
				content = append(content, '\n')
			}
			loader, repository := writeRawJournal(t, content)
			defer repository.Close()
			if _, err := loader.Load(context.Background(), testThreadID); err == nil || !strings.Contains(err.Error(), "corrupted") {
				t.Fatalf("Load() error = %v", err)
			}
		})
	}
}

func encodeTestBatch(t *testing.T, start uint64, drafts []RecordDraft) []byte {
	t.Helper()
	var content bytes.Buffer
	for index, draft := range drafts {
		content.Write(encodeTestRecord(t, start+uint64(index), start, uint32(index), uint32(len(drafts)), draft))
		content.WriteByte('\n')
	}
	return content.Bytes()
}

func encodeTestRecord(
	t *testing.T,
	sequence uint64,
	batchID uint64,
	batchIndex uint32,
	batchSize uint32,
	draft RecordDraft,
) []byte {
	t.Helper()
	record, err := BuildRecord(
		Identity{SessionID: testSessionID, ThreadID: testThreadID},
		draft, sequence, time.Unix(0, 0).UTC(), batchID, batchIndex, batchSize,
	)
	requireNoError(t, err)
	_, encoded, err := EncodeRecord(record)
	requireNoError(t, err)
	return encoded
}

type testJournalLoader struct {
	loader *Loader
	lease  *JournalLease
}

func (loader *testJournalLoader) Load(ctx context.Context, _ domain.ThreadID) (LoadResult, error) {
	loaded, err := loader.loader.Load(ctx, loader.lease)
	if err == nil && loaded.NeedsRepair() {
		loaded.Repair, err = loader.loader.Repair(ctx, loader.lease, loaded)
	}
	return loaded, err
}

func writeRawJournal(t *testing.T, content []byte) (*testJournalLoader, *Repository) {
	t.Helper()
	repository, lease := installCurrentFixture(t, content)
	t.Cleanup(func() { _ = lease.Close() })
	return &testJournalLoader{loader: NewLoader(), lease: lease}, repository
}
