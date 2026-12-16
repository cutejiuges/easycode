package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/provider/openai"
	"easycode/internal/secret"
	"easycode/internal/session"
)

func TestPromptSubmitRecoveryClosesJournalBeforeLoadingHooks(t *testing.T) {
	fixture := readAppTestFile(t, "../session/testdata/current/prompt_submit_initial_session_start.jsonl")
	lines := bytes.SplitN(fixture, []byte{'\n'}, 6)
	prefix := append(bytes.Join(lines[:5], []byte{'\n'}), '\n')
	root, journalPath, thread := installPreviewFixture(t, prefix)
	workspace := privateAppTempDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("offline prompt recovery contacted the provider")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	cfg := config.Config{Provider: config.Provider{
		Family: domain.ProviderOpenAI, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("mock-hook-recovery-key"),
	}}

	var previous []byte
	for range 2 {
		ctx := context.Background()
		resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, string(thread), false, workspace, chatResourceHooks{
			loadHooks: func(context.Context, string, string) (domain.HookSnapshot, error) {
				content := readSwitchJournal(t, journalPath)
				rows := bytes.Split(bytes.TrimSuffix(content, []byte{'\n'}), []byte{'\n'})
				if len(rows) != 8 || !bytes.HasPrefix(content, prefix) {
					t.Fatal("prompt and turn recovery did not precede configuration loading")
				}
				for index, kind := range []session.EventKind{session.EventPromptSubmitHookClosed, session.EventTurnFailed} {
					record, err := session.DecodeRecord(rows[6+index])
					if err != nil || record.EventKind != kind {
						t.Fatalf("unexpected recovery fact %d: %v", 6+index, err)
					}
				}
				record, decodeErr := session.DecodeRecord(rows[5])
				if decodeErr != nil {
					t.Fatal(decodeErr)
				}
				finished, decodeErr := session.DecodeHookExecutionFinished(record)
				if decodeErr != nil || finished.Result.Origin != "recovery" ||
					finished.Result.Code != domain.HookOutcomeUncertain || finished.Result.ExitKnown {
					t.Fatalf("recovered run did not preserve uncertainty: %v", decodeErr)
				}
				return domain.NewHookSnapshot(nil, nil)
			},
		})
		if err := resources.close(ctx); err != nil {
			t.Fatal(err)
		}
		_, replay := loadToolLoopPlan(t, root, thread)
		if replay.InterruptedPromptSubmit != nil || replay.InterruptedTail != nil || len(replay.NativeCommits) != 0 {
			t.Fatal("recovery left work open or wrote native user input")
		}
		current := readSwitchJournal(t, journalPath)
		if previous != nil && !bytes.Equal(previous, current) {
			t.Fatal("second recovery modified the already closed prompt journal")
		}
		previous = current
	}
}

func TestAsyncContextRestoreKeepsNativeCursorsOutsideUserRecall(t *testing.T) {
	ctx := context.Background()
	fixture := readAppTestFile(t, "../session/testdata/current/async_context.jsonl")
	root, path, thread := installPreviewFixture(t, fixture)
	preview, _, err := previewSession(ctx, root, thread, defaultPreviewDependencies())
	if err != nil || len(preview.Messages) != 5 || preview.Messages[3].Message.Text != "second input" || len(preview.Messages[3].Message.Prompt) != 0 {
		t.Fatal("hook context leaked into session preview or displaced user input", err)
	}
	service, err := openSessionService(root)
	if err != nil {
		t.Fatal(err)
	}
	defer service.close()
	instance, err := openai.New(openai.Config{BaseURL: "https://example.invalid", Model: "fixture-model", APIKey: secret.New("fixture-key")})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	assembled, err := service.resume(ctx, testSessionProvider(instance, "responses"), "fixture-model", thread)
	if err != nil {
		t.Fatal(err)
	}
	if err := assembled.writer.Close(ctx); err != nil || !bytes.Equal(readSwitchJournal(t, path), fixture) {
		t.Fatal("restore modified committed history", err)
	}
	q := newTranscriptQueries(thread, nil)
	defer q.Close()
	if err := q.bindTranscript(assembled.conversation.(provider.TranscriptProjector), mustAppToolCatalog(t), assembled.nativeCommits, nil, nil); err != nil {
		t.Fatal(err)
	}
	query := protocol.TranscriptListQuery{ThreadID: thread, Mode: protocol.TranscriptMain, Limit: 5}
	main, err := q.ListTranscript(ctx, query)
	if err != nil || len(main.Items) != 5 || main.Items[4].Cursor.Sequence != 7 || main.Items[1].Text != "second input" {
		t.Fatal("detail filtered after main window", err)
	}
	query.Mode, query.Limit = protocol.TranscriptDetail, 3
	var cursors []protocol.TranscriptCursor
	for {
		page, err := q.ListTranscript(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if item.Kind != domain.TranscriptPromptContext && item.Kind != domain.TranscriptAsyncHookContext {
				continue
			}
			detail, err := q.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{ThreadID: thread, Cursor: item.Cursor, Source: protocol.TranscriptText, Limit: 4096})
			if err != nil || !bytes.Contains([]byte(detail.Text), []byte("shared fixture context")) || bytes.Contains([]byte(item.Text), []byte("fixture")) {
				t.Fatal("missing detail or unsafe list summary", err)
			}
			cursors = append(cursors, item.Cursor)
		}
		if !page.NextBefore.Valid() {
			break
		}
		query.Before = page.NextBefore
	}
	if len(cursors) != 3 || cursors[0] != (protocol.TranscriptCursor{Sequence: 34, Item: 1}) || cursors[1].Sequence != 31 || cursors[2].Sequence != 12 {
		t.Fatal("identical bodies lost distinct commit cursors", cursors)
	}
}
