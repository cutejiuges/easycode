package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/session"
)

func TestInteractivePatchDenyFeedbackAndConflictForBothProviders(t *testing.T) {
	providers := []struct {
		name   string
		family domain.ProviderFamily
		model  string
		serve  func(io.Writer, int)
	}{
		{name: "OpenAI Responses", family: domain.ProviderOpenAI, model: "gpt-test", serve: writeOpenAIPatchSample},
		{name: "Anthropic Messages", family: domain.ProviderAnthropic, model: "claude-test", serve: writeAnthropicPatchSample},
	}
	for _, providerCase := range providers {
		for _, scenario := range []string{"deny feedback", "conflict"} {
			t.Run(providerCase.name+"/"+scenario, func(t *testing.T) {
				workspace := t.TempDir()
				path := filepath.Join(workspace, "main.go")
				writeAppTestFile(t, path, []byte("old\n"), 0o600)
				var recorder requestRecorder
				server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
					requestIndex, _ := recorder.record(t, request)
					sample := requestIndex + 1
					writer.Header().Set("Content-Type", "text/event-stream")
					providerCase.serve(writer, sample)
				}))
				defer server.Close()
				resources := mustOpenChatResourcesWithHooks(t,
					context.Background(), config.Config{Provider: config.Provider{
						Family: providerCase.family, BaseURL: server.URL, APIKey: secret.New("patch-scenario-secret"), Model: providerCase.model,
					}}, dataPaths{sessionRoot: filepath.Join(t.TempDir(), "sessions")}, "", false, workspace,
					chatResourceHooks{interactiveApprovals: true},
				)
				controlSession := mustStartTUIControlSession(t, context.Background(), resources)
				events, err := submitInteractiveFixture(t, controlSession, context.Background(), "Update main.go")
				if err != nil {
					t.Fatal(err)
				}
				for event := range events {
					if event.Kind != protocol.EventToolApprovalRequested {
						continue
					}
					payload, decodeErr := protocol.DecodeToolApprovalRequested(event)
					if decodeErr != nil {
						t.Fatal(decodeErr)
					}
					decision := protocol.ApprovalDeny
					feedback := "keep the old name"
					if scenario == "conflict" {
						writeAppTestFile(t, path, []byte("external\n"), 0o600)
						decision = protocol.ApprovalAllowOnce
						feedback = ""
					}
					if resolveErr := controlSession.ResolveApproval(context.Background(), event.TurnID, payload, decision, feedback); resolveErr != nil {
						t.Fatal(resolveErr)
					}
				}
				if err := controlSession.Shutdown(context.Background()); err != nil {
					t.Fatal(err)
				}
				closeAppTestResources(t, resources)
				content, _ := os.ReadFile(path)
				captured := recorder.snapshot()
				wantContent, wantOutput := "old\n", "keep the old name"
				if scenario == "conflict" {
					wantContent, wantOutput = "external\n", "patch_conflict"
				}
				if string(content) != wantContent || len(captured) != 2 || !strings.Contains(string(captured[1]), wantOutput) {
					t.Fatalf("content=%q continuation=%s", content, captured[len(captured)-1])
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
			if err != nil {
				t.Fatal(err)
			}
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
					if plan.ToolRecovery != nil || plan.InterruptedTail != nil || len(plan.Turns) != 2 || len(plan.SampleUsages) != 2 || len(plan.Tools) != 1 ||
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
	repository, err := session.OpenOrCreateRepository(dataRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repository.Close() }()
	lease, err := repository.Open(context.Background(), threadID)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := session.NewLoader().Load(context.Background(), lease)
	if err != nil {
		_ = lease.Close()
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	plan, err := session.NewReplayPlanner().Plan(loaded)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, plan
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
	patch := "*** Begin Patch\n*** Update File: main.go\n@@\n-old\n+new\n*** End Patch\n"
	encoded, _ := json.Marshal(patch)
	_, _ = io.WriteString(writer, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-patch\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"custom_tool_call\",\"id\":\"ctc-1\",\"call_id\":\"call-patch\",\"name\":\"apply_patch\"}}\n\n")
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.custom_tool_call_input.delta\",\"item_id\":\"ctc-1\",\"output_index\":0,\"delta\":%s}\n\n", encoded)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.custom_tool_call_input.done\",\"item_id\":\"ctc-1\",\"output_index\":0,\"input\":%s}\n\n", encoded)
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"custom_tool_call\",\"id\":\"ctc-1\",\"call_id\":\"call-patch\",\"name\":\"apply_patch\",\"input\":%s}}\n\n", encoded)
	_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-patch\"}}\n\n")
}

func writeAnthropicPatchSample(writer io.Writer, sample int) {
	if sample != 1 {
		writeAnthropicAppTurn(writer, sample)
		return
	}
	_, _ = io.WriteString(writer, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-patch\",\"model\":\"claude-test\"}}\n\n")
	writeAnthropicToolUse(writer, 0, "toolu-edit", "Edit", `{"file_path":"main.go","old_string":"old","new_string":"new"}`)
	_, _ = io.WriteString(writer, "data: {\"type\":\"message_stop\"}\n\n")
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
			if err != nil {
				t.Fatal(err)
			}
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
			if err != nil {
				t.Fatal(err)
			}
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
	if err != nil {
		t.Fatal(err)
	}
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
