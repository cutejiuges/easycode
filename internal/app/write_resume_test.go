package app

import (
	"context"
	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWriteRecoveryPairsEveryTailWithoutReplayingFilesOrGrants(t *testing.T) {
	for _, scenario := range []struct {
		family domain.ProviderFamily
		add    bool
	}{{domain.ProviderOpenAI, false}, {domain.ProviderAnthropic, false}, {domain.ProviderOpenAI, true}} {
		family := scenario.family
		name := string(family)
		if scenario.add {
			name += "-add"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dataRoot := filepath.Join(t.TempDir(), "sessions")
			var mu sync.Mutex
			var requests [][]byte
			phase := 0
			recovering := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				requests = append(requests, body)
				sample := len(requests)
				currentPhase, currentRecovering := phase, recovering
				phase++
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				var calls []writeScenarioCall
				if currentPhase == 0 {
					if currentRecovering {
						calls = []writeScenarioCall{{"Write", `{"file_path":"new/a","content":"must-not-replay"}`}, {"Write", `{"file_path":"other/a","content":"must-ask-again"}`}}
					} else {
						if scenario.add {
							var stream strings.Builder
							writeStreamingPatchFixture(&stream, family, "create", func(int) bool { return true })
							io.WriteString(w, strings.ReplaceAll(stream.String(), "new.go", "new/a"))
							return
						}
						calls = []writeScenarioCall{{"Write", `{"file_path":"new/a","content":"original"}`}}
					}
				}
				serveWriteScenarioSample(w, family, sample, calls)
			}))
			defer server.Close()
			model := "gpt-test"
			if family == domain.ProviderAnthropic {
				model = "claude-test"
			}
			cfg := config.Config{Provider: config.Provider{Family: family, BaseURL: server.URL, APIKey: secret.New("resume-fixture"), Model: model}}
			resources := mustOpenChatResourcesWithHooks(t, context.Background(), cfg, dataPaths{sessionRoot: dataRoot}, "", false, root, chatResourceHooks{interactiveApprovals: true})
			control := mustStartTUIControlSession(t, context.Background(), resources)
			events, err := submitInteractiveFixture(t, control, context.Background(), "create")
			requireNoError(t, err)
			completed := false
			for event := range events {
				if event.Kind == protocol.EventToolApprovalRequested {
					p, err := protocol.DecodeToolApprovalRequested(event)
					requireNoError(t, err)
					decision := protocol.ApprovalAllowSession
					if scenario.add {
						decision = protocol.ApprovalAllowOnce
					}
					requireNoError(t, control.ResolveApproval(context.Background(), event.TurnID, p, decision, ""))
				}
				if event.Kind == protocol.EventTurnCompleted {
					completed = true
				}
				if event.Kind == protocol.EventTurnFailed {
					t.Fatal("seed turn failed")
				}
			}
			if !completed {
				t.Fatal("seed turn incomplete")
			}
			requireNoError(t, control.Shutdown(context.Background()))
			thread := resources.identity.ThreadID
			journalPath, err := resources.service.repository.JournalPath(thread)
			requireNoError(t, err)
			closeAppTestResources(t, resources)
			baseline := readAppTestFile(t, journalPath)
			loaded := loadHeadlessJournal(t, dataRoot, thread)
			for _, record := range loaded.Records {
				marker := ""
				switch record.EventKind {
				case session.EventToolCallReady:
					marker = "session interrupted before approval"
				case session.EventToolApprovalDecided:
					marker = "session interrupted before execution"
				case session.EventToolExecutionStarted:
					marker = "execution outcome is uncertain"
				case session.EventToolCallResult:
					marker = "Created new/a"
				default:
					continue
				}
				t.Run(string(record.EventKind), func(t *testing.T) {
					writeJournalPrefix(t, journalPath, baseline, record.Sequence)
					writeAppTestFile(t, filepath.Join(root, "new/a"), []byte("external-after-crash"), 0600)
					orphan := filepath.Join(root, ".easycode-write-orphan")
					writeAppTestFile(t, orphan, []byte("preserve"), 0600)
					mu.Lock()
					before := len(requests)
					phase = 0
					recovering = true
					mu.Unlock()
					resumed := mustOpenChatResources(t, context.Background(), cfg, dataRoot, string(thread), root)
					mu.Lock()
					after := len(requests)
					mu.Unlock()
					review, err := resumed.transcriptQueries.ListTurnChanges(t.Context(), protocol.TurnChangeQuery{ThreadID: thread, TurnID: record.TurnID})
					if err != nil || len(review.Items) != 1 || (review.FileOperations == 1) != (record.EventKind == session.EventToolCallResult) ||
						(review.Items[0].Call.Activity.Status == "outcome_uncertain") != (record.EventKind == session.EventToolExecutionStarted) {
						t.Fatal("unexpected recovery review", err, review)
					}
					if after != before {
						t.Fatal("resume called Provider")
					}
					content, err := os.ReadFile(filepath.Join(root, "new/a"))
					if err != nil || string(content) != "external-after-crash" {
						t.Fatal("resume replayed Write", err)
					}
					if content, err := os.ReadFile(orphan); err != nil || string(content) != "preserve" {
						t.Fatal("resume scanned/cleaned orphan", err)
					}
					submitAppTurn(t, resumed, "try writes after recovery")
					closeAppTestResources(t, resumed)
					mu.Lock()
					first := string(requests[before])
					last := string(requests[len(requests)-1])
					mu.Unlock()
					if !strings.Contains(first, marker) || scenario.add && !strings.Contains(first, "custom_tool_call_output") {
						t.Fatal("missing paired recovery output", marker)
					}
					if !strings.Contains(last, "write_requires_full_read") || !strings.Contains(last, "approval_required") {
						t.Fatal("resume restored Read observation or session grant", last)
					}
					if _, err := os.Stat(filepath.Join(root, "other")); !os.IsNotExist(err) {
						t.Fatal("resume grant created new directory")
					}
				})
			}
		})
	}
}
