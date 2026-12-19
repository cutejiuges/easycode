//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/tool/builtin"
	"easycode/internal/tui"
)

func TestFreshSessionFirstRequestAndRecovery(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, _ := recorder.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				if n == 0 {
					serveWriteScenarioSample(w, family, 1, []writeScenarioCall{taskScenarioCall(family, false)})
					return
				}
				_, _ = w.Write(activeReasoningFixture(family, n+1, false))
			}))
			defer server.Close()
			cfg := reasoningFixtureConfig(t, cacheFixtureConfig(t, config.Config{Provider: config.Provider{
				Family: family, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("fresh-fixture"),
			}}, true))
			paths, cwd, _ := pickerFixture(t)
			runner, hooks := clearHookFixture(t, cwd)
			owner, a, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, cwd, hooks)
			trustEndHook(t, ctx, a)
			appEffortTurn(t, a, "previous-work-marker", false)
			waitCompactionIdle(t, a)
			oldTasks := switchTaskSnapshot(t, ctx, a)
			if oldTasks.Counts.Total == 0 {
				t.Fatal("missing source tasks")
			}
			setAppWorkMode(t, ctx, a, domain.WorkModePlan, "source-plan")
			appEffortSet(t, a, "source-low", appEffortChoice(t, "low"))
			repo := a.service.repository
			oldPath, _ := repo.JournalPath(a.identity.ThreadID)
			before := readSwitchJournal(t, oldPath)
			request := tui.PickerRequest{ID: 1, Operation: tui.PickerFresh, Source: a.identity.ThreadID, Title: "local-title-marker"}
			b, result := finishCreationFixture(t, ctx, owner, request, candidates)
			if result.CreatedSessionID == a.identity.SessionID || b.identity.SessionID != result.CreatedSessionID ||
				b.title != request.Title || b.resumed || len(recorder.snapshot()) != 2 || runner.runs.Load() != 1 ||
				a.session.HookEntries()[0].Activity.Detail != "clear" || b.session.HookEntries()[0].State == "trusted" {
				t.Fatal("incorrect identity, retirement, trust or request during handoff")
			}
			status := queryFixtureStatus(t, ctx, b, "fresh-status")
			if status.WorkMode != domain.WorkModeDefault || status.ParentThreadID != "" || status.Usage.Samples.Count != 0 ||
				switchTaskSnapshot(t, ctx, b).Counts.Total != 0 || appEffortSnapshot(t, b, "fresh-effort").Source != "startup" {
				t.Fatal("fresh session inherited source state")
			}
			path, _ := repo.JournalPath(b.identity.ThreadID)
			seed := readSwitchJournal(t, path)
			copyRoot, _ := installThreadFixture(t, seed, b.identity.ThreadID)
			cold := mustOpenChatResources(t, ctx, cfg, copyRoot, string(b.identity.ThreadID), cwd)
			defer closeResumeTestResources(t, cold)
			if _, err := assembleChatModel(ctx, cold); err != nil {
				t.Fatal(err)
			}
			liveCache, restoredCache := queryFixtureCacheSnapshot(t, ctx, b, "initial-cache"), queryFixtureCacheSnapshot(t, ctx, cold, "initial-cache")
			if liveCache.Baseline != "fresh" || restoredCache.Baseline != "restored_baseline" || liveCache.LastSample != nil || restoredCache.LastSample != nil {
				t.Fatal("initial cache diagnostics inherited a previous sample or wrong baseline")
			}
			for _, chat := range []*chatResources{b, cold} {
				appEffortTurn(t, chat, "fresh-work-marker", false)
				waitCompactionIdle(t, chat)
			}
			requests := recorder.snapshot()
			if len(requests) != 4 || !bytes.Equal(requests[2], requests[3]) || !bytes.Contains(requests[2], []byte("fresh-work-marker")) ||
				bytes.Contains(requests[2], []byte("previous-work-marker")) || bytes.Contains(requests[2], []byte(request.Title)) ||
				bytes.Contains(requests[2], []byte("opaque-reasoning-sentinel")) || !bytes.Equal(before, readSwitchJournal(t, oldPath)) {
				t.Fatal("fresh request or source journal differs")
			}
			assertRequestFingerprintEqual(t, requests[2], requests[3])
			assertSwitchCacheEqual(t, ctx, b, cold)
			assertCreationCachePolicy(t, family, b.identity.ThreadID, requests[2])

			// 保存后撤销进入，确认新根仍可被重建索引找到，旧会话仍按原生历史恢复。
			request.ID, request.Source, request.Title = 2, b.identity.ThreadID, ""
			submitPickerRequest(t, owner, request)
			ready := awaitPickerStage(t, ctx, owner, tui.PickerPrepared)
			<-candidates
			owner.CancelResume(request)
			returned := awaitPickerStage(t, ctx, owner, tui.PickerCancelled)
			if returned.CreatedSessionID != ready.CreatedSessionID || returned.CreatedThreadID != ready.CreatedThreadID || returned.CreationPublication != tui.CreationPublished || !b.session.Live() {
				t.Fatal("discarded candidate lost the saved root")
			}
			owner.Stop()
			if err := owner.Wait(); err != nil {
				t.Fatal(err)
			}
			binding, _ := bindProvider(family)
			latest, err := selectContinueThread(ctx, paths, repo, cfg, binding.wire, cwd)
			if err != nil || latest != ready.CreatedThreadID {
				t.Fatal("empty root absent from --continue", err)
			}
			back := mustOpenChatResources(t, ctx, cfg, paths.sessionRoot, string(a.identity.ThreadID), cwd)
			defer closeResumeTestResources(t, back)
			if _, err := assembleChatModel(ctx, back); err != nil {
				t.Fatal(err)
			}
			if !oldTasks.Equal(switchTaskSnapshot(t, ctx, back)) || queryFixtureStatus(t, ctx, back, "back-status").Usage.Samples.Count != 2 {
				t.Fatal("return lost source state")
			}
		})
	}
}

func clearHookFixture(t *testing.T, cwd string) (*appHookRunner, chatResourceHooks) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(cwd, ".easycode"), 0700); err != nil {
		t.Fatal(err)
	}
	writeAppTestFile(t, filepath.Join(cwd, ".easycode", "hooks.json"), []byte(`{"hooks":{"SessionEnd":[{"matcher":"clear","hooks":[{"id":"retire","type":"command","command":"true"}]}]}}`), 0600)
	runner := &appHookRunner{}
	return runner, chatResourceHooks{
		newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
			return runner, nil
		},
	}
}

func trustEndHook(t *testing.T, ctx context.Context, a *chatResources) {
	t.Helper()
	view := a.session.HookView()
	command, err := protocol.NewManageHooksCommand("trust-end", protocol.HookControl{Expected: view.Version, Reference: view.Entries[0].Declaration.Reference, Action: protocol.HookReviewTrust})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.session.ManageHooks(ctx, command); err != nil {
		t.Fatal(err)
	}
}

func TestFreshAcceptanceAndExitChooseOneRetirement(t *testing.T) {
	for _, exitFirst := range []bool{true, false} {
		ctx := t.Context()
		paths, cwd, cfg := pickerFixture(t)
		runner, hooks := clearHookFixture(t, cwd)
		hooks.interactiveApprovals = true
		source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, cwd, hooks)
		defer closeResumeTestResources(t, source)
		if _, err := assembleChatModel(ctx, source); err != nil {
			t.Fatal(err)
		}
		source.runtime.ActivateHooks()
		trustEndHook(t, ctx, source)
		permit, err := source.session.ReserveHandoff(ctx, chatRuntime.HandoffFresh)
		if err != nil {
			t.Fatal(err)
		}
		// 不启动 worker，使退出严格落在接受和实际关闭之间。
		owner := newPickerOwner(nil)
		target, _, _ := startBranchGateSource(t, ctx)
		req := tui.PickerRequest{ID: 1, Operation: tui.PickerFresh, Source: source.identity.ThreadID}
		owner.offered = &pickerCandidate{permit: permit, execution: pickerExecution{resources: target, result: tui.PickerResult{Request: req}}}
		if exitFirst {
			source.session.MarkHookExit()
		}
		if owner.Accept(req.ID) == exitFirst || runner.runs.Load() != 0 {
			t.Fatal("exit or acceptance did not reserve exactly one retirement reason")
		}
		source.session.MarkHookExit()
		owner.Stop()
		closeResumeTestResources(t, source)
		if exitFirst && runner.runs.Load() != 0 || !exitFirst && runner.runs.Load() != 1 {
			t.Fatal("clear observer ran without acceptance or was lost to shutdown")
		}
	}
}
