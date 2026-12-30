package app

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
)

func TestAutomaticCompactionRealProvidersAndResume(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		scenarios := []string{"accepted", "provider_rejected", "headless_match", "headless_over_budget"}
		if family == domain.ProviderAnthropic {
			scenarios = append(scenarios, "plan")
		}
		for _, scenario := range scenarios {
			name := string(family) + "/" + scenario
			t.Run(name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				accepted := scenario == "accepted" || scenario == "plan"
				overBudget := scenario == "headless_over_budget"
				headless := scenario == "headless_match" || overBudget
				var recorder requestRecorder
				noTools := []byte(`"tool_choice":"none"`)
				if family == domain.ProviderAnthropic {
					noTools = []byte(`"tool_choice":{"type":"none"}`)
				}
				var summaries atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					index, body := recorder.record(t, r)
					n := index + 1
					isSummary := bytes.Contains(body, noTools)
					if isSummary {
						summaries.Add(1)
						if n == 2 && bytes.Contains(body, []byte("new-exact-correction")) {
							t.Error("pending input entered summary")
						}
						if !bytes.Contains(body, []byte("latest-prior-correction")) {
							t.Error("prior correction omitted")
						}
						if n == 2 && !bytes.Contains(body, []byte(preCompactFixtureFocus)) {
							t.Error("automatic summary lost approved focus")
						}
						if scenario == "provider_rejected" {
							http.Error(w, "private-error-body", http.StatusRequestEntityTooLarge)
							return
						}
						writeCompactionSample(w, family, reasoningFixtureStream(family, n, false))
					} else {
						writeCompactionSample(w, family, compactionTextSample(family, n))
					}
				}))
				defer server.Close()
				// 十工具目录增加了摘要请求开销；窗口须覆盖输入和 4096 输出预留，旧历史仍超过软阈值。
				budget, _ := contextplan.NewBudget(22000, 0, 0)
				cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: "claude-test", BaseURL: server.URL, APIKey: secret.New("private-test-key")}, ContextBudget: budget}, false)
				root, workspace := filepath.Join(t.TempDir(), "sessions"), t.TempDir()
				runner := &compactionFixtureRunner{t: t, automatic: true, post: accepted}
				hooks := compactionFixtureHooks(t, runner, "auto")
				hooks.interactiveApprovals = !headless
				resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, "", false, workspace, hooks)
				first := "latest-prior-correction " + strings.Repeat("historical work ", 3500)
				inputs := []string{first, "new-exact-correction\n  keep this indentation  "}
				if overBudget {
					submitAppTurn(t, resources, first)
					events, err := resources.session.Submit(ctx, inputs[1]+strings.Repeat("oversized correction ", 8000))
					requireNoError(t, err)
					var rejected bool
					for event := range events {
						if event.Kind == protocol.EventTurnFailed {
							rejected = bytes.Contains(event.Payload, []byte(`"context_limit_exceeded"`))
						}
					}
					requireNoError(t, resources.close(ctx))
					if !rejected || len(recorder.snapshot()) != 1 || runner.runs != 0 {
						t.Fatal("over-budget fallback reached provider or hook runner")
					}
					return
				}
				if !headless {
					requireNoError(t, resources.session.StartInteractive(ctx))
				}
				if scenario == "plan" {
					setAppWorkMode(t, ctx, resources, domain.WorkModePlan, "plan")
				}
				for _, input := range inputs {
					if headless {
						submitAppTurn(t, resources, input)
					} else {
						submitCheckedAutoTurn(t, ctx, resources, input, scenario == "provider_rejected")
					}
				}
				thread := resources.identity.ThreadID
				closeAppTestResources(t, resources)
				captured := recorder.snapshot()
				count, summaryCount := len(captured), int(summaries.Load())
				wantSummary, wantPost := 0, 0
				switch {
				case accepted:
					wantSummary, wantPost = 1, 1
				case !headless:
					wantSummary = 1
				}
				if count != 2+wantSummary || summaryCount != wantSummary || runner.runs != wantSummary+wantPost || runner.postRuns != wantPost {
					t.Fatalf("requests=%d summaries=%d checks=%d", count, summaryCount, runner.runs)
				}
				if wantSummary == 1 {
					assertExecutionInstructions(t, family, captured[1], "")
				}
				next := captured[count-1]
				if scenario != "plan" {
					assertExecutionInstructions(t, family, next, contextplan.WorkModeInstructions(domain.WorkModeDefault))
				}
				if bytes.Count(next, []byte("new-exact-correction\\n  keep this indentation  ")) != 1 || bytes.Contains(next, []byte(preCompactFixtureFocus)) {
					t.Fatal("input text lost")
				}
				if accepted && (bytes.Contains(next, []byte("historical work")) || !bytes.Contains(next, []byte("Continue the existing task directly"))) {
					t.Fatal("active window was not replaced")
				}
				if !accepted && !bytes.Contains(next, []byte("historical work")) {
					t.Fatal("failure replaced old window")
				}
				if scenario == "plan" {
					path, err := resources.service.repository.JournalPath(thread)
					requireNoError(t, err)
					if bytes.Count(readSwitchJournal(t, path), []byte(`"event_kind":"compaction_completed"`)) != 1 {
						t.Fatal("expected one committed summary")
					}
					for i, body := range captured {
						var wire struct {
							System string     `json:"system"`
							Tools  []struct{} `json:"tools"`
						}
						requireNoError(t, codec.Unmarshal(body, &wire))
						if i == 1 && (len(wire.Tools) != 11 || !bytes.Contains(body, noTools)) ||
							i != 1 && (len(wire.Tools) != 7 || domain.ContentFingerprint([]byte(wire.System)) != "1f12ca556656133166a2f1fc8e7352eb166d286c6e704f0a61491a411f3995e1") {
							t.Fatal("automatic compaction changed the captured sampling policy", i)
						}
					}
				}
				resumed := mustOpenChatResources(t, context.Background(), cfg, root, string(thread), workspace)
				submitAppTurn(t, resumed, "after-resume")
				closeAppTestResources(t, resumed)
			})
		}
	}
}

func submitCheckedAutoTurn(t *testing.T, ctx context.Context, resources *chatResources, input string, allowRejection bool) {
	t.Helper()
	if result, err := appendInteractiveText(ctx, resources.session, input); err != nil || result.Status() != protocol.CommandStatusAccepted {
		t.Fatalf("turn admission: %v", err)
	}
	for {
		select {
		case item, open := <-resources.session.Outputs():
			if !open {
				t.Fatal("closed before turn terminal")
			}
			event, compact := item.ContextEvent()
			if !compact {
				event, _ = item.TurnEvent()
			}
			switch event.Kind {
			case protocol.EventHookTrustRequested:
				request, err := protocol.DecodeHookTrustRequested(event)
				if err != nil || !event.TurnID.Valid() || compact && !event.CompactionID.Valid() {
					t.Fatalf("automatic review lost scope: %v", err)
				}
				requireNoError(t, resources.session.ResolveHookTrust(ctx, event.TurnID, request, protocol.HookTrustSession))
			case protocol.EventCompactionFailed:
				if !allowRejection {
					t.Fatal("unexpected automatic compaction failure")
				}
			case protocol.EventTurnFailed:
				t.Fatal("automatic compaction turn failed")
			case protocol.EventTurnCompleted:
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
