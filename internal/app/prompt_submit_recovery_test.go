package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"

	"easycode/internal/provider/openai"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/session/catalog"
	"easycode/internal/tool/builtin"
)

func TestPromptSubmitRecoveryClosesJournalBeforeLoadingHooks(t *testing.T) {
	fixture := readAppTestFile(t, "../session/testdata/current/prompt_submit_initial_session_start.jsonl")
	lines := bytes.SplitN(fixture, []byte{'\n'}, 6)
	prefix := append(bytes.Join(lines[:5], []byte{'\n'}), '\n')
	workspace := privateAppTempDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("offline prompt recovery contacted the provider")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	cfg := config.Config{Provider: config.Provider{
		Family: domain.ProviderOpenAI, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("mock-hook-recovery-key"),
	}}

	prefix = liveServiceHistory(t, prefix, cfg.Provider.ServiceID())
	root, journalPath, thread := installPreviewFixture(t, prefix)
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
		if replay.HasRecoveryWork() || len(replay.NativeCommits) != 0 {
			t.Fatal("recovery left work open or wrote native user input")
		}
		current := readSwitchJournal(t, journalPath)
		if previous != nil && !bytes.Equal(previous, current) {
			t.Fatal("second recovery modified the already closed prompt journal")
		}
		previous = current
	}
	t.Run("old async run survives prompt compensation", func(t *testing.T) {
		raw := liveServiceHistory(t, readAppTestFile(t, "../session/testdata/current/async_context.jsonl"), cfg.Provider.ServiceID())
		root, path, thread := installPreviewFixture(t, raw)
		source, _ := loadToolLoopPlan(t, root, thread)
		// 保留第 13 行的准入，略去结束和手动压缩。同一实例开始新回合并中断提示检查。
		prefix := bytes.Clone(prefixLines(raw, 13))
		for i, index := range []int{14, 15, 16, 21, 22, 23} {
			r := source.Records[index]
			if r.EventKind == session.EventTurnStarted {
				r.Payload = source.Records[4].Payload
			}
			r.Sequence = uint64(14 + i)
			r.BatchID = r.Sequence - uint64(r.BatchIndex)
			_, line, err := session.EncodeRecord(r)
			if err != nil {
				t.Fatal(err)
			}
			prefix = append(append(prefix, line...), '\n')
		}
		writeAppTestFile(t, path, prefix, 0600)
		service := mustOpenSessionService(t, root)
		defer service.close()
		// 模拟已写入普通中断终态、尚未向 Runtime 交接异步草稿时退出。
		binding := testSessionProvider(&fakeProviderFactory{Provider: fixtureProvider(t)}, "responses")
		binding.serviceID = cfg.Provider.ServiceID()
		first, err := service.resume(t.Context(), binding, cfg.Provider.Model, thread)
		if err != nil || first.writer.Close(t.Context()) != nil || len(first.hookRecovery) != 1 {
			t.Fatal("missing deferred async closure", err)
		}
		cut, plan := loadAppPlan(t, service, thread)
		_, pendingPrompt := plan.PendingPromptSubmit()
		deferred, err := plan.InterruptedHookRuns(true)
		if err != nil || len(deferred) != 1 || len(cut.Records) != 22 || cut.Records[20].EventKind != session.EventPromptSubmitHookClosed || cut.Records[21].EventKind != session.EventTurnFailed ||
			plan.TurnRecovery() != nil || !plan.HasIndependentRecovery() || pendingPrompt {
			t.Fatal("unexpected order before async handoff")
		}
		durable := readAppTestFile(t, path)
		for range 2 {
			resumed := mustOpenChatResources(t, t.Context(), cfg, root, string(thread), workspace)
			closeAppTestResources(t, resumed)
			after, plan := loadAppPlan(t, service, thread)
			if len(after.Records) != 23 || after.Records[22].TurnID != source.Records[12].TurnID || plan.HasRecoveryWork() ||
				!bytes.HasPrefix(readAppTestFile(t, path), durable) || !bytes.Equal(after.Records[22].Payload, first.hookRecovery[0].PayloadBytes()) {
				t.Fatal("reopen did not settle exactly the original outstanding run")
			}
			durable = readAppTestFile(t, path)
		}
	})
}

func TestAsyncContextRestoreKeepsNativeCursorsOutsideUserRecall(t *testing.T) {
	ctx := context.Background()
	fixture := readAppTestFile(t, "../session/testdata/current/async_context.jsonl")
	root, path, thread := installPreviewFixture(t, fixture)
	preview, _, err := previewSession(ctx, root, thread, defaultPreviewDependencies())
	if err != nil || len(preview.Messages) != 5 || preview.Messages[3].Message.Text != "second input" || len(preview.Messages[3].Message.Prompt) != 0 {
		t.Fatal("hook context leaked into session preview or displaced user input", err)
	}
	service := mustOpenSessionService(t, root)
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
	if err := q.bindTranscript(assembled.projector, mustAppToolCatalog(t), assembled.nativeCommits, nil, nil); err != nil {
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

// 通过命令上下文关闭确认后台结果已经入队，第二个运行留到续轮提交之后。
type asyncPromptRunner struct {
	release chan struct{}
	queued  chan (<-chan struct{})
}

func (*asyncPromptRunner) Preflight(context.Context) domain.HookCode { return domain.HookOK }
func (r *asyncPromptRunner) Run(ctx context.Context, id domain.HookRunIdentity, d domain.HookDeclaration, _ domain.HookInput, _ time.Duration) domain.HookExecution {
	out := domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: domain.HookContinue, Code: domain.HookOK, ExitKnown: true, CleanupConfirmed: true, Origin: "execution"}}
	if d.Reference.ID == "feedback" {
		r.queued <- ctx.Done()
		select {
		case <-r.release:
		case <-ctx.Done():
		}
		out.Feedback, _ = domain.NewHookFeedbackCandidate("unique async note")
	} else {
		<-ctx.Done()
	}
	return out
}

func TestRestoreAsyncContinuationAfterTools(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			runner := &asyncPromptRunner{make(chan struct{}), make(chan (<-chan struct{}), 1)}
			var requests requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, _ := requests.record(t, r)
				if n == 1 {
					close(runner.release)
					select {
					case done := <-runner.queued:
						select {
						case <-done:
						case <-ctx.Done():
							return
						}
					case <-ctx.Done():
						return
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if family == domain.ProviderOpenAI {
					writeOpenAIToolLoopSample(w, n+1)
				} else {
					writeAnthropicToolLoopSample(w, n+1)
				}
			}))
			defer server.Close()
			work := t.TempDir()
			writeAppTestFile(t, filepath.Join(work, "README.md"), []byte("pre-crash\n"), 0600)
			root := filepath.Join(privateAppTempDir(t), "sessions")
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: "claude-test", BaseURL: server.URL, APIKey: secret.New("fixture")}}, true)
			var ds []domain.HookDeclaration
			for _, id := range []string{"feedback", "pending"} {
				d, err := domain.NewHookCommand(domain.HookReference{Source: domain.HookSourceUser, Event: domain.HookUserPromptSubmit, Feedback: domain.HookFeedbackModel, Revision: domain.HookDigest(nil), ID: id, TimeoutSeconds: 10, Async: true}, domain.NewUserPromptSubmitHookScope(), "true")
				if err != nil {
					t.Fatal(err)
				}
				ds = append(ds, d)
			}
			source := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, "", false, work, chatResourceHooks{
				interactiveApprovals: true,
				loadHooks: func(context.Context, string, string) (domain.HookSnapshot, error) {
					return domain.NewHookSnapshot(ds, nil)
				},
				newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
					return runner, nil
				},
			})
			mustStartTUIControlSession(t, ctx, source)
			for _, d := range ds {
				ref := d.Reference
				cmd, err := protocol.NewManageHooksCommand(protocol.RequestID(ref.ID), protocol.HookControl{Expected: source.session.HookView().Version, Action: protocol.HookReviewTrust, Reference: ref})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = source.session.ManageHooks(ctx, cmd); err != nil {
					t.Fatal(err)
				}
			}
			events, err := submitInteractiveFixture(t, source.session, ctx, "read")
			if err != nil {
				t.Fatal(err)
			}
			for event := range events {
				if event.Kind == protocol.EventTurnFailed {
					t.Fatal(string(event.Payload))
				}
			}
			thread := source.identity.ThreadID
			path, err := source.service.repository.JournalPath(thread)
			if err != nil {
				t.Fatal(err)
			}
			closeAppTestResources(t, source)
			loaded, plan := loadToolLoopPlan(t, root, thread)
			if len(requests.snapshot()) != 3 || len(plan.Turns) != 1 || plan.Turns[0].State != session.ReplayedTurnCompleted || len(plan.SampleUsages) != 3 {
				t.Fatal("missing successful continuation")
			}
			seq := plan.SampleUsages[1].Sequence + 1
			delivery := loaded.Records[seq-1]
			commit, err := session.DecodeNativeCommitPayload(delivery)
			if err != nil || commit.Async == nil || commit.Async.Placement != domain.AsyncContinuation || delivery.BatchSize != 3 || delivery.BatchIndex != 2 {
				t.Fatal("not a continuation", err)
			}
			baseline := readAppTestFile(t, path)
			writeJournalPrefix(t, path, baseline, seq-1)
			torn, prior := loadToolLoopPlan(t, root, thread)
			paired, ok := prior.TurnRecovery().(session.ToolRecoveryPlan)
			if !torn.NeedsRepair() || !ok || !paired.Outputs().Committed() || len(prior.SampleUsages) != 1 {
				t.Fatal("partial continuation survived")
			}
			writeJournalPrefix(t, path, baseline, seq)
			prefix := readAppTestFile(t, path)
			rows, report, err := loadSessionList(ctx, dataPaths{sessionRoot: root, catalogPath: filepath.Join(filepath.Dir(root), "catalog.json")}, catalog.ListQuery{Scope: catalog.ListAllDirectories}, "", defaultSessionListDependencies())
			if err != nil || rows.Len() != 1 || report.Invalid != 0 {
				t.Error("catalog missed interrupted turn", report, err)
			}
			preview, _, err := previewSession(ctx, root, thread, defaultPreviewDependencies())
			if err != nil || !preview.Incomplete || !bytes.Equal(prefix, readAppTestFile(t, path)) {
				t.Fatal("invalid preview", err)
			}
			for _, m := range preview.Messages {
				if bytes.Contains([]byte(m.Message.Text), []byte("unique async note")) {
					t.Fatal("feedback in recall")
				}
			}
			first := mustOpenChatResources(t, ctx, cfg, root, string(thread), work)
			closeAppTestResources(t, first)
			recovered := readAppTestFile(t, path)
			loaded, plan = loadToolLoopPlan(t, root, thread)
			failure, err := session.DecodeTurnFailedPayload(loaded.Records[seq])
			if err != nil || failure.Code != "session_interrupted" || len(loaded.Records) != int(seq)+2 || len(plan.SampleUsages) != 2 || len(plan.Tools) != 1 || plan.HasRecoveryWork() {
				t.Fatal("invalid recovery", err)
			}
			// 第二次中断发生在回合终态之后、另一个后台运行结算之前。
			writeJournalPrefix(t, path, recovered, seq+1)
			resumed := mustOpenChatResources(t, ctx, cfg, root, string(thread), work)
			defer resumed.close(ctx)
			againRoot := copyCompletionJournal(t, thread, readAppTestFile(t, path))
			loaded, plan = loadToolLoopPlan(t, againRoot, thread)
			last, err := session.DecodeHookRunFinished(loaded.Records[len(loaded.Records)-1])
			if err != nil || last.Result.Origin != "recovery" || last.Result.Identity.RunID == commit.Async.Receipts[0].RunID || len(loaded.Records) != int(seq)+2 || len(plan.Turns) != 1 || plan.HasRecoveryWork() {
				t.Fatal("background replay", err)
			}
			again := mustOpenChatResources(t, ctx, cfg, againRoot, string(thread), work)
			defer again.close(ctx)
			if len(requests.snapshot()) != 3 {
				t.Fatal("recovery made a request")
			}
			againPath, err := again.service.repository.JournalPath(thread)
			if err != nil || !bytes.Equal(readAppTestFile(t, path), readAppTestFile(t, againPath)) {
				t.Fatal("repeated recovery changed journal", err)
			}
			for _, host := range []*chatResources{resumed, again} {
				mustStartTUIControlSession(t, ctx, host)
			}
			compareFollowUpObservations(t, ctx, resumed, again)
			b := requests.snapshot()
			if len(b) != 5 || !bytes.Equal(b[3], b[4]) || bytes.Count(b[3], []byte("unique async note")) != 1 || !bytes.Contains(b[3], []byte("pre-crash")) {
				t.Fatal("recovery changed native history")
			}
			// 两次恢复可能同时丢失同一条记录。用中断前已发出的请求独立核对原生顺序。
			history := func(body []byte) []json.RawMessage {
				var request struct{ Input, Messages []json.RawMessage }
				if err := codec.Unmarshal(body, &request); err != nil {
					t.Fatal(err)
				}
				if family == domain.ProviderOpenAI {
					return request.Input
				}
				return request.Messages
			}
			live, restored := history(b[2]), history(b[3])
			// 新输入会移走 Anthropic 反馈上的缓存标记，前面的输入、调用、结果和回答应逐字节一致。
			note := []byte("unique async note")
			if len(live) != 5 || len(restored) != 6 ||
				!bytes.Contains(live[4], note) || !bytes.Contains(restored[4], note) || !bytes.Contains(restored[5], []byte("again")) {
				t.Fatal("restored request lost the live continuation prefix")
			}
			for i := range 4 {
				if !bytes.Equal(live[i], restored[i]) {
					t.Fatalf("native item %d changed during recovery", i)
				}
			}
		})
	}
}
