//go:build darwin || (linux && (amd64 || arm64) && linux_sandbox)

package app

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func runArtifactTestTurn(t *testing.T, resources *chatResources, prompt string) protocol.ToolTerminalPayload {
	t.Helper()
	control := resources.session
	events, err := submitInteractiveFixture(t, control, context.Background(), prompt)
	requireNoError(t, err)
	var shell protocol.ToolTerminalPayload
	completed := false
	for event := range events {
		switch event.Kind {
		case protocol.EventToolApprovalRequested:
			p, err := protocol.DecodeToolApprovalRequested(event)
			requireNoError(t, err)
			requireNoError(t, control.ResolveApproval(context.Background(), event.TurnID, p, protocol.ApprovalAllowOnce, ""))
		case protocol.EventToolTerminal:
			p, err := protocol.DecodeToolTerminal(event)
			requireNoError(t, err)
			if p.Tool == protocol.ToolShell {
				shell = p
			}
		case protocol.EventTurnCompleted:
			completed = true
		case protocol.EventTurnFailed:
			t.Fatalf("artifact turn failed: %s", event.Payload)
		}
	}
	if !completed {
		t.Fatal("artifact turn did not complete")
	}
	return shell
}

func runArtifactShell(t *testing.T, resources *chatResources, prompt string) protocol.ToolTerminalPayload {
	t.Helper()
	shell := runArtifactTestTurn(t, resources, prompt)
	if runtime.GOOS == "linux" && shell.Code == "sandbox_unavailable" {
		t.Fatalf("%s: sandbox_unavailable. Check user namespaces and the AppArmor policy for this test executable (docs/testing.md).", prompt)
	}
	if shell.Status != "success" || !shell.ExitKnown {
		t.Fatalf("shell did not report success: status=%q code=%q exit_known=%t", shell.Status, shell.Code, shell.ExitKnown)
	}
	if shell.ExitCode != 0 {
		t.Fatalf("shell exited with code %d", shell.ExitCode)
	}
	return shell
}

// AppArmor 按可执行文件匹配策略。由本测试程序走真实审批和启动路径，探测记录留在独立会话。
func requireLinuxArtifactSandbox(t *testing.T) {
	t.Helper()
	var recorder requestRecorder
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index, _ := recorder.record(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		if index == 0 {
			writeExecCommandSample(w, domain.ProviderOpenAI, "/bin/true", 1000)
			return
		}
		writeOpenAIAppTurn(w, index+1)
	}))
	defer server.Close()
	cfg := config.Config{Provider: config.Provider{Family: domain.ProviderOpenAI, Model: "gpt-test", BaseURL: server.URL, APIKey: secret.New("artifact-fixture")}}
	root, workspace := privateAppTempDir(t), privateAppTempDir(t)
	resources := mustOpenChatResourcesWithHooks(t, t.Context(), cfg, dataPaths{sessionRoot: root}, "", false, workspace, chatResourceHooks{interactiveApprovals: true})
	defer closeAppTestResources(t, resources)
	mustStartTUIControlSession(t, t.Context(), resources)
	runArtifactShell(t, resources, "Linux sandbox probe /bin/true")
}

func TestArtifactResumeKeepsNativeRequestAndReadOnlyHistory(t *testing.T) {
	if runtime.GOOS == "linux" {
		requireLinuxArtifactSandbox(t)
	}
	for _, family := range []domain.ProviderFamily{domain.ProviderOpenAI, domain.ProviderAnthropic} {
		t.Run(string(family), func(t *testing.T) {
			ctx := context.Background()
			root, workspace := privateAppTempDir(t), privateAppTempDir(t)
			writeAppTestFile(t, filepath.Join(workspace, "README.md"), []byte("workspace read"), 0o600)
			// 在工程中固定双端一致的输出，避免依赖发行版经 /etc/alternatives 选择的 awk。
			writeAppTestFile(t, filepath.Join(workspace, "payload.txt"), bytes.Repeat([]byte("0123456789"), 1_700_000), 0o600)
			var recorder requestRecorder
			pattern := regexp.MustCompile(`artifact_id: ([a-f0-9]{32})`)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index, body := recorder.record(t, r)
				n := index + 1
				w.Header().Set("Content-Type", "text/event-stream")
				var calls []writeScenarioCall
				switch n {
				case 1:
					name := "exec_command"
					if family == domain.ProviderAnthropic {
						name = "Bash"
					}
					calls = []writeScenarioCall{{name, `{"command":"cat payload.txt; printf warning >&2"}`}}
				case 2:
					match := pattern.FindSubmatch(body)
					if len(match) != 2 {
						// 正常结束模拟响应，交由主测试区分命令、保存与请求编译失败。
						break
					}
					calls = []writeScenarioCall{{"ReadArtifact", fmt.Sprintf(`{"artifact_id":%q,"offset":300000,"limit":20}`, match[1])}, {"Read", `{"file_path":"README.md"}`}, {"ReadArtifact", `{"artifact_id":"ffffffffffffffffffffffffffffffff","limit":20}`}}
				}
				serveWriteScenarioSample(w, family, n, calls)
			}))
			defer server.Close()
			model := "gpt-test"
			if family == domain.ProviderAnthropic {
				model = "claude-test"
			}
			cfg := config.Config{Provider: config.Provider{Family: family, Model: model, BaseURL: server.URL, APIKey: secret.New("artifact-fixture")}}
			resources := mustOpenChatResourcesWithHooks(t, ctx, cfg, dataPaths{sessionRoot: root}, "", false, workspace, chatResourceHooks{interactiveApprovals: true})
			defer closeAppTestResources(t, resources)
			mustStartTUIControlSession(t, ctx, resources)
			shell := runArtifactShell(t, resources, "run and inspect")
			if shell.Stdout.Reference == nil || shell.Stderr.Reference == nil {
				t.Fatalf("shell output not saved: stdout=%+v stderr=%+v", shell.Stdout.Summary, shell.Stderr.Summary)
			}
			waitCompactionIdle(t, resources)
			requests := recorder.snapshot()
			if len(requests) < 2 || !bytes.Contains(requests[1], []byte("artifact_id: "+shell.Stdout.Reference.ID)) {
				t.Fatal("saved stdout reference missing from provider request")
			}
			if len(requests) != 3 {
				t.Fatalf("expected three requests after artifact read, got %d", len(requests))
			}
			finalRequest := requests[2]
			if !bytes.Contains(finalRequest, []byte("01234567890123456789")) || !bytes.Contains(finalRequest, []byte("unauthorized")) {
				t.Fatal("ReadArtifact native outputs lost ordered results")
			}
			thread := resources.identity.ThreadID
			journalPath, _ := resources.service.repository.JournalPath(thread)
			baseline := readAppTestFile(t, journalPath)
			list, err := resources.transcriptQueries.ListTranscript(ctx, protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: thread, Limit: 50})
			if err != nil || len(list.Items) < 1 {
				t.Fatalf("history: %v", err)
			}
			var item protocol.TranscriptListItem
			for _, candidate := range list.Items {
				if candidate.Activity.Tool == protocol.ToolShell {
					item = candidate
					break
				}
			}
			if item.Stdout.Status != "partial" || item.Stdout.SavedBytes != tool.ArtifactStreamBytes || item.Stdout.ObservedBytes != 17000000 || item.Stderr.Status != "complete" {
				t.Fatal("history lost separate storage states")
			}
			prefixEnd, err := resources.transcriptQueries.ReadToolOutput(ctx, protocol.ToolOutputQuery{ThreadID: thread, InvocationID: item.Activity.InvocationID, Stream: protocol.ToolStdout, Offset: tool.ArtifactStreamBytes - 3, Limit: 65536})
			if err != nil || !prefixEnd.StoredEOF || prefixEnd.SourceComplete || len(prefixEnd.Text) != 3 {
				t.Fatal("partial saved EOF was reported as complete command output")
			}
			query := protocol.ToolOutputQuery{ThreadID: thread, InvocationID: item.Activity.InvocationID, Stream: protocol.ToolStderr, Limit: 65536}
			page, err := resources.transcriptQueries.ReadToolOutput(ctx, query)
			if err != nil || page.Text != "warning" || !page.SourceComplete {
				t.Fatalf("stderr: %+v %v", page, err)
			}
			if !item.ModelShortened || page.TranscriptResultNotes != item.TranscriptResultNotes || prefixEnd.TranscriptResultNotes != item.TranscriptResultNotes {
				t.Fatal("saved streams lost frozen result limits")
			}
			artifacts := filepath.Join(root, "artifacts")
			requireNoError(t, os.Chmod(artifacts, 0755))
			if denied, err := resources.transcriptQueries.ReadToolOutput(ctx, query); err != tool.ArtifactReadUnavailable || denied != (protocol.ToolOutputPage{}) {
				t.Fatal("host exposed output after losing private storage", err)
			}
			requireNoError(t, os.Chmod(artifacts, 0700))
			if after, _ := os.ReadFile(journalPath); !bytes.Equal(after, baseline) || len(recorder.snapshot()) != 3 {
				t.Fatal("host query changed journal or invoked Provider")
			}
			invocationDir := filepath.Join(artifacts, string(thread), item.Activity.InvocationID)
			objects, err := os.ReadDir(invocationDir)
			requireNoError(t, err)
			for _, object := range objects {
				info, err := object.Info()
				requireNoError(t, err)
				if object.Name() != "reservation" && info.Size() == 7 {
					path := filepath.Join(invocationDir, object.Name())
					writeAppTestFile(t, path, []byte("changed"), 0o600)
					if _, err := resources.transcriptQueries.ReadToolOutput(ctx, query); err != tool.ArtifactReadCorrupt {
						t.Fatalf("tampered output: %v", err)
					}
					writeAppTestFile(t, path, []byte("warning"), 0o600)
				}
			}
			runArtifactTestTurn(t, resources, "next")
			requests = recorder.snapshot()
			if len(requests) != 4 {
				t.Fatalf("expected one continuation request, got %d total", len(requests))
			}
			uninterrupted := requests[3]
			requireNoError(t, resources.close(ctx))
			orphanID, _ := tool.GenerateInvocationID()
			orphan := filepath.Join(root, "artifacts", string(thread), string(orphanID), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.stage")
			requireNoError(t, os.MkdirAll(filepath.Dir(orphan), 0o700))
			writeAppTestFile(t, orphan, []byte("orphan evidence"), 0o600)
			corrupt := append([]byte(nil), baseline...)
			corrupt[0] = '!'
			writeAppTestFile(t, journalPath, corrupt, 0o600)
			if rejected, err := openChatResources(ctx, cfg, root, string(thread), workspace); err == nil {
				_ = rejected.close(ctx)
				t.Fatal("corrupt journal accepted")
			}
			if b, err := os.ReadFile(orphan); err != nil || string(b) != "orphan evidence" {
				t.Fatal("corrupt journal triggered orphan cleanup")
			}
			if b, err := os.ReadFile(journalPath); err != nil || !bytes.Equal(b, corrupt) {
				t.Fatal("corrupt journal was repaired")
			}
			writeAppTestFile(t, journalPath, baseline, 0o600)
			entries, err := os.ReadDir(invocationDir)
			requireNoError(t, err)
			for _, entry := range entries {
				if entry.Name() != "reservation" {
					requireNoError(t, os.Remove(filepath.Join(invocationDir, entry.Name())))
				}
			}
			resumed := mustOpenChatResources(t, ctx, cfg, root, string(thread), workspace)
			defer closeAppTestResources(t, resumed)
			if _, err := os.Stat(orphan); !os.IsNotExist(err) {
				t.Fatal("validated resume did not remove orphan")
			}
			list, err = resumed.transcriptQueries.ListTranscript(ctx, protocol.TranscriptListQuery{Mode: protocol.TranscriptDetail, ThreadID: thread, Limit: 50})
			if err != nil || len(list.Items) < 1 {
				t.Fatal("missing objects changed restored command history")
			}
			found := false
			for _, candidate := range list.Items {
				if candidate.Cursor == item.Cursor {
					found = true
					if candidate.Preview != item.Preview {
						t.Fatal("restored preview changed")
					}
				}
			}
			if !found {
				t.Fatal("restored call missing")
			}
			if _, err := resumed.transcriptQueries.ReadToolOutput(ctx, query); err != tool.ArtifactReadUnavailable {
				t.Fatalf("missing object: %v", err)
			}
			if after, _ := os.ReadFile(journalPath); !bytes.Equal(after, baseline) || len(recorder.snapshot()) != 4 {
				t.Fatal("resume/query rewrote completed journal or called Provider")
			}
			mustStartTUIControlSession(t, ctx, resumed)
			runArtifactTestTurn(t, resumed, "next")
			requests = recorder.snapshot()
			if len(requests) != 5 || !bytes.Equal(requests[4], uninterrupted) {
				t.Fatal("artifact deletion changed canonical restored request")
			}
		})
	}
}
