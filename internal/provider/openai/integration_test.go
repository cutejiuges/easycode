package openai

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestConversationStreamIdentityIntegration(t *testing.T) {
	failedPatch := patchFrames()
	failedPatch[len(failedPatch)-1] = `{"type":"response.completed","response":{"id":"resp-edit","status":"failed","usage":{"output_tokens":12}}}`
	tests := []struct {
		name      string
		events    []string
		wantKind  provider.StreamEventKind
		wantFault fault.Code
	}{
		{
			name: "failed status after patch", events: failedPatch,
			wantKind: provider.StreamEventFailed, wantFault: fault.CodeStreamProtocol,
		},
		{
			name: "invalid usage beside error",
			events: []string{
				`{"type":"response.created","response":{"id":"r"}}`,
				`{"type":"response.completed","response":{"id":"r","error":"private","usage":false}}`,
			},
			wantKind: provider.StreamEventFailed, wantFault: fault.CodeStreamProtocol,
		},
		{
			name: "invalid envelope beside error",
			events: []string{
				`{"type":"response.created","response":{"id":"r"}}`,
				`{"type":"response.completed","response":{"id":"r","error":"private"},"delta":false}`,
			},
			wantKind: provider.StreamEventFailed, wantFault: fault.CodeStreamProtocol,
		},
		{
			name:     "late HTTP event after patch",
			events:   append(patchFrames(), `{"type":"response.output_text.delta","delta":"late"}`),
			wantKind: provider.StreamEventFailed, wantFault: fault.CodeStreamProtocol,
		},
		{
			name: "conflicting terminal identity",
			events: []string{
				`{"type":"response.created","response":{"id":"resp-1"}}`,
				`{"type":"response.completed","response":{"id":"resp-2"}}`,
			},
			wantKind:  provider.StreamEventFailed,
			wantFault: fault.CodeStreamProtocol,
		},
		{
			name: "event before created",
			events: []string{
				`{"type":"response.output_text.delta","delta":"early"}`,
			},
			wantKind:  provider.StreamEventFailed,
			wantFault: fault.CodeStreamProtocol,
		},
		{
			name: "unknown active event",
			events: []string{
				`{"type":"response.created","response":{"id":"resp-1"}}`,
				`{"type":"response.future_event","future":{"enabled":true}}`,
				`{"type":"response.output_item.done","item":{"type":"message","id":"msg-1","role":"assistant","content":[{"type":"output_text","text":"answer"}]}}`,
				`{"type":"response.completed","response":{"id":"resp-1"}}`,
			},
			wantKind: provider.StreamEventCompleted,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", "text/event-stream")
				for _, event := range test.events {
					_, _ = io.WriteString(writer, "data: "+event+"\n\n")
				}
			}))
			defer server.Close()

			instance, err := New(Config{BaseURL: server.URL, APIKey: secret.New("test-key"), Model: "gpt-test"})
			if err != nil {
				t.Fatalf("new provider: %v", err)
			}
			defer closeProvider(t, instance)
			conversation := testConversation(t, instance)
			stream, err := conversation.Stream(context.Background(), testOpenAITurnInput(t, conversation, "question"))
			if err != nil {
				t.Fatalf("start stream: %v", err)
			}

			terminal := readOpenAITerminal(t, conversation, stream)
			if terminal.Kind() != test.wantKind {
				t.Fatalf("terminal kind: got %s want %s", terminal.Kind(), test.wantKind)
			}
			if test.wantFault != "" {
				var faultError *fault.Error
				if !errors.As(terminal.Error(), &faultError) || faultError.Code != test.wantFault {
					t.Fatalf("terminal error: got %v want code %s", terminal.Error(), test.wantFault)
				}
				if strings.Contains(terminal.Error().Error(), "private") {
					t.Fatal("decoder exposed response content")
				}
				if terminal.PreparedSample() != nil || len(conversation.historySnapshot()) != 1 {
					t.Fatalf("invalid stream committed history: %#v", conversation.historySnapshot())
				}
				return
			}
			if terminal.PreparedSample() == nil {
				t.Fatal("completed stream has no prepared sample")
			}
			if err := terminal.PreparedSample().Finalize(); err != nil {
				t.Fatalf("finalize prepared sample: %v", err)
			}
			if history := conversation.historySnapshot(); len(history) != 2 || len(history[1].Outputs) != 1 || history[1].Outputs[0].ID != "msg-1" {
				t.Fatalf("committed history: %#v", history)
			}
		})
	}
}

func TestConversationUsesNativeHistoryAcrossTwoTurnsAndBaseURLForms(t *testing.T) {
	for _, test := range []struct {
		name     string
		prefix   string
		wantPath string
	}{
		{name: "host only", wantPath: "/responses"},
		{name: "path prefix", prefix: "/openai/v1/", wantPath: "/openai/v1/responses"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			var requests []responsesRequest
			var rawRequests [][]byte
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != test.wantPath {
					t.Errorf("request path: got %q want %q", request.URL.Path, test.wantPath)
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					t.Errorf("read request: %v", err)
					return
				}
				var decoded responsesRequest
				if err := codec.Unmarshal(body, &decoded); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				mu.Lock()
				requests = append(requests, decoded)
				rawRequests = append(rawRequests, append([]byte(nil), body...))
				turn := len(requests)
				mu.Unlock()

				writer.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(writer, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp"+string(rune('0'+turn))+"\"}}\n\n")
				_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"answer\"}\n\n")
				_, _ = io.WriteString(writer, "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"message\",\"id\":\"msg-"+string(rune('0'+turn))+"\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"answer\"}]}}\n\n")
				_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp"+string(rune('0'+turn))+"\"}}\n\n")
			}))
			defer server.Close()

			instance, err := New(Config{
				BaseURL: server.URL + test.prefix,
				APIKey:  secret.New("test-key"),
				Model:   "gpt-test",
			})
			if err != nil {
				t.Fatalf("new provider: %v", err)
			}
			defer closeProvider(t, instance)
			conversation := testConversation(t, instance)

			runCompletedTurn(t, conversation, "first")
			runCompletedTurn(t, conversation, "second")

			mu.Lock()
			defer mu.Unlock()
			if len(requests) != 2 {
				t.Fatalf("request count: %d", len(requests))
			}
			firstCompiled, err := testSamplingPlan(t, "gpt-test", []nativeHistoryEntry{testInputEntry(t, NewUserItem("first"))}, nil, testsupport.ToolCatalog(t)).body()
			if err != nil {
				t.Fatalf("compile first expected request: %v", err)
			}
			secondCompiled, err := testSamplingPlan(t, "gpt-test", append(testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, NewUserItem("first")), {
				Kind: nativeHistorySample,
				Outputs: []NativeItem{{
					Type: "message", ID: "msg-1", Role: "assistant",
					Content: []ContentPart{{Type: "output_text", Text: "answer"}},
				}},
			}}), testInputEntry(t, NewUserItem("second"))), nil, testsupport.ToolCatalog(t)).body()
			if err != nil {
				t.Fatalf("compile second expected request: %v", err)
			}
			if !bytes.Equal(rawRequests[0], firstCompiled.Bytes()) || !bytes.Equal(rawRequests[1], secondCompiled.Bytes()) {
				t.Fatalf("HTTP body differs from compiler output:\nfirst=%s\nsecond=%s", rawRequests[0], rawRequests[1])
			}
			if len(requests[0].Input) != 1 || requests[0].Input[0].Content[0].Text != "first" {
				t.Fatalf("first request input: %#v", requests[0].Input)
			}
			second := requests[1].Input
			if len(second) != 3 || second[0].Content[0].Text != "first" || second[1].ID != "msg-1" || second[2].Content[0].Text != "second" {
				t.Fatalf("second request input: %#v", second)
			}
		})
	}
}

func runCompletedTurn(t *testing.T, conversation provider.Conversation, text string) {
	t.Helper()
	input := testOpenAITurnInput(t, conversation, text)
	stream, err := conversation.Stream(context.Background(), input)
	if err != nil {
		t.Fatalf("start turn %q: %v", text, err)
	}
	terminalCount := 0
	terminalSeen := false
	for event := range stream {
		if err := event.Validate(); err != nil {
			t.Fatalf("turn %q invalid event: %v", text, err)
		}
		if terminalSeen {
			t.Fatalf("turn %q event after terminal: %s", text, event.Kind())
		}
		if event.Kind().Terminal() {
			terminalCount++
			terminalSeen = true
			if event.Kind() != provider.StreamEventCompleted || event.Error() != nil {
				t.Fatalf("turn %q terminal: %#v", text, event)
			}
			if event.PreparedSample() == nil {
				t.Fatalf("turn %q completed without prepared sample", text)
			}
			if err := event.PreparedSample().Finalize(); err != nil {
				t.Fatalf("turn %q finalize: %v", text, err)
			}
		}
	}
	if terminalCount != 1 {
		t.Fatalf("turn %q terminal count: %d", text, terminalCount)
	}
	if concrete, ok := conversation.(*Conversation); ok && concrete.operations.Busy() {
		t.Fatalf("turn %q channel closed before conversation became inactive", text)
	}
}

func TestResponsesProbe(t *testing.T) {
	const (
		created    = `{"type":"response.created","response":{"id":"r"}}`
		answer     = `{"type":"response.output_item.done","item":{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":"已收到"}]}}`
		completed  = `{"type":"response.completed","response":{"id":"r"}}`
		incomplete = `{"type":"response.incomplete","response":{"id":"r","incomplete_details":{"reason":"max_output_tokens"}}}`
	)
	for _, test := range []struct {
		name   string
		events []string
		want   provider.ProbeOutcome
		reason provider.ProbeReason
	}{
		{"held-open", []string{created, answer, completed}, provider.ProbeOK, 0},
		{"delta", []string{created, `{"type":"response.output_text.delta","delta":"ok"}`, completed}, provider.ProbeIncomplete, 0},
		{"progress", []string{created, strings.Replace(answer, `"role"`, `"phase":"commentary","role"`, 1), completed}, provider.ProbeIncomplete, 0},
		{"empty-phase", []string{created, strings.Replace(answer, `"role"`, `"phase":"","role"`, 1), completed}, provider.ProbeIncomplete, 0},
		{"conflict", []string{created, strings.Replace(answer, `"role"`, `"status":"in_progress","Status":"completed","role"`, 1), completed}, provider.ProbeProtocol, 0},
		{"limit", []string{created, answer, incomplete}, provider.ProbeIncomplete, provider.ProbeOutputLimit},
		{"filtered", []string{created, strings.Replace(incomplete, "max_output_tokens", "content_filter", 1)}, provider.ProbeIncomplete, provider.ProbeRestricted},
		{"unknown", []string{created, strings.Replace(incomplete, "max_output_tokens", "private", 1)}, provider.ProbeIncomplete, 0},
		{"identity", []string{created, strings.Replace(incomplete, `"r"`, `"other"`, 1)}, provider.ProbeProtocol, 0},
		{"service", []string{created, strings.Replace(completed, "completed", "failed", 1), completed}, provider.ProbeProviderError, 0},
		{"early-error", []string{`{"type":"error"}`}, provider.ProbeProviderError, 0},
		{"error-in-success", []string{created, answer, `{"type":"response.completed","response":{"id":"r","error":{}}}`}, provider.ProbeProtocol, 0},
		{"tool", []string{created, `{"type":"response.output_item.done","item":{"type":"function_call","id":"f","name":"Shell","call_id":"call","arguments":"{}"}}`, completed}, provider.ProbeProtocol, 0},
		{"tail", []string{created, answer, completed, answer}, provider.ProbeProtocol, 0},
		{"tail-without-text", []string{created, completed, answer}, provider.ProbeProtocol, 0},
		{"start-usage", []string{`{"type":"response.created","response":{"id":"r","usage":{"output_tokens":-1}}}`, answer, completed}, provider.ProbeProtocol, 0},
		{"usage", []string{created, strings.Replace(incomplete, `"id":"r"`, `"id":"r","usage":{"input_tokens":1,"input_tokens_details":{"cached_tokens":2}}`, 1)}, provider.ProbeProtocol, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != "POST" || r.URL.Path != "/prefix/responses" || r.Header.Get("Authorization") != "Bearer test-key" || string(body) != `{"model":"Case","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Reply with OK."}]}],"max_output_tokens":8,"store":false,"stream":true}` {
					t.Error("invalid HTTP probe request")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: "+strings.Join(test.events, "\n\ndata: ")+"\n\n")
				if test.name == "held-open" {
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}
			}))
			defer server.Close()
			inference, err := domain.NewOpenAIInference("high", "auto", 8)
			if err != nil {
				t.Fatal(err)
			}
			instance, err := New(Config{BaseURL: server.URL + "/prefix", APIKey: secret.New("test-key"), Model: "Case", Inference: inference, CachePolicy: testCachePolicy(t, domain.OpenAICacheThread, domain.OpenAIHTTPSSE)})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			result := instance.Probe(ctx)
			wantStart := test.name != "start-usage" && test.name != "early-error"
			if instance.Close() != nil || result.Started != wantStart || result.Outcome != test.want || result.Reason != test.reason || posts.Load() != 1 {
				t.Fatalf("unexpected probe: %+v", result)
			}
		})
	}
}
