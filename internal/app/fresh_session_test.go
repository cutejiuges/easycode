//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/session"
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
		owner := newPickerOwner(nil, nil)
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

func TestNamedProfileHandoffs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var calls requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := calls.record(t, r)
		family := domain.ProviderOpenAI
		if n == 0 {
			if !strings.HasPrefix(r.URL.Path, "/a/") || r.Header.Get("Authorization") != "Bearer fixture-a" {
				t.Error("unexpected source route")
			}
		} else {
			family = domain.ProviderAnthropic
			if !strings.HasPrefix(r.URL.Path, "/c/") || r.Header.Get("X-Api-Key") != "fixture-c" {
				t.Error("wrong target or late credential lookup")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write(activeReasoningFixture(family, 1, false))
	}))
	defer server.Close()
	paths, cwd, _ := pickerFixture(t)
	path := filepath.Join(t.TempDir(), "profiles.json")
	t.Setenv("EASYCODE_KEY_OTHER", "")
	t.Setenv("EASYCODE_KEY_TARGET", "fixture-c")
	writeAppTestFile(t, path, []byte(fmt.Sprintf(`{"profiles":{
		"daily":{"provider":"openai","base_url":"%[1]s/a","model":"fixture-model","api_key":"fixture-a","openai_reasoning_effort":"high"},
		"review":{"provider":"openai","base_url":"%[1]s/b","model":"fixture-model","api_key":"fixture-b"},
		"missing":{"provider":"openai","base_url":"%[1]s/b","model":"fixture-model","api_key_env":"EASYCODE_KEY_OTHER"},
		"other":{"provider":"anthropic","base_url":"%[1]s/c","model":"fixture-model","api_key_env":"EASYCODE_KEY_TARGET","anthropic_effort":"medium"},
		"untrusted":{"api_key_env":"EASYCODE_KEY_OTHER","base_url":"%[1]s","provider":"untrusted\u001b","model":"untrusted\ncontrol"},
		"raw":{"api_key_env":"EASYCODE_KEY_OTHER","base_url":"%[1]s","model":"fixture","provider":"openai","openai_reasoning_effort":"untrusted\ncontrol"}
	}}`, server.URL)), 0600)
	cfg, profiles, err := config.LoadInteractive(config.Selection{Path: path, Profile: "daily"})
	requireNoError(t, err)
	for _, row := range modelDirectory(profiles) {
		if strings.ContainsAny(row.Provider+row.Model+row.Effort, "\n\x1b") || strings.Contains(row.Provider+row.Model+row.Effort, "untrusted") {
			t.Fatal("unchecked declaration leaked into picker")
		}
	}
	owner, a, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, cwd, chatResourceHooks{}, profiles)
	thread := a.identity.ThreadID
	selectProfile := func(id uint64, name string, transfer bool) tui.PickerRequest {
		t.Helper()
		r := tui.PickerRequest{ID: id, Operation: tui.PickerSelectModel, Source: thread, Profile: name}
		submitPickerRequest(t, owner, r)
		result := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
		if result.Error != "" || result.Selection.Target.Name != name || result.Selection.MayTransfer != transfer {
			t.Fatal("incorrect transfer eligibility", name, result.Error)
		}
		return r
	}
	dismiss := func(r tui.PickerRequest) tui.PickerResult {
		t.Helper()
		owner.CancelResume(r)
		return awaitPickerStage(t, ctx, owner, tui.PickerCancelled)
	}
	submitPickerRequest(t, owner, tui.PickerRequest{ID: 1, Operation: tui.PickerSelectModel, Source: thread, Profile: "missing"})
	if got := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); got.Error == "" || got.Selection.Target.Name != "" {
		t.Fatal("missing credential prepared a selection")
	}
	r := selectProfile(2, "review", false)
	// 只读选择不会占用交接许可。
	permit, err := a.session.ReserveHandoff(ctx, chatRuntime.HandoffResume)
	requireNoError(t, err)
	requireNoError(t, permit.Release(ctx))
	dismiss(r)
	appEffortTurn(t, a, "source-only-marker", false)
	waitCompactionIdle(t, a)
	selectProfile(3, "review", true)
	commit := tui.PickerRequest{ID: 5, Operation: tui.PickerBranch, Source: thread, ModelSelectionID: 3}
	if owner.Submit(commit) {
		t.Fatal("selection without review authorized transfer")
	}
	review := tui.PickerRequest{ID: 4, Operation: tui.PickerReviewTransfer, Source: thread, ModelSelectionID: 3}
	submitPickerRequest(t, owner, review)
	page := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if !page.Selection.TargetThread.Valid() || page.Selection.SourceSeq == 0 {
		t.Fatal("review missing proposed identity")
	}
	if held, err := a.session.ReserveHandoff(ctx, chatRuntime.HandoffBranch); held != nil || err == nil {
		t.Fatal("review did not hold the branch permit")
	}
	assertTargetRecoveryFailureIsLocal(t, ctx, a, page.Selection.TargetThread, server.URL+"/b")
	dismiss(review)
	commit.ModelSelectionID = 4
	journals, err := a.service.repository.EnumerateJournals(ctx)
	if err != nil || len(journals) != 1 || len(calls.snapshot()) != 1 || owner.Submit(commit) {
		t.Fatal("cancelled transfer changed storage, generated or could be replayed", err)
	}
	selectProfile(6, "other", false)
	fresh := tui.PickerRequest{ID: 7, Operation: tui.PickerFresh, Source: thread, ModelSelectionID: 6}
	submitPickerRequest(t, owner, fresh)
	ready := awaitPickerStage(t, ctx, owner, tui.PickerPrepared)
	candidate := <-candidates
	// 即使线程号与服务相同，也不能用另一份冻结配置接管。
	wrong := *candidate.target
	wrong.ProfileName = "changed"
	candidate.target = &wrong
	if owner.Accept(fresh.ID) {
		t.Fatal("accepted a different frozen selection")
	}
	got := dismiss(fresh)
	if got.CreationPublication != tui.CreationPublished || got.CreatedThreadID != ready.CreatedThreadID || !a.session.Live() {
		t.Fatal("candidate rejection lost durable result or active source")
	}
	assertSessionLeaseAvailable(t, a.service, got.CreatedThreadID)
	selectProfile(8, "other", false)
	t.Setenv("EASYCODE_KEY_TARGET", "changed-after-selection")
	fresh.ID, fresh.ModelSelectionID = 9, 8
	c, result := finishCreationFixture(t, ctx, owner, fresh, candidates)
	view := result.ActivatedConfig
	if view == nil || view.Profile != "other" || !view.ExplicitConfig || view.ProfileSource != string(config.ProfileInteractive) ||
		c.identity.SessionID == a.identity.SessionID || a.session.Live() || len(calls.snapshot()) != 1 {
		t.Fatal("incorrect activated selection")
	}
	appEffortSet(t, c, "override", appEffortChoice(t, "low"))
	appEffortSet(t, c, "reset", domain.NewResetEffortChoice())
	if appEffortSnapshot(t, c, "new-startup").Selected.Value != "medium" {
		t.Fatal("reset used the original process settings")
	}
	appEffortTurn(t, c, "target-only-marker", false)
	waitCompactionIdle(t, c)
	bodies := calls.snapshot()
	if len(bodies) != 2 || bytes.Contains(bodies[1], []byte("source-only-marker")) || !bytes.Contains(bodies[1], []byte("target-only-marker")) {
		t.Fatal("fresh profile inherited history")
	}
	next, _ := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: 10, Operation: tui.PickerFresh, Source: c.identity.ThreadID}, candidates)
	if next.target != c.target {
		t.Fatal("ordinary new session reverted to startup profile")
	}
	open := tui.PickerRequest{ID: 11, Operation: tui.PickerOpen, Source: next.identity.ThreadID, ThreadID: thread}
	submitPickerRequest(t, owner, open)
	if result := awaitPickerStage(t, ctx, owner, tui.PickerCancelled); result.Error == "" || result.Fatal {
		t.Fatal("direct resume with wrong profile")
	}
	open.ID, open.ThreadID = 12, ""
	submitPickerRequest(t, owner, open)
	awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	query := tui.PickerRequest{ID: 13, Source: open.Source, Operation: tui.PickerList, List: tui.SessionSelection{SnapshotID: 12}}
	submitPickerRequest(t, owner, query)
	list := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if len(list.Entries) != 3 {
		t.Fatal("missing saved roots", list.Error)
	}
	for _, row := range list.Entries {
		if row.ServiceMatched != (row.ThreadID != thread) {
			t.Fatal("list compatibility disagrees with active service")
		}
	}
	dismiss(query)
	open.ID, open.ThreadID = 14, c.identity.ThreadID
	submitPickerRequest(t, owner, open)
	awaitPickerStage(t, ctx, owner, tui.PickerPrepared)
	if !owner.Accept(open.ID) {
		t.Fatal("failed to resume with activated profile")
	}
	if got := awaitPickerStage(t, ctx, owner, tui.PickerActivated); got.ActivatedConfig.Profile != "other" || len(calls.snapshot()) != 2 {
		t.Fatal("resume lost profile binding or sent a request")
	}
}

// 在审阅许可内单独注入目标重放故障，随后继续使用原会话。
func assertTargetRecoveryFailureIsLocal(t *testing.T, ctx context.Context, source *chatResources, thread domain.ThreadID, url string) {
	t.Helper()
	writer := source.writer.(*session.JournalWriter)
	plan, _, err := source.branchSnapshot(ctx, source.creationCWD, (*session.JournalWriter).ReadTransferSnapshot)
	requireNoError(t, err)
	tip, err := plan.TransferTip()
	requireNoError(t, err)
	service := *source.service
	service.plan = func(context.Context, session.LoadResult) (session.ReplayPlan, error) {
		return session.ReplayPlan{}, errors.New("injected target replay error")
	}
	binding := source.binding
	binding.serviceID = (config.Provider{BaseURL: url}).ServiceID()
	creation := &journalCreation{branchSource: writer, origin: &historyTransfer{tip: tip, thread: thread}, target: session.Identity{SessionID: source.identity.SessionID, ThreadID: thread}}
	_, err = service.createStaged(ctx, binding, source.target.Provider.Model, source.creationCWD, creation, nil)
	if fault.Project(err).Code != fault.CodeSessionCorruption || session.IsBranchSourceUnsafe(err) || writer.Poisoned() || creation.publication != session.NotPublished {
		t.Fatal("target replay failure affected healthy source", err)
	}
}
