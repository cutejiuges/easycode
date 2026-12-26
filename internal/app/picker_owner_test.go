package app

import (
	"context"
	"easycode/internal/domain"
	"easycode/internal/extension/plugin"
	"easycode/internal/headless"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/tool/builtin"
	"easycode/internal/tui"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type pickerJournal struct {
	closes atomic.Int32
	fail   bool
}

func (j *pickerJournal) AppendBatch(context.Context, []session.RecordDraft) ([]session.Record, error) {
	return nil, nil
}
func (j *pickerJournal) Poisoned() bool { return false }
func (j *pickerJournal) Close(context.Context) error {
	j.closes.Add(1)
	if j.fail {
		return errors.New("injected close failure")
	}
	return nil
}
func selectStartupFixture(t *testing.T, owner *pickerOwner, thread domain.ThreadID) tui.PickerRequest {
	t.Helper()
	submitPickerRequest(t, owner, tui.PickerRequest{ID: 1, Operation: tui.PickerRefresh})
	awaitPickerStage(t, t.Context(), owner, tui.PickerCompleted)
	q := tui.SessionSelection{SnapshotID: 1, Preferred: thread}
	submitPickerRequest(t, owner, tui.PickerRequest{ID: 2, Operation: tui.PickerList, All: true, List: q})
	result := awaitPickerStage(t, t.Context(), owner, tui.PickerCompleted)
	if result.Error != "" || len(result.Entries) == 0 || result.Entries[result.Selected-result.Start].ThreadID != thread {
		t.Fatal("target missing", result.Error)
	}
	return tui.PickerRequest{ID: 3, Operation: tui.PickerResume, ThreadID: thread, List: tui.SessionSelection{SnapshotID: 1, MatchID: 2, Position: result.Selected}}
}

func TestPickerOwnerResourceHandoffAndLateSuccess(t *testing.T) {
	for _, mode := range []string{"accepted", "late", "cleanup_failure"} {
		t.Run(mode, func(t *testing.T) {
			entered := make(chan struct{})
			release := make(chan struct{})
			journal := &pickerJournal{fail: mode == "cleanup_failure"}
			paths, cwd, cfg := pickerFixture(t)
			thread := newPickerFixtureThread(t, t.Context(), paths, cwd, cfg)
			owner := newPickerOwner(newPickerOperations(paths, cwd, nil, &chatEnvironment{}), &cfg)
			owner.execute = func(ctx, lifetime context.Context, r tui.PickerRequest, _ resumeTarget) pickerExecution {
				close(entered)
				<-release
				return pickerExecution{result: tui.PickerResult{Request: r, Chat: &tui.Model{}}, resources: &chatResources{writer: journal}}
			}
			owner.Start(t.Context())
			request := selectStartupFixture(t, owner, thread)
			submitPickerRequest(t, owner, request)
			<-entered
			if mode != "accepted" {
				owner.Stop()
			}
			close(release)
			if mode == "accepted" {
				result := <-owner.Results()
				if !owner.Accept(result.Request.ID) || owner.Accept(result.Request.ID) {
					t.Fatal("handoff must succeed exactly once")
				}
				if journal.closes.Load() != 0 {
					t.Fatal("accepted resource closed early")
				}
				owner.Stop()
			}
			err := owner.Wait()
			if (err != nil) != (mode == "cleanup_failure") {
				t.Fatal("wrong cleanup result", err)
			}
			if journal.closes.Load() != 1 {
				t.Fatal("resource not closed exactly once")
			}
		})
	}
}

func TestPickerOwnerParentCancellationWaitsForWorker(t *testing.T) {
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	owner := newPickerOwner(nil, nil)
	owner.load = func(ctx context.Context) (catalogSnapshot, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		<-release
		return catalogSnapshot{}, ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	owner.Start(ctx)
	owner.Submit(tui.PickerRequest{ID: 1, Operation: tui.PickerRefresh})
	<-entered
	cancel()
	<-cancelled
	select {
	case <-owner.done:
		t.Fatal("owner abandoned worker before cleanup")
	default:
	}
	close(release)
	if err := owner.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestPickerStopReleasesOwnerWhenTerminalStopsReading(t *testing.T) {
	entered := make(chan struct{})
	owner := newPickerOwner(nil, nil)
	owner.load = func(ctx context.Context) (catalogSnapshot, error) {
		close(entered)
		<-ctx.Done()
		return catalogSnapshot{cleanupFailed: true}, ctx.Err()
	}
	// 前一条预览还未被终端取走，停止后不再有消费者。
	owner.results <- tui.PickerResult{Stage: tui.PickerCompleted}
	owner.Start(t.Context())
	submitPickerRequest(t, owner, tui.PickerRequest{ID: 1, Operation: tui.PickerRefresh})
	<-entered
	owner.Stop()
	select {
	case <-owner.done:
		if owner.Wait() == nil {
			t.Fatal("stop lost the cleanup failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop blocked on a terminal that no longer reads results")
	}
}

func TestEndedLifetimeRollsBackBeforeExtensionHandoff(t *testing.T) {
	ctx := context.Background()
	paths, cwd, cfg := pickerFixture(t)
	id := newPickerFixtureThread(t, ctx, paths, cwd, cfg)
	env := &chatEnvironment{}
	defer env.close()
	lifetime, end := context.WithCancel(ctx)
	defer end()
	r, err := openChatResourcesWithHooks(ctx, lifetime, headless.ModeInteractive, &cfg, paths, string(id), false, cwd, chatResourceHooks{
		environment: env, interactiveApprovals: true,
		newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
			end()
			return &blockingAppHook{}, nil
		},
	})
	if r != nil || !errors.Is(err, context.Canceled) || env.extensions != nil || env.roots == nil {
		t.Fatalf("invalid handoff after lifetime ended: resources=%t, extensions=%t, err=%v", r != nil, env.extensions != nil, err)
	}
	assertSessionLeaseAvailable(t, newSessionService(env.roots.repository), id)
}

func TestHookReloadKeepsFrozenPluginsAndPublishesOnAdoption(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Setenv("HOME", privateAppTempDir(t))
	paths, cwd, cfg := pickerFixture(t)
	target := newPickerFixtureThread(t, ctx, paths, cwd, cfg)
	dir := privateAppTempDir(t)
	for _, path := range []string{filepath.Join(dir, ".easycode-plugin"), filepath.Join(cwd, ".easycode")} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	const manifest = `{"name":"checks","hooks":"./hooks.json"}`
	const original = `{"hooks":{"Stop":[{"hooks":[{"id":"check","type":"command","command":"true"}]}]}}`
	const changed = `{"hooks":{"Stop":[{"hooks":[{"id":"check","type":"command","command":"false"}]}]}}`
	pluginPath, projectPath := filepath.Join(dir, "hooks.json"), filepath.Join(cwd, ".easycode/hooks.json")
	manifestPath := filepath.Join(dir, ".easycode-plugin/plugin.json")
	writeAppTestFile(t, manifestPath, []byte(manifest), 0600)
	writeAppTestFile(t, pluginPath, []byte(original), 0600)
	writeAppTestFile(t, projectPath, []byte(original), 0600)
	var checkpoint func()
	env := &chatEnvironment{}
	source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, cwd, chatResourceHooks{
		environment: env, interactiveApprovals: true, pluginDirs: []string{dir},
		pluginOptions: plugin.Options{AfterRead: func() {
			if checkpoint != nil {
				checkpoint()
			}
		}},
		newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
			return &blockingAppHook{}, nil
		},
	})
	defer env.close()
	defer source.close(context.Background())
	if _, err := assembleChatModel(ctx, source); err != nil {
		t.Fatal(err)
	}
	host := source.session
	if len(source.plugins) != 1 || source.plugins[0].Hooks != 1 || source.plugins[0].Available != 0 || source.plugins[0].Status != domain.PluginAvailable {
		t.Fatal("hook-only plugin not available")
	}
	run := func(callCtx context.Context, id string, action protocol.HookAction, ref domain.HookReference) (protocol.HookReceipt, error) {
		c, err := protocol.NewManageHooksCommand(protocol.RequestID(id), protocol.HookControl{Expected: host.HookView().Version, Action: action, Reference: ref})
		if err != nil {
			t.Fatal(err)
		}
		return host.ManageHooks(callCtx, c)
	}
	entries := host.HookEntries()
	if len(entries) != 2 {
		t.Fatal("missing plugin declarations")
	}
	if _, err := run(ctx, "trust", protocol.HookReviewTrust, entries[1].Declaration.Reference); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, "disable", protocol.HookDisable, entries[0].Declaration.Reference); err != nil {
		t.Fatal(err)
	}
	before := host.HookView()
	writeAppTestFile(t, projectPath, []byte(changed), 0600)
	writeAppTestFile(t, manifestPath, []byte(manifest+" "), 0600)
	if receipt, err := run(ctx, "bad", protocol.HookReload, domain.HookReference{}); err == nil || !slices.Equal(receipt.Sources, []string{"plugin:checks"}) || !slices.Equal(host.HookEntries(), before.Entries) {
		t.Fatal("altered manifest published partial snapshot", err, receipt)
	}
	writeAppTestFile(t, manifestPath, []byte(manifest), 0600)
	loadCtx, cancelLoad := context.WithCancel(ctx)
	defer cancelLoad()
	checkpoint = func() {
		if held, err := host.ReserveHandoff(ctx, chatRuntime.HandoffBranch); held != nil || err == nil {
			t.Fatal("handoff during reload")
		}
		cancelLoad()
	}
	if _, err := run(loadCtx, "cancel", protocol.HookReload, domain.HookReference{}); !errors.Is(err, context.Canceled) || host.HookView().Version != before.Version || !slices.Equal(host.HookEntries(), before.Entries) {
		t.Fatal("cancelled reload leaked state", err)
	}
	checkpoint = nil
	receipt, err := run(ctx, "reload", protocol.HookReload, domain.HookReference{})
	after := host.HookEntries()
	if err != nil || !slices.Equal(receipt.Sources, []string{"project"}) || after[0].State != "untrusted" || after[0].Declaration.Command != "false" || after[1].State != "trusted" {
		t.Fatal("unexpected publication", err, receipt)
	}
	candidate := newPickerOperations(paths, cwd, nil, env).execute(ctx, ctx, tui.PickerRequest{ID: 1, Operation: tui.PickerOpen, ThreadID: target, Source: source.identity.ThreadID}, resumeTarget{cfg: &cfg})
	if candidate.resources == nil {
		t.Fatal(candidate.result.Error)
	}
	defer candidate.resources.close(context.Background())
	future := candidate.resources.session.HookEntries()
	if len(future) != 2 || future[0].Declaration != after[0].Declaration || future[1].Declaration != after[1].Declaration || future[1].State == "trusted" {
		t.Fatal("new instance lost declarations or inherited trust")
	}
}

func TestPickerOwnerDiscardsSupersededObservation(t *testing.T) {
	for _, fatal := range []bool{false, true} {
		owner := newPickerOwner(nil, nil)
		entered, release := make(chan struct{}), make(chan struct{})
		var loads atomic.Int32
		owner.load = func(ctx context.Context) (catalogSnapshot, error) {
			if loads.Add(1) == 1 {
				close(entered)
				<-ctx.Done()
				<-release
				if fatal {
					return catalogSnapshot{cleanupFailed: true}, os.ErrClosed
				}
			}
			return catalogSnapshot{}, nil
		}
		owner.Start(t.Context())
		refresh := tui.PickerRequest{ID: 1, Operation: tui.PickerRefresh}
		submitPickerRequest(t, owner, refresh)
		<-entered
		refresh.ID++
		submitPickerRequest(t, owner, refresh)
		// 清理前替换尚未执行的刷新，过期协调的快照不能被安装。
		query := tui.PickerRequest{ID: 3, Operation: tui.PickerList, All: true, List: tui.SessionSelection{SnapshotID: 1}}
		submitPickerRequest(t, owner, query)
		close(release)
		result := <-owner.Results()
		owner.Stop()
		err := owner.Wait()
		if result.Fatal != fatal || (err != nil) != fatal || loads.Load() != 1 || !fatal && (result.Request != query || result.Error == "") {
			t.Fatal(result, err)
		}
	}
}
