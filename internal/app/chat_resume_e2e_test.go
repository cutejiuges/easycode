//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/context/estimate"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tui"
)

func TestInChatResumePreservesCanonicalProviderContinuation(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			workspace := continuationWorkspace(t, privateAppTempDir(t))
			sourceFile := filepath.Join(workspace, "source")
			writeAppTestFile(t, sourceFile, []byte("FROZEN_SWITCH_FILE\n"), 0600)
			requests := make(chan []byte, 10)
			var count atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				n := int(count.Add(1))
				select {
				case requests <- body:
				case <-r.Context().Done():
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if n == 3 {
					var stream bytes.Buffer
					serveWriteScenarioSample(&stream, family, n, []writeScenarioCall{taskScenarioCall(family, false)})
					_, _ = w.Write(withReasoningFixture(family, stream.Bytes()))
					return
				}
				_, _ = w.Write(activeReasoningFixture(family, n, false))
			}))
			defer server.Close()
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{
				Family: family, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("chat-resume-fixture"),
			}}, true)
			cfg = reasoningFixtureConfig(t, cfg)
			dataHome := privateAppTempDir(t)
			paths := dataPaths{sessionRoot: filepath.Join(dataHome, "sessions"), catalogPath: filepath.Join(dataHome, "catalog.json")}
			target := mustOpenChatResources(t, ctx, cfg, paths.sessionRoot, "", workspace)
			defer closeResumeTestResources(t, target)
			if err := target.session.StartInteractive(ctx); err != nil {
				t.Fatal(err)
			}
			appEffortTurn(t, target, "ARCHIVE_BEFORE_SWITCH", false)
			waitCompactionIdle(t, target)
			compactForSwitch(t, ctx, target)
			appEffortTurn(t, target, "inspect @source", false)
			savedTasks := switchTaskSnapshot(t, ctx, target)
			if savedTasks.Counts.Total != 2 || savedTasks.Counts.InProgress != 1 {
				t.Fatal("target did not commit the planned tasks")
			}
			journal, err := target.service.repository.JournalPath(target.identity.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			closeResumeTestResources(t, target)
			durable := readSwitchJournal(t, journal)
			copyRoot, copyJournal, thread := installPreviewFixture(t, durable)
			if err := os.Remove(sourceFile); err != nil {
				t.Fatal(err)
			}
			if count.Load() != 4 {
				t.Fatalf("target creation sampled %d times", count.Load())
			}
			for range 4 {
				<-requests
			}

			// 只有聊天内切换携带原生插件声明；独立恢复仍为空来源。
			checks := privateAppTempDir(t)
			if err := os.Mkdir(filepath.Join(checks, ".easycode-plugin"), 0700); err != nil {
				t.Fatal(err)
			}
			writeAppTestFile(t, filepath.Join(checks, ".easycode-plugin/plugin.json"), []byte(`{"name":"local-checks","hooks":"./hooks.json"}`), 0600)
			writeAppTestFile(t, filepath.Join(checks, "hooks.json"), []byte(`{"hooks":{"Notification":[{"matcher":"permission_prompt","hooks":[{"id":"unmatched","type":"command","command":"printf private-hook-sentinel"}]}]}}`), 0600)
			environment := &chatEnvironment{}
			defer func() {
				if err := environment.close(); err != nil {
					t.Error(err)
				}
			}()
			source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{
				interactiveApprovals: true, environment: environment, pluginDirs: []string{checks},
			})
			defer closeResumeTestResources(t, source)
			if _, err := assembleChatModel(ctx, source); err != nil {
				t.Fatal(err)
			}
			appEffortSet(t, source, "source-effort", appEffortChoice(t, "low"))
			owner := newPickerOwner(newPickerOperations(paths, workspace, nil, environment), &cfg)
			execute := owner.execute
			candidates := make(chan *chatResources, 1)
			owner.execute = func(operation, lifetime context.Context, request tui.PickerRequest, selectedCWD resumeTarget) pickerExecution {
				execution := execute(operation, lifetime, request, selectedCWD)
				candidates <- execution.resources
				return execution
			}
			owner.initial = source
			owner.Start(ctx)
			defer func() {
				owner.Stop()
				if err := owner.Wait(); err != nil {
					t.Error(err)
				}
			}()
			request := tui.PickerRequest{ID: 1, Operation: tui.PickerOpen, Source: source.identity.ThreadID, ThreadID: thread}
			if !owner.Submit(request) {
				t.Fatal("active picker did not admit a direct target")
			}
			ready := waitSwitchResult(t, ctx, owner)
			if ready.Request != request || ready.Stage != tui.PickerPrepared || ready.Chat == nil || !owner.Accept(request.ID) {
				t.Fatalf("candidate not ready: %s", ready.Error)
			}
			activated := waitSwitchResult(t, ctx, owner)
			switched := <-candidates
			if activated.Request != request || activated.Stage != tui.PickerActivated || activated.Chat == nil || switched.identity != target.identity {
				t.Fatalf("wrong candidate activated: %s", activated.Error)
			}
			// 只给交接目标登记，独立恢复的等价副本保持无观察，直接比较下一次原生请求。
			if result, err := switched.session.WatchStatus(ctx, "switched-watch"); err != nil || result.Disposition() != protocol.CommandDispositionWatching {
				t.Fatal("watch admission failed", err)
			}
			first := waitSwitchObservation(t, ctx, switched, protocol.EventStatusUpdated, "switched-watch")
			current, err := protocol.DecodeStatusUpdated(first)
			if err != nil || current.Window == nil || current.Effort.Activity != "idle" || current.Effort.Family != family || first.ThreadID != thread {
				t.Fatal("missing restored status", err)
			}
			if got := switchTaskSnapshot(t, ctx, switched); !savedTasks.Equal(got) {
				t.Fatal("switch lost the durable task state or source")
			}
			if got := appEffortSnapshot(t, switched, "switch-effort"); got.Source != "startup" || got.SelectionRevision != 0 {
				t.Fatal("candidate inherited source effort")
			}
			project := branchContextFixture(t, ctx, switched).Sources[2]
			tokens, err := project.Estimate.Domain()
			if err != nil || project.Kind != "project_instructions" || project.Revision != environment.instructions.Revision() || tokens != estimate.String(environment.instructions.RenderedText()) {
				t.Fatal("context estimate does not match the injected project instructions")
			}
			if sources, truncated := switched.session.ProjectInstructionSources(); truncated || len(sources) != 1 || sources[0] != continuationSource {
				t.Fatal("context query did not expose the frozen project instruction source")
			}
			if count.Load() != 4 || !bytes.Equal(readSwitchJournal(t, journal), durable) {
				t.Fatal("switch sampled, reran tools or rewrote the completed journal")
			}

			restarted := mustOpenChatResources(t, ctx, cfg, copyRoot, string(thread), workspace)
			defer closeResumeTestResources(t, restarted)
			if _, err := assembleChatModel(ctx, restarted); err != nil {
				t.Fatal(err)
			}
			view := switched.session.HookView()
			if len(view.Entries) != 1 || view.Entries[0].Declaration.Reference.PluginID != "local-checks" || len(restarted.session.HookEntries()) != 0 {
				t.Fatal("unexpected hook sources at activation")
			}
			if view.Entries[0].State == "untrusted" {
				c, err := protocol.NewManageHooksCommand("review-unused", protocol.HookControl{Expected: view.Version, Reference: view.Entries[0].Declaration.Reference, Action: protocol.HookReviewTrust})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = switched.session.ManageHooks(ctx, c); err != nil {
					t.Fatal(err)
				}
			}
			for _, current := range []*chatResources{switched, restarted} {
				appEffortTurn(t, current, "continue explicitly", false)
				waitCompactionIdle(t, current)
			}
			left, right := <-requests, <-requests
			if count.Load() != 6 || !bytes.Equal(left, right) {
				t.Fatal("switch and independent resume produced different next requests")
			}
			assertRequestFingerprintEqual(t, left, right)
			assertContinuationInstructions(t, family, left)
			checkSwitchedNativeOrder(t, family, left)
			leftCache, rightCache := assertSwitchCacheEqual(t, ctx, switched, restarted)
			assertOrdinaryPlanCacheBaseline(t, leftCache, rightCache)
			if project := leftCache.Sources[2]; !project.Present || project.Revision != environment.instructions.Revision() {
				t.Fatal("cache is missing the frozen project instruction revision")
			}
			owner.Stop()
			if err := owner.Wait(); err != nil {
				t.Fatal(err)
			}
			closeResumeTestResources(t, restarted)
			lastSeed := switchJournalRecord(t, durable, false)
			for _, path := range []string{journal, copyJournal} {
				records := readSwitchJournal(t, path)
				if !bytes.HasPrefix(records, durable) || switchJournalRecord(t, records[len(durable):], true).Sequence != lastSeed.Sequence+1 {
					t.Fatal("continuation did not append from the same next journal sequence")
				}
			}
		})
	}
}

func waitSwitchResult(t *testing.T, ctx context.Context, owner *pickerOwner) tui.PickerResult {
	t.Helper()
	select {
	case result, open := <-owner.Results():
		if !open {
			t.Fatal("picker closed before publishing the handoff result")
		}
		return result
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return tui.PickerResult{}
	}
}

func switchCacheSnapshot(t *testing.T, ctx context.Context, resources *chatResources) protocol.CacheSnapshotPayload {
	t.Helper()
	return queryFixtureCacheSnapshot(t, ctx, resources, "switch-cache")
}

func checkSwitchedNativeOrder(t *testing.T, family domain.ProviderFamily, request []byte) {
	t.Helper()
	call, output := []byte(`"type":"function_call"`), []byte(`"type":"function_call_output"`)
	if family == domain.ProviderAnthropic {
		call, output = []byte(`"type":"tool_use"`), []byte(`"type":"tool_result"`)
	}
	fileIndex, callIndex, outputIndex, answerIndex := bytes.Index(request, []byte("FROZEN_SWITCH_FILE")), bytes.Index(request, call), bytes.Index(request, output), bytes.Index(request, []byte("answer-4"))
	if fileIndex < 0 || callIndex <= fileIndex || outputIndex <= callIndex || answerIndex <= outputIndex ||
		!bytes.Contains(request, []byte("opaque-reasoning-sentinel")) || bytes.Contains(request, []byte("ARCHIVE_BEFORE_SWITCH")) ||
		!bytes.Contains(request, []byte("answer-2")) {
		t.Fatal("continuation lost checkpoint, opaque reasoning, frozen file or native tool pairing")
	}
}

func closeResumeTestResources(t *testing.T, resources *chatResources) {
	t.Helper()
	if err := closePickerResources(resources); err != nil {
		t.Error(err)
	}
}

func switchJournalRecord(t *testing.T, data []byte, first bool) session.Record {
	t.Helper()
	data = bytes.TrimSuffix(data, []byte("\n"))
	if first {
		data, _, _ = bytes.Cut(data, []byte("\n"))
	} else if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		data = data[i+1:]
	}
	record, err := session.DecodeRecord(data)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func assertSwitchCacheEqual(t *testing.T, ctx context.Context, switched, restarted *chatResources) (protocol.CacheSnapshotPayload, protocol.CacheSnapshotPayload) {
	t.Helper()
	leftCache, rightCache := switchCacheSnapshot(t, ctx, switched), switchCacheSnapshot(t, ctx, restarted)
	if leftCache.StableFingerprint == "" || leftCache.StableFingerprint != rightCache.StableFingerprint ||
		leftCache.LastSample == nil || rightCache.LastSample == nil ||
		leftCache.LastSample.RequestFingerprint != rightCache.LastSample.RequestFingerprint ||
		leftCache.LastSample.NativeFingerprint != rightCache.LastSample.NativeFingerprint {
		t.Fatal("switch changed stable, native or request cache fingerprints")
	}
	return leftCache, rightCache
}

// 最小跨页数据集走真实协调和交接，两个协议的续写等价由上面的直接恢复用例验证。
func TestInChatResumeFromSecondPage(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	paths, cwd, cfg := pickerFixture(t)
	thread := newPickerFixtureThread(t, ctx, paths, cwd, cfg)
	env := &chatEnvironment{}
	defer env.close()
	source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, cwd, chatResourceHooks{interactiveApprovals: true, environment: env})
	defer closeResumeTestResources(t, source)
	_, err := assembleChatModel(ctx, source)
	requireNoError(t, err)
	for range tui.SessionPageSize {
		identity, err := session.GenerateRootIdentity()
		requireNoError(t, err)
		w, _, err := session.CreateRootJournal(ctx, source.service.repository, identity, session.RootJournalConfig{ServiceID: cfg.Provider.ServiceID(),
			Provider: domain.ProviderOpenAI, ProviderWire: "responses", Model: "gpt-test", CreationCWD: cwd,
		})
		requireNoError(t, err)
		requireNoError(t, w.Close(ctx))
	}
	owner := newPickerOwner(newPickerOperations(paths, cwd, nil, env), &cfg)
	owner.initial = source
	owner.Start(ctx)
	defer func() { owner.Stop(); requireNoError(t, owner.Wait()) }()
	r := tui.PickerRequest{ID: 1, Operation: tui.PickerOpen, Source: source.identity.ThreadID}
	submitPickerRequest(t, owner, r)
	awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	r.ID, r.Operation, r.List.SnapshotID = 2, tui.PickerList, 1
	submitPickerRequest(t, owner, r)
	first := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if !first.HasMore || len(first.Entries) != tui.SessionPageSize || first.Total != tui.SessionPageSize+1 {
		t.Fatal("wrong first page", first.Total, first.Error)
	}
	r.ID, r.List.MatchID, r.List.Position = 3, 2, tui.SessionPageSize
	submitPickerRequest(t, owner, r)
	last := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if last.HasMore || len(last.Entries) != 1 || last.Entries[0].ThreadID != thread {
		t.Fatal("wrong continuation", last.Error)
	}
	r.ID, r.Operation, r.ThreadID = 4, tui.PickerPreview, first.Entries[0].ThreadID
	submitPickerRequest(t, owner, r)
	if awaitPickerStage(t, ctx, owner, tui.PickerCompleted).Error == "" {
		t.Fatal("position accepted another target")
	}
	r.ID, r.Operation, r.ThreadID = 5, tui.PickerResume, thread
	submitPickerRequest(t, owner, r)
	awaitPickerStage(t, ctx, owner, tui.PickerPrepared)
	if !owner.Accept(r.ID) || awaitPickerStage(t, ctx, owner, tui.PickerActivated).Request != r {
		t.Fatal("paged selection was not activated")
	}
	requirePickerLeaseBusy(t, ctx, env.roots.repository, thread)
}
