//go:build darwin || (linux && (amd64 || arm64) && linux_sandbox)

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
	"easycode/internal/tool"
	"easycode/internal/tui"
	tea "github.com/charmbracelet/bubbletea"
)

func TestReadPatchExecApprovedLoopForBothProviders(t *testing.T) {
	const command = `test "$(cat main.go)" = new && env > command-environment && printf verified > exec-marker && printf checks-passed`
	for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AUTHORIZATION", "COOKIE", "HTTPS_PROXY", "ALL_PROXY", "EASYCODE_INTERNAL_SESSION", "BASH_ENV", "DYLD_INSERT_LIBRARIES"} {
		t.Setenv(name, "command-private-secret")
	}
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			workspace := t.TempDir()
			for name, content := range map[string]string{"README.md": "run local checks\n", "main.go": "old\n"} {
				writeAppTestFile(t, filepath.Join(workspace, name), []byte(content), 0600)
			}
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				requestIndex, _ := recorder.record(t, request)
				sample := requestIndex + 1
				writer.Header().Set("Content-Type", "text/event-stream")
				switch sample {
				case 1:
					writeMarkdownReadSample(writer, family)
				case 2:
					writeStreamingPatchFixture(writer, family, "", func(int) bool { return true })
				case 3:
					writeExecCommandSample(writer, family, command, 1000)
				default:
					if family == domain.ProviderOpenAI {
						writeOpenAIAppTurn(writer, sample)
					} else {
						writeAnthropicAppTurn(writer, sample)
					}
				}
			}))
			defer server.Close()
			root := filepath.Join(t.TempDir(), "sessions")
			model := "gpt-test"
			if family == domain.ProviderAnthropic {
				model = "claude-test"
			}
			resources := mustOpenChatResourcesWithHooks(t, context.Background(), cacheFixtureConfig(t, config.Config{Provider: config.Provider{
				Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("exec-private-key"),
			}}, false), dataPaths{sessionRoot: root}, "", false, workspace, chatResourceHooks{interactiveApprovals: true})
			defer resources.close(context.Background())
			control := mustStartTUIControlSession(t, context.Background(), resources)
			defer control.Shutdown(context.Background())
			events, err := submitInteractiveFixture(t, control, context.Background(), "Read, edit, run checks, and summarize")
			requireNoError(t, err)
			var approvals []string
			var commandStarted, commandTerminal, completed int
			var completedUsage domain.SampleUsage
			var ui tea.Model = tui.NewModel(resources.startOperations(context.Background()), "test", control).WithTranscriptQueries(resources.identity.ThreadID, resources.transcriptQueries)
			ui, _ = ui.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			for event := range events {
				var render tea.Cmd
				ui, render = ui.Update(tui.RuntimeEventMsg{Event: event})
				if event.Kind == protocol.EventTranscriptCommitted && render != nil {
					ui, _ = ui.Update(render())
				}
				switch event.Kind {
				case protocol.EventToolApprovalRequested:
					payload, err := protocol.DecodeToolApprovalRequested(event)
					requireNoError(t, err)
					approvals = append(approvals, payload.Capability)
					requireNoError(t, control.ResolveApproval(context.Background(), event.TurnID, payload, protocol.ApprovalAllowOnce, ""))
				case protocol.EventToolStarted:
					payload, err := protocol.DecodeToolActivity(event)
					requireNoError(t, err)
					if payload.Tool == protocol.ToolShell {
						commandStarted++
					}
				case protocol.EventToolTerminal:
					payload, err := protocol.DecodeToolActivity(event)
					requireNoError(t, err)
					if payload.Tool != protocol.ToolShell {
						continue
					}
					commandTerminal++
					if err != nil || payload.Status != "success" || !payload.ExitKnown || payload.ExitCode != 0 {
						t.Fatalf("command terminal = %#v %v", payload, err)
					}
				case protocol.EventTurnCompleted:
					completed++
					payload, err := protocol.DecodeTurnCompleted(event)
					requireNoError(t, err)
					completedUsage, err = payload.Usage.Domain()
					requireNoError(t, err)
				case protocol.EventTurnFailed:
					t.Fatalf("turn failed: %s", event.Payload)
				}
			}
			if strings.Join(approvals, ",") != "fs.patch,process.exec" || commandStarted != 1 || commandTerminal != 1 || completed != 1 {
				t.Fatalf("approval/lifecycle = %v %d/%d/%d", approvals, commandStarted, commandTerminal, completed)
			}
			if strings.Contains(ui.View(), "Status:") || !strings.Contains(ui.View(), "answer-4") || !strings.Contains(ui.View(), "Shell(") {
				t.Fatalf("final TUI lost completed command: %s", ui.View())
			}
			view := ui.View()
			before, read, after := strings.Index(view, "Inspect inputs"), strings.Index(view, "Read 1 file"), strings.Index(view, "Inputs reviewed")
			if before < 0 || read <= before || after <= read || strings.Count(view, "Inputs reviewed") != 1 {
				t.Fatalf("interleaved Markdown projection: %s", view)
			}
			var query tea.Cmd
			ui, query = ui.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
			if query != nil {
				ui, _ = ui.Update(query())
			}
			page, err := resources.transcriptQueries.ListTranscript(context.Background(), protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: resources.identity.ThreadID, Limit: 50})
			requireNoError(t, err)
			for _, item := range page.Items {
				if item.Activity.Tool == protocol.ToolShell {
					break
				}
				ui, _ = ui.Update(tea.KeyMsg{Type: tea.KeyDown})
			}
			ui, query = ui.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if query != nil {
				ui, _ = ui.Update(query())
			}
			if !strings.Contains(ui.View(), "checks-passed") {
				t.Fatal("TUI details lost frozen result")
			}
			ui, query = ui.Update(tea.KeyMsg{Type: tea.KeyLeft})
			if query != nil {
				ui, _ = ui.Update(query())
			}
			if !strings.Contains(ui.View(), "command-environment") {
				t.Fatal("TUI details lost full command")
			}
			requireNoError(t, control.Shutdown(context.Background()))
			if resources.operations.RunOperation(func(context.Context, context.CancelFunc) { t.Error("new operation after control shutdown") }) == nil {
				t.Fatal("closed session still active")
			}
			closeAppTestResources(t, resources)
			for name, want := range map[string]string{"main.go": "new\n", "exec-marker": "verified"} {
				got, err := os.ReadFile(filepath.Join(workspace, name))
				if err != nil || string(got) != want {
					t.Fatalf("%s = %q %v", name, got, err)
				}
			}
			captured := recorder.snapshot()
			if len(captured) != 4 {
				t.Fatalf("requests = %d", len(captured))
			}
			var toolsBaseline []byte
			for _, body := range captured {
				var request struct {
					Tools json.RawMessage `json:"tools"`
				}
				requireNoError(t, json.Unmarshal(body, &request))
				if toolsBaseline == nil {
					toolsBaseline = bytes.Clone(request.Tools)
				}
				if !bytes.Equal(toolsBaseline, request.Tools) || bytes.Contains(request.Tools, []byte(command)) || bytes.Contains(request.Tools, []byte(workspace)) {
					t.Fatal("command state invalidated stable tool catalog")
				}
				var facades []json.RawMessage
				if err := json.Unmarshal(request.Tools, &facades); err != nil || len(facades) != 11 {
					t.Fatal("request catalog lost a real capability")
				}
			}
			last := string(captured[3])
			for _, required := range []string{"call-exec", "Exec outcome: success (ok)", "new"} {
				if !strings.Contains(last, required) {
					t.Fatalf("continuation lost %q", required)
				}
			}
			if strings.Contains(last, workspace) || strings.Contains(last, "exec-private-key") {
				t.Fatal("continuation leaked host data")
			}
			loaded, plan := loadToolLoopPlan(t, root, resources.identity.ThreadID)
			var ready, started, results, decisions int
			for _, record := range loaded.Records {
				switch record.EventKind {
				case session.EventToolCallReady:
					ready++
				case session.EventToolExecutionStarted:
					started++
				case session.EventToolCallResult:
					results++
				case session.EventToolApprovalDecided:
					decisions++
				}
			}
			if ready != 3 || started != 3 || results != 3 || decisions != 2 || plan.TurnRecovery() != nil || len(plan.NativeCommits) != 8 || len(plan.SampleUsages) != 4 {
				t.Fatalf("ledger counts = %d/%d/%d/%d, commits=%d usage=%d", ready, started, results, decisions, len(plan.NativeCommits), len(plan.SampleUsages))
			}
			var usages []domain.SampleUsage
			for _, usage := range plan.SampleUsages {
				usages = append(usages, usage.Usage)
			}
			aggregate, err := domain.AggregateSampleUsage(usages)
			if err != nil || aggregate != completedUsage {
				t.Fatal("turn usage diverged from durable samples")
			}
			assertExecLoopNativeOrder(t, plan, family)
			repository, err := session.OpenOrCreateRepository(root)
			requireNoError(t, err)
			journalPath, err := repository.JournalPath(resources.identity.ThreadID)
			requireNoError(t, err)
			requireNoError(t, repository.Close())
			baseline := readAppTestFile(t, journalPath)
			environment := readAppTestFile(t, filepath.Join(workspace, "command-environment"))
			for _, content := range [][]byte{environment, baseline, []byte(ui.View()), bytes.Join(captured, nil)} {
				if bytes.Contains(content, []byte("command-private-secret")) || bytes.Contains(content, []byte("exec-private-key")) {
					t.Fatal("secret escaped environment boundary")
				}
			}
			var execID tool.InvocationID
			var frozen string
			var checkpoints []session.Record
			for _, record := range loaded.Records {
				if record.EventKind == session.EventToolCallReady {
					payload, err := session.DecodeToolCallReadyPayload(record)
					requireNoError(t, err)
					if payload.Capability == tool.CapabilityExec {
						execID = payload.InvocationID
						checkpoints = append(checkpoints, record)
					}
				} else if execID != "" {
					switch record.EventKind {
					case session.EventToolApprovalDecided, session.EventToolExecutionStarted:
						checkpoints = append(checkpoints, record)
					case session.EventToolCallResult:
						payload, err := session.DecodeToolCallResultPayload(record)
						requireNoError(t, err)
						frozen = payload.Preview
						checkpoints = append(checkpoints, record)
					}
				}
			}
			if len(checkpoints) != 4 {
				t.Fatalf("Exec checkpoints = %d", len(checkpoints))
			}
			for _, checkpoint := range checkpoints {
				t.Run("recover-"+string(checkpoint.EventKind), func(t *testing.T) {
					writeJournalPrefix(t, journalPath, baseline, checkpoint.Sequence)
					writeAppTestFile(t, filepath.Join(workspace, "exec-marker"), []byte("must-not-rerun"), 0600)
					resumed := mustOpenChatResources(t, context.Background(), cacheFixtureConfig(t, config.Config{Provider: config.Provider{
						Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("exec-private-key"),
					}}, false), root, string(resources.identity.ThreadID), workspace)
					closeAppTestResources(t, resumed)
					count := len(recorder.snapshot())
					marker, err := os.ReadFile(filepath.Join(workspace, "exec-marker"))
					if err != nil || string(marker) != "must-not-rerun" || count != 4 {
						t.Fatal("recovery repeated process or Provider side effects")
					}
					recovered, recoveryPlan := loadToolLoopPlan(t, root, resources.identity.ThreadID)
					if recoveryPlan.TurnRecovery() != nil {
						t.Fatal("recovery did not seal interrupted turn")
					}
					var found bool
					for _, record := range recovered.Records {
						if record.EventKind != session.EventToolCallResult {
							continue
						}
						payload, err := session.DecodeToolCallResultPayload(record)
						requireNoError(t, err)
						if payload.InvocationID != execID {
							continue
						}
						found = true
						if checkpoint.EventKind == session.EventToolExecutionStarted && payload.Status != tool.ResultOutcomeUncertain {
							t.Fatal("started command was not marked uncertain")
						}
						if checkpoint.EventKind == session.EventToolCallResult && payload.Preview != frozen {
							t.Fatal("durable command preview changed on recovery")
						}
					}
					if !found {
						t.Fatal("missing compensated command result")
					}
					sealed := readAppTestFile(t, journalPath)
					lines := bytes.SplitAfter(baseline, []byte("\n"))
					if !bytes.HasPrefix(sealed, bytes.Join(lines[:checkpoint.Sequence], nil)) {
						t.Fatal("recovery rewrote committed journal bytes")
					}
				})
			}
		})
	}
}

// 同一采样依次提交正文、读取调用和正文，验证两种原生结构的投影顺序。
func writeMarkdownReadSample(w io.Writer, family domain.ProviderFamily) {
	text := func(index int, value string) {
		if family == domain.ProviderOpenAI {
			fmt.Fprintf(w, "data: {\"type\":\"response.output_text.delta\",\"output_index\":%d,\"delta\":%q}\n\n", index, value)
			fmt.Fprintf(w, "data: {\"type\":\"response.output_item.done\",\"output_index\":%d,\"item\":{\"type\":\"message\",\"id\":\"msg-read-%d\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":%q}]}}\n\n", index, index, value)
		} else {
			fmt.Fprintf(w, "data: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\ndata: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", index, index, value, index)
		}
	}
	if family == domain.ProviderOpenAI {
		io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-tool\"}}\n\n")
		text(0, "# Inspect inputs")
		writeOpenAIFunctionCall(w, 1, "fc-1", "call-1", "Read", `{"file_path":"README.md"}`)
		text(2, "**Inputs reviewed**")
		io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-tool\"}}\n\n")
	} else {
		io.WriteString(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-tool\",\"model\":\"claude-test\"}}\n\n")
		text(0, "# Inspect inputs")
		writeAnthropicToolUse(w, 1, "toolu-1", "Read", `{"file_path":"README.md"}`)
		text(2, "**Inputs reviewed**")
		io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	}
}

// 用工作区管道固定退出顺序，只有模型完成后才放行或定向停止。
func TestBackgroundExecPairAndRecover(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
			defer cancel()
			workspace, root := t.TempDir(), filepath.Join(t.TempDir(), "sessions")
			requireNoError(t, os.Chmod(workspace, 0700))
			gate := filepath.Join(workspace, "release")
			requireNoError(t, unix.Mkfifo(gate, 0600))
			f, err := os.OpenFile(gate, os.O_RDWR, 0)
			requireNoError(t, err)
			defer f.Close()
			var recorder requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i, _ := recorder.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				if i == 0 {
					writeExecCommandSample(w, family, "printf x >> starts; read line < release; printf 末块; printf warning >&2; exit 3", 12000)
				} else if family == domain.ProviderOpenAI {
					writeOpenAIAppTurn(w, i+1)
				} else {
					writeAnthropicAppTurn(w, i+1)
				}
			}))
			defer server.Close()
			model := "gpt-test"
			if family == domain.ProviderAnthropic {
				model = "claude-test"
			}
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("exec-test-key")}}, false)
			res := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, "", false, workspace, chatResourceHooks{interactiveApprovals: true})
			defer res.close(context.Background())
			control := mustStartTUIControlSession(t, ctx, res)
			send := func(c protocol.Command, err error) {
				requireNoError(t, err)
				reply, err := control.ControlCommand(ctx, c)
				requireNoError(t, err)
				if reply.Status() != protocol.CommandStatusAccepted {
					t.Fatalf("control rejected: %s", c.Kind())
				}
			}
			send(protocol.NewWatchCommandsCommand("watch"))
			_, err = appendInteractiveText(ctx, control, "run it")
			requireNoError(t, err)
			var target protocol.ShellTarget
			var approvals, receipts int
			var finished uint64
			continued := false
			for finished == 0 {
				select {
				case <-ctx.Done():
					t.Fatalf("no completion: approvals=%d offered=%t receipts=%d continued=%t", approvals, target.Started != 0, receipts, continued)
				case item, ok := <-control.Outputs():
					if !ok {
						t.Fatal("closed before settlement")
					}
					if e, ok := item.ContextEvent(); ok && e.Kind == protocol.EventCommandUpdate {
						p, err := protocol.DecodeCommandUpdate(e)
						requireNoError(t, err)
						if a := p.Current; a != nil && a.Phase == protocol.ShellOffered && target.Started == 0 {
							target = a.Target
							send(protocol.NewBackgroundExecCommand("move", target))
						}
						finished = p.Finished
					}
					e, ok := item.TurnEvent()
					if !ok {
						continue
					}
					switch e.Kind {
					case protocol.EventToolApprovalRequested:
						a, err := protocol.DecodeToolApprovalRequested(e)
						requireNoError(t, err)
						approvals++
						requireNoError(t, control.ResolveApproval(ctx, e.TurnID, a, protocol.ApprovalAllowOnce, ""))
					case protocol.EventToolTerminal:
						p, err := protocol.DecodeToolTerminal(e)
						requireNoError(t, err)
						if p.Status != "backgrounded" || p.ResultPreview != tool.BackgroundReceipt {
							t.Fatalf("unexpected terminal: %s/%s", p.Status, p.Code)
						}
						receipts++
					case protocol.EventTurnFailed:
						t.Fatalf("turn failed: %s", e.Payload)
					case protocol.EventTurnCompleted:
						continued = true
						page, err := res.transcriptQueries.ListCommands(ctx, protocol.CommandQuery{ThreadID: res.identity.ThreadID, Active: target.Invocation})
						requireNoError(t, err)
						if len(page.Rows) != 1 || page.Rows[0].Command == "" || page.Rows[0].Call.CommandSequence != 0 {
							t.Fatal("missing active command")
						}
						if family == domain.ProviderOpenAI {
							_, err = f.WriteString("done\n")
							requireNoError(t, err)
						} else {
							send(protocol.NewStopBackgroundExecCommand("stop", target))
						}
					}
				}
			}
			thread := res.identity.ThreadID
			page, err := res.transcriptQueries.ListCommands(ctx, protocol.CommandQuery{ThreadID: thread, Through: finished})
			requireNoError(t, err)
			if !continued || approvals != 1 || receipts != 1 || len(page.Notices) != 1 || page.Notices[0].Call.CommandSequence != finished {
				t.Fatal("lost or duplicated command")
			}
			closeAppTestResources(t, res)
			_, plan := loadToolLoopPlan(t, root, thread)
			if len(plan.Tools) != 1 || plan.Tools[0].Finished == nil || plan.PendingCommand().Receipt != 0 {
				t.Fatal("missing settled command")
			}
			entry := plan.Tools[0]
			actual := entry.LocalResult()
			if family == domain.ProviderOpenAI {
				if code, ok := actual.ExecMetadata().ExitCode(); !ok || code != 3 || !strings.Contains(actual.Preview().Text(), "末块") || !strings.Contains(actual.Preview().Text(), "warning") {
					t.Fatal("lost final output")
				}
			} else if actual.Status() != tool.ResultCancelled {
				t.Fatalf("expected cancellation, got %s", actual.Code())
			}
			repository, err := session.OpenOrCreateRepository(root)
			requireNoError(t, err)
			journal, err := repository.JournalPath(thread)
			requireNoError(t, err)
			requireNoError(t, repository.Close())
			baseline := readAppTestFile(t, journal)
			for _, cut := range []uint64{entry.ResultSequence, finished - 1} {
				writeJournalPrefix(t, journal, baseline, cut)
				for range 2 {
					resumed := mustOpenChatResources(t, ctx, cfg, root, string(thread), workspace)
					closeAppTestResources(t, resumed)
				}
				_, restored := loadToolLoopPlan(t, root, thread)
				if restored.PendingCommand().Receipt != 0 || restored.Tools[0].LocalResult().Code() != "background_interrupted" || restored.Tools[0].Result.Preview().Text() != tool.BackgroundReceipt {
					t.Fatal("incorrect recovery")
				}
			}
			requests := recorder.snapshot()
			if len(requests) != 2 || bytes.Count(requests[1], []byte(tool.BackgroundReceipt)) != 1 || string(readAppTestFile(t, filepath.Join(workspace, "starts"))) != "x" {
				t.Fatal("duplicated model output or process")
			}
		})
	}
}
