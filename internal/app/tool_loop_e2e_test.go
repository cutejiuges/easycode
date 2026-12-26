package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
)

func TestInteractivePatchDenyFeedbackAndConflictForBothProviders(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		for _, scenario := range []string{"deny feedback", "conflict", "lost terminal"} {
			if scenario == "lost terminal" && family != domain.ProviderAnthropic {
				continue
			}
			t.Run(string(family)+"/"+scenario, func(t *testing.T) {
				workspace := t.TempDir()
				path := filepath.Join(workspace, "main.go")
				writeAppTestFile(t, path, []byte("old\n"), 0o600)
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				steps := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
				var recorder requestRecorder
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					n, _ := recorder.record(t, r)
					w.Header().Set("Content-Type", "text/event-stream")
					if n != 0 {
						if family == domain.ProviderOpenAI {
							writeOpenAIAppTurn(w, n+1)
						} else {
							writeAnthropicAppTurn(w, n+1)
						}
						return
					}
					// 两处都只等宿主真正接收快照，不以服务端已写出或等待时长代替。
					writeStreamingPatchFixture(w, family, scenario, func(step int) bool {
						w.(http.Flusher).Flush()
						wait, stop := context.WithTimeout(r.Context(), 5*time.Second)
						defer stop()
						select {
						case <-steps[step]:
							return true
						case <-ctx.Done():
						case <-wait.Done():
						}
						return false
					})
				}))
				defer server.Close()
				defer cancel()
				resources := mustOpenChatResourcesWithHooks(t, ctx, config.Config{Provider: config.Provider{
					Family: family, BaseURL: server.URL, APIKey: secret.New("patch-scenario-secret"), Model: "fixture-model",
				}}, dataPaths{sessionRoot: filepath.Join(t.TempDir(), "sessions")}, "", false, workspace,
					chatResourceHooks{interactiveApprovals: true})
				defer closeAppTestResources(t, resources)
				control := mustStartTUIControlSession(t, ctx, resources)
				admission, err := appendInteractiveText(ctx, control, "Update main.go")
				requireNoError(t, err)
				want := []string{"new"}
				if scenario == "deny feedback" {
					want = append(want, "later")
				}
				partial, collected, approvals, committed := false, 0, 0, false
			events:
				for {
					var item protocol.ControlItem
					select {
					case <-ctx.Done():
						t.Fatal("patch stream did not advance")
					case next, ok := <-control.Outputs():
						if !ok {
							t.Fatal("control stream closed before terminal")
						}
						item = next
					}
					event, ok := item.TurnEvent()
					if !ok {
						continue
					}
					if item.RequestID() != admission.RequestID() {
						t.Fatal("turn changed request")
					}
					switch event.Kind {
					case protocol.EventPatchDraftUpdated:
						p, err := protocol.DecodePatchDraftUpdated(event)
						if err != nil || committed || p.SampleIndex != 0 || collected >= len(want) || int(p.DraftIndex) != collected {
							t.Fatal("unexpected draft", err)
						}
						if p.Stage == protocol.PatchDraftCollected {
							if !partial || p.Path != "main.go" || len(p.Lines) != 2 || p.Lines[1].Text != want[collected] {
								t.Fatal("incomplete final draft")
							}
							collected++
							if collected == len(want) {
								close(steps[1])
							}
						} else if !partial && p.Path == "main.go" && len(p.Lines) == 1 && p.Lines[0].Text == "old" {
							partial = true
							close(steps[0])
						}
					case protocol.EventTranscriptCommitted:
						p, err := protocol.DecodeTranscriptCommitted(event)
						requireNoError(t, err)
						if p.Sample != nil {
							if collected != len(want) || scenario == "lost terminal" {
								t.Fatal("invalid sample commit")
							}
							committed = true
						}
					case protocol.EventToolReady, protocol.EventToolStarted, protocol.EventToolTerminal:
						if !committed {
							t.Fatal("tool activity before sample commit")
						}
					case protocol.EventToolApprovalRequested:
						p, err := protocol.DecodeToolApprovalRequested(event)
						if err != nil || !committed || approvals >= len(want) || p.Presentation == nil || !strings.Contains(p.Presentation.Text(), "+"+want[approvals]+"\n") {
							t.Fatal("approval did not use the ordered candidate", err)
						}
						approvals++
						decision, feedback := protocol.ApprovalDeny, "keep the old name"
						if scenario == "conflict" {
							writeAppTestFile(t, path, []byte("external\n"), 0o600)
							decision, feedback = protocol.ApprovalAllowOnce, ""
						}
						requireNoError(t, control.ResolveApproval(ctx, event.TurnID, p, decision, feedback))
					case protocol.EventTurnCompleted, protocol.EventTurnFailed:
						if (event.Kind == protocol.EventTurnFailed) != (scenario == "lost terminal") || collected != len(want) {
							t.Fatal("unexpected patch terminal", event.Kind)
						}
						break events
					}
				}
				content := readAppTestFile(t, path)
				captured := recorder.snapshot()
				if scenario == "lost terminal" {
					journal, err := resources.service.repository.JournalPath(resources.identity.ThreadID)
					requireNoError(t, err)
					if len(captured) != 1 || string(content) != "old\n" || approvals != 0 || bytes.Contains(readAppTestFile(t, journal), []byte("toolu-edit")) {
						t.Fatal("retried or executed a discarded draft")
					}
					return
				}
				wantContent, wantOutput := "old\n", "keep the old name"
				if scenario == "conflict" {
					wantContent, wantOutput = "external\n", "patch_conflict"
				}
				if approvals != len(want) || string(content) != wantContent || len(captured) != 2 || !strings.Contains(string(captured[1]), wantOutput) || bytes.Contains(captured[1], []byte("patch_draft_updated")) {
					t.Fatalf("incorrect patch effect, approvals=%d requests=%d", approvals, len(captured))
				}
			})
		}
	}
}

func TestToolLoopCrashPointsReconcileLocallyForBothProviders(t *testing.T) {
	for _, test := range []struct {
		name   string
		family domain.ProviderFamily
		model  string
		serve  func(io.Writer, int)
	}{
		{name: "OpenAI Responses", family: domain.ProviderOpenAI, model: "gpt-test", serve: writeOpenAIToolLoopSample},
		{name: "Anthropic Messages", family: domain.ProviderAnthropic, model: "claude-test", serve: writeAnthropicToolLoopSample},
	} {
		t.Run(test.name, func(t *testing.T) {
			workspace := t.TempDir()
			readPath := filepath.Join(workspace, "README.md")
			writeAppTestFile(t, readPath, []byte("original before crash\n"), 0o600)
			var requests requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				n, _ := requests.record(t, request)
				sample := n + 1
				writer.Header().Set("Content-Type", "text/event-stream")
				if sample <= 2 {
					test.serve(writer, sample)
					return
				}
				if test.family == domain.ProviderOpenAI {
					writeOpenAIAppTurn(writer, sample)
				} else {
					writeAnthropicAppTurn(writer, sample)
				}
			}))
			defer server.Close()
			applicationConfig := config.Config{Provider: config.Provider{
				Family: test.family, BaseURL: server.URL,
				APIKey: secret.New("recovery-secret"), Model: test.model,
			}}
			dataRoot := filepath.Join(t.TempDir(), "sessions")
			created := mustOpenChatResources(t,
				context.Background(), applicationConfig, dataRoot, "", workspace,
			)
			submitAppTurn(t, created, "Read README.md")
			threadID := created.identity.ThreadID
			journalPath, err := created.service.repository.JournalPath(threadID)
			requireNoError(t, err)
			closeAppTestResources(t, created)
			baseline := readAppTestFile(t, journalPath)
			checkpoints := toolCrashCheckpoints(t, dataRoot, threadID)
			writeAppTestFile(t, readPath, []byte("changed after crash\n"), 0o600)

			for _, checkpoint := range checkpoints {
				t.Run(checkpoint.name, func(t *testing.T) {
					writeJournalPrefix(t, journalPath, baseline, checkpoint.sequence)
					ctx := context.Background()
					before := len(requests.snapshot())
					resumed := mustOpenChatResources(t, ctx, applicationConfig, dataRoot, string(threadID), workspace)
					if len(requests.snapshot()) != before {
						t.Fatal("recovery contacted provider")
					}
					reconciledJournal := readAppTestFile(t, journalPath)
					mustStartTUIControlSession(t, ctx, resumed)
					direct := submitObservedFollowUp(t, ctx, resumed, "continue after recovery")
					closeAppTestResources(t, resumed)
					if len(requests.snapshot()) != before+1 {
						t.Fatal("unexpected continuation count")
					}
					writeAppTestFile(t, journalPath, reconciledJournal, 0600)
					if checkpoint.name == "started" {
						// 模拟首次补偿已写入不确定结果和输出，但尚未写入回合终态。
						loaded, _ := loadToolLoopPlan(t, dataRoot, threadID)
						writeJournalPrefix(t, journalPath, reconciledJournal, loaded.Records[len(loaded.Records)-2].Sequence)
						second := mustOpenChatResources(t, context.Background(), applicationConfig, dataRoot, string(threadID), workspace)
						closeAppTestResources(t, second)
						after, _ := loadToolLoopPlan(t, dataRoot, threadID)
						failure, err := session.DecodeTurnFailedPayload(after.Records[len(after.Records)-1])
						if err != nil || failure.Code != "outcome_uncertain" || failure.Cancelled || len(after.Records) != len(loaded.Records) {
							t.Fatalf("repeated recovery lost uncertain result: %+v, %v", failure, err)
						}
					}
					restarted := mustOpenChatResources(t, ctx, applicationConfig, dataRoot, string(threadID), workspace)
					if len(requests.snapshot()) != before+1 {
						t.Fatal("repeated recovery contacted provider")
					}
					mustStartTUIControlSession(t, ctx, restarted)
					replayed := submitObservedFollowUp(t, ctx, restarted, "continue after recovery")
					closeAppTestResources(t, restarted)
					bodies := requests.snapshot()
					if len(bodies) != before+2 || !bytes.Equal(bodies[before], bodies[before+1]) ||
						direct == nil || replayed == nil || direct.RequestFingerprint != replayed.RequestFingerprint ||
						direct.NativeFingerprint != replayed.NativeFingerprint {
						t.Fatal("direct and restarted reconciled requests differ")
					}
					body := string(bodies[before+1])
					if !strings.Contains(body, "continue after recovery") ||
						!strings.Contains(body, checkpoint.outputMarker) ||
						strings.Contains(body, "changed after crash") {
						t.Fatalf("recovered request does not preserve local compensation: %s", body)
					}
					_, plan := loadToolLoopPlan(t, dataRoot, threadID)
					if plan.TurnRecovery() != nil || len(plan.Turns) != 2 || len(plan.SampleUsages) != 2 || len(plan.Tools) != 1 ||
						plan.Turns[0].State != session.ReplayedTurnFailed ||
						plan.Turns[1].State != session.ReplayedTurnCompleted {
						t.Fatalf("reconciled replay plan = %#v", plan)
					}
				})
			}
		})
	}
}

type toolCrashCheckpoint struct {
	name         string
	sequence     uint64
	outputMarker string
}

func toolCrashCheckpoints(t *testing.T, dataRoot string, threadID domain.ThreadID) []toolCrashCheckpoint {
	t.Helper()
	loaded, _ := loadToolLoopPlan(t, dataRoot, threadID)
	checkpoints := make([]toolCrashCheckpoint, 0, 4)
	nativeCommits := 0
	for _, record := range loaded.Records {
		switch record.EventKind {
		case session.EventToolCallReady:
			checkpoints = append(checkpoints, toolCrashCheckpoint{
				name: "ready", sequence: record.Sequence,
				outputMarker: "session interrupted before execution",
			})
		case session.EventToolExecutionStarted:
			checkpoints = append(checkpoints, toolCrashCheckpoint{
				name: "started", sequence: record.Sequence, outputMarker: "execution outcome is uncertain",
			})
		case session.EventToolCallResult:
			checkpoints = append(checkpoints, toolCrashCheckpoint{
				name: "result", sequence: record.Sequence, outputMarker: "original before crash",
			})
		case session.EventProviderNativeCommit:
			nativeCommits++
			if nativeCommits == 3 {
				checkpoints = append(checkpoints, toolCrashCheckpoint{
					name: "output", sequence: record.Sequence, outputMarker: "original before crash",
				})
			}
		}
	}
	if len(checkpoints) != 4 {
		t.Fatalf("tool checkpoints = %#v", checkpoints)
	}
	return checkpoints
}

func writeJournalPrefix(t *testing.T, path string, journal []byte, sequence uint64) {
	t.Helper()
	lines := bytes.SplitAfter(journal, []byte("\n"))
	if sequence == 0 || int(sequence) > len(lines) {
		t.Fatalf("journal prefix sequence = %d, lines = %d", sequence, len(lines))
	}
	writeAppTestFile(t, path, bytes.Join(lines[:sequence], nil), 0o600)
}

func loadToolLoopPlan(
	t *testing.T,
	dataRoot string,
	threadID domain.ThreadID,
) (session.LoadResult, session.ReplayPlan) {
	t.Helper()
	service := mustOpenSessionService(t, dataRoot)
	defer service.close()
	return loadAppPlan(t, service, threadID)
}

func writeOpenAIToolLoopSample(writer io.Writer, sample int) {
	if sample == 1 {
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-tool\"}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc-1\",\"call_id\":\"call-1\",\"name\":\"Read\"}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"fc-1\",\"output_index\":0,\"delta\":\"{\\\"file_path\\\":\\\"README.md\\\"}\"}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.function_call_arguments.done\",\"item_id\":\"fc-1\",\"output_index\":0,\"arguments\":\"{\\\"file_path\\\":\\\"README.md\\\"}\"}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"function_call\",\"id\":\"fc-1\",\"call_id\":\"call-1\",\"name\":\"Read\",\"arguments\":\"{\\\"file_path\\\":\\\"README.md\\\"}\"}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-tool\"}}\n\n")
		return
	}
	writeOpenAIAppTurn(writer, sample)
}

func writeAnthropicToolLoopSample(writer io.Writer, sample int) {
	if sample == 1 {
		_, _ = io.WriteString(writer, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-tool\",\"model\":\"claude-test\"}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu-1\",\"name\":\"Read\",\"input\":{}}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"file_path\\\":\\\"README.md\\\"}\"}}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		_, _ = io.WriteString(writer, "data: {\"type\":\"message_stop\"}\n\n")
		return
	}
	writeAnthropicAppTurn(writer, sample)
}

func writeOpenAIPatchSample(writer io.Writer, sample int) {
	if sample != 1 {
		writeOpenAIAppTurn(writer, sample)
		return
	}
	writeStreamingPatchFixture(writer, domain.ProviderOpenAI, "", func(int) bool { return true })
}

func writeAnthropicPatchSample(writer io.Writer, sample int) {
	if sample != 1 {
		writeAnthropicAppTurn(writer, sample)
		return
	}
	writeStreamingPatchFixture(writer, domain.ProviderAnthropic, "", func(int) bool { return true })
}

func writeStreamingPatchFixture(w io.Writer, family domain.ProviderFamily, scenario string, proceed func(int) bool) {
	frame := func(format string, args ...any) { fmt.Fprintf(w, "data: "+format+"\n\n", args...) }
	if family == domain.ProviderOpenAI {
		frame(`{"type":"response.created","response":{"id":"resp-patch"}}`)
	} else {
		frame(`{"type":"message_start","message":{"id":"msg-patch","model":"claude-test"}}`)
	}
	for i, next := range []string{"new", "later"} {
		if i == 1 && scenario != "deny feedback" {
			break
		}
		if family == domain.ProviderOpenAI {
			id, call := fmt.Sprintf("ctc-%d", i+1), []string{"call-patch", "call-later"}[i]
			prefix, suffix := "*** Begin Patch\n*** Update File: main.go\n@@\n-old\n", "+"+next+"\n*** End Patch\n"
			frame(`{"type":"response.output_item.added","output_index":%d,"item":{"type":"custom_tool_call","id":%q,"call_id":%q,"name":"apply_patch"}}`, i, id, call)
			const delta = `{"type":"response.custom_tool_call_input.delta","item_id":%q,"output_index":%d,"delta":%q}`
			frame(delta, id, i, prefix)
			if i == 0 && !proceed(0) {
				return
			}
			frame(delta, id, i, suffix)
			frame(`{"type":"response.custom_tool_call_input.done","item_id":%q,"output_index":%d,"input":%q}`, id, i, prefix+suffix)
			frame(`{"type":"response.output_item.done","output_index":%d,"item":{"type":"custom_tool_call","id":%q,"call_id":%q,"name":"apply_patch","input":%q}}`, i, id, call, prefix+suffix)
		} else {
			frame(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":%q,"name":"Edit","input":{}}}`, i, []string{"toolu-edit", "toolu-later"}[i])
			const delta = `{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`
			frame(delta, i, `{"file_path":"main.go","old_string":"old",`)
			if i == 0 && !proceed(0) {
				return
			}
			frame(delta, i, `"new_string":"`+next+`"}`)
			frame(`{"type":"content_block_stop","index":%d}`, i)
		}
	}
	if !proceed(1) || scenario == "lost terminal" {
		return
	}
	if family == domain.ProviderOpenAI {
		frame(`{"type":"response.completed","response":{"id":"resp-patch"}}`)
	} else {
		frame(`{"type":"message_stop"}`)
	}
}

func writeOpenAIFunctionCall(writer io.Writer, index int, itemID string, callID string, name string, arguments string) {
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.output_item.added\",\"output_index\":%d,\"item\":{\"type\":\"function_call\",\"id\":%q,\"call_id\":%q,\"name\":%q}}\n\n", index, itemID, callID, name)
	encodedArguments, _ := json.Marshal(arguments)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":%q,\"output_index\":%d,\"delta\":%s}\n\n", itemID, index, encodedArguments)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.function_call_arguments.done\",\"item_id\":%q,\"output_index\":%d,\"arguments\":%s}\n\n", itemID, index, encodedArguments)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.output_item.done\",\"output_index\":%d,\"item\":{\"type\":\"function_call\",\"id\":%q,\"call_id\":%q,\"name\":%q,\"arguments\":%s}}\n\n", index, itemID, callID, name, encodedArguments)
}

func writeAnthropicToolUse(writer io.Writer, index int, callID string, name string, arguments string) {
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":\"tool_use\",\"id\":%q,\"name\":%q,\"input\":{}}}\n\n", index, callID, name)
	encodedArguments, _ := json.Marshal(arguments)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":%s}}\n\n", index, encodedArguments)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", index)
}

func TestProviderCallIDScopeAcrossSamplesAndTurns(t *testing.T) {
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx := context.Background()
			work := t.TempDir()
			writeAppTestFile(t, filepath.Join(work, "README.md"), []byte("read once\n"), 0600)
			var requests requestRecorder
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n, _ := requests.record(t, r)
				w.Header().Set("Content-Type", "text/event-stream")
				// 两次续聊使用相同的响应序列，较早的失败样本仅复用配对 ID。
				if n >= 5 {
					n -= 3
				}
				ids := []string{"Call-1"}
				switch n {
				case 1:
					ids = []string{"uncommitted", "Call-1"}
				case 3:
					ids = []string{"call-1"}
				case 4:
					if family == domain.ProviderOpenAI {
						writeOpenAIAppTurn(w, n)
					} else {
						writeAnthropicAppTurn(w, n)
					}
					return
				}
				const args = `{"file_path":"README.md"}`
				if family == domain.ProviderOpenAI {
					fmt.Fprintf(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-%d\"}}\n\n", n)
					for i, id := range ids {
						writeOpenAIFunctionCall(w, i, fmt.Sprintf("fc-%d-%d", n, i), id, "Read", args)
					}
					fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-%d\"}}\n\n", n)
				} else {
					fmt.Fprintf(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-%d\",\"model\":\"claude-test\"}}\n\n", n)
					for i, id := range ids {
						writeAnthropicToolUse(w, i, id, "Read", args)
					}
					io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
				}
			}))
			defer server.Close()
			cfg := cacheFixtureConfig(t, config.Config{Provider: config.Provider{Family: family, Model: "claude-test", BaseURL: server.URL, APIKey: secret.New("fixture")}}, true)
			live := mustOpenChatResources(t, ctx, cfg, filepath.Join(t.TempDir(), "sessions"), "", work)
			defer live.close(ctx)
			mustStartTUIControlSession(t, ctx, live)
			events, err := submitInteractiveFixture(t, live.session, ctx, "read")
			requireNoError(t, err)
			var failures, ready int
			for e := range events {
				switch e.Kind {
				case protocol.EventTurnFailed:
					p, _ := protocol.DecodeTurnFailed(e)
					if p.Code != "stream_protocol_error" {
						t.Fatal(p.Code)
					}
					failures++
				case protocol.EventToolReady:
					ready++
				case protocol.EventToolApprovalRequested, protocol.EventTurnCompleted:
					t.Errorf("unexpected %v", e.Kind)
				}
			}
			thread := live.identity.ThreadID
			path, err := live.service.repository.JournalPath(thread)
			requireNoError(t, err)
			root := copyCompletionJournal(t, thread, readAppTestFile(t, path))
			if failures != 1 || ready != 1 || len(requests.snapshot()) != 2 {
				t.Errorf("failures %d ready %d requests %d", failures, ready, len(requests.snapshot()))
			}
			loaded, plan := loadToolLoopPlan(t, root, thread)
			failure, err := session.DecodeTurnFailedPayload(loaded.Records[len(loaded.Records)-1])
			if err != nil || failure.Code != "stream_protocol_error" || len(plan.Tools) != 1 || !plan.Tools[0].HasResult || len(plan.SampleUsages) != 1 || len(plan.NativeCommits) != 3 {
				t.Fatal("candidate crossed the commit boundary", err)
			}
			restored := mustOpenChatResources(t, ctx, cfg, root, string(thread), work)
			mustStartTUIControlSession(t, ctx, restored)
			compareFollowUpObservations(t, ctx, live, restored)
			bodies := requests.snapshot()
			if len(bodies) != 8 || !bytes.Equal(bodies[2], bodies[5]) || !bytes.Equal(bodies[4], bodies[7]) || bytes.Contains(bodies[2], []byte("uncommitted")) {
				t.Fatal("rejected sample affected next request")
			}
			closeAppTestResources(t, restored)
			_, plan = loadToolLoopPlan(t, root, thread)
			if len(plan.Tools) != 3 || len(plan.SampleUsages) != 4 || plan.Tools[0].Invocation.InvocationID() == plan.Tools[1].Invocation.InvocationID() {
				t.Fatal("turn identity did not reset")
			}
		})
	}
}

func submitObservedFollowUp(t *testing.T, ctx context.Context, host *chatResources, text string) *protocol.CacheObservationPayload {
	t.Helper()
	events, err := submitInteractiveFixture(t, host.session, ctx, text)
	requireNoError(t, err)
	completed := false
	for e := range events {
		if e.Kind == protocol.EventTurnCompleted {
			completed = true
		}
	}
	if !completed {
		t.Fatal("follow-up failed")
	}
	return completionCacheSnapshot(t, ctx, host).LastSample
}

func compareFollowUpObservations(t *testing.T, ctx context.Context, first, restarted *chatResources) {
	t.Helper()
	a, b := submitObservedFollowUp(t, ctx, first, "again"), submitObservedFollowUp(t, ctx, restarted, "again")
	if a == nil || b == nil || a.RequestFingerprint != b.RequestFingerprint || a.NativeFingerprint != b.NativeFingerprint {
		t.Fatal("request fingerprints differ")
	}
}
