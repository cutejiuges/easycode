package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
)

func TestForegroundAgent(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx := context.Background()
			workspace := privateAppTempDir(t)
			base := privateAppTempDir(t)
			paths := dataPaths{sessionRoot: filepath.Join(base, "sessions"), catalogPath: filepath.Join(base, "catalog.json")}
			writeAppTestFile(t, filepath.Join(workspace, "guide.txt"), []byte("CHILD_ONLY_EVIDENCE"), 0600)
			rules := filepath.Join(workspace, "AGENTS.md")
			writeAppTestFile(t, rules, []byte("FROZEN_WORKSPACE_RULES"), 0600)
			name, model, role := "run_agent", "gpt-test", "Explore"
			if family == domain.ProviderAnthropic {
				name, model, role = "Agent", "claude-test", "Review"
			}
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index, _ := recorder.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				var calls []writeScenarioCall
				switch index {
				case 0:
					calls = []writeScenarioCall{{name, `{"description":"查找资料","subagent_type":"` + role + `","prompt":"@guide.txt /inspect source"}`}}
				case 1:
					calls = []writeScenarioCall{{"Read", `{"file_path":"guide.txt"}`}}
				case 2:
					if family == domain.ProviderOpenAI {
						var s bytes.Buffer
						writeOpenAIAppTurn(&s, 3)
						_, _ = w.Write(bytes.ReplaceAll(s.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`)))
						return
					}
				}
				serveWriteScenarioSample(w, family, index+1, calls)
			}))
			defer server.Close()
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, false)
			resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
			writeAppTestFile(t, rules, []byte("CHANGED_WORKSPACE_RULES"), 0600)
			submitAppTurn(t, resources, "PARENT_ONLY_SCOPE")
			closeAppTestResources(t, resources)
			bodies := recorder.snapshot()
			if len(bodies) != 4 {
				t.Fatalf("requests=%d", len(bodies))
			}
			for i, body := range bodies {
				var wire struct {
					Tools []struct {
						Name string `json:"name"`
					} `json:"tools"`
				}
				requireNoError(t, codec.Unmarshal(body, &wire))
				text := string(body)
				child := i == 1 || i == 2
				var executionRole domain.AgentRole
				if child {
					executionRole = domain.AgentRole(role)
				}
				assertExecutionInstructions(t, family, body, contextplan.ExecutionInstructions(domain.WorkModeDefault, executionRole))
				if !strings.Contains(text, "FROZEN_WORKSPACE_RULES") || strings.Contains(text, "CHANGED_WORKSPACE_RULES") ||
					strings.Contains(text, "PARENT_ONLY_SCOPE") == child || strings.Contains(text, "CHILD_ONLY_EVIDENCE") != (i == 2) ||
					child && (!strings.Contains(text, "@guide.txt /inspect source") || len(wire.Tools) != 4 ||
						!strings.Contains(text, "foreground read-only worker")) || i == 3 && !strings.Contains(text, "answer-3") {
					t.Fatalf("isolation or delivery failed in request %d", i)
				}
			}
			id := resources.identity.ThreadID
			loaded, plan := loadToolLoopPlan(t, paths.sessionRoot, id)
			if len(plan.Tools) != 1 || plan.Tools[0].Result.Code() != "ok" {
				t.Fatal("missing agent result")
			}
			receipt := plan.Tools[0].Result.AgentResult().Receipt
			if receipt == nil || receipt.Stats.Reads.Read != 1 || receipt.Stats.Samples != 2 {
				t.Fatal("invalid agent statistics")
			}
			for _, r := range loaded.Records {
				if r.EventKind == session.EventAgentCreated || bytes.Contains(r.Payload, []byte("CHILD_ONLY_EVIDENCE")) {
					t.Fatal("parent history leak")
				}
			}
			repo := resources.service.repository
			parent, err := repo.JournalPath(id)
			requireNoError(t, err)
			childPath := agentJournalPath(t, repo, paths.sessionRoot, receipt.Child)
			baseline, private := readAppTestFile(t, parent), readAppTestFile(t, childPath)
			resume := func() {
				t.Helper()
				resumed := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
				closeAppTestResources(t, resumed)
			}
			checkpoints := toolCrashCheckpoints(t, paths.sessionRoot, id)
			if family == domain.ProviderOpenAI {
				continued := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", true, workspace, chatResourceHooks{})
				if continued.identity.ThreadID != id {
					t.Fatal("continued a private thread")
				}
				closeAppTestResources(t, continued)
			}
			for _, cut := range checkpoints {
				t.Run(cut.name, func(t *testing.T) {
					writeJournalPrefix(t, parent, baseline, cut.sequence)
					resume()
					after, replayed := loadToolLoopPlan(t, paths.sessionRoot, id)
					got := replayed.Tools[0].Result
					if after.Records[len(after.Records)-1].EventKind != session.EventTurnFailed ||
						cut.name == "ready" && got.Code() != "session_interrupted_before_execution" ||
						cut.name != "ready" && !reflect.DeepEqual(got, plan.Tools[0].Result) {
						t.Fatalf("incorrect recovery %s", got.Code())
					}
				})
			}
			writeJournalPrefix(t, childPath, private, receipt.Sequence-1)
			for _, missing := range []bool{false, true} {
				if missing {
					requireNoError(t, os.Remove(childPath))
				}
				writeJournalPrefix(t, parent, baseline, checkpoints[1].sequence)
				resume()
				_, after := loadToolLoopPlan(t, paths.sessionRoot, id)
				if got := after.Tools[0].Result; got.Code() != "outcome_uncertain" || got.Budget().Allowance() != 1024 {
					t.Fatalf("missing proof %v: %s", missing, got.Code())
				}
			}
			writeAppTestFile(t, parent, baseline, 0600)
			resume()
			before := readAppTestFile(t, parent)
			resume()
			if !bytes.Equal(before, readAppTestFile(t, parent)) {
				t.Fatal("redelivered agent result")
			}
			if len(recorder.snapshot()) != 4 {
				t.Fatal("unexpected external recovery")
			}
		})
	}
}

// 快项必须等慢项也抵达服务。慢项由等待提示或前项终态释放，不靠请求先后猜测身份。
func TestForegroundAgentPair(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			name, model := "run_agent", "gpt-test"
			reverse := family == domain.ProviderOpenAI
			if !reverse {
				name, model = "Agent", "claude-test"
			}
			var recorder requestRecorder
			held, release := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i, body := recorder.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				if i == 0 {
					serveWriteScenarioSample(w, family, 1, []writeScenarioCall{
						{name, `{"description":"Trace","subagent_type":"Explore","prompt":"TRACE_A"}`},
						{name, `{"description":"Trace","subagent_type":"Explore","prompt":"TRACE_B"}`},
					})
					return
				}
				if i > 2 {
					serveWriteScenarioSample(w, family, 4, nil)
					return
				}
				first := bytes.Contains(body, []byte("TRACE_A"))
				if first == bytes.Contains(body, []byte("TRACE_B")) || bytes.Contains(body, []byte("PARENT_SCOPE")) {
					t.Error("shared child history")
					return
				}
				gate := held
				if first == reverse {
					close(held)
					gate = release
				}
				select {
				case <-gate:
				case <-ctx.Done():
					return
				}
				answer := 3
				if first {
					answer = 2
				}
				var buf bytes.Buffer
				serveWriteScenarioSample(&buf, family, answer, nil)
				_, _ = w.Write(bytes.ReplaceAll(buf.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`)))
			}))
			defer server.Close()
			paths := dataPaths{sessionRoot: filepath.Join(privateAppTempDir(t), "sessions")}
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, false)
			workspace := privateAppTempDir(t)
			h := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
			requireNoError(t, h.session.Start(ctx))
			events, err := h.session.Submit(ctx, "PARENT_SCOPE")
			requireNoError(t, err)
			var waiting protocol.AgentProgress
			terminals := 0
			for event := range events {
				switch event.Kind {
				case protocol.EventAgentProgress:
					p, err := protocol.DecodeAgentProgress(event)
					requireNoError(t, err)
					if reverse && p.Phase == "awaiting_delivery" && waiting.Sequence == 0 {
						waiting = p
						close(release)
					}
				case protocol.EventToolTerminal:
					terminals++
					if !reverse && terminals == 1 {
						close(release)
					}
				}
			}
			closeAppTestResources(t, h)
			bodies := recorder.snapshot()
			if terminals != 2 || len(bodies) != 4 {
				t.Fatalf("missing ordered output: terminals=%d requests=%d", terminals, len(bodies))
			}
			before, after, ok := bytes.Cut(bodies[3], []byte("answer-2"))
			if !ok || bytes.Contains(before, []byte("answer-3")) || !bytes.Contains(after, []byte("answer-3")) {
				t.Fatal("out-of-order parent request")
			}
			id := h.identity.ThreadID
			_, plan := loadToolLoopPlan(t, paths.sessionRoot, id)
			a, b := plan.Tools[0], plan.Tools[1]
			if a.Admission.Sequence() >= b.Admission.Sequence() || b.Admission.Sequence() >= a.ResultSequence || a.ResultSequence >= b.ResultSequence || a.Result.Budget().Allowance() != 32768 || b.Result.Budget().Allowance() != 32768 {
				t.Fatal("wrong start, allowance or result order")
			}
			if !reverse {
				return
			}
			proof := b.Result.AgentResult().Receipt
			if proof == nil || waiting.Sequence != proof.Sequence || waiting.Child != proof.Child {
				t.Fatal("waiting without completion")
			}
			checkPairRecovery(t, ctx, cfg, paths, workspace, id)
			if len(recorder.snapshot()) != 4 {
				t.Fatal("restarted during recovery")
			}
		})
	}
}

func agentJournalPath(t *testing.T, repo *session.Repository, root string, child domain.ThreadID) string {
	t.Helper()
	path, err := repo.JournalPath(child)
	requireNoError(t, err)
	rel, err := filepath.Rel(root, path)
	requireNoError(t, err)
	return filepath.Join(root, "subagents", rel)
}

func checkPairRecovery(t *testing.T, ctx context.Context, cfg config.Config, paths dataPaths, workspace string, id domain.ThreadID) {
	t.Helper()
	loaded, plan := loadToolLoopPlan(t, paths.sessionRoot, id)
	holder := mustOpenSessionService(t, paths.sessionRoot)
	defer holder.close()
	parent, err := holder.repository.JournalPath(id)
	requireNoError(t, err)
	var files [2]string
	var links [2]domain.AgentLink
	for i, c := range plan.Tools {
		s, err := session.DecodeToolExecutionStartedPayload(loaded.Records[c.Admission.Sequence()-1])
		requireNoError(t, err)
		links[i] = *s.Agent
		files[i] = agentJournalPath(t, holder.repository, paths.sessionRoot, links[i].Child)
	}
	baseline, first, second := readAppTestFile(t, parent), readAppTestFile(t, files[0]), readAppTestFile(t, files[1])
	writeJournalPrefix(t, parent, baseline, plan.Tools[1].Admission.Sequence())
	torn := append(readAppTestFile(t, parent), '{')
	writeAppTestFile(t, parent, torn, 0600)
	refuse := func(code fault.Code, expected []byte) {
		t.Helper()
		host, err := openChatResourcesWithHooks(ctx, ctx, headless.ModeInteractive, &cfg, paths, string(id), false, workspace, chatResourceHooks{})
		if host != nil {
			closeAppTestResources(t, host)
			t.Fatal("accepted ambiguous child evidence")
		}
		if err == nil || fault.Project(err).Code != code || !bytes.Equal(torn, readAppTestFile(t, parent)) ||
			!bytes.Equal(first, readAppTestFile(t, files[0])) || !bytes.Equal(expected, readAppTestFile(t, files[1])) {
			t.Fatalf("unsafe repair: %v", err)
		}
		a, err := holder.repository.OpenAgent(ctx, links[0])
		requireNoError(t, err)
		requireNoError(t, a.Close())
	}
	b, err := holder.repository.OpenAgent(ctx, links[1])
	requireNoError(t, err)
	refuse(fault.CodeSessionBusy, second)
	requireNoError(t, b.Close())
	for _, invalid := range [][]byte{nil, first} {
		writeAppTestFile(t, files[1], invalid, 0600)
		refuse(fault.CodeSessionCorruption, invalid)
	}
	// 未完成的前缀同样要核验文件身份，不能将不唯一的日志当成已确认缺证。
	writeJournalPrefix(t, files[1], second, plan.Tools[1].Result.AgentResult().Receipt.Sequence-1)
	requireNoError(t, os.Link(files[1], files[1]+".copy"))
	refuse(fault.CodeSessionCorruption, readAppTestFile(t, files[1]))
	requireNoError(t, os.Remove(files[1]+".copy"))
	writeAppTestFile(t, files[1], second, 0600)
	resume := func() {
		t.Helper()
		h := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
		closeAppTestResources(t, h)
	}
	resume()
	_, both := loadToolLoopPlan(t, paths.sessionRoot, id)
	for i, c := range both.Tools {
		if !reflect.DeepEqual(c.Result, plan.Tools[i].Result) {
			t.Fatal("changed frozen receipt")
		}
	}
	requireNoError(t, os.Remove(files[0]))
	writeJournalPrefix(t, parent, baseline, plan.Tools[1].Admission.Sequence())
	resume()
	recovered, mixed := loadToolLoopPlan(t, paths.sessionRoot, id)
	if mixed.Tools[0].Result.Code() != "outcome_uncertain" || !reflect.DeepEqual(mixed.Tools[1].Result, plan.Tools[1].Result) {
		t.Fatal("lost peer receipt")
	}
	last := len(recovered.Records) - 1
	end, err := session.DecodeTurnFailedPayload(recovered.Records[last])
	requireNoError(t, err)
	if end.Code != "outcome_uncertain" {
		t.Fatalf("lost closure: %s", end.Code)
	}
	// 已交付项的私有文件即使损坏也不再读取。两处重开都必须得到完全相同的配对和终态。
	mixedBytes := readAppTestFile(t, parent)
	writeAppTestFile(t, files[0], nil, 0600)
	for i, cut := range []uint64{mixed.Tools[0].ResultSequence, uint64(last)} {
		if i == 1 {
			writeAppTestFile(t, files[1], nil, 0600)
		}
		writeJournalPrefix(t, parent, mixedBytes, cut)
		resume()
		resume()
		again, replay := loadToolLoopPlan(t, paths.sessionRoot, id)
		if len(again.Records) != len(recovered.Records) || !reflect.DeepEqual(replay.Tools, mixed.Tools) || !bytes.Equal(again.Records[last].Payload, recovered.Records[last].Payload) {
			t.Fatalf("repeated delivery after %d", cut)
		}
	}
}

// 相同任务在不同调用处独立结算。越权、无终答和第五次拒绝都不可触发额外执行。
func TestAgentOrderedLimits(t *testing.T) {
	ctx := t.Context()
	workspace := privateAppTempDir(t)
	var requests requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i, body := requests.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		a := writeScenarioCall{"run_agent", `{"description":"Review scope","subagent_type":"Review","prompt":"Review the given files"}`}
		var calls []writeScenarioCall
		switch i {
		case 0:
			b := a
			b.arguments = strings.Replace(b.arguments, "the given files", "the second target", 1)
			calls = []writeScenarioCall{a, a, a, b, a}
		case 1:
			calls = []writeScenarioCall{a}
		case 2:
			calls = []writeScenarioCall{{"Write", `{"file_path":"unexpected","content":"private"}`}}
		case 3, 4:
			var buf bytes.Buffer
			writeOpenAIAppTurn(&buf, i+1)
			phase := "commentary"
			if bytes.Contains(body, []byte("the second target")) {
				phase = "final_answer"
			}
			_, _ = w.Write(bytes.ReplaceAll(buf.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"`+phase+`"`)))
			return
		}
		serveWriteScenarioSample(w, domain.ProviderOpenAI, i+1, calls)
	}))
	defer server.Close()
	paths := dataPaths{sessionRoot: filepath.Join(t.TempDir(), "sessions")}
	cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "gpt-test", BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, false)
	h := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
	submitAppTurn(t, h, "Check calls")
	closeAppTestResources(t, h)
	_, plan := loadToolLoopPlan(t, paths.sessionRoot, h.identity.ThreadID)
	want := []string{"subagent_run_failed", "subagent_run_failed", "subagent_no_final_answer", "ok", "subagent_limit_exceeded"}
	if len(plan.Tools) != len(want) || len(requests.snapshot()) != 6 {
		t.Fatalf("calls=%d requests=%d", len(plan.Tools), len(requests.snapshot()))
	}
	for i, c := range plan.Tools {
		if c.Result.Code() != want[i] || (c.Admission.Sequence() != 0) != (i < 4) || i > 0 && i < 4 && ((i%2 == 0) != (c.Admission.Sequence() > plan.Tools[i-1].ResultSequence) || c.ResultSequence <= plan.Tools[i-1].ResultSequence) {
			t.Fatalf("call %d: %s", i, c.Result.Code())
		}
	}
	if _, err := os.Stat(filepath.Join(workspace, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("child gained write access")
	}
}

// 阻塞在响应首事件之前，确认取消经过私有连接，等待父结果和关闭后才能重开父子日志。
func TestInterruptForegroundAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ready, closed := make(chan struct{}, 2), make(chan struct{}, 2)
	var recorder requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := recorder.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 0 {
			serveWriteScenarioSample(w, domain.ProviderOpenAI, 1, []writeScenarioCall{
				{"Read", `{"file_path":"before.txt"}`},
				{"run_agent", `{"description":"Trace","subagent_type":"Explore","prompt":"Inspect the project"}`},
				{"run_agent", `{"description":"Check","subagent_type":"Explore","prompt":"Check project rules"}`},
				{"Read", `{"file_path":"after.txt"}`},
			})
			return
		}
		if n == 1 || n == 2 {
			w.(http.Flusher).Flush()
			ready <- struct{}{}
			select {
			case <-r.Context().Done():
				closed <- struct{}{}
			case <-ctx.Done():
			}
			return
		}
		t.Error("parent restarted after interrupt")
	}))
	defer server.Close()
	workspace := privateAppTempDir(t)
	paths := dataPaths{sessionRoot: filepath.Join(t.TempDir(), "sessions")}
	cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "gpt-test", BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, false)
	writeAppTestFile(t, filepath.Join(workspace, "before.txt"), []byte("first result"), 0600)
	host := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
	requireNoError(t, host.session.Start(ctx))
	events, err := host.session.Submit(ctx, "Delegate")
	requireNoError(t, err)
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	host.session.Interrupt()
	progress, terminal := false, false
	for event := range events {
		switch event.Kind {
		case protocol.EventAgentProgress:
			p, err := protocol.DecodeAgentProgress(event)
			requireNoError(t, err)
			progress = p.Role == domain.Explore
		case protocol.EventTurnFailed:
			terminal = true
		}
	}
	closeAppTestResources(t, host)
	for range 2 {
		select {
		case <-closed:
		case <-ctx.Done():
			t.Fatal("child stream still open")
		}
	}
	id := host.identity.ThreadID
	loaded, plan := loadToolLoopPlan(t, paths.sessionRoot, id)
	if !terminal || len(plan.Tools) != 4 || plan.Tools[0].Result.Code() != "ok" ||
		plan.Tools[1].Result.Code() != "subagent_cancelled" || plan.Tools[1].Result.AgentResult().Receipt == nil ||
		plan.Tools[2].Result.Code() != "subagent_cancelled" || plan.Tools[2].Result.AgentResult().Receipt == nil ||
		plan.Tools[3].Admission.Sequence() != 0 || plan.Tools[3].Result.Code() != "cancelled" {
		t.Fatalf("cancel not confirmed progress=%t terminal=%t calls=%d", progress, terminal, len(plan.Tools))
	}
	path, err := host.service.repository.JournalPath(id)
	requireNoError(t, err)
	baseline := readAppTestFile(t, path)
	writeJournalPrefix(t, path, baseline, plan.Tools[2].Admission.Sequence())
	resumed := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
	closeAppTestResources(t, resumed)
	after, restored := loadToolLoopPlan(t, paths.sessionRoot, id)
	if len(after.Records) != len(loaded.Records) || len(restored.Tools) != 4 || !reflect.DeepEqual(restored.Tools[0].Result, plan.Tools[0].Result) ||
		!reflect.DeepEqual(restored.Tools[1].Result, plan.Tools[1].Result) ||
		!reflect.DeepEqual(restored.Tools[2].Result, plan.Tools[2].Result) ||
		restored.Tools[3].Result.Code() != "session_interrupted_before_execution" || len(recorder.snapshot()) != 3 {
		t.Fatal("cancelled proof was not restored locally")
	}
	// A 已交付，B 仅留私有终态。不能把缺失的完成凭据推断为已取消。
	proof := plan.Tools[2].Result.AgentResult().Receipt
	private := agentJournalPath(t, host.service.repository, paths.sessionRoot, proof.Child)
	writeJournalPrefix(t, private, readAppTestFile(t, private), proof.Sequence-1)
	writeJournalPrefix(t, path, baseline, plan.Tools[1].ResultSequence)
	resumed = mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
	closeAppTestResources(t, resumed)
	after, restored = loadToolLoopPlan(t, paths.sessionRoot, id)
	end, err := session.DecodeTurnFailedPayload(after.Records[len(after.Records)-1])
	requireNoError(t, err)
	if !reflect.DeepEqual(restored.Tools[1], plan.Tools[1]) || restored.Tools[2].Result.Code() != "outcome_uncertain" || end.Code != "outcome_uncertain" || len(recorder.snapshot()) != 3 {
		t.Fatal("inferred a cancellation without proof")
	}
}

// 服务端以正文识别两个同名委派。目标连接断开后才许可同伴回答。
func TestStopForegroundSubagent(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			name, model, index := "run_agent", "gpt-test", 1
			if family == domain.ProviderAnthropic {
				name, model, index = "Agent", "claude-test", 0
			}
			var requests requestRecorder
			ready := make(chan struct{}, 2)
			stopped, release := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, body := requests.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				switch n {
				case 0:
					serveWriteScenarioSample(w, family, 1, []writeScenarioCall{
						{"Read", `{"file_path":"guide.txt"}`},
						{name, `{"description":"Trace","subagent_type":"Explore","prompt":"TRACE_A"}`},
						{name, `{"description":"Trace","subagent_type":"Explore","prompt":"TRACE_B"}`},
						{"Grep", `{"pattern":"evidence"}`},
					})
				case 1, 2:
					first := bytes.Contains(body, []byte("TRACE_A"))
					if first == bytes.Contains(body, []byte("TRACE_B")) {
						t.Error("ambiguous child")
						return
					}
					w.(http.Flusher).Flush()
					ready <- struct{}{}
					if first == (index == 0) {
						select {
						case <-r.Context().Done():
							close(stopped)
						case <-ctx.Done():
						}
						return
					}
					select {
					case <-release:
					case <-ctx.Done():
						return
					case <-r.Context().Done():
						t.Error("peer stopped")
						return
					}
					var buf bytes.Buffer
					serveWriteScenarioSample(&buf, family, 2, nil)
					_, _ = w.Write(bytes.ReplaceAll(buf.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`)))
				default:
					serveWriteScenarioSample(w, family, min(5, n+1), nil)
				}
			}))
			defer server.Close()
			defer cancel()
			workspace := privateAppTempDir(t)
			writeAppTestFile(t, filepath.Join(workspace, "guide.txt"), []byte("evidence"), 0600)
			paths := dataPaths{sessionRoot: filepath.Join(privateAppTempDir(t), "sessions")}
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, true)
			h := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
			control := mustStartTUIControlSession(t, ctx, h)
			defer h.close(context.Background())
			// 唯一消费者与提交方独立。父终态后交还控制流给后续缓存观测。
			starts := make(chan protocol.ForegroundTarget, 2)
			finished := make(chan bool, 1)
			go func() {
				var ack, completed bool
				defer func() { finished <- ack && completed }()
				for item := range control.Outputs() {
					if r, ok := item.CommandResult(); ok && r.CommandKind() == protocol.CommandStopForegroundSubagent {
						ack = r.RequestID() == "stop-one" && r.Disposition() == protocol.CommandDispositionStopping
					}
					e, ok := item.TurnEvent()
					if !ok {
						continue
					}
					switch e.Kind {
					case protocol.EventToolStarted:
						p, err := protocol.DecodeToolActivity(e)
						if err == nil && p.Tool == protocol.ToolAgent {
							starts <- protocol.ForegroundTarget{Session: e.SessionID, Parent: e.ThreadID, Turn: e.TurnID, Invocation: p.InvocationID, Child: p.AgentChild}
						}
					case protocol.EventTurnCompleted, protocol.EventTurnFailed:
						completed = e.Kind == protocol.EventTurnCompleted
						return
					}
				}
			}()
			_, err := appendInteractiveText(ctx, control, "inspect")
			requireNoError(t, err)
			var targets [2]protocol.ForegroundTarget
			for i := range targets {
				select {
				case <-ready:
				case <-finished:
					t.Fatal("parent ended before parallel requests")
				case <-ctx.Done():
					t.Fatal("no parallel requests")
				}
				select {
				case targets[i] = <-starts:
				case <-finished:
					t.Fatal("parent ended before target identification")
				case <-ctx.Done():
					t.Fatal("missing identity")
				}
			}
			queued, err := appendInteractiveText(ctx, control, "RETRACT_THIS")
			requireNoError(t, err)
			out, err := control.StopForegroundSubagent(ctx, "stop-one", targets[index])
			if err != nil || out.Disposition() != protocol.CommandDispositionStopping {
				t.Fatal("stop not accepted", err, out)
			}
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal("target connection retained")
			}
			if got, err := control.Retract(ctx, []domain.InputID{queued.EntryID()}); err != nil || got.Disposition() != protocol.CommandDispositionRetracted {
				t.Fatal("parent queue changed", err)
			}
			close(release)
			select {
			case ok := <-finished:
				if !ok {
					t.Fatal("missing stop receipt or completion")
				}
			case <-ctx.Done():
				t.Fatal("parent stalled")
			}
			appEffortIdle(t, h)
			id := h.identity.ThreadID
			path, err := h.service.repository.JournalPath(id)
			requireNoError(t, err)
			prefix := readAppTestFile(t, path)
			root := copyCompletionJournal(t, id, prefix)
			_, plan := loadToolLoopPlan(t, root, id)
			if len(plan.Tools) != 4 {
				t.Fatal("missing calls")
			}
			a, b := plan.Tools[1], plan.Tools[2]
			if plan.Tools[0].Result.Code() != "ok" || plan.Tools[3].Result.Code() != "ok" || plan.Tools[3].Admission.Sequence() <= b.ResultSequence || a.ResultSequence >= b.ResultSequence || plan.Tools[index+1].Result.Code() != "subagent_cancelled" || plan.Tools[2-index].Result.Code() != "ok" || a.Result.AgentResult().Receipt == nil || b.Result.AgentResult().Receipt == nil {
				t.Fatal("wrong ordered settlement", a.Result.Code(), b.Result.Code(), plan.Tools[3].Result.Code())
			}
			reopened := mustOpenChatResources(t, ctx, cfg, root, string(id), workspace)
			defer reopened.close(context.Background())
			mustStartTUIControlSession(t, ctx, reopened)
			compareFollowUpObservations(t, ctx, h, reopened)
			bodies := requests.snapshot()
			if len(bodies) != 6 || !bytes.Equal(bodies[4], bodies[5]) || bytes.Contains(prefix, []byte("stop-one")) || bytes.Contains(bodies[3], []byte("RETRACT_THIS")) || !bytes.Contains(bodies[3], []byte("subagent_cancelled")) || !bytes.Contains(bodies[3], []byte("answer-2")) {
				t.Fatal("changed canonical continuation")
			}
			for _, call := range []string{"write-1-0", "write-1-1", "write-1-2", "write-1-3"} {
				if bytes.Count(bodies[3], []byte(`"`+call+`"`)) != 2 {
					t.Fatal("incorrect native pairing", call)
				}
			}
		})
	}
}

// 让子流始终等到父回合结束。相同前缀的恢复实例不复制私有日志。
func TestBackgroundAgentHandoff(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			name, model := "run_agent", "gpt-test"
			stop := family == domain.ProviderAnthropic
			if stop {
				name, model = "Agent", "claude-test"
			}
			var requests requestRecorder
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, body := requests.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				switch n {
				case 0:
					serveWriteScenarioSample(w, family, 1, []writeScenarioCall{{name, `{"description":"Trace settings","subagent_type":"Explore","prompt":"TRACE_SETTINGS"}`}})
					return
				case 1:
					w.(http.Flusher).Flush()
					select {
					case <-release:
					case <-ctx.Done():
						return
					case <-r.Context().Done():
						if !stop {
							t.Error("parent cancelled the child")
						}
						return
					}
				case 3:
					if !stop {
						writeCompactionSample(w, family, compactionTextSample(family, 4))
						return
					}
				case 2:
					if !bytes.Contains(body, []byte("This receipt contains no result")) || bytes.Contains(body, []byte("Background agent report.")) {
						t.Error("missing sole handoff receipt")
					}
				}
				var buf bytes.Buffer
				serveWriteScenarioSample(&buf, family, min(n+1, 4), nil)
				_, _ = w.Write(bytes.ReplaceAll(buf.Bytes(), []byte(`"phase":"final"`), []byte(`"phase":"final_answer"`)))
			}))
			defer server.Close()
			defer cancel()
			workspace := privateAppTempDir(t)
			paths := dataPaths{sessionRoot: filepath.Join(privateAppTempDir(t), "sessions")}
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, true)
			cfg.ContextBudget, _ = contextplan.NewBudget(200000, 16384, 100)
			h := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
			control := mustStartTUIControlSession(t, ctx, h)
			defer h.close(context.Background())
			watch, _ := protocol.NewWatchBackgroundAgentCommand("watch")
			_, err := control.ControlCommand(ctx, watch)
			requireNoError(t, err)
			_, err = appendInteractiveText(ctx, control, strings.Repeat("inspect ", 600))
			requireNoError(t, err)
			var target protocol.BackgroundTarget
			var complete, handed, unblocked, settled bool
			for !settled {
				select {
				case <-ctx.Done():
					t.Fatalf("stalled at %d requests, target=%+v complete=%v", len(requests.snapshot()), target, complete)
				case item, ok := <-control.Outputs():
					if !ok {
						t.Fatal("control stream closed")
					}
					if e, ok := item.ContextEvent(); ok && e.Kind == protocol.EventBackgroundAgentUpdate {
						p, err := protocol.DecodeBackgroundAgentUpdate(e)
						requireNoError(t, err)
						if a := p.Current; a != nil {
							target = a.Target
							if a.Phase == protocol.BackgroundAgentOffered && !handed {
								cmd, err := protocol.NewBackgroundAgentCommand("move", target)
								requireNoError(t, err)
								ack, err := control.ControlCommand(ctx, cmd)
								if err != nil || ack.Disposition() != protocol.CommandDispositionResolving {
									t.Fatal("not handed off", ack, err)
								}
								handed = true
							}
							settled = a.Phase == protocol.BackgroundAgentPending && p.Finished > target.Receipt
						}
					}
					if e, ok := item.TurnEvent(); ok {
						if e.Kind == protocol.EventTurnFailed {
							t.Fatalf("turn failed: %s", e.Payload)
						}
						if e.Kind == protocol.EventTurnCompleted {
							complete = true
						}
					}
					if complete && target.Receipt != 0 && !unblocked {
						if stop {
							cmd, err := protocol.NewStopBackgroundAgentCommand("stop", target)
							requireNoError(t, err)
							ack, err := control.ControlCommand(ctx, cmd)
							if err != nil || ack.Disposition() != protocol.CommandDispositionStopping {
								t.Fatal("not stopped", ack, err)
							}
						} else {
							close(release)
						}
						unblocked = true
					}
				}
			}
			if !unblocked || len(requests.snapshot()) != 3 {
				t.Fatal("unexpected child execution or wake")
			}
			appEffortIdle(t, h)
			id := h.identity.ThreadID
			path, err := h.service.repository.JournalPath(id)
			requireNoError(t, err)
			first := 3
			if !stop {
				compactForSwitch(t, ctx, h)
				first++
			}
			root := copyCompletionJournal(t, id, readAppTestFile(t, path))
			_, plan := loadToolLoopPlan(t, root, id)
			p, ok := plan.PendingReport()
			if !ok || len(plan.Tools) != 1 || p.Report.Description != "Trace settings" || stop && p.Report.Code != "subagent_cancelled" || !stop && p.Report.Code != "ok" {
				t.Fatal("missing settlement", p.Report.Code)
			}
			notice, err := h.transcriptQueries.NextAgentResult(ctx, id, 0, p.Source.Finished)
			requireNoError(t, err)
			// 展示端只应持有快照，对快照的修改不能污染原调用或下一次详情查询。
			if notice.Agent == nil || notice.Agent.Stats == nil {
				t.Fatal("missing settlement statistics")
			}
			notice.Agent.Stats.Millis = -1
			page, err := h.transcriptQueries.ListTranscript(ctx, protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: id, Agent: target.Invocation, Limit: 1})
			requireNoError(t, err)
			if len(page.Items) != 1 || page.Items[0].Cursor != notice.Cursor || page.Items[0].Agent.Stats.Millis < 0 || notice.Agent.Code != p.Report.Code || notice.Agent.Started != target.Started || notice.Agent.Receipt != target.Receipt || notice.Agent.Delivered != 0 {
				t.Fatal("invalid agent lookup", notice.Agent, target)
			}
			reopened := mustOpenChatResources(t, ctx, cfg, root, string(id), workspace)
			defer reopened.close(context.Background())
			mustStartTUIControlSession(t, ctx, reopened)
			compareFollowUpObservations(t, ctx, h, reopened)
			bodies := requests.snapshot()
			if len(bodies) != first+2 || !bytes.Equal(bodies[first], bodies[first+1]) || bytes.Count(bodies[first], []byte("Background agent report.")) != 1 || bytes.Contains(bodies[first], []byte("This receipt contains no result")) != stop || !bytes.Contains(bodies[first], []byte("Trace settings")) {
				t.Fatal("inconsistent report delivery")
			}
			delivered := readAppTestFile(t, path)
			afterRoot := copyCompletionJournal(t, id, delivered)
			_, after := loadToolLoopPlan(t, afterRoot, id)
			seq := after.Tools[0].Settlement.Delivered
			if _, waiting := after.PendingReport(); waiting || seq <= p.Source.Finished {
				t.Fatal("delivery was not installed")
			}
			body, err := h.transcriptQueries.ReadTranscriptBody(ctx, protocol.TranscriptBodyQuery{ThreadID: id, Cursor: notice.Cursor, Source: protocol.TranscriptResult, DetailSequence: seq, Limit: 4096})
			requireNoError(t, err)
			if body.Agent.Delivered != seq || !strings.Contains(body.Text, p.Report.Result) || !strings.Contains(body.Text, "Handoff receipt") {
				t.Fatal("missing inspection result")
			}
			restored := mustOpenChatResources(t, ctx, cfg, afterRoot, string(id), workspace)
			defer restored.close(context.Background())
			mustStartTUIControlSession(t, ctx, restored)
			compareFollowUpObservations(t, ctx, h, restored)
			bodies = requests.snapshot()
			if len(bodies) != first+4 || !bytes.Equal(bodies[first+2], bodies[first+3]) || bytes.Count(bodies[first+3], []byte("Background agent report.")) != 1 {
				t.Fatal("replayed delivery")
			}
			requireNoError(t, h.close(ctx))
			// 分别截在交接回执、正常退场及报告发布处。恢复不得另发请求。
			for _, cut := range []uint64{target.Receipt, p.Source.Finished - 1, seq} {
				writeJournalPrefix(t, path, delivered, cut)
				recovered := mustOpenChatResources(t, ctx, cfg, paths.sessionRoot, string(id), workspace)
				closeAppTestResources(t, recovered)
				_, replay := loadToolLoopPlan(t, paths.sessionRoot, id)
				_, pending := replay.PendingReport()
				result := replay.Tools[0].Settlement
				if pending != (cut != seq) || result == nil || result.Outcome.Code != p.Report.Code || len(requests.snapshot()) != first+4 {
					t.Fatalf("invalid independent recovery at %d: pending=%t, result=%+v", cut, pending, result)
				}
			}

		})
	}
}
