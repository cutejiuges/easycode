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
			workspace := t.TempDir()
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
			ordinary, err := repo.JournalPath(receipt.Child)
			requireNoError(t, err)
			rel, err := filepath.Rel(paths.sessionRoot, ordinary)
			requireNoError(t, err)
			childPath := filepath.Join(paths.sessionRoot, "subagents", rel)
			baseline, private := readAppTestFile(t, parent), readAppTestFile(t, childPath)
			resume := func() {
				t.Helper()
				resumed := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
				closeAppTestResources(t, resumed)
			}
			checkpoints := toolCrashCheckpoints(t, paths.sessionRoot, id)
			if family == domain.ProviderOpenAI {
				started, err := session.DecodeToolExecutionStartedPayload(loaded.Records[checkpoints[1].sequence-1])
				requireNoError(t, err)
				writeJournalPrefix(t, parent, baseline, checkpoints[1].sequence)
				torn := append(readAppTestFile(t, parent), '{')
				writeAppTestFile(t, parent, torn, 0600)
				refuse := func(code fault.Code) {
					t.Helper()
					host, err := openChatResourcesWithHooks(ctx, ctx, headless.ModeInteractive, &cfg, paths, string(id), false, workspace, chatResourceHooks{})
					if host != nil || err == nil || fault.Project(err).Code != code || !bytes.Equal(torn, readAppTestFile(t, parent)) {
						t.Fatalf("unsafe repair: %v", err)
					}
				}
				holder := mustOpenSessionService(t, paths.sessionRoot)
				child, err := holder.repository.OpenAgent(ctx, *started.Agent)
				requireNoError(t, err)
				refuse(fault.CodeSessionBusy)
				requireNoError(t, child.Close())
				requireNoError(t, holder.close())
				writeAppTestFile(t, childPath, nil, 0600)
				refuse(fault.CodeSessionCorruption)
				if len(readAppTestFile(t, childPath)) != 0 {
					t.Fatal("recreated empty child")
				}
				writeAppTestFile(t, childPath, private, 0600)
				resume()
				writeAppTestFile(t, parent, baseline, 0600)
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

// 相同任务在不同调用处独立结算。越权、无终答和第五次拒绝都不可触发额外执行。
func TestAgentOrderedLimits(t *testing.T) {
	ctx := t.Context()
	workspace := t.TempDir()
	var requests requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i, _ := requests.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		a := writeScenarioCall{"run_agent", `{"description":"Review scope","subagent_type":"Review","prompt":"Review the given files"}`}
		var calls []writeScenarioCall
		switch i {
		case 0:
			calls = []writeScenarioCall{a, a, a, a, a}
		case 1:
			calls = []writeScenarioCall{a}
		case 2:
			calls = []writeScenarioCall{{"Write", `{"file_path":"unexpected","content":"private"}`}}
		case 3, 4:
			var buf bytes.Buffer
			writeOpenAIAppTurn(&buf, i+1)
			phase := "commentary"
			if i == 4 {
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
		if c.Result.Code() != want[i] || (c.Admission.Sequence() != 0) != (i < 4) || i > 0 && c.Admission.Sequence() != 0 && c.Admission.Sequence() <= plan.Tools[i-1].ResultSequence {
			t.Fatalf("call %d: %s", i, c.Result.Code())
		}
	}
	if _, err := os.Stat(filepath.Join(workspace, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("child gained write access")
	}
}

// 阻塞在响应首事件之前，确认取消经过私有连接，等待父结果和关闭后才能重开两份日志。
func TestInterruptForegroundAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	ready, closed := make(chan struct{}), make(chan struct{})
	var recorder requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := recorder.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 0 {
			serveWriteScenarioSample(w, domain.ProviderOpenAI, 1, []writeScenarioCall{
				{"Read", `{"file_path":"before.txt"}`},
				{"run_agent", `{"description":"Trace","subagent_type":"Explore","prompt":"Inspect the project"}`},
				{"Read", `{"file_path":"after.txt"}`},
			})
			return
		}
		if n == 1 {
			w.(http.Flusher).Flush()
			close(ready)
			select {
			case <-r.Context().Done():
				close(closed)
			case <-ctx.Done():
			}
			return
		}
		t.Error("parent restarted after interrupt")
	}))
	defer server.Close()
	workspace := t.TempDir()
	paths := dataPaths{sessionRoot: filepath.Join(t.TempDir(), "sessions")}
	cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "gpt-test", BaseURL: server.URL, APIKey: secret.New("agent-fixture")}}, false)
	writeAppTestFile(t, filepath.Join(workspace, "before.txt"), []byte("first result"), 0600)
	host := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, "", false, workspace, chatResourceHooks{})
	requireNoError(t, host.session.Start(ctx))
	events, err := host.session.Submit(ctx, "Delegate")
	requireNoError(t, err)
	select {
	case <-ready:
		host.session.Interrupt()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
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
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("child stream still open")
	}
	id := host.identity.ThreadID
	loaded, plan := loadToolLoopPlan(t, paths.sessionRoot, id)
	if !terminal || len(plan.Tools) != 3 || plan.Tools[0].Result.Code() != "ok" ||
		plan.Tools[1].Result.Code() != "subagent_cancelled" || plan.Tools[1].Result.AgentResult().Receipt == nil ||
		plan.Tools[2].Admission.Sequence() != 0 || plan.Tools[2].Result.Code() != "cancelled" {
		t.Fatalf("cancel not confirmed progress=%t terminal=%t calls=%d", progress, terminal, len(plan.Tools))
	}
	path, err := host.service.repository.JournalPath(id)
	requireNoError(t, err)
	writeJournalPrefix(t, path, readAppTestFile(t, path), plan.Tools[1].Admission.Sequence())
	resumed := mustOpenChatResourcesWithHooks(t, ctx, cfg, paths, string(id), false, workspace, chatResourceHooks{})
	closeAppTestResources(t, resumed)
	after, restored := loadToolLoopPlan(t, paths.sessionRoot, id)
	if len(after.Records) != len(loaded.Records) || len(restored.Tools) != 3 || !reflect.DeepEqual(restored.Tools[0].Result, plan.Tools[0].Result) ||
		!reflect.DeepEqual(restored.Tools[1].Result, plan.Tools[1].Result) ||
		restored.Tools[2].Result.Code() != "session_interrupted_before_execution" || len(recorder.snapshot()) != 2 {
		t.Fatal("cancelled proof was not restored locally")
	}
}
