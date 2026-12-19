//go:build darwin

package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tool/builtin"
	"easycode/internal/tui"
)

func TestSessionStartRealRunnerBothProvidersAndCheckpointRestore(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
		for _, trigger := range []string{"manual", "auto"} {
			t.Run(string(family)+"/"+trigger, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				workspace, root := t.TempDir(), filepath.Join(t.TempDir(), "sessions")
				writeSessionStartFixture(t, workspace, false)
				var recorder requestRecorder
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
					_, body := recorder.record(t, request)
					w.Header().Set("Content-Type", "text/event-stream")
					text := "ordinary-answer"
					if bytes.Contains(body, []byte(`"tool_choice":"none"`)) || bytes.Contains(body, []byte(`"tool_choice":{"type":"none"}`)) {
						text = "independent-summary"
					}
					serveStopAssistant(w, family, text)
				}))
				defer server.Close()
				cfg := config.Config{Provider: config.Provider{Family: family, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("private-session-start-key")}}
				if trigger == "auto" {
					cfg.ContextBudget, _ = contextplan.NewBudget(22000, 0, 0)
				}
				cfg = cacheFixtureConfig(t, cfg, true)
				open := func(thread string, interactive bool) *chatResources {
					resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, thread, false, workspace, chatResourceHooks{interactiveApprovals: interactive})
					t.Cleanup(func() { _ = resources.close(context.Background()) })
					if interactive {
						if err := resources.session.StartInteractive(ctx); err != nil {
							t.Fatal(err)
						}
					}
					return resources
				}
				close := func(resources *chatResources) {
					closeAppTestResources(t, resources)
				}
				first := open("", true)
				thread := first.identity.ThreadID
				journalPath, err := first.service.repository.JournalPath(thread)
				if err != nil {
					t.Fatal(err)
				}
				if got := runSessionStartFixtureTurn(t, ctx, first, "first-user "+strings.Repeat("substantial history ", 2850)); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartStartup}) {
					t.Fatal("new session used wrong source", got)
				}
				close(first)
				resumed := open(string(thread), true)
				if trigger == "manual" {
					result, err := resumed.session.CompactContext(ctx, "")
					if err != nil || result.Status() != protocol.CommandStatusAccepted {
						t.Fatal("manual compaction admission", result.Status(), err)
					}
					got, postClosed := sessionStartFixtureEvents(t, ctx, resumed, protocol.EventCompactionCompleted)
					if !postClosed || !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartCompact}) {
						t.Fatal("manual compaction lost post-then-compact ordering", got, postClosed)
					}
					close(resumed)
					resumed = open(string(thread), true)
				}
				want := []domain.SessionStartSource{domain.SessionStartResume}
				if trigger == "auto" {
					want = []domain.SessionStartSource{domain.SessionStartCompact, domain.SessionStartResume}
				}
				if got := runSessionStartFixtureTurn(t, ctx, resumed, "resumed-exact-user "+strings.Repeat("correction ", 500)); !slices.Equal(got, want) {
					t.Fatal("wrong compact/resume source order", got)
				}
				close(resumed)
				captured := recorder.snapshot()
				if len(captured) != 3 || !bytes.Contains(captured[0], []byte("context-startup")) || !bytes.Contains(captured[1], []byte("context-startup")) || bytes.Contains(captured[1], []byte("context-compact")) || bytes.Contains(captured[1], []byte("resumed-exact-user")) {
					t.Fatal("unexpected first sample or old-window summary", len(captured))
				}
				continuation := captured[2]
				summary, compact, resume, realInput := bytes.Index(continuation, []byte("independent-summary")), bytes.Index(continuation, []byte("context-compact")), bytes.Index(continuation, []byte("context-resume")), bytes.Index(continuation, []byte("resumed-exact-user"))
				if summary < 0 || summary >= compact || compact >= resume || resume >= realInput || bytes.Contains(continuation, []byte("context-startup")) || bytes.Count(continuation, []byte("context-compact")) != 1 {
					t.Fatal("wrong native continuation order", summary, compact, resume, realInput)
				}
				before, err := os.ReadFile(journalPath)
				if err != nil || bytes.Contains(before, []byte("RAW-SESSION-START-STDERR")) || bytes.Contains(before, []byte("private-session-start-key")) {
					t.Fatal("unsafe saved session", err)
				}
				loaded, plan := loadToolLoopPlan(t, root, thread)
				if len(plan.Compactions) != 1 {
					t.Fatal("expected one verified checkpoint", len(plan.Compactions))
				}
				headless := open(string(thread), false)
				close(headless)
				after, err := os.ReadFile(journalPath)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("offline restore changed completed facts", err)
				}
				if trigger == "manual" && family == domain.ProviderOpenAI {
					assertInterruptedCompactSessionStart(t, ctx, cfg, workspace, before, loaded, nil)
				}
				if len(recorder.snapshot()) != len(captured) {
					t.Fatal("restoring context dispatched a provider request")
				}
			})
		}
	}
}

func TestSessionStartBranchUsesDeferredResumeContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	workspace, home := privateAppTempDir(t), privateAppTempDir(t)
	writeSessionStartFixture(t, workspace, false)
	var recorder requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, body := recorder.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		answer := "fixture-answer"
		if bytes.Contains(body, []byte(`"tool_choice":"none"`)) {
			answer = "retained-manual-summary"
			if bytes.Contains(body, []byte("retained-followup")) {
				answer = "excluded-auto-summary"
			}
		}
		serveStopAssistant(w, domain.ProviderOpenAI, answer)
	}))
	defer server.Close()
	cfg := config.Config{Provider: config.Provider{
		Family: domain.ProviderOpenAI, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("branch-context-fixture"),
	}}
	cfg.ContextBudget, _ = contextplan.NewBudget(22000, 0, 0)
	paths := dataPaths{sessionRoot: filepath.Join(home, "sessions"), catalogPath: filepath.Join(home, "catalog.json")}
	owner, source, candidates := startBranchFixture(t, ctx, cfg, paths, workspace)
	if got := runSessionStartFixtureTurn(t, ctx, source, "source prompt "+strings.Repeat("foundational history ", 900)); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartStartup}) {
		t.Fatal("source did not commit startup context", got)
	}
	waitCompactionIdle(t, source)
	if result, err := source.session.CompactContext(ctx, ""); err != nil || result.Status() != protocol.CommandStatusAccepted {
		t.Fatal("manual checkpoint admission failed", err)
	}
	if got, _ := sessionStartFixtureEvents(t, ctx, source, protocol.EventCompactionCompleted); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartCompact}) {
		t.Fatal("manual checkpoint did not commit compact context", got)
	}
	waitCompactionIdle(t, source)
	if got := runSessionStartFixtureTurn(t, ctx, source, "retained-followup "+strings.Repeat("retained detail ", 500)); len(got) != 0 {
		t.Fatal("retained follow-up unexpectedly compacted", got)
	}
	waitCompactionIdle(t, source)
	sourcePath, err := source.service.repository.JournalPath(source.identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	retained := readSwitchJournal(t, sourcePath)
	selected := "excluded-rewind-prompt " + strings.Repeat("substantial history ", 2850)
	if got := runSessionStartFixtureTurn(t, ctx, source, selected); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartCompact}) {
		t.Fatal("selected turn did not commit automatic checkpoint context", got)
	}
	waitCompactionIdle(t, source)
	durable := readSwitchJournal(t, sourcePath)
	if !bytes.Contains(durable[len(retained):], []byte("excluded-auto-summary")) {
		t.Fatal("selected turn did not include the excluded automatic checkpoint")
	}
	branch := activateHistoricalBranchFixture(t, ctx, owner, source, candidates, 1, selected)
	path, err := branch.service.repository.JournalPath(branch.identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	seed := readSwitchJournal(t, path)
	marker := switchJournalRecord(t, seed, false)
	if len(recorder.snapshot()) != 5 || marker.EventKind != session.EventThreadForked ||
		marker.Sequence != switchJournalRecord(t, retained, false).Sequence+1 ||
		!bytes.HasPrefix(seed, retained) || bytes.Contains(seed, []byte("excluded-auto-summary")) ||
		!bytes.Equal(readSwitchJournal(t, sourcePath), durable) {
		t.Fatal("branch did not retain precisely the closed scope before selected turn")
	}
	copyRoot, _ := installThreadFixture(t, seed, branch.identity.ThreadID)
	cold := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: copyRoot}, string(branch.identity.ThreadID), false, workspace, chatResourceHooks{interactiveApprovals: true})
	defer closeResumeTestResources(t, cold)
	if err := cold.session.StartInteractive(ctx); err != nil {
		t.Fatal(err)
	}
	for _, chat := range []*chatResources{branch, cold} {
		if got := runSessionStartFixtureTurn(t, ctx, chat, "branch prompt"); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartResume}) {
			t.Fatal("branch did not independently authorize resume context", got)
		}
		waitCompactionIdle(t, chat)
	}
	captured := recorder.snapshot()
	if len(captured) != 7 {
		t.Fatalf("wanted five original and two continuation requests, got %d", len(captured))
	}
	live, reopened := captured[5], captured[6]
	if !bytes.Equal(live, reopened) || bytes.Count(live, []byte("context-compact")) != 1 ||
		!bytes.Contains(live, []byte("retained-manual-summary")) || bytes.Contains(live, []byte("excluded-auto-summary")) ||
		bytes.Contains(live, []byte("excluded-rewind-prompt")) ||
		bytes.Count(live, []byte("context-resume")) != 1 || !bytes.Contains(live, []byte("branch prompt")) {
		t.Fatal("branch continuation changed inherited or newly authorized context")
	}
	// 空根本身不启动检查，同一个初态首次直入和独立重开使用不同来源。
	fresh, _ := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: 3, Source: branch.identity.ThreadID, Operation: tui.PickerFresh}, candidates)
	emptyPath, err := fresh.service.repository.JournalPath(fresh.identity.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	initial := readSwitchJournal(t, emptyPath)
	if bytes.Count(initial, []byte("\n")) != 2 || len(recorder.snapshot()) != len(captured) {
		t.Fatal("new root already ran a hook or a model request")
	}
	root, _ := installThreadFixture(t, initial, fresh.identity.ThreadID)
	restored := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, string(fresh.identity.ThreadID), false, workspace, chatResourceHooks{interactiveApprovals: true})
	defer closeResumeTestResources(t, restored)
	if err := restored.session.StartInteractive(ctx); err != nil {
		t.Fatal(err)
	}
	if got := runSessionStartFixtureTurn(t, ctx, fresh, "first new prompt"); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartStartup}) {
		t.Fatal("new root did not use startup", got)
	}
	if got := runSessionStartFixtureTurn(t, ctx, restored, "first restored prompt"); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartResume}) {
		t.Fatal("reopened empty root did not use resume", got)
	}
}

func writeSessionStartFixture(t *testing.T, workspace string, stop bool) {
	t.Helper()
	dir := filepath.Join(workspace, ".easycode")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	command := `input=$(cat); printf RAW-SESSION-START-STDERR >&2; case "$input" in *'"source":"startup"'*) source=startup ;; *'"source":"resume"'*) source=resume ;; *'"source":"compact"'*) source=compact ;; *) exit 2 ;; esac; printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"context-%s"}}' "$source"`
	hooks := map[string]any{
		"SessionStart": []any{map[string]any{"matcher": "*", "hooks": []any{map[string]any{"id": "context", "type": "command", "command": command, "feedback": "model"}}}},
		"PostCompact":  []any{map[string]any{"matcher": "manual", "hooks": []any{map[string]any{"id": "observer", "type": "command", "command": "cat >/dev/null; exit 7"}}}},
	}
	if stop {
		stopCommand := `input=$(cat); case "$input" in *'"sample_index":0'*) printf '%s' '{"decision":"block","reason":"stop-feedback-exact"}' ;; *) printf '{}' ;; esac`
		hooks["Stop"] = []any{map[string]any{"hooks": []any{map[string]any{"id": "completion", "type": "command", "command": stopCommand, "feedback": "model"}}}}
	}
	raw, err := codec.MarshalStable(map[string]any{"hooks": hooks})
	if err != nil {
		t.Fatal(err)
	}
	writeAppTestFile(t, filepath.Join(dir, "hooks.json"), raw, 0600)
}

func runSessionStartFixtureTurn(t *testing.T, ctx context.Context, resources *chatResources, text string) []domain.SessionStartSource {
	t.Helper()
	if result, err := appendInteractiveText(ctx, resources.session, text); err != nil || result.Status() != protocol.CommandStatusAccepted {
		t.Fatal("input admission", result.Status(), err)
	}
	got, _ := sessionStartFixtureEvents(t, ctx, resources, protocol.EventTurnCompleted)
	return got
}

func sessionStartFixtureEvents(t *testing.T, ctx context.Context, resources *chatResources, terminal protocol.EventKind) ([]domain.SessionStartSource, bool) {
	t.Helper()
	var sources []domain.SessionStartSource
	var postClosed bool
	for {
		select {
		case item, open := <-resources.session.Outputs():
			if !open {
				t.Fatal("control closed before terminal")
			}
			event, ok := item.TurnEvent()
			if !ok {
				event, ok = item.ContextEvent()
			}
			if !ok {
				continue
			}
			switch event.Kind {
			case protocol.EventHookTrustRequested:
				request, err := protocol.DecodeHookTrustRequested(event)
				if err != nil {
					t.Fatal(err)
				}
				if request.Declaration.Reference.Event == domain.HookSessionStart && event.CompactionID.Valid() && !postClosed {
					status := queryFixtureStatus(t, ctx, resources, "compact-start-status")
					if status.Effort.Activity != "compacting" || status.Window == nil || status.Usage.Compactions.Count != 1 {
						t.Fatal("SessionStart did not observe committed compaction without a post hook")
					}
				}
				if err := resources.session.ResolveHookTrust(ctx, event.TurnID, request, protocol.HookTrustSession); err != nil {
					t.Fatal(err)
				}
			case protocol.EventPostCompactClosed:
				postClosed = true
			case protocol.EventSessionStart:
				payload, err := protocol.DecodeSessionStart(event)
				if err != nil {
					t.Fatal(err)
				}
				if payload.State == protocol.SessionStartApplied {
					sources = append(sources, payload.Target.Source)
					if payload.Target.Source == domain.SessionStartCompact && payload.Target.Scope.Trigger == domain.CompactionManual && !postClosed {
						t.Fatal("compact context applied before post observation closed")
					}
				}
			case protocol.EventTurnFailed, protocol.EventCompactionFailed:
				t.Fatalf("operation failed: %s", event.Payload)
			}
			if event.Kind == terminal {
				return sources, postClosed
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func TestSessionStartCompactPrecedesFrozenStopContinuation(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderAnthropic, domain.ProviderOpenAI} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			workspace, root := t.TempDir(), filepath.Join(t.TempDir(), "sessions")
			writeSessionStartFixture(t, workspace, true)
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				index, body := recorder.record(t, request)
				w.Header().Set("Content-Type", "text/event-stream")
				text := "finished-answer"
				if index == 0 {
					text = "old-stop-candidate " + strings.Repeat("long partial solution ", 2600)
				} else if bytes.Contains(body, []byte(`"tool_choice":"none"`)) || bytes.Contains(body, []byte(`"tool_choice":{"type":"none"}`)) {
					text = "compact-summary-exact"
				}
				serveStopAssistant(w, family, text)
			}))
			defer server.Close()
			budget, _ := contextplan.NewBudget(22000, 0, 0)
			cfg := config.Config{Provider: config.Provider{Family: family, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("private-session-start-key")}, ContextBudget: budget}
			resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, "", false, workspace, chatResourceHooks{interactiveApprovals: true})
			defer resources.close(context.Background())
			if err := resources.session.StartInteractive(ctx); err != nil {
				t.Fatal(err)
			}
			if got := runSessionStartFixtureTurn(t, ctx, resources, "initial-stop-user"); !slices.Equal(got, []domain.SessionStartSource{domain.SessionStartStartup, domain.SessionStartCompact}) {
				t.Fatal("wrong automatic compact boundary", got)
			}
			thread := resources.identity.ThreadID
			closeAppTestResources(t, resources)
			captured := recorder.snapshot()
			if len(captured) != 3 || !bytes.Contains(captured[1], []byte("old-stop-candidate")) || bytes.Contains(captured[1], []byte("stop-feedback-exact")) {
				t.Fatal("summary did not use only the prior window", len(captured))
			}
			final := captured[2]
			summary, compact, feedback := bytes.Index(final, []byte("compact-summary-exact")), bytes.Index(final, []byte("context-compact")), bytes.Index(final, []byte("stop-feedback-exact"))
			if summary < 0 || summary >= compact || compact >= feedback || bytes.Contains(final, []byte("old-stop-candidate")) {
				t.Fatal("lost ordered Stop continuation", summary, compact, feedback)
			}
			loaded, plan := loadToolLoopPlan(t, root, thread)
			if len(plan.Stops) != 2 || len(plan.Compactions) != 1 || plan.Stops[0].DeliverySequence == 0 || plan.Stops[1].Plan.Sample().SampleIndex != 1 || plan.Stops[1].Plan.Sample().TurnID != plan.Stops[0].Plan.Sample().TurnID {
				t.Fatal("Stop did not preserve its sample identity")
			}
			path, err := resources.service.repository.JournalPath(thread)
			if err != nil {
				t.Fatal(err)
			}
			assertInterruptedCompactSessionStart(t, ctx, cfg, workspace, readAppTestFile(t, path), loaded, &plan.Stops[0])
			requestCount := len(recorder.snapshot())
			if requestCount != len(captured) {
				t.Fatal("recovery contacted the Provider", requestCount)
			}
		})
	}
}

func assertInterruptedCompactSessionStart(t *testing.T, ctx context.Context, cfg config.Config, workspace string, original []byte, loaded session.LoadResult, stop *session.ReplayedStop) {
	t.Helper()
	thread := loaded.Identity.ThreadID
	var interrupted uint64
	for _, record := range loaded.Records {
		if record.EventKind != session.EventSessionStartHookStarted {
			continue
		}
		identity, err := session.DecodeSessionStartHookStarted(record)
		if err != nil {
			t.Fatal(err)
		}
		target, _ := identity.Target.SessionStart()
		if target.Source == domain.SessionStartCompact {
			interrupted = record.Sequence
			break
		}
	}
	if interrupted == 0 || stop != nil && interrupted >= stop.DeliverySequence {
		t.Fatal("missing compact activation before feedback")
	}
	prefix := prefixLines(original, int(interrupted))
	resumeRoot, resumePath, _ := installPreviewFixture(t, prefix)
	pending, before := loadToolLoopPlan(t, resumeRoot, thread)
	_, hasStop := before.TurnRecovery().(session.StopRecoveryPlan)
	_, activation := before.PendingSessionStart()
	if _, err := session.NewReplayPlanner().PlanMetadata(ctx, pending); err != nil || !activation ||
		(stop != nil) != hasStop || stop == nil && before.TurnRecovery() != nil {
		t.Fatal("wrong compact activation obligations", err)
	}
	if stop == nil {
		preview, cleanup, err := previewSession(ctx, resumeRoot, thread, defaultPreviewDependencies())
		if err != nil || cleanup || pending.NeedsRepair() || !bytes.Equal(prefix, readAppTestFile(t, resumePath)) {
			t.Fatal("expected a read-only preview of an isolated compact activation", err)
		}
		if !preview.Incomplete {
			t.Fatal("preview omitted unfinished idle activation")
		}
	}
	runner := &appHookRunner{}
	var recovered []byte
	for range 2 {
		resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: resumeRoot}, string(thread), false, workspace, chatResourceHooks{
			newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
				return runner, nil
			},
		})
		if err := resources.close(ctx); err != nil {
			t.Fatal(err)
		}
		current, err := os.ReadFile(resumePath)
		if err != nil || !bytes.HasPrefix(current, prefix) || recovered != nil && !bytes.Equal(current, recovered) {
			t.Fatal("recovery rewrote committed bytes or repeated local compensation", err)
		}
		recovered = current
	}
	result, plan := loadToolLoopPlan(t, resumeRoot, thread)
	if runner.runs.Load() != 0 || len(result.Records) <= int(interrupted) || plan.HasRecoveryWork() {
		t.Fatal("recovery executed a Hook or left unfinished work")
	}
	closed, err := session.DecodeSessionStartHookClosed(result.Records[interrupted])
	if err != nil || closed.State != session.SessionStartUncertain || closed.Native != nil {
		t.Fatal("incorrect activation closure", err)
	}
	if stop == nil {
		if len(result.Records) != int(interrupted)+1 || len(plan.NativeCommits) != len(before.NativeCommits) {
			t.Fatal("idle compact recovery wrote more than the activation closure")
		}
		preview, cleanup, err := previewSession(ctx, resumeRoot, thread, defaultPreviewDependencies())
		if err != nil || cleanup || preview.Incomplete || !bytes.Equal(recovered, readAppTestFile(t, resumePath)) {
			t.Fatal("preview retained closed obligations", err)
		}
		return
	}
	feedback, ok := stop.Decision.Feedback()
	latest := plan.NativeCommits[len(plan.NativeCommits)-1]
	if !ok || len(result.Records) != int(interrupted)+3 || latest.Sequence != interrupted+2 || latest.Feedback == nil || *latest.Feedback != feedback ||
		result.Records[interrupted+2].EventKind != session.EventTurnFailed {
		t.Fatal("recovery did not close SessionStart before delivering the exact frozen Stop bytes", err)
	}
}
