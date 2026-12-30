package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/extension/hook"
	"easycode/internal/headless"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tool/builtin"
	"easycode/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
)

const preCompactFixtureFocus = "hook emphasis marker"

type compactionFixtureRunner struct {
	t          *testing.T
	runs       int
	blockFirst bool
	automatic  bool
	fork       bool
	post       bool
	postRuns   int
}

func (*compactionFixtureRunner) Preflight(context.Context) domain.HookCode { return domain.HookOK }

func (runner *compactionFixtureRunner) Run(_ context.Context, id domain.HookRunIdentity, declaration domain.HookDeclaration, input domain.HookInput, _ time.Duration) domain.HookExecution {
	runner.runs++
	stdin, err := input.Bytes()
	if id.Event == domain.HookPostCompact {
		runner.postRuns++
		want := `"compact_summary":"answer-2"`
		if runner.blockFirst {
			want = `"compact_summary":"short handoff"`
		}
		if runner.automatic && (!bytes.Contains(stdin, []byte(`"trigger":"auto"`)) ||
			!bytes.Contains(stdin, []byte(`"sample_index":0`)) || bytes.Contains(stdin, []byte("new-exact-correction"))) {
			runner.t.Error("PostCompact leaked a pending input or lost the automatic scope")
		}
		if err != nil || !bytes.Contains(stdin, []byte(want)) || bytes.Contains(stdin, []byte("archived task details")) ||
			bytes.Contains(stdin, []byte("custom_instructions")) || bytes.Contains(stdin, []byte("encrypted_content")) ||
			bytes.Contains(stdin, []byte("test signature")) || bytes.Contains(stdin, []byte("task_progress")) {
			runner.t.Error("PostCompact did not receive just the installed semantic summary")
		}
		return domain.HookExecution{Result: domain.HookRunResult{
			Identity: id, Status: domain.HookError, Code: domain.HookExitFailed, Origin: "execution",
			ExitKnown: true, ExitCode: 2, CleanupConfirmed: true, StderrBytes: 7,
		}}
	}
	trigger, instructions := `"trigger":"manual"`, `"custom_instructions":"preserve unfinished tests"`
	if runner.fork {
		instructions = `"custom_instructions":null`
	}
	if runner.automatic {
		trigger, instructions = `"trigger":"auto"`, `"custom_instructions":null`
	}
	if err != nil || !bytes.Contains(stdin, []byte(instructions)) || !bytes.Contains(stdin, []byte(trigger)) || bytes.Contains(stdin, []byte("archived task details")) || bytes.Contains(stdin, []byte("new-exact-correction")) {
		runner.t.Error("hook stdin lost or leaked compaction input")
	}
	stdout := []byte(`{"hookSpecificOutput":{"hookEventName":"PreCompact","summaryInstructions":"` + preCompactFixtureFocus + `"}}`)
	if runner.blockFirst && runner.runs == 1 {
		stdout = []byte(`{"continue":false}`)
	}
	parsed := hook.ParseExecution(id.Event, declaration.Reference.Feedback, 0, stdout, domain.HookRewriteContext{})
	return domain.HookExecution{Result: domain.HookRunResult{Identity: id, Status: parsed.Status, Code: parsed.Code, Origin: "execution", ExitKnown: true, CleanupConfirmed: true, StdoutBytes: int64(len(stdout))}, Feedback: parsed.Feedback}
}

// 命令交付后等待确定回执。到期先停止宿主投递，最终结果仍由资源持有者收取。
func stopCompactionSessionOnExpiry(ctx context.Context, res *chatResources) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = res.session.Shutdown(ctx)
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}

func TestPreCompactOpenAIHandshakeFallbackKeepsOneGateDecision(t *testing.T) {
	start := time.Now()
	history := strings.Repeat("archived task details ", 1000)
	var requests, handshakes, summaries atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		if r.Header.Get("Upgrade") == "websocket" {
			if handshakes.Add(1) != 1 || n != 2 || r.Method != http.MethodGet {
				t.Error("unexpected handshake")
			}
			w.WriteHeader(http.StatusUpgradeRequired)
			return
		}
		var wire struct {
			Input      []json.RawMessage `json:"input"`
			Previous   json.RawMessage   `json:"previous_response_id"`
			ToolChoice string            `json:"tool_choice"`
			Stream     bool              `json:"stream"`
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || codec.Unmarshal(body, &wire) != nil || !wire.Stream || wire.Previous != nil {
			t.Error("invalid streaming request")
			return
		}
		input := wire.Input
		if wire.ToolChoice == "none" {
			if summaries.Add(1) != 1 || n != 3 || len(input) != 3 || !bytes.Contains(input[0], []byte(history)) ||
				!bytes.Contains(input[1], []byte("short handoff")) || !bytes.Contains(input[2], []byte(`preserve unfinished tests\n\n`+preCompactFixtureFocus)) {
				t.Error("unexpected fallback or incomplete approved summary")
			}
		} else if n != 1 || len(input) != 1 || !bytes.Contains(input[0], []byte(history)) {
			t.Error("unexpected ordinary request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		serveStopAssistant(w, domain.ProviderOpenAI, "short handoff")
	})
	closeSession := func(res *chatResources) {
		began := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		t.Logf("closing total=%v", time.Since(start))
		err := res.close(ctx)
		t.Logf("cleanup elapsed=%v total=%v", time.Since(began), time.Since(start))
		if err != nil {
			t.Errorf("cleanup failed: %T", err)
		}
	}
	stage := func(name string, run func(context.Context)) {
		began := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		t.Logf("%s start total=%v", name, time.Since(start))
		defer func() {
			// 同步提交可能到期后才返回错误，提前失败也要保留该段的取消证据。
			t.Logf("%s elapsed=%v total=%v context=%v requests=%d upgrades=%d summaries=%d", name, time.Since(began), time.Since(start), ctx.Err(), requests.Load(), handshakes.Load(), summaries.Load())
		}()
		run(ctx)
		if deadline, _ := ctx.Deadline(); ctx.Err() != nil || !time.Now().Before(deadline) {
			t.Fatal("stage expired or canceled")
		}
		if t.Failed() {
			t.FailNow()
		}
	}
	var res *chatResources
	runner := &compactionFixtureRunner{t: t, blockFirst: true, post: true}
	lifetime := t.Context()
	stage("setup", func(ctx context.Context) {
		server := httptest.NewServer(handler)
		t.Cleanup(func() {
			server.Close()
			if !t.Failed() && (requests.Load() != 3 || handshakes.Load() != 1 || summaries.Load() != 1 || runner.runs != 3 || runner.postRuns != 1) {
				t.Fatal("unexpected request or hook count after shutdown")
			}
		})
		root, workspace := filepath.Join(t.TempDir(), "sessions"), privateAppTempDir(t)
		cfg := config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("fixture")}}
		seed, err := openChatResources(ctx, cfg, root, "", workspace)
		if err != nil {
			t.Fatalf("seed failed: %T", err)
		}
		func() {
			defer closeSession(seed)
			defer stopCompactionSessionOnExpiry(ctx, seed)()
			submitAppTurnContext(t, ctx, seed, history)
		}()
		if t.Failed() || ctx.Err() != nil {
			t.Fatal("seed did not finish in setup")
		}
		t.Logf("restore total=%v", time.Since(start))
		cfg = cacheFixtureConfigMode(t, cfg, true, "websocket_auto")
		res, err = openChatResourcesWithHooks(ctx, lifetime, headless.ModeInteractive, &cfg, dataPaths{sessionRoot: root}, string(seed.identity.ThreadID), false, workspace, compactionFixtureHooks(t, runner, "manual"))
		if err != nil {
			t.Fatalf("restore failed: %T", err)
		}
		t.Cleanup(func() { closeSession(res) })
		defer stopCompactionSessionOnExpiry(ctx, res)()
		if err := res.session.StartInteractive(lifetime); err != nil {
			t.Fatalf("interactive start: %T", err)
		}
	})
	var previous protocol.CommandResult
	for i, name := range []string{"deny", "fallback"} {
		stage(name, func(ctx context.Context) {
			defer stopCompactionSessionOnExpiry(ctx, res)()
			result, err := res.session.CompactContext(ctx, "preserve unfinished tests")
			if err != nil || result.Status() != protocol.CommandStatusAccepted || !result.CompactionID().Valid() || !result.RequestID().Valid() ||
				result.RequestID() == previous.RequestID() || result.CompactionID() == previous.CompactionID() {
				t.Fatal("invalid compaction admission")
			}
			previous = result
			t.Logf("%s accepted total=%v", name, time.Since(start))
			waitFallbackIdle(t, ctx, res, result, i == 0, start)
		})
		if i == 0 && (requests.Load() != 1 || runner.runs != 1 || runner.postRuns != 0) {
			t.Fatal("blocked compaction repeated a check or called provider")
		}
	}
}

// 终态和随后的快照共用一个消费者，查询期间仍能识别重复终态。
func waitFallbackIdle(t *testing.T, ctx context.Context, res *chatResources, result protocol.CommandResult, denied bool, start time.Time) {
	t.Helper()
	var last protocol.EventKind
	var query protocol.RequestID
	var queries int
	defer func() { t.Logf("last=%q queries=%d total=%v", last, queries, time.Since(start)) }()
	for {
		select {
		case item, open := <-res.session.Outputs():
			if !open {
				t.Fatal("host closed before idle")
			}
			event, _ := item.ContextEvent()
			switch {
			case event.Kind == protocol.EventContextSnapshot:
				snapshot, err := protocol.DecodeContextSnapshot(event)
				if err != nil || query == "" || item.RequestID() != query ||
					event.ThreadID != res.identity.ThreadID || event.SessionID != res.identity.SessionID {
					t.Fatal("invalid or uncorrelated idle snapshot")
				}
				if snapshot.Activity == "idle" {
					t.Logf("idle total=%v", time.Since(start))
					return
				}
			case event.CompactionID != "" || event.Kind == protocol.EventCompactionFailed || event.Kind == protocol.EventCompactionCompleted:
				last = event.Kind
				if query != "" || item.RequestID() != result.RequestID() || event.CompactionID != result.CompactionID() {
					t.Fatal("unexpected compaction event")
				}
				switch event.Kind {
				case protocol.EventHookTrustRequested:
					t.Logf("resolve trust total=%v", time.Since(start))
					request, err := protocol.DecodeHookTrustRequested(event)
					if err != nil || res.session.ResolveHookTrust(ctx, "", request, protocol.HookTrustSession) != nil {
						t.Fatal("trust response failed")
					}
					continue
				case protocol.EventCompactionCompleted:
					if denied {
						t.Fatal("blocked summary completed")
					}
				case protocol.EventCompactionFailed:
					failure, err := protocol.DecodeCompactionFailed(event)
					if !denied || err != nil || failure.Code != protocol.CompactionFailureHookDenied || !failure.Durable {
						t.Fatal("unexpected compaction failure")
					}
				default:
					continue
				}
				t.Logf("terminal=%s query idle total=%v", last, time.Since(start))
			default:
				continue
			}
			queries++
			query = protocol.RequestID(fmt.Sprintf("idle-%s-%d", result.RequestID(), queries))
			if r, err := res.session.QueryContext(ctx, query); err != nil || r.Status() != protocol.CommandStatusAccepted || r.RequestID() != query {
				t.Fatal("idle query rejected")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func compactionFixtureHooks(t *testing.T, runner *compactionFixtureRunner, matcher string) chatResourceHooks {
	t.Helper()
	return chatResourceHooks{
		interactiveApprovals: true,
		loadHooks: func(context.Context, string, string) (domain.HookSnapshot, error) {
			if matcher == "" {
				return domain.NewHookSnapshot(nil, nil)
			}
			scope, err := domain.ParseCompactionHookScope(matcher)
			if err != nil {
				return domain.HookSnapshot{}, err
			}
			declaration, err := domain.NewPreCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackModel, domain.HookDigest([]byte(matcher)), "compact-focus", scope, "fixture", 5)
			if err != nil {
				return domain.HookSnapshot{}, err
			}
			declarations := []domain.HookDeclaration{declaration}
			if runner.post {
				post, err := domain.NewPostCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, declaration.Reference.Revision, "observe-compact", scope, "fixture", 5)
				if err != nil {
					return domain.HookSnapshot{}, err
				}
				declarations = append(declarations, post)
			}
			return domain.NewHookSnapshot(declarations, nil)
		},
		newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
			return runner, nil
		},
	}
}

func compactionTextSample(family domain.ProviderFamily, sample int) []byte {
	var data bytes.Buffer
	serveWriteScenarioSample(&data, family, sample, nil)
	return data.Bytes()
}

func writeCompactionSample(w http.ResponseWriter, family domain.ProviderFamily, wire []byte) {
	w.Header().Set("Content-Type", "text/event-stream")
	if family == domain.ProviderAnthropic {
		wire = bytes.Replace(wire, []byte(`data: {"type":"message_stop"}`), []byte("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}"), 1)
	}
	_, _ = w.Write(wire)
}

func TestManualCompactionProvidersResumeEquivalent(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, body := recorder.record(t, r)
				compact := bytes.Contains(body, []byte(`"tool_choice"`))
				assertReasoningRequest(t, family, body, compact)
				if compact {
					writeCompactionSample(w, family, activeReasoningFixture(family, 2, false))
				} else {
					writeCompactionSample(w, family, compactionTextSample(family, 1))
				}
			}))
			defer server.Close()
			budget, _ := contextplan.NewBudget(200000, 16384, 100)
			cfg := config.Config{Provider: config.Provider{Family: family, BaseURL: server.URL, APIKey: secret.New("compaction-secret"), Model: "claude-test"}, ContextBudget: budget}
			cfg = reasoningFixtureConfig(t, cfg)
			var nextRequests [][]byte
			var nextObservations []protocol.CacheObservationPayload
			for _, scenario := range []struct {
				matcher  string
				resume   bool
				wantRuns int
			}{{}, {matcher: "auto"}, {matcher: "manual", wantRuns: 2}, {matcher: "manual", resume: true, wantRuns: 2}} {
				root, cwd := filepath.Join(t.TempDir(), "sessions"), t.TempDir()
				paths := dataPaths{sessionRoot: root}
				runner := &compactionFixtureRunner{t: t, post: scenario.matcher == "manual"}
				resources := mustOpenChatResourcesWithHooks(t, context.Background(), cfg, paths, "", false, cwd, compactionFixtureHooks(t, runner, scenario.matcher))
				requireNoError(t, resources.session.StartInteractive(context.Background()))
				appEffortTurn(t, resources, strings.Repeat("archived task details ", 1000), false)
				waitCompactionIdle(t, resources)
				var ordinaryFingerprint string
				if runner.post {
					queryCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					baseline := queryFixtureCacheSnapshot(t, queryCtx, resources, "pre-compaction-cache")
					cancel()
					if baseline.LastSample == nil {
						t.Fatal("missing ordinary sampling baseline")
					}
					ordinaryFingerprint = baseline.LastSample.NativeFingerprint
				}
				var model tea.Model = tui.NewModel(resources.startOperations(context.Background()), "test", resources.session)
				model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				model, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/compact preserve unfinished tests")})
				var command tea.Cmd
				model, command = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
				if command == nil {
					t.Fatal("TUI did not dispatch compact")
				}
				model, _ = model.Update(command())
				var result protocol.CommandResult
				for item := range resources.session.Outputs() {
					model, _ = model.Update(item)
					if accepted, ok := item.CommandResult(); ok && accepted.CommandKind() == protocol.CommandCompactContext {
						result = accepted
						break
					}
				}
				if result.Status() != protocol.CommandStatusAccepted {
					t.Fatal("TUI compaction not accepted")
				}
				started, completed, closed := 0, 0, 0
				var checkpointSequence uint64
				var installedRevision uint64
				for item := range resources.session.Outputs() {
					if event, ok := item.TurnEvent(); ok && event.Kind == protocol.EventAssistantReasoning {
						t.Fatal("compaction reasoning entered ordinary turn")
					}
					model, _ = model.Update(item)
					event, ok := item.ContextEvent()
					if !ok {
						continue
					}
					if event.CompactionID != result.CompactionID() {
						t.Fatal("compaction correlation lost")
					}
					if event.Kind == protocol.EventCompactionStarted {
						started++
					}
					if event.Kind == protocol.EventPostCompactInstalled {
						phase, err := protocol.DecodePostCompactInstalled(event)
						if err != nil || phase.Count != 1 || !runner.post || runner.postRuns != 0 {
							t.Fatal("invalid post install phase", err)
						}
						checkpointSequence = phase.CheckpointSequence
						installedRevision = phase.Revision
					}
					if event.Kind == protocol.EventHookTrustRequested {
						request, err := protocol.DecodeHookTrustRequested(event)
						requireNoError(t, err)
						if request.Declaration.Reference.Event == domain.HookPostCompact {
							cacheCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
							cache := queryFixtureCacheSnapshot(t, cacheCtx, resources, "post-compact-review-cache")
							assertInstalledContext(t, cacheCtx, resources, installedRevision)
							cancel()
							if cache.LastSummary == nil || cache.LastSummary.CompactionID != event.CompactionID ||
								cache.LastSample == nil || cache.LastSample.NativeFingerprint != ordinaryFingerprint ||
								cache.Activity != "compacting" || checkpointSequence == 0 {
								t.Fatal("post review did not observe committed cache and original sample baseline")
							}
						}
						requireNoError(t, resources.session.ResolveHookTrust(context.Background(), event.TurnID, request, protocol.HookTrustSession))
					}
					if event.Kind == protocol.EventPostCompactClosed {
						result, err := protocol.DecodePostCompactClosed(event)
						if err != nil || result.State != protocol.PostCompactFailed || result.CheckpointSequence != checkpointSequence ||
							result.Code != domain.HookExitFailed || result.Finished != 1 {
							t.Fatalf("unexpected post close: %+v %v", result, err)
						}
						closed++
					}
					if event.Kind == protocol.EventCompactionFailed {
						t.Fatalf("compaction failed: %s", event.Payload)
					}
					if event.Kind == protocol.EventCompactionCompleted {
						completed++
						break
					}
				}
				if started != 1 || completed != 1 || (closed == 1) != runner.post {
					t.Fatal("compaction lifecycle duplicated")
				}
				if !strings.Contains(model.View(), "Conversation compacted") {
					t.Fatal("TUI completion boundary missing")
				}
				waitCompactionIdle(t, resources)
				page, err := resources.transcriptQueries.ListTranscript(context.Background(), protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: resources.identity.ThreadID, Limit: 50})
				requireNoError(t, err)
				if len(page.Items) != 3 || page.Items[0].Kind != domain.TranscriptCompaction || page.Items[1].Kind != domain.TranscriptAssistant || page.Items[2].Kind != domain.TranscriptUser {
					t.Fatalf("full transcript lost: %#v", page.Items)
				}
				body, err := resources.transcriptQueries.ReadTranscriptBody(context.Background(), protocol.TranscriptBodyQuery{ThreadID: resources.identity.ThreadID, Cursor: page.Items[0].Cursor, Source: protocol.TranscriptText, Limit: 1024})
				if err != nil || body.Text != "answer-2" {
					t.Fatalf("summary detail=%q err=%v", body.Text, err)
				}
				thread := resources.identity.ThreadID
				journalPath, err := resources.service.repository.JournalPath(thread)
				requireNoError(t, err)
				if scenario.resume {
					closeAppTestResources(t, resources)
					journal := readAppTestFile(t, journalPath)
					writeJournalPrefix(t, journalPath, journal, checkpointSequence+1)
					resources = mustOpenChatResourcesWithHooks(t, context.Background(), cfg, paths, string(thread), false, cwd, compactionFixtureHooks(t, runner, scenario.matcher))
					if len(resources.history.Turns) != 1 || !strings.Contains(resources.history.Turns[0].Messages[0].Text, "archived task details") {
						t.Fatal("resume lost original user input")
					}
					requireNoError(t, resources.session.StartInteractive(context.Background()))
				}
				appEffortTurn(t, resources, "continue explicitly", false)
				cacheCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				cache := completionCacheSnapshot(t, cacheCtx, resources)
				if scenario.resume {
					usage := queryFixtureStatus(t, cacheCtx, resources, "status-resumed").Usage
					if usage.Samples.Count != 2 || usage.Compactions.Count != 1 || usage.FailedCompactions.Count != 0 || usage.UnavailableCompactions != 0 {
						t.Fatal("interrupted post observation changed committed usage")
					}
				}
				cancel()
				if cache.LastSample == nil {
					t.Fatal("continuation has no canonical request observation")
				}
				nextObservations = append(nextObservations, *cache.LastSample)
				closeAppTestResources(t, resources)
				if runner.runs != scenario.wantRuns {
					t.Fatalf("unexpected executions: %d", runner.runs)
				}
				if scenario.resume {
					loaded, plan := loadToolLoopPlan(t, root, thread)
					if len(plan.Compactions) != 1 || plan.Compactions[0].TerminalSequence != checkpointSequence || plan.HasIndependentRecovery() ||
						loaded.Records[checkpointSequence+1].EventKind != session.EventPostCompactHookClosed {
						t.Fatal("resume did not close the observed prefix at the original checkpoint")
					}
					closed, err := session.DecodePostCompactHookClosedPayload(loaded.Records[checkpointSequence+1])
					if err != nil || closed.State != protocol.PostCompactUncertain || closed.Finished != 0 {
						t.Fatalf("resume invented a result for the lone admission: %+v %v", closed, err)
					}
				}
				journal, err := os.ReadFile(journalPath)
				if err != nil || bytes.Contains(journal, []byte(preCompactFixtureFocus)) || bytes.Contains(journal, []byte("preserve unfinished tests")) {
					t.Fatalf("focus persisted in journal or journal unavailable: %v", err)
				}
				requests := recorder.snapshot()
				nextRequests = append(nextRequests, requests[len(requests)-1])
			}
			captured := recorder.snapshot()
			count := len(captured)
			if count != 12 {
				t.Fatalf("unexpected automatic continuation or regeneration: %d requests", count)
			}
			if !bytes.Equal(nextRequests[0], nextRequests[2]) || !bytes.Equal(nextRequests[2], nextRequests[3]) {
				t.Fatal("restored request differs from uninterrupted request")
			}
			if nextObservations[0].RequestFingerprint != nextObservations[2].RequestFingerprint || nextObservations[2].RequestFingerprint != nextObservations[3].RequestFingerprint ||
				nextObservations[0].NativeFingerprint != nextObservations[2].NativeFingerprint || nextObservations[2].NativeFingerprint != nextObservations[3].NativeFingerprint {
				t.Fatal("restored fingerprints differ from uninterrupted request")
			}
			if bytes.Contains(nextRequests[2], []byte("archived task details")) || bytes.Contains(nextRequests[2], []byte("preserve unfinished tests")) || bytes.Contains(nextRequests[2], []byte(preCompactFixtureFocus)) || !bytes.Contains(nextRequests[2], []byte("answer-2")) {
				t.Fatal("active window did not replace archived input")
			}
			if !bytes.Equal(captured[1], captured[4]) {
				t.Fatal("nonmatching declaration changed the summary request")
			}
			for _, index := range []int{1, 4, 7, 10} {
				assertExecutionInstructions(t, family, captured[index], "")
				assertExecutionInstructions(t, family, captured[index+1], contextplan.WorkModeInstructions(domain.WorkModeDefault))
				if !bytes.Contains(captured[index], []byte("preserve unfinished tests")) || !bytes.Contains(captured[index], []byte("archived task details")) {
					t.Fatal("summary request lost source or instructions")
				}
			}
			focus := []byte(`\n\n` + preCompactFixtureFocus)
			for _, index := range []int{7, 10} {
				if !bytes.Equal(bytes.Replace(captured[index], focus, nil, 1), captured[1]) {
					t.Fatal("checked summary altered data outside the authorized focus")
				}
			}
		})
	}
}

func assertInstalledContext(t *testing.T, ctx context.Context, resources *chatResources, revision uint64) {
	t.Helper()
	const id protocol.RequestID = "post-compact-review-context"
	if result, err := resources.session.QueryContext(ctx, id); err != nil || result.Status() != protocol.CommandStatusAccepted {
		t.Fatal("post review context query rejected", err)
	}
	snapshot, err := protocol.DecodeContextSnapshot(waitSwitchObservation(t, ctx, resources, protocol.EventContextSnapshot, id))
	if err != nil || snapshot.Revision != revision || snapshot.Activity != "compacting" {
		t.Fatalf("review observed the wrong context revision or activity: %+v %v", snapshot, err)
	}
	status := queryFixtureStatus(t, ctx, resources, "post-compact-review-status")
	if status.Effort.Activity != "compacting" || status.Window == nil || status.Window.Total.Tokens == nil || snapshot.Total.Tokens == nil ||
		*status.Window.Total.Tokens != *snapshot.Total.Tokens || status.Usage.Samples.Count != 1 || status.Usage.Compactions.Count != 1 {
		t.Fatal("post review did not observe the installed window and committed usage together")
	}
}

// waitCompactionIdle 通过真实只读控制快照等待 owner 收到 worker 清理完成，不猜测调度时序。
func waitCompactionIdle(t *testing.T, resources *chatResources) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		requestID, err := domain.GenerateInputID()
		requireNoError(t, err)
		if _, err := resources.session.QueryContext(ctx, protocol.RequestID("test-context-"+string(requestID))); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case item := <-resources.session.Outputs():
				event, ok := item.ContextEvent()
				if !ok || event.Kind != protocol.EventContextSnapshot {
					continue
				}
				snapshot, err := protocol.DecodeContextSnapshot(event)
				requireNoError(t, err)
				if snapshot.Activity == "idle" {
					return
				}
			case <-ctx.Done():
				t.Fatal("owner did not finish cleanup")
			}
			break
		}
	}
}
