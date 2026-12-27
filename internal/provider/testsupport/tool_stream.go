package testsupport

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
	"easycode/internal/tool"
)

// ToolStreamConversation 对照真实原生提交数，拒绝只检查终态却漏掉部分提交。
type ToolStreamConversation interface {
	provider.Conversation
	TestNativeCount() int
}

// CheckToolSSE 保留两家实际 wire 拒绝和取消；Task 的严格 JSON 在所属 decoder 验证。
func CheckToolSSE(t *testing.T, family domain.ProviderFamily, capability tool.CapabilityID, check func(tool.ReadyCall) bool, frames func(*testing.T, string) []string, create func(*testing.T, string) (ToolStreamConversation, provider.TurnInput)) {
	t.Helper()
	type streamCase struct {
		mode  string
		chunk int
	}
	cases := []streamCase{{"valid", 1}, {"partial", 1}}
	if capability == tool.CapabilityExec {
		cases = append(cases, []streamCase{{"valid", 17}, {"mixed", 17}, {"duplicate", 1}, {"early-terminal", 1}, {"cancelled", 1}}...)
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%d", tc.mode, tc.chunk), func(t *testing.T) {
			mode, chunkLimit := tc.mode, tc.chunk
			events := frames(t, mode)
			var body strings.Builder
			for _, event := range events {
				body.WriteString("data: ")
				body.WriteString(event)
				body.WriteString("\n\n")
			}
			started, cleaned := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				defer close(cleaned)
				if request.URL.Path != "/prefix/"+family.Wire() {
					t.Error("API prefix lost")
				}
				writer.Header().Set("Content-Type", "text/event-stream")
				data := []byte(body.String())
				random := rand.New(rand.NewSource(19))
				for len(data) > 0 {
					size := min(len(data), 1+random.Intn(chunkLimit))
					if _, err := writer.Write(data[:size]); err != nil {
						return
					}
					writer.(http.Flusher).Flush()
					data = data[size:]
				}
				if mode == "cancelled" {
					close(started)
					<-request.Context().Done()
				}
			}))
			t.Cleanup(server.Close)
			conversation, turn := create(t, server.URL+"/prefix")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stream, err := conversation.Stream(ctx, turn)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "cancelled" {
				<-started
				cancel()
			}
			terminals := 0
			for event := range stream {
				if !event.Kind().Terminal() {
					continue
				}
				terminals++
				if mode == "mixed" {
					summary := fault.Project(event.Error())
					name := "exec_command"
					if family == domain.ProviderAnthropic {
						name = "Bash"
					}
					if summary.Code != fault.CodeStreamProtocol || summary.Message != "Invalid "+name+` workdir. Use "." for root or "src" for a subdirectory. Omit the "./" prefix.` {
						t.Fatalf("mixed sample: %v", summary)
					}
				}
				if mode != "valid" {
					if event.Kind() == provider.StreamEventCompleted || event.PreparedSample() != nil {
						t.Fatal("invalid tool sample committed")
					}
					continue
				}
				if event.Kind() != provider.StreamEventCompleted || event.PreparedSample() == nil {
					t.Fatalf("valid tool stream failed: %v", event.Error())
				}
				ready, err := event.PreparedSample().ReadyCalls()
				if err != nil || len(ready) != 1 || ready[0].Capability() != capability || !check(ready[0]) {
					t.Fatal("chunked UTF-8 tool changed")
				}
				if err := event.PreparedSample().Finalize(); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "cancelled" {
				<-cleaned
			}
			if terminals != 1 {
				t.Fatalf("terminal count=%d", terminals)
			}
			want := 1
			if mode == "valid" {
				want = 2
			}
			if conversation.TestNativeCount() != want {
				t.Fatal("invalid tool stream changed native history")
			}
		})
	}
}

// PatchMessages 将分帧样本送入现有采样测试入口。
func PatchMessages(frames []string) <-chan transport.SSEMessage {
	messages := make(chan transport.SSEMessage, len(frames))
	for _, data := range frames {
		messages <- transport.SSEMessage{Event: &transport.SSEEvent{Data: data}}
	}
	close(messages)
	return messages
}

// ReadPatchStream 检查固定修改样本在真实采样中先交付拟议片段，再收齐，最后只有一个终态。
func ReadPatchStream(t *testing.T, stream provider.StreamEvents) provider.StreamEvent {
	t.Helper()
	var terminal provider.StreamEvent
	var state protocol.PatchDraftStreamState
	var early bool
	for event := range stream {
		if event.Validate() != nil || terminal.Kind().Terminal() {
			t.Fatal("invalid or late stream event")
		}
		if event.Kind().Terminal() {
			terminal = event
			continue
		}
		semantic := event.Semantic()
		if semantic.Kind != protocol.EventPatchDraftUpdated {
			continue
		}
		p, err := protocol.DecodePatchDraftUpdated(semantic)
		if err != nil || state.Accept(p) != nil {
			t.Fatal("invalid patch draft sequence")
		}
		if p.Stage == protocol.PatchDraftGenerating && p.Path == "main.go" && len(p.Lines) == 2 && p.Lines[0].Text == "old" && p.Lines[1].Text == "new" {
			early = true
		}
	}
	if !early || state.Complete() != nil || !terminal.Kind().Terminal() {
		t.Fatal("missing patch draft, collection or terminal")
	}
	return terminal
}

// CommitPatchStream 对比真实流和已有样本，后续恢复消费流式提交。
func CommitPatchStream(t *testing.T, stream provider.StreamEvents, expected provider.NativeCommitEnvelope) provider.NativeCommitEnvelope {
	t.Helper()
	terminal := ReadPatchStream(t, stream)
	if terminal.Kind() != provider.StreamEventCompleted {
		t.Fatal(terminal.Error())
	}
	sample := terminal.PreparedSample()
	commit, err := sample.Envelope()
	if err != nil || !bytes.Equal(commit.Payload(), expected.Payload()) {
		t.Fatal("patch observation changed native commit")
	}
	if err := sample.Finalize(); err != nil {
		t.Fatal(err)
	}
	return commit
}

// PatchDraft 读取必须在该原生帧交付的替换快照。
func PatchDraft(t *testing.T, event *protocol.Event) protocol.PatchDraftUpdatedPayload {
	t.Helper()
	if event == nil {
		t.Fatal("missing patch draft")
	}
	p, err := protocol.DecodePatchDraftUpdated(*event)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
