//go:build darwin || linux

package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tool/builtin"
	"easycode/internal/tui"

	"github.com/coder/websocket"
)

func TestSessionBranchPreservesNativeContinuation(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			workspace := privateAppTempDir(t)
			file := filepath.Join(workspace, "source")
			writeAppTestFile(t, file, []byte("FROZEN_SWITCH_FILE\n"), 0600)
			requests := make(chan []byte, 12)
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
				if n == 3 || n == 5 || n == 9 {
					var stream bytes.Buffer
					serveWriteScenarioSample(&stream, family, n, []writeScenarioCall{taskScenarioCall(family, n != 3)})
					_, _ = w.Write(withReasoningFixture(family, stream.Bytes()))
					return
				}
				_, _ = w.Write(activeReasoningFixture(family, n, false))
			}))
			defer server.Close()
			cfg := reasoningFixtureConfig(t, cacheFixtureConfig(t, config.Config{Provider: config.Provider{
				Family: family, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("branch-fixture"),
			}}, true))
			dataHome := privateAppTempDir(t)
			paths := dataPaths{sessionRoot: filepath.Join(dataHome, "sessions"), catalogPath: filepath.Join(dataHome, "catalog.json")}
			if err := os.Mkdir(filepath.Join(workspace, ".easycode"), 0700); err != nil {
				t.Fatal(err)
			}
			writeAppTestFile(t, filepath.Join(workspace, ".easycode", "hooks.json"), []byte(`{"hooks":{"SessionEnd":[{"matcher":"branch","hooks":[{"id":"retirement","type":"command","command":"true"}]}],"PreModelRequest":[{"matcher":"*","hooks":[{"id":"prepare","type":"command","command":"true"}]}],"PostModelRequest":[{"matcher":"*","hooks":[{"id":"published","type":"command","command":"true"}]}]}}`), 0600)
			owner, source, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, workspace, chatResourceHooks{
				newHookRunner: func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error) {
					return &appHookRunner{}, nil
				},
			})
			for _, entry := range source.session.HookEntries() {
				view := source.session.HookView()
				ref := entry.Declaration.Reference
				cmd, err := protocol.NewManageHooksCommand(protocol.RequestID(ref.ID), protocol.HookControl{Expected: view.Version, Action: protocol.HookReviewTrust, Reference: ref})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = source.session.ManageHooks(ctx, cmd); err != nil {
					t.Fatal(err)
				}
			}

			appEffortTurn(t, source, "ARCHIVE_BEFORE_SWITCH", false)
			waitCompactionIdle(t, source)
			compactForSwitch(t, ctx, source)
			checks := source.session.HookEntries()
			if len(checks) != 3 || checks[0].Activity.Phase != "" || checks[1].Activity.Phase != "completed" || checks[2].Activity.Phase != "completed" || !strings.Contains(checks[2].Activity.Detail, "compaction") {
				t.Fatal("summary observations or premature retirement")
			}
			appEffortTurn(t, source, "inspect @source", false)
			waitCompactionIdle(t, source)
			tasks := switchTaskSnapshot(t, ctx, source)
			if tasks.Counts.Total != 2 || tasks.Counts.InProgress != 1 {
				t.Fatal("source did not commit the planned tasks")
			}
			confirmTitle(t, ctx, source.session, "branch-rename-source", "Original")
			ordinaryContext := branchContextFixture(t, ctx, source)
			sourcePath, err := source.service.repository.JournalPath(source.identity.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			retained := readSwitchJournal(t, sourcePath)
			const rewindPrompt = "excluded source alternative"
			appEffortTurn(t, source, rewindPrompt, false)
			waitCompactionIdle(t, source)
			if got := switchTaskSnapshot(t, ctx, source); tasks.Equal(got) {
				t.Fatal("source fixture did not change tasks after the cut")
			}
			confirmTitle(t, ctx, source.session, "branch-rename-later", "Later title")
			setAppWorkMode(t, ctx, source, domain.WorkModePlan, "branch-source-plan")
			appEffortSet(t, source, "branch-source-effort", appEffortChoice(t, "low"))
			durable := readSwitchJournal(t, sourcePath)
			root := queryFixtureStatus(t, ctx, source, "status-source")
			if root.ParentThreadID != "" || root.WorkMode != domain.WorkModePlan || root.Usage.Samples.Count != 5 || root.Usage.Compactions.Count != 1 {
				t.Fatal("root status did not count the full thread across compaction and tools")
			}
			const currentFile = "CHANGED_AFTER_FROZEN_READ\n"
			writeAppTestFile(t, file, []byte(currentFile), 0600)
			for range 6 {
				<-requests
			}
			branch := activateHistoricalBranchFixture(t, ctx, owner, source, candidates, 1, rewindPrompt)
			if end := source.session.HookEntries()[0].Activity; end.Phase != "completed" || end.Detail != "branch" {
				t.Fatal("branch did not retire the adopted source independently", end)
			}
			// 只有源实例注入了测试执行器。分支使用本机执行器，仅继承声明，不继承信任和运行状态。
			if branch.latestLocalTurn != "" || source.transcriptQueries.changes.turn == "" {
				t.Fatal("branch retained ancestor turn or source lost current turn")
			}
			fresh := branch.session.HookEntries()
			if len(fresh) != len(checks) {
				t.Fatalf("branch retained %d of %d hook declarations", len(fresh), len(checks))
			}
			for i, entry := range fresh {
				want := domain.HookListEntry{Declaration: checks[i].Declaration, State: "untrusted", Code: domain.HookOK}
				if runtime.GOOS == "linux" {
					want.State, want.Code = "unsupported", domain.HookUnsupported
				}
				if entry != want {
					t.Fatalf("unexpected branch hook %d: state=%s code=%s", i, entry.State, entry.Code)
				}
			}
			if branch.identity.SessionID != source.identity.SessionID || branch.identity.ThreadID == source.identity.ThreadID ||
				count.Load() != 6 || !bytes.Equal(readSwitchJournal(t, sourcePath), durable) {
				t.Fatal("branch identity, source bytes or request count differ")
			}
			if current, err := os.ReadFile(file); err != nil || string(current) != currentFile {
				t.Fatal("branch changed workspace bytes", err)
			}
			if got := switchTaskSnapshot(t, ctx, branch); !tasks.Equal(got) {
				t.Fatal("branch lost inherited task state or its durable source")
			}
			if got := appEffortSnapshot(t, branch, "branched-effort"); got.Source != "startup" || got.SelectionRevision != 0 {
				t.Fatal("branch inherited temporary effort")
			}
			path, err := branch.service.repository.JournalPath(branch.identity.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			seed := readSwitchJournal(t, path)
			last := switchJournalRecord(t, seed, false)
			if !bytes.HasPrefix(seed, retained) || last.EventKind != session.EventThreadForked ||
				last.Sequence != switchJournalRecord(t, retained, false).Sequence+1 || last.ParentThreadID != source.identity.ThreadID {
				t.Fatal("branch did not seal the exact committed source prefix")
			}
			// 使用同一分支 ID 的独立副本比对续写，副本所在仓库没有源 journal。
			copyRoot, copyPath := installThreadFixture(t, seed, branch.identity.ThreadID)
			preview, _, err := previewSession(ctx, copyRoot, branch.identity.ThreadID, defaultPreviewDependencies())
			if err != nil || preview.Title != "Original (Branch)" || preview.ParentThreadID != source.identity.ThreadID || len(preview.Messages) < 4 {
				t.Fatalf("independent branch preview failed: %+v %v", preview, err)
			}
			var catalogOut, catalogErr bytes.Buffer
			outcome := ListSessions(ctx, SessionListOptions{
				All: true, Limit: 20, SessionDataRoot: copyRoot, SessionCatalogPath: filepath.Join(filepath.Dir(copyRoot), "catalog.json"),
				Output: &catalogOut, ErrorOutput: &catalogErr,
			})
			if outcome.ExitCode() != 0 || catalogErr.Len() != 0 ||
				!bytes.Contains(catalogOut.Bytes(), []byte("Branch of: "+source.identity.ThreadID)) ||
				!bytes.Contains(catalogOut.Bytes(), []byte("Title: Original (Branch)")) {
				t.Fatalf("branch missing in rebuilt catalog: %s %s", catalogOut.String(), catalogErr.String())
			}
			restarted := mustOpenChatResources(t, ctx, cfg, copyRoot, string(branch.identity.ThreadID), workspace)
			defer closeResumeTestResources(t, restarted)
			if _, err := assembleChatModel(ctx, restarted); err != nil {
				t.Fatal(err)
			}
			branchContext := branchContextFixture(t, ctx, branch)
			if !reflect.DeepEqual(branchContext.Sources, branchContextFixture(t, ctx, restarted).Sources) ||
				branchContext.Sources[0].Revision != ordinaryContext.Sources[0].Revision ||
				branchContext.Sources[1].Revision != ordinaryContext.Sources[1].Revision {
				t.Fatal("branch inherited Plan Mode or lost the restored native footprint")
			}
			// 只在恢复副本上插入查询，用另一侧的实际续写验证请求和缓存不变。
			initial := queryFixtureStatus(t, ctx, restarted, "status-seed")
			if initial.ParentThreadID != source.identity.ThreadID || initial.Window == nil || !reflect.DeepEqual(initial.Window.Total, branchContext.Total) ||
				initial.Usage.Samples.Count != 0 || initial.Usage.Compactions.Count != 0 || count.Load() != 6 || !bytes.Equal(readSwitchJournal(t, copyPath), seed) {
				t.Fatal("status mutated a branch, lost its window or counted inherited usage")
			}
			confirmTitle(t, ctx, branch.session, "branch-rename-child", "Renamed alternative")
			for _, current := range []*chatResources{branch, restarted} {
				appEffortTurn(t, current, "continue branch explicitly", false)
				waitCompactionIdle(t, current)
			}
			left, right := <-requests, <-requests
			if count.Load() != 8 || !bytes.Equal(left, right) || bytes.Contains(left, []byte(rewindPrompt)) ||
				bytes.Contains(left, []byte("CHANGED_AFTER_FROZEN_READ")) {
				t.Fatal("live and independently resumed branch produced different canonical requests")
			}
			assertRequestFingerprintEqual(t, left, right)
			checkSwitchedNativeOrder(t, family, left)
			sample := queryFixtureStatus(t, ctx, restarted, "status-continued").Usage.Samples
			if sample.Count != 1 || sample.Usage == nil || sample.Usage.Output.Value == nil || *sample.Usage.Output.Value != 40 ||
				sample.Usage.ReasoningOutput.Value == nil || *sample.Usage.ReasoningOutput.Value != 30 {
				t.Fatal("branch continuation did not record exactly one sample with reasoning")
			}
			assertSwitchCacheEqual(t, ctx, branch, restarted)
			assertCreationCachePolicy(t, family, branch.identity.ThreadID, left)
			appEffortTurn(t, branch, "update branch tasks", false)
			waitCompactionIdle(t, branch)
			updated := switchTaskSnapshot(t, ctx, branch)
			if tasks.Equal(updated) {
				t.Fatal("the branch did not advance its task state")
			}
			compactForSwitch(t, ctx, branch)
			waitCompactionIdle(t, branch)
			compacted := queryFixtureStatus(t, ctx, branch, "status-compacted")
			if compacted.Usage.Samples.Count != 3 || compacted.Usage.Compactions.Count != 1 {
				t.Fatal("branch compaction changed the scope of thread usage")
			}
			if family == domain.ProviderOpenAI {
				child := activateHistoricalBranchFixture(t, ctx, owner, branch, candidates, 3, "update branch tasks")
				nested := queryFixtureStatus(t, ctx, child, "status-nested")
				if nested.ParentThreadID != branch.identity.ThreadID || nested.Usage.Samples.Count != 0 || nested.Usage.Compactions.Count != 0 {
					t.Fatal("nested branch did not reset at the latest fork")
				}
			}
			owner.Stop()
			if err := owner.Wait(); err != nil {
				t.Fatal(err)
			}
			reopened := mustOpenChatResources(t, ctx, cfg, paths.sessionRoot, string(branch.identity.ThreadID), workspace)
			defer closeResumeTestResources(t, reopened)
			if _, err := assembleChatModel(ctx, reopened); err != nil {
				t.Fatal(err)
			}
			if got := switchTaskSnapshot(t, ctx, reopened); !updated.Equal(got) || count.Load() != 11 {
				t.Fatal("branch compaction lost task progress or ran a model during recovery")
			}
			if got := queryFixtureStatus(t, ctx, reopened, "status-reopened"); got.ParentThreadID != source.identity.ThreadID || !reflect.DeepEqual(got.Usage, compacted.Usage) {
				t.Fatal("reopening the branch changed its parent or recorded usage")
			}
			if !bytes.Equal(readSwitchJournal(t, sourcePath), durable) || reopened.title != "Renamed alternative" {
				t.Fatal("branch continuation changed source journal or failed to persist its own title")
			}
			if family == domain.ProviderOpenAI {
				closeResumeTestResources(t, restarted)
				for range 3 {
					<-requests
				}
				checkBranchHeadlessContinue(t, ctx, workspace, copyRoot, server.URL, branch.identity)
				if !bytes.Contains(<-requests, []byte(`"/rewind"`)) {
					t.Fatal("headless continuation did not forward the literal prompt")
				}
			}
		})
	}
}

func TestCrossProviderSummaryFork(t *testing.T) {
	for _, from := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(from), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cwd, home := privateAppTempDir(t), privateAppTempDir(t)
			t.Setenv("HOME", home)
			paths := dataPaths{sessionRoot: filepath.Join(home, "sessions"), catalogPath: filepath.Join(home, "catalog.json")}
			var src, dst requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				family := domain.ProviderOpenAI
				if strings.HasSuffix(r.URL.Path, "/messages") {
					family = domain.ProviderAnthropic
				}
				rec := &dst
				if family == from {
					rec = &src
				}
				n, body := rec.record(t, r)
				wire := activeReasoningFixture(family, n+1, false)
				if bytes.Contains(body, []byte(`"tool_choice"`)) {
					wire = bytes.ReplaceAll(wire, []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`))
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write(wire)
			}))
			t.Cleanup(server.Close)
			path := filepath.Join(home, "profiles.json")
			writeAppTestFile(t, path, []byte(fmt.Sprintf(`{"profiles":{
				"openai":{"provider":"openai","base_url":%[1]q,"model":"fixture-model","api_key":"fixture-openai","openai_prompt_cache_key":"thread"},
				"anthropic":{"provider":"anthropic","base_url":%[1]q,"model":"fixture-model","api_key":"fixture-anthropic","anthropic_prompt_cache":"ephemeral_1h"}}}`, server.URL)), 0600)
			cfg, profiles, err := config.LoadInteractive(config.Selection{Path: path, Profile: string(from)})
			requireNoError(t, err)
			to := domain.ProviderOpenAI
			runner := &compactionFixtureRunner{t: t, fork: true}
			hooks := chatResourceHooks{}
			generate := from == domain.ProviderOpenAI
			if generate {
				to = domain.ProviderAnthropic
				hooks = compactionFixtureHooks(t, runner, "manual")
			}
			target, err := profiles.Prepare(string(to))
			requireNoError(t, err)
			owner, source, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, cwd, hooks, profiles)
			appEffortTurn(t, source, strings.Repeat("source-only-marker ", 300), false)
			waitCompactionIdle(t, source)
			var id uint64
			if !generate {
				compactForSwitch(t, ctx, source)
				id++
				source, _ = finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: id, Operation: tui.PickerBranch, Source: source.identity.ThreadID}, candidates)
			}
			thread := source.identity.ThreadID
			sourcePath, err := source.service.repository.JournalPath(thread)
			requireNoError(t, err)
			before := readSwitchJournal(t, sourcePath)
			step := func(op tui.PickerOperation) tui.PickerResult {
				t.Helper()
				r := tui.PickerRequest{ID: id + 1, Operation: op, Source: thread, ModelSelectionID: id}
				if op == tui.PickerSelectModel {
					r.Profile = string(to)
					r.ModelSelectionID = 0
				}
				id++
				submitPickerRequest(t, owner, r)
				res := waitSwitchResult(t, ctx, owner)
				for res.Stage == tui.PickerProgress {
					res = waitSwitchResult(t, ctx, owner)
				}
				if res.Request != r || res.Fatal {
					t.Fatal("invalid picker result", res.Error)
				}
				return res
			}
			review := func() tui.PickerResult {
				t.Helper()
				if !step(tui.PickerSelectModel).Selection.MaySummarize {
					t.Fatal("same origin hid cross-protocol choice")
				}
				r := step(tui.PickerReviewSummary)
				if r.Stage != tui.PickerCompleted {
					t.Fatal("source review failed", r.Error)
				}
				if generate {
					if r.Summary.Text.Text() != "" || owner.Submit(tui.PickerRequest{ID: id + 1, Operation: tui.PickerBranch, Source: thread, ModelSelectionID: id}) {
						t.Fatal("bypassed generation consent")
					}
					return step(tui.PickerGenerateSummary)
				}
				return r
			}
			if generate {
				blocked := review()
				if !strings.Contains(blocked.Error, "hook_trust_required") || len(src.snapshot()) != 1 || runner.runs != 0 {
					t.Fatal("untrusted summary sent", blocked.Error)
				}
				trustEndHook(t, ctx, source)
				abandoned := review()
				if abandoned.Summary.Text.Text() != "answer-2" {
					t.Fatal("no generated candidate", abandoned.Error)
				}
				owner.CancelResume(abandoned.Request)
				if !awaitPickerStage(t, ctx, owner, tui.PickerCancelled).SummaryObserved {
					t.Fatal("lost billed usage")
				}
				appEffortTurn(t, source, "latest correction", false)
				waitCompactionIdle(t, source)
				if !bytes.Contains(src.snapshot()[2], []byte("source-only-marker")) {
					t.Fatal("generation replaced the source")
				}
			}
			if !generate {
				// 在审阅与发布之间注入合法的标题提交，旧选择过期后仍可按最新切点复用。
				_ = review()
				draft, err := session.NewSessionTitleUpdatedDraft("renamed after review")
				requireNoError(t, err)
				_, err = source.writer.(*session.JournalWriter).AppendBatch(ctx, []session.RecordDraft{draft})
				requireNoError(t, err)
				before = readSwitchJournal(t, sourcePath)
				if failed := step(tui.PickerBranch); failed.Stage != tui.PickerCancelled || failed.CreationPublication != tui.CreationNotPublished ||
					!strings.Contains(failed.Error, "/model") || <-candidates != nil {
					t.Fatal("expired summary selection did not return to model selection", failed.Error)
				}
			}
			r := review()
			text := r.Summary.Text.Text()
			want := "answer-2"
			if generate {
				want = "answer-4"
			}
			if text != want || generate != r.Summary.Generated || len(dst.snapshot()) != 0 {
				t.Fatal("summary review did not match the source", r.Error, text)
			}
			durable := readSwitchJournal(t, sourcePath)
			assertExecutionInstructions(t, from, src.snapshot()[1], "")
			if generate {
				bodies := src.snapshot()
				if len(bodies) != 4 || !bytes.Contains(bodies[3], []byte(preCompactFixtureFocus)) || !bytes.Contains(bodies[3], []byte("latest correction")) ||
					bytes.Contains(durable, []byte(want)) || !bytes.HasPrefix(durable, before) || runner.runs != 2 {
					t.Fatal("generated summary leaked or missed the latest context")
				}
				assertExecutionInstructions(t, from, bodies[3], "")
			} else if len(src.snapshot()) != 2 || !bytes.Equal(before, durable) {
				t.Fatal("checkpoint reuse charged or changed the source")
			}
			id++
			branch, result := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: id, Operation: tui.PickerBranch, Source: thread, ModelSelectionID: id - 1}, candidates)
			bid := branch.identity.ThreadID
			journal, err := branch.service.repository.JournalPath(bid)
			requireNoError(t, err)
			seed := readSwitchJournal(t, journal)
			if result.CreatedThreadID != r.Selection.TargetThread || bytes.Count(seed, []byte("\n")) != 1 || !bytes.Contains(seed, []byte(want)) ||
				bytes.Contains(seed, []byte("source-only-marker")) || bytes.Contains(seed, []byte("reasoning-sentinel")) || bytes.Contains(seed, []byte(preCompactFixtureFocus)) {
				t.Fatal("target origin crossed disclosure boundary")
			}
			root, _ := installThreadFixture(t, seed, bid)
			preview, _, err := previewSession(ctx, root, bid, defaultPreviewDependencies())
			if err != nil || len(preview.Messages) != 0 || preview.ParentThreadID != thread {
				t.Fatal("invalid independent preview", err)
			}
			restarted := mustOpenChatResources(t, ctx, target, root, string(bid), cwd)
			defer closeResumeTestResources(t, restarted)
			_, err = assembleChatModel(ctx, restarted)
			requireNoError(t, err)
			checkImportedTranscript(t, ctx, restarted)
			status := queryFixtureStatus(t, ctx, restarted, "fork-status")
			if status.Usage.ForkSummaries.Count != 0 || status.Usage.Samples.Count != 0 || status.ParentThreadID != thread || len(dst.snapshot()) != 0 {
				t.Fatal("imported execution or usage")
			}
			if !reflect.DeepEqual(branchContextFixture(t, ctx, branch).Sources, branchContextFixture(t, ctx, restarted).Sources) {
				t.Fatal("restored footprint changed")
			}
			for _, b := range []*chatResources{branch, restarted} {
				appEffortTurn(t, b, strings.Repeat("target input ", 240), false)
				waitCompactionIdle(t, b)
			}
			requests := dst.snapshot()
			if len(requests) != 2 || !bytes.Equal(requests[0], requests[1]) || bytes.Count(requests[0], []byte(want)) != 1 || bytes.Contains(requests[0], []byte("source-only-marker")) ||
				bytes.Contains(requests[0], []byte("reasoning-sentinel")) || bytes.Index(requests[0], []byte(want)) >= bytes.Index(requests[0], []byte("target input")) {
				t.Fatal("independent request differs or leaked source items")
			}
			assertSwitchCacheEqual(t, ctx, branch, restarted)
			assertExecutionInstructions(t, to, requests[0], contextplan.WorkModeInstructions(domain.WorkModeDefault))
			assertCreationCachePolicy(t, to, bid, requests[0])
			local := branch
			if generate {
				if entries := branch.session.HookEntries(); len(entries) != 1 || entries[0].State != "untrusted" && entries[0].State != "unsupported" {
					t.Fatal("source hook approval crossed providers")
				}
				// 恢复副本没有源实例注入的检查声明，直接验证新窗口可压缩。
				local = restarted
			}
			compactForSwitch(t, ctx, local)
			page, err := local.transcriptQueries.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{ThreadID: bid, Cursor: protocol.TranscriptCursor{Sequence: 1}, Source: protocol.TranscriptText, Limit: 128})
			if err != nil || page.Text != want {
				t.Fatal("origin missing after compaction", err)
			}
			if !generate {
				appEffortTurn(t, branch, "after imported checkpoint", false)
				waitCompactionIdle(t, branch)
				branch = activateHistoricalBranchFixture(t, ctx, owner, branch, candidates, id+1, "after imported checkpoint")
				id += 2
			}
			id++
			child, _ := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: id, Source: branch.identity.ThreadID, Operation: tui.PickerBranch}, candidates)
			if got := queryFixtureStatus(t, ctx, child, "child-usage"); got.Usage.Compactions.Count != 0 || got.Usage.ForkSummaries.Count != 0 || got.ParentThreadID != branch.identity.ThreadID {
				t.Fatal("wrong child lineage")
			}
			thread, to = child.identity.ThreadID, from
			if !step(tui.PickerSelectModel).Selection.MaySummarize {
				t.Fatal("return to source bypassed cross-provider review")
			}
			checkSummaryContinue(t, ctx, path, cwd, seed, restarted.identity, source.identity.ThreadID, cfg, target)
			if !bytes.Equal(durable, readSwitchJournal(t, sourcePath)) {
				t.Fatal("branch modified source")
			}
		})
	}
}

func checkImportedTranscript(t *testing.T, ctx context.Context, resources *chatResources) {
	t.Helper()
	q := resources.transcriptQueries
	for _, mode := range []protocol.TranscriptListMode{protocol.TranscriptMain, protocol.TranscriptDetail} {
		page, err := q.ListTranscript(ctx, protocol.TranscriptListQuery{Mode: mode, ThreadID: resources.identity.ThreadID, Limit: 2})
		if err != nil || len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0], protocol.NewImportedSummaryTranscriptListItem()) || q.hasCommittedInput() {
			t.Fatal("summary appeared as a user input or leaked its text", err)
		}
	}
	item := protocol.NewImportedSummaryTranscriptListItem()
	check := func(valid bool) {
		t.Helper()
		encoded, err := codec.MarshalStable(item)
		requireNoError(t, err)
		var decoded protocol.TranscriptListItem
		if (codec.UnmarshalRecord(encoded, &decoded) == nil) != valid {
			t.Fatal("unexpected imported summary decode")
		}
	}
	check(true)
	item.TurnID = domain.TurnID(resources.identity.ThreadID)
	check(false)
	item.TurnID, item.CompactionID = "", domain.CompactionID(resources.identity.ThreadID)
	check(false)
	item.CompactionID, item.Cursor.Item = "", 1
	check(false)
	item.Cursor.Item, item.Kind = 0, domain.TranscriptAssistant
	check(false)
}

// checkSummaryContinue 使用只有独立起点的目录，分开验证目录协调与按 ID 恢复。
func checkSummaryContinue(t *testing.T, ctx context.Context, path, cwd string, seed []byte, id session.Identity, parent domain.ThreadID, source, target config.Config) {
	t.Helper()
	t.Chdir(cwd)
	root, journal := installThreadFixture(t, seed, id.ThreadID)
	wrong, err := openChatResources(ctx, source, root, string(id.ThreadID), cwd)
	if wrong != nil || fault.Project(err).Code != fault.CodeSessionIncompatible || !bytes.Equal(seed, readSwitchJournal(t, journal)) {
		t.Fatal("source binding accepted or modified an independent target")
	}
	var output bytes.Buffer
	options := Options{Mode: headless.ModeJSON, Prompt: "continue independently", ContinueSession: true,
		Profile: target.ProfileName, ConfigPath: path, SessionDataRoot: root,
		SessionCatalogPath: filepath.Join(filepath.Dir(root), "catalog.json"), Output: &output}
	if outcome := Run(ctx, options); outcome.ExitCode() != 0 {
		t.Fatalf("headless summary continuation failed: %+v", outcome)
	}
	started := decodeThreadStarted(t, output.String())
	if !started.Resumed || started.SessionID != id.SessionID || started.ThreadID != id.ThreadID ||
		bytes.Contains(output.Bytes(), []byte("fork_summar")) || bytes.Contains(output.Bytes(), []byte("imported_summary")) {
		t.Fatal("summary changed headless events")
	}
	repo, err := session.OpenOrCreateRepository(root)
	requireNoError(t, err)
	defer repo.Close()
	lease, err := repo.Create(ctx, parent)
	requireNoError(t, err)
	defer lease.Close()
	if outcome := Run(ctx, options); outcome.Failure.Code != fault.CodeSessionBusy {
		t.Fatalf("unindexed leased journal was ignored: %+v", outcome)
	}
	restarted := mustOpenChatResources(t, ctx, target, root, string(id.ThreadID), cwd)
	closeResumeTestResources(t, restarted)
}

func TestAuthorizedServiceBranch(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			workspace, home := privateAppTempDir(t), privateAppTempDir(t)
			t.Setenv("HOME", home)
			paths := dataPaths{sessionRoot: filepath.Join(home, "sessions"), catalogPath: filepath.Join(home, "catalog.json")}
			var from, to requestRecorder
			var upgrades atomic.Int32
			endpoint := func(rec *requestRecorder, key string) string {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if family == domain.ProviderOpenAI && r.Header.Get("Authorization") != "Bearer "+key ||
						family == domain.ProviderAnthropic && r.Header.Get("x-api-key") != key {
						t.Error("request used the wrong service credential")
					}
					if rec == &to && r.Header.Get("Upgrade") == "websocket" {
						upgrades.Add(1)
						http.Error(w, "upgrade unavailable", http.StatusNotFound)
						return
					}
					index, body := rec.record(t, r)
					if rec == &from && bytes.Contains(body, []byte(`"tool_choice":"none"`)) {
						http.Error(w, "summary rejected", http.StatusRequestEntityTooLarge)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					if rec == &to && index == 2 {
						if family == domain.ProviderAnthropic {
							http.Error(w, "history rejected", http.StatusBadRequest)
							return
						}
						var stream bytes.Buffer
						serveWriteScenarioSample(&stream, family, 3, []writeScenarioCall{taskScenarioCall(family, false)})
						_, _ = w.Write(withReasoningFixture(family, stream.Bytes()))
						return
					}
					_, _ = w.Write(activeReasoningFixture(family, index+1, false))
				}))
				t.Cleanup(srv.Close)
				return srv.URL
			}
			policy := `"openai_prompt_cache_key":"thread","openai_transport":"websocket_auto"`
			if family == domain.ProviderAnthropic {
				policy = `"anthropic_prompt_cache":"ephemeral_1h"`
			}
			cfgPath := filepath.Join(home, "config.json")
			writeAppTestFile(t, cfgPath, []byte(fmt.Sprintf(`{"profiles":{
				"from":{"provider":%q,"base_url":%q,"model":"fixture-model","api_key":"fixture-from","context_window_tokens":22000},
				"to":{"provider":%q,"base_url":%q,"model":"fixture-model","api_key":"fixture-to",%s,%s}}}`,
				family, endpoint(&from, "fixture-from"), family, endpoint(&to, "fixture-to"), reasoningFields(family), policy)), 0600)
			cfg, profiles, err := config.LoadInteractive(config.Selection{Path: cfgPath, Profile: "from"})
			requireNoError(t, err)
			owner, source, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, workspace, chatResourceHooks{}, profiles)
			appEffortTurn(t, source, "source evidence", false)
			waitCompactionIdle(t, source)
			sourcePath, err := source.service.repository.JournalPath(source.identity.ThreadID)
			requireNoError(t, err)
			durable := readSwitchJournal(t, sourcePath)
			branch := activateTransferFixture(t, ctx, owner, source, candidates, 1, "to")
			path, err := branch.service.repository.JournalPath(branch.identity.ThreadID)
			requireNoError(t, err)
			seed := readSwitchJournal(t, path)
			fork, err := session.DecodeThreadForkedPayload(switchJournalRecord(t, seed, false))
			requireNoError(t, err)
			target, err := config.Load(config.Selection{Path: cfgPath, Profile: "to"})
			requireNoError(t, err)
			if !bytes.HasPrefix(seed, durable) || !bytes.Equal(durable, readSwitchJournal(t, sourcePath)) ||
				fork.ServiceTransition != session.AuthorizedTransfer || fork.ServiceID != target.Provider.ServiceID() {
				t.Fatal("incorrect transfer provenance")
			}
			copyRoot, _ := installThreadFixture(t, seed, branch.identity.ThreadID)
			restarted := mustOpenChatResources(t, ctx, target, copyRoot, string(branch.identity.ThreadID), workspace)
			defer closeResumeTestResources(t, restarted)
			_, err = assembleChatModel(ctx, restarted)
			requireNoError(t, err)
			if !reflect.DeepEqual(branchContextFixture(t, ctx, branch).Sources, branchContextFixture(t, ctx, restarted).Sources) ||
				len(from.snapshot()) != 1 || len(to.snapshot()) != 0 || upgrades.Load() != 0 {
				t.Fatal("transfer or resume generated a request or changed the native footprint")
			}
			for _, current := range []*chatResources{branch, restarted} {
				appEffortTurn(t, current, "destination only", false)
				waitCompactionIdle(t, current)
			}
			sent := to.snapshot()
			if len(sent) != 2 || !bytes.Equal(sent[0], sent[1]) || len(from.snapshot()) != 1 ||
				family == domain.ProviderOpenAI && upgrades.Load() != 2 {
				t.Fatal("different live and resumed continuation or incorrect service")
			}
			prompt, opaque := bytes.Index(sent[0], []byte("source evidence")), bytes.Index(sent[0], []byte("opaque-reasoning-sentinel"))
			if prompt < 0 || opaque < prompt || opaque > bytes.Index(sent[0], []byte("destination only")) {
				t.Fatal("transferred native history is incomplete or out of order")
			}
			assertReasoningRequest(t, family, sent[0], false)
			assertRequestFingerprintEqual(t, sent[0], sent[1])
			assertCreationCachePolicy(t, family, branch.identity.ThreadID, sent[0])
			assertSwitchCacheEqual(t, ctx, branch, restarted)
			if family == domain.ProviderAnthropic {
				appEffortTurn(t, branch, "reject the continuation", true)
				waitCompactionIdle(t, branch)
				if sent = to.snapshot(); len(sent) != 3 || !bytes.Contains(sent[2], []byte("opaque-reasoning-sentinel")) || len(from.snapshot()) != 1 {
					t.Fatal("rejected history was retried or sent back to the source")
				}
				return
			}

			// 回退与普通派生都不得退回根服务。返回较小窗口的服务需要反向独立授权。
			rewound := activateHistoricalBranchFixture(t, ctx, owner, branch, candidates, 4, "destination only")
			child, _ := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: 6, Operation: tui.PickerBranch, Source: rewound.identity.ThreadID}, candidates)
			if rewound.target.Provider.ServiceID() != fork.ServiceID || child.target.Provider.ServiceID() != fork.ServiceID {
				t.Fatal("rewind or ordinary branch lost effective service")
			}
			wrong, err := openChatResources(ctx, cfg, paths.sessionRoot, string(branch.identity.ThreadID), workspace)
			if wrong != nil || fault.Project(err).Code != fault.CodeSessionIncompatible {
				t.Fatal("original service could resume destination history")
			}
			appEffortTurn(t, child, strings.Repeat("historical work ", 3500), false)
			waitCompactionIdle(t, child)
			back := activateTransferFixture(t, ctx, owner, child, candidates, 7, "from")
			if len(from.snapshot()) != 1 || len(to.snapshot()) != 4 || switchTaskSnapshot(t, ctx, back).Counts.InProgress != 1 {
				t.Fatal("return transfer sent history before a new turn")
			}
			submitCheckedAutoTurn(t, ctx, back, "PENDING_CORRECTION", true)
			waitCompactionIdle(t, back)
			got := from.snapshot()
			if len(got) != 3 || len(to.snapshot()) != 4 || !bytes.Contains(got[1], []byte(`"tool_choice":"none"`)) ||
				!bytes.Contains(got[1], []byte("historical work")) || !bytes.Contains(got[1], []byte("检查中文代码")) || bytes.Contains(got[1], []byte("destination only")) ||
				bytes.Contains(got[1], []byte("PENDING_CORRECTION")) || !bytes.Contains(got[2], []byte("historical work")) ||
				bytes.Count(got[2], []byte("PENDING_CORRECTION")) != 1 {
				t.Fatal("first-turn compaction used the wrong window, task state, pending input or service")
			}
		})
	}
}

func checkBranchHeadlessContinue(t *testing.T, ctx context.Context, workspace, root, url string, identity session.Identity) {
	t.Helper()
	t.Chdir(workspace)
	for _, key := range []string{"EASYCODE_PROVIDER", "EASYCODE_BASE_URL", "EASYCODE_API_KEY", "EASYCODE_MODEL"} {
		t.Setenv(key, "")
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	configBody := fmt.Sprintf(`{"provider":"openai","base_url":%q,"api_key":"fixture","model":"fixture-model"}`, url)
	writeAppTestFile(t, configPath, []byte(configBody), 0600)
	var output bytes.Buffer
	outcome := Run(ctx, Options{
		Mode: headless.ModeJSON, Prompt: "/rewind", ContinueSession: true,
		ConfigPath: configPath, SessionDataRoot: root, SessionCatalogPath: filepath.Join(filepath.Dir(root), "catalog.json"), Output: &output,
	})
	if outcome.ExitCode() != 0 {
		t.Fatalf("headless branch continuation failed: %+v", outcome)
	}
	started := decodeThreadStarted(t, output.String())
	if !started.Resumed || started.ThreadID != identity.ThreadID || started.SessionID != identity.SessionID ||
		bytes.Contains(output.Bytes(), []byte("parent_thread_id")) || bytes.Contains(output.Bytes(), []byte("ARCHIVE_BEFORE_SWITCH")) ||
		!bytes.Contains(output.Bytes(), []byte("answer-12")) {
		t.Fatalf("headless continuation changed the external stream or replayed history: %s", output.String())
	}
}

func startBranchFixture(t *testing.T, ctx context.Context, cfg config.Config, paths dataPaths, workspace string) (*pickerOwner, *chatResources, <-chan *chatResources) {
	t.Helper()
	return startBranchFixtureWithHooks(t, ctx, cfg, paths, workspace, chatResourceHooks{})
}

func startBranchFixtureWithHooks(t *testing.T, ctx context.Context, cfg config.Config, paths dataPaths, workspace string, hooks chatResourceHooks, profiles ...config.Profiles) (*pickerOwner, *chatResources, <-chan *chatResources) {
	t.Helper()
	environment := &chatEnvironment{}
	t.Cleanup(func() {
		if err := environment.close(); err != nil {
			t.Error(err)
		}
	})
	hooks.interactiveApprovals, hooks.environment = true, environment
	source := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, hooks)
	if _, err := assembleChatModel(ctx, source); err != nil {
		closeResumeTestResources(t, source)
		t.Fatal(err)
	}
	operations := newPickerOperations(paths, workspace, nil, environment)
	owner := newPickerOwner(operations, &cfg)
	if len(profiles) != 0 {
		owner.profiles = profiles[0]
	}
	owner.rewind = newRewindPickerExecutor(workspace)
	executor := operations.create
	candidates := make(chan *chatResources, 1)
	owner.create = func(operation, lifetime context.Context, request tui.PickerRequest, source *chatResources, selection creationSelection, admit creationAdmission) pickerExecution {
		result := executor(operation, lifetime, request, source, selection, admit)
		candidates <- result.resources
		return result
	}
	owner.initial = source
	owner.Start(ctx)
	t.Cleanup(func() {
		owner.Stop()
		if err := owner.Wait(); err != nil {
			t.Error(err)
		}
	})
	return owner, source, candidates
}

func activateTransferFixture(t *testing.T, ctx context.Context, owner *pickerOwner, source *chatResources, candidates <-chan *chatResources, id uint64, name string) *chatResources {
	t.Helper()
	thread := source.identity.ThreadID
	submitPickerRequest(t, owner, tui.PickerRequest{ID: id, Source: thread, Operation: tui.PickerSelectModel, Profile: name})
	selected := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if selected.Error != "" || !selected.Selection.MayTransfer || selected.Selection.Target.Name != name {
		t.Fatalf("transfer option missing: %s", selected.Error)
	}
	submitPickerRequest(t, owner, tui.PickerRequest{ID: id + 1, Source: thread, Operation: tui.PickerReviewTransfer, ModelSelectionID: id})
	review := awaitPickerStage(t, ctx, owner, tui.PickerCompleted)
	if review.Error != "" || review.Selection.SourceSeq == 0 || !review.Selection.TargetThread.Valid() ||
		review.Selection.Target != selected.Selection.Target || review.Selection.Origin == review.Selection.SourceOrigin {
		t.Fatalf("incomplete transfer review: %s", review.Error)
	}
	request := tui.PickerRequest{ID: id + 2, Source: thread, Operation: tui.PickerBranch, ModelSelectionID: id + 1}
	branch, result := finishCreationFixture(t, ctx, owner, request, candidates)
	if result.CreatedThreadID != review.Selection.TargetThread || result.CreatedSessionID != source.identity.SessionID ||
		result.CreationPublication != tui.CreationPublished || branch.target.ProfileName != name || owner.Submit(request) {
		t.Fatal("authorized transfer did not publish exclusively to its reviewed destination")
	}
	return branch
}

func activateHistoricalBranchFixture(t *testing.T, ctx context.Context, owner *pickerOwner, source *chatResources, candidates <-chan *chatResources, browseID uint64, prompt string) *chatResources {
	t.Helper()
	browse := tui.PickerRequest{ID: browseID, Operation: tui.PickerRewind, Source: source.identity.ThreadID}
	if !owner.Submit(browse) {
		t.Fatal("rewind browse admission failed")
	}
	list := waitSwitchResult(t, ctx, owner)
	if list.Request != browse || list.Stage != tui.PickerCompleted || list.Error != "" || len(list.RewindEntries) == 0 {
		t.Fatalf("rewind list failed: %+v", list)
	}
	entry := list.RewindEntries[len(list.RewindEntries)-1]
	request := tui.PickerRequest{ID: browse.ID + 1, Operation: tui.PickerBranch, Source: browse.Source, BrowseID: browse.ID, RewindSelection: entry.RewindSelection}
	branch, activated := finishCreationFixture(t, ctx, owner, request, candidates)
	if activated.RewindDraft.Text != prompt {
		t.Fatal("activation did not return the verified prompt")
	}
	return branch
}

func finishCreationFixture(t *testing.T, ctx context.Context, owner *pickerOwner, request tui.PickerRequest, candidates <-chan *chatResources) (*chatResources, tui.PickerResult) {
	t.Helper()
	if !owner.Submit(request) {
		t.Fatal("creation admission failed")
	}
	ready := waitSwitchResult(t, ctx, owner)
	if ready.Request != request || ready.Stage != tui.PickerPrepared || ready.Chat == nil || ready.RewindDraft.Text != "" || !owner.Accept(request.ID) {
		t.Fatalf("creation not ready: %+v", ready)
	}
	activated := waitSwitchResult(t, ctx, owner)
	if activated.Request != request || activated.Stage != tui.PickerActivated || activated.Chat == nil ||
		activated.CreatedThreadID != ready.CreatedThreadID || !activated.CreatedThreadID.Valid() {
		t.Fatalf("creation not activated: %+v", activated)
	}
	// 只获取与该尝试绑定的 fixture 资源，生产入口始终仅暴露 typed TUI 结果。
	branch := <-candidates
	if branch == nil || branch.identity.ThreadID != activated.CreatedThreadID {
		t.Fatal("activated session did not retain the bound resources")
	}
	return branch, activated
}

func branchContextFixture(t *testing.T, ctx context.Context, resources *chatResources) protocol.ContextSnapshotPayload {
	t.Helper()
	const id protocol.RequestID = "branch-context"
	if result, err := resources.session.QueryContext(ctx, id); err != nil || result.Status() != protocol.CommandStatusAccepted {
		t.Fatal("context snapshot not accepted", err)
	}
	result, err := protocol.DecodeContextSnapshot(waitSwitchObservation(t, ctx, resources, protocol.EventContextSnapshot, id))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func openSocketFixture(t *testing.T, ctx context.Context, sample func(io.Writer, int)) (*httptest.Server, <-chan []byte, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	requests := make(chan []byte, 5)
	var connections, attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		socket, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.CloseNow()
		connections.Add(1)
		for {
			_, payload, err := socket.Read(ctx)
			if err != nil {
				return
			}
			n := int(attempts.Add(1))
			select {
			case requests <- payload:
			case <-ctx.Done():
				return
			}
			var events bytes.Buffer
			sample(&events, n)
			for _, line := range bytes.Split(events.Bytes(), []byte("\n")) {
				if event, ok := bytes.CutPrefix(line, []byte("data: ")); ok {
					if err := socket.Write(ctx, websocket.MessageText, event); err != nil {
						return
					}
				}
			}
		}
	}))

	return server, requests, &connections, &attempts
}

func TestForegroundAgentWebSocketCursors(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	server, requests, connections, attempts := openSocketFixture(t, ctx, func(w io.Writer, n int) {
		switch n {
		case 1:
			a := writeScenarioCall{"run_agent", `{"description":"Find config","subagent_type":"Explore","prompt":"Locate configuration"}`}
			serveWriteScenarioSample(w, domain.ProviderOpenAI, n, []writeScenarioCall{a, a})
		case 2:
			serveWriteScenarioSample(w, domain.ProviderOpenAI, n, []writeScenarioCall{{"Glob", `{"pattern":"*.go"}`}})
		default:
			var buf bytes.Buffer
			writeOpenAIAppTurn(&buf, n)
			_, _ = w.Write(bytes.ReplaceAll(buf.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`)))
		}
	})
	defer server.Close()
	cfg := cacheFixtureConfigMode(t, config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "fixture-model", BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, true, "websocket_auto")
	root := filepath.Join(privateAppTempDir(t), "sessions")
	host := mustOpenChatResources(t, ctx, cfg, root, "", privateAppTempDir(t))
	submitAppTurnContext(t, ctx, host, "Parent request")
	closeAppTestResources(t, host)
	if connections.Load() != 3 || attempts.Load() != 5 {
		t.Fatalf("connections=%d attempts=%d", connections.Load(), attempts.Load())
	}
	_, plan := loadToolLoopPlan(t, root, host.identity.ThreadID)
	parent, _ := domain.ThreadCacheKey(host.identity.ThreadID)
	want := map[string]string{parent: "write-1"}
	for _, c := range plan.Tools {
		proof := c.Result.AgentResult().Receipt
		if proof == nil {
			t.Fatal("missing agent receipt")
		}
		key, _ := domain.ThreadCacheKey(proof.Child)
		want[key] = ""
		if proof.Stats.Samples == 2 {
			want[key] = "write-2"
		}
	}
	if len(want) != 3 {
		t.Fatal("shared prompt cache key")
	}
	seen := make(map[string]bool)
	for range 5 {
		var req struct {
			Key      string `json:"prompt_cache_key"`
			Previous string `json:"previous_response_id"`
		}
		requireNoError(t, codec.Unmarshal(<-requests, &req))
		prev, ok := want[req.Key]
		if !ok || !seen[req.Key] && req.Previous != "" || seen[req.Key] && req.Previous != prev {
			t.Fatalf("cursor mismatch: %+v", req)
		}
		if seen[req.Key] || prev == "" {
			delete(want, req.Key)
		}
		seen[req.Key] = true
	}
	if len(want) != 0 {
		t.Fatal("missing continuation")
	}
}

func TestSessionBranchStartsOpenAIWebSocketWithoutSourceCursor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	server, requests, connections, attempts := openSocketFixture(t, ctx, writeOpenAIAppTurn)
	defer server.Close()
	var destinationConnections atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationConnections.Add(1)
		server.Config.Handler.ServeHTTP(w, r)
	}))
	defer destination.Close()
	workspace, home := privateAppTempDir(t), privateAppTempDir(t)
	t.Setenv("HOME", home)
	const profile = `{"provider":"openai","model":"fixture-model","base_url":%q,"api_key":"branch-websocket","openai_prompt_cache_key":"thread","openai_transport":"websocket_auto"}`
	path := filepath.Join(home, "config.json")
	writeAppTestFile(t, path, []byte(fmt.Sprintf(`{"profiles":{"from":`+profile+`,"to":`+profile+`}}`, server.URL, destination.URL)), 0600)
	cfg, profiles, err := config.LoadInteractive(config.Selection{Path: path, Profile: "from"})
	requireNoError(t, err)
	paths := dataPaths{sessionRoot: filepath.Join(home, "sessions"), catalogPath: filepath.Join(home, "catalog.json")}
	owner, source, candidates := startBranchFixtureWithHooks(t, ctx, cfg, paths, workspace, chatResourceHooks{}, profiles)
	for _, prompt := range []string{"original question", "original follow-up"} {
		appEffortTurn(t, source, prompt, false)
		waitCompactionIdle(t, source)
	}
	<-requests
	if previous := <-requests; !bytes.Contains(previous, []byte(`"previous_response_id":"resp-1"`)) {
		t.Fatal("source failed to establish an incremental cursor")
	}
	branch := activateHistoricalBranchFixture(t, ctx, owner, source, candidates, 1, "original follow-up")
	appEffortTurn(t, branch, "branch question", false)
	body := <-requests
	key, _ := domain.ThreadCacheKey(branch.identity.ThreadID)
	old, _ := domain.ThreadCacheKey(source.identity.ThreadID)
	if connections.Load() != 2 || attempts.Load() != 3 || !bytes.Contains(body, []byte(key)) ||
		bytes.Contains(body, []byte(old)) || bytes.Contains(body, []byte("previous_response_id")) ||
		!bytes.Contains(body, []byte("original question")) || !bytes.Contains(body, []byte("answer-1")) ||
		bytes.Contains(body, []byte("original follow-up")) || bytes.Contains(body, []byte("answer-2")) {
		t.Fatal("branch did not send a full request over its own connection and cache key")
	}
	waitCompactionIdle(t, branch)
	fresh, _ := finishCreationFixture(t, ctx, owner, tui.PickerRequest{ID: 3, Operation: tui.PickerFresh, Source: branch.identity.ThreadID}, candidates)
	appEffortTurn(t, fresh, "fresh question", false)
	body = <-requests
	freshKey, _ := domain.ThreadCacheKey(fresh.identity.ThreadID)
	if connections.Load() != 3 || attempts.Load() != 4 || !bytes.Contains(body, []byte(freshKey)) ||
		bytes.Contains(body, []byte("previous_response_id")) || bytes.Contains(body, []byte("branch question")) ||
		bytes.Contains(body, []byte("original question")) || !bytes.Contains(body, []byte("fresh question")) {
		t.Fatal("fresh session inherited branch history or cursor")
	}
	waitCompactionIdle(t, fresh)
	transferred := activateTransferFixture(t, ctx, owner, fresh, candidates, 4, "to")
	if destinationConnections.Load() != 0 {
		t.Fatal("authorization opened a destination socket")
	}
	appEffortTurn(t, transferred, "transferred question", false)
	body = <-requests
	assertCreationCachePolicy(t, domain.ProviderOpenAI, transferred.identity.ThreadID, body)
	if destinationConnections.Load() != 1 || attempts.Load() != 5 || bytes.Contains(body, []byte(freshKey)) ||
		!bytes.Contains(body, []byte("fresh question")) || !bytes.Contains(body, []byte("answer-4")) || !bytes.Contains(body, []byte("transferred question")) {
		t.Fatal("transferred conversation omitted native history or reused its source socket")
	}
}

func assertCreationCachePolicy(t *testing.T, family domain.ProviderFamily, thread domain.ThreadID, request []byte) {
	t.Helper()
	if family == domain.ProviderOpenAI {
		key, _ := domain.ThreadCacheKey(thread)
		if !bytes.Contains(request, []byte(key)) || bytes.Contains(request, []byte("previous_response_id")) {
			t.Fatal("OpenAI session reused source routing or omitted its key")
		}
	} else if !bytes.Contains(request, []byte(`"ttl":"1h"`)) {
		t.Fatal("Anthropic session lost its cache marker policy")
	}
}
