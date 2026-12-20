package runtime

import (
	"context"
	"testing"

	"easycode/internal/provider"
	"easycode/internal/session"
)

func TestCacheObservationOnlyAfterDurableFinalize(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "sync failure"}[fail], func(t *testing.T) {
			conversation := &fakeConversation{stream: fixedStream(completedProviderEvent(t))}
			journal := &fakeJournal{}
			runtime := newTestRuntime(t, conversation, journal)
			checked := false
			journal.hook = func(drafts []session.RecordDraft) {
				for _, draft := range drafts {
					if draft.EventKind() == session.EventSampleUsage {
						checked = true
						if runtime.cache.snapshot.LastSample != nil || runtime.cache.snapshot.LastTurn != nil || runtime.threadUsage.Samples.Count() != 0 {
							t.Error("observation advanced before durable result")
						}
					}
				}
			}
			if fail {
				journal.failAt = 3
			}
			_, err := collectTurn(runtime, context.Background(), nil)
			if fail {
				if err == nil || runtime.cache.snapshot.LastSample != nil || runtime.cache.snapshot.LastTurn != nil || runtime.threadUsage.Samples.Count() != 0 {
					t.Fatal("Sync failure published success")
				}
				return
			}
			if err != nil || !checked || runtime.cache.snapshot.LastSample == nil || runtime.cache.snapshot.LastTurn == nil {
				t.Fatalf("missing durable observations: checked=%t err=%v", checked, err)
			}
			if runtime.cache.snapshot.LastSummary != nil {
				t.Fatal("sample counted as summary")
			}
			if usage, err := runtime.threadUsage.Samples.Total(); err != nil || usage != testRuntimeUsage(t) {
				t.Fatal("sample and turn total counted separately")
			}
			if err := runtime.cache.snapshot.Validate(); err != nil {
				t.Fatal(err)
			}
			before := runtime.cache.snapshot.LastTurn
			journal.hook = func(drafts []session.RecordDraft) {
				if drafts[len(drafts)-1].EventKind() == session.EventTurnCompleted {
					runtime.toolHistory = failedResultObserver{rejectNative: true}
				}
			}
			conversation.stream = fixedStream(completedProviderEvent(t))
			if _, err := collectTurn(runtime, t.Context(), nil); err == nil || !runtime.executionBlocked.Load() || runtime.cache.snapshot.LastTurn != before || runtime.threadUsage.Samples.Count() != 2 || journal.calls != 6 {
				t.Fatal("failed projection changed committed totals", err)
			}
		})
	}
}

var _ provider.Conversation = (*controlledConversation)(nil)
