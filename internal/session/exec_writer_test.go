package session

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"easycode/internal/tool"
)

func TestExecLedgerWriteAndSyncFailuresPoisonBeforeAcknowledgement(t *testing.T) {
	invocation := replayExecInvocation(t)
	ready, err := NewToolCallReadyDraft(testTurnID, invocation, 0, 0)
	requireNoError(t, err)
	approval := mustPatchApprovalDraft(t, invocation, tool.NewCandidateFingerprint([]byte("candidate")), tool.ApprovalOutcomeAllowOnce)
	started, err := NewToolExecutionStartedDraft(testTurnID, invocation.InvocationID())
	requireNoError(t, err)
	result := replayExecResult(t, invocation, tool.ResultSuccess, "ok")
	exec, _ := invocation.Exec()
	b := BackgroundCommand{testTurnID, 5, exec, tool.ExecModelPreviewBytes}
	finished, err := NewBackgroundExecFinishedDraft(b, tool.InputResultRecovery, b.Interrupted())
	requireNoError(t, err)
	const golden = `{"invocation_id":"01890f3e-7bcd-7abc-8abc-0123456789ad","receipt_sequence":5,"source":"recovery","status":"outcome_uncertain","code":"background_interrupted","preview":"The session ended before the background command's outcome was recorded. Its exit status is unknown.","exec_metadata":{"stdout_saving":{"status":"not_needed","reason":"","descriptor":null},"stderr_saving":{"status":"not_needed","reason":"","descriptor":null},"workdir":"src","exit_code":0,"exit_known":false,"duration_ms":0,"stdout_observed":0,"stdout_retained":0,"stderr_observed":0,"stderr_retained":0,"timed_out":false,"cancelled":false,"truncated":false}}`
	if string(finished.PayloadBytes()) != golden {
		t.Fatal("unexpected recovery encoding", string(finished.PayloadBytes()))
	}
	f := newReplayFixture(t)
	f.appendMetadata()
	f.appendBatch(mustDraft(t, EventTurnStarted, testTurnID, TurnStartedPayload{}))
	f.appendInitialInputs(testTurnID)
	record, err := BuildRecord(Identity{SessionID: testSessionID, ThreadID: testThreadID}, finished, f.next, time.Unix(0, 0).UTC(), f.next, 0, 1)
	requireNoError(t, err)
	future := record
	future.Sequence, future.BatchID = b.Receipt, b.Receipt
	if _, err := DecodeRecord(withResultChecksum(t, future)); err == nil {
		t.Fatal("accepted settlement at receipt sequence")
	}
	record.Payload = bytes.Replace([]byte(golden), []byte(`"exit_known":false`), []byte(`"exit_known":true`), 1)
	var bad []byte
	for _, row := range f.records {
		bad = append(append(bad, withResultChecksum(t, row)...), '\n')
	}
	bad = append(append(bad, withResultChecksum(t, record)...), []byte("\n{\"seq\":")...)
	repo, lease := installCurrentFixture(t, bad)
	defer repo.Close()
	defer lease.Close()
	if _, err := NewLoader().Load(t.Context(), lease); err == nil {
		t.Fatal("invented recovery exit before torn tail")
	}
	assertJournalBytes(t, repo, bad)
	for _, draft := range []RecordDraft{ready, approval, started, result, finished} {
		for _, syncFailure := range []bool{false, true} {
			t.Run(string(draft.EventKind())+map[bool]string{false: "/write", true: "/sync"}[syncFailure], func(t *testing.T) {
				file := &memoryJournalFile{shortWrite: !syncFailure}
				if syncFailure {
					file.syncErr = errors.New("injected Sync failure")
				}
				writer, err := startJournalWriter(file, Identity{SessionID: testSessionID, ThreadID: testThreadID}, f.next, func() time.Time { return time.Unix(0, 0).UTC() })
				requireNoError(t, err)
				defer writer.Close(context.Background())
				if records, err := writer.AppendBatch(context.Background(), []RecordDraft{draft}); err == nil || len(records) != 0 || !writer.Poisoned() {
					t.Fatal("failed durable fact was acknowledged")
				}
				before := file.writeCount
				if _, err := writer.AppendBatch(context.Background(), []RecordDraft{draft}); err == nil || file.writeCount != before {
					t.Fatal("poisoned writer retried a fact")
				}
			})
		}
	}
}
