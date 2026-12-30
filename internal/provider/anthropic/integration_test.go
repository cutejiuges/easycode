package anthropic

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestConversationUsesNativeHistoryAcrossTwoTurnsAndBaseURLForms(t *testing.T) {
	for _, test := range []struct {
		name     string
		prefix   string
		wantPath string
	}{
		{name: "host only", wantPath: "/messages"},
		{name: "path prefix", prefix: "/anthropic/v1/", wantPath: "/anthropic/v1/messages"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			var requests []messagesRequest
			var rawRequests [][]byte
			var methods []string
			var headers []http.Header
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.URL.Path != test.wantPath {
					t.Errorf("request path: got %q want %q", request.URL.Path, test.wantPath)
				}
				body, err := io.ReadAll(request.Body)
				if err != nil {
					t.Errorf("read request: %v", err)
					return
				}
				var decoded messagesRequest
				if err := codec.Unmarshal(body, &decoded); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				mu.Lock()
				requests = append(requests, decoded)
				rawRequests = append(rawRequests, append([]byte(nil), body...))
				methods = append(methods, request.Method)
				headers = append(headers, request.Header.Clone())
				mu.Unlock()

				writer.Header().Set("Content-Type", "text/event-stream")
				writeSuccessfulAnthropicTurn(writer)
			}))
			defer server.Close()

			instance, err := New(Config{
				BaseURL: server.URL + test.prefix,
				APIKey:  secret.New("test-key"),
				Model:   "claude-test",
			})
			if err != nil {
				t.Fatalf("new provider: %v", err)
			}
			defer closeAnthropicProvider(t, instance)
			conversation := testConversation(t, instance)

			runCompletedAnthropicTurn(t, conversation, "first")
			runCompletedAnthropicTurn(t, conversation, "second")

			mu.Lock()
			defer mu.Unlock()
			if len(requests) != 2 {
				t.Fatalf("request count: %d", len(requests))
			}
			firstCompiled, err := testSamplingPlan(t, "claude-test", []nativeHistoryEntry{testInputEntry(t, newUserMessage("first"))}, nil, testsupport.ToolCatalog(t)).body(domain.AnthropicCacheDisabled)
			if err != nil {
				t.Fatalf("compile first expected request: %v", err)
			}
			secondCompiled, err := testSamplingPlan(t, "claude-test", append(testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, newUserMessage("first")), {
				Kind: nativeHistorySample,
				Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{
					{Type: blockTypeThinking, Thinking: "private", Signature: "opaque-signature"},
					{Type: blockTypeRedactedThinking, RedactedData: "opaque-data"},
					{Type: blockTypeText, Text: "answer"},
				}},
			}}), testInputEntry(t, newUserMessage("second"))), nil, testsupport.ToolCatalog(t)).body(domain.AnthropicCacheDisabled)
			if err != nil {
				t.Fatalf("compile second expected request: %v", err)
			}
			if !bytes.Equal(rawRequests[0], firstCompiled.Bytes()) || !bytes.Equal(rawRequests[1], secondCompiled.Bytes()) {
				t.Fatalf("HTTP body differs from compiler output:\nfirst=%s\nsecond=%s", rawRequests[0], rawRequests[1])
			}
			for index := range requests {
				if methods[index] != http.MethodPost {
					t.Fatalf("request method: %q", methods[index])
				}
				if headers[index].Get("x-api-key") != "test-key" || headers[index].Get("anthropic-version") != apiVersion {
					t.Fatalf("Anthropic headers: %#v", headers[index])
				}
				if headers[index].Get("Accept") != "text/event-stream" || headers[index].Get("Content-Type") != "application/json" {
					t.Fatalf("content headers: %#v", headers[index])
				}
			}
			if len(requests[0].Messages) != 1 || requests[0].Messages[0].Content[0].Text != "first" {
				t.Fatalf("first request: %#v", requests[0])
			}
			second := requests[1]
			if second.Model != "claude-test" || second.MaxTokens != DefaultMaxOutputTokens || !second.Stream || len(second.Messages) != 3 {
				t.Fatalf("second request shape: %#v", second)
			}
			if second.Messages[0].Role != roleUser || second.Messages[0].Content[0].Text != "first" || second.Messages[2].Content[0].Text != "second" {
				t.Fatalf("second request user history: %#v", second.Messages)
			}
			assistant := second.Messages[1]
			if assistant.Role != roleAssistant || len(assistant.Content) != 3 {
				t.Fatalf("assistant history: %#v", assistant)
			}
			if assistant.Content[0].Thinking != "private" || assistant.Content[0].Signature != "opaque-signature" {
				t.Fatalf("thinking history: %#v", assistant.Content[0])
			}
			if assistant.Content[1].RedactedData != "opaque-data" || assistant.Content[2].Text != "answer" {
				t.Fatalf("assistant block order: %#v", assistant.Content)
			}
		})
	}
}

func writeSuccessfulAnthropicTurn(writer io.Writer) {
	_, _ = io.WriteString(writer, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg-1\",\"model\":\"claude-test\",\"usage\":{\"input_tokens\":5}}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\",\"signature\":\"\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"private\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"opaque-signature\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_start\",\"index\":1,\"content_block\":{\"type\":\"redacted_thinking\",\"data\":\"opaque-data\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_stop\",\"index\":1}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_start\",\"index\":2,\"content_block\":{\"type\":\"text\",\"text\":\"answer\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_delta\",\"index\":2,\"delta\":{\"type\":\"text_delta\",\"text\":\"answer\"}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"content_block_stop\",\"index\":2}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":4}}\n\n")
	_, _ = io.WriteString(writer, "data: {\"type\":\"message_stop\"}\n\n")
}

func runCompletedAnthropicTurn(t *testing.T, conversation provider.Conversation, text string) []provider.StreamEvent {
	t.Helper()
	committedBefore := len(conversation.ProjectHistory().Turns)
	stream, err := conversation.Stream(context.Background(), testAnthropicTurnInput(t, conversation, text))
	if err != nil {
		t.Fatalf("start turn %q: %v", text, err)
	}
	var events []provider.StreamEvent
	terminalCount := 0
	terminalSeen := false
	for event := range stream {
		if err := event.Validate(); err != nil {
			t.Fatalf("turn %q invalid event: %v", text, err)
		}
		if terminalSeen {
			t.Fatalf("turn %q event after terminal: %s", text, event.Kind())
		}
		events = append(events, event)
		if event.Kind().Terminal() {
			terminalCount++
			terminalSeen = true
			if event.Kind() != provider.StreamEventCompleted || event.Error() != nil {
				t.Fatalf("turn %q terminal: %#v", text, event)
			}
			if event.PreparedSample() == nil {
				t.Fatalf("turn %q completed without prepared sample", text)
			}
			if got := len(conversation.ProjectHistory().Turns); got != committedBefore+1 {
				t.Fatalf("turn %q committed before finalization: %d", text, got)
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
	if got := len(conversation.ProjectHistory().Turns); got != committedBefore+1 {
		t.Fatalf("turn %q committed turns: %d", text, got)
	}
	return events
}

func TestProviderRequestErrorIsSanitizedAndNotRetried(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, r *http.Request) {
		requests++
		var request messagesRequest
		body, err := io.ReadAll(r.Body)
		if err != nil || codec.Unmarshal(body, &request) != nil || request.System != contextplan.WorkModeInstructions(domain.WorkModeDefault) {
			t.Error("rejected request lacked default instructions")
		}
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(writer, "sensitive-response-body")
	}))
	defer server.Close()

	instance, err := New(Config{BaseURL: server.URL, APIKey: secret.New("top-secret"), Model: "claude-test"})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	defer closeAnthropicProvider(t, instance)
	conversation := testConversation(t, instance)
	_, err = conversation.Stream(context.Background(), testAnthropicTurnInput(t, conversation, "hello"))
	if err == nil {
		t.Fatal("expected provider request error")
	}
	if requests != 1 {
		t.Fatalf("request was retried: %d", requests)
	}
	for _, sensitive := range []string{"top-secret", "sensitive-response-body", "x-api-key"} {
		if strings.Contains(err.Error(), sensitive) {
			t.Fatalf("provider error leaked %q: %v", sensitive, err)
		}
	}
}

func TestMessagesProbe(t *testing.T) {
	const (
		start  = `data: {"type":"message_start","message":{"id":"m","model":"Case"}}` + "\n\n"
		block  = `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"initial"}}` + "\n\n"
		delta  = `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"收到"}}` + "\n\n"
		end    = `data: {"type":"content_block_stop","index":0}` + "\n\n"
		reason = `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n"
		stop   = `data: {"type":"message_stop"}` + "\n\n"
		text   = start + block + delta + end
	)
	for _, test := range []struct {
		name, events string
		want         provider.ProbeOutcome
		reason       provider.ProbeReason
	}{
		{"default", text + stop, provider.ProbeOK, 0},
		{"lower", text + reason + stop, provider.ProbeOK, 0},
		{"limit", text + reason + strings.Replace(reason, "end_turn", "max_tokens", 1) + stop, provider.ProbeIncomplete, provider.ProbeOutputLimit},
		{"refusal", text + strings.Replace(reason, `"end_turn"`, `"refusal","Stop_Reason":"end_turn"`, 1) + stop, provider.ProbeIncomplete, provider.ProbeRestricted},
		{"empty", text + strings.Replace(reason, "end_turn", "", 1) + stop, provider.ProbeIncomplete, 0},
		{"initial", start + block + end + stop, provider.ProbeIncomplete, 0},
		{"active", start + block + delta + stop, provider.ProbeProtocol, 0},
		{"eof", text, provider.ProbeInterrupted, 0},
		{"service", text + `data: {"type":"error"}` + "\n\n" + stop, provider.ProbeProviderError, 0},
		{"tool", start + `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c","name":"Shell","input":{}}}` + "\n\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}` + "\n\n" + end + stop, provider.ProbeProtocol, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			limit := "64"
			inference := reasoningRestoreSettings(t)
			if test.name == "lower" {
				inference = testInference(t, 8)
				limit = "8"
			}
			var posts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != "POST" || r.URL.EscapedPath() != "/prefix%2F/messages" || r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") != "2023-06-01" || string(body) != `{"model":"Case","messages":[{"role":"user","content":[{"type":"text","text":"Reply with OK."}]}],"max_tokens":`+limit+`,"stream":true}` {
					t.Error("invalid Messages probe request")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, test.events)
			}))
			defer server.Close()
			instance, err := New(Config{BaseURL: server.URL + "/prefix%2F/", APIKey: secret.New("test-key"), Model: "Case", Inference: inference, CachePolicy: testCachePolicy(t, domain.AnthropicCache1h)})
			if err != nil {
				t.Fatal(err)
			}
			var before []byte
			compile := func() []byte {
				wire, err := testConversation(t, instance).TestRequest(testsupport.DefaultSamplingInput(t, instance.config.Inference))
				if err != nil {
					t.Fatal(err)
				}
				return wire.Bytes()
			}
			if test.name == "default" {
				before = compile()
			}
			result := instance.Probe(t.Context())
			if before != nil && !bytes.Equal(before, compile()) {
				t.Fatal("probe changed conversation request")
			}
			if instance.Close() != nil || result.Outcome != test.want || !result.Started || result.Reason != test.reason || posts.Load() != 1 {
				t.Fatalf("unexpected probe: %+v", result)
			}
		})
	}
}
