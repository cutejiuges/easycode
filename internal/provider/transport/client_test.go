package transport

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"easycode/internal/codec"
)

func TestStreamSSEUsesStableJSONAndHeaders(t *testing.T) {
	checkSSERequest(t, mustCanonical(t, map[string]any{"z": 1, "a": 2}, DefaultMaxRequestBytes))
}

func checkSSERequest(t *testing.T, body codec.CanonicalJSON) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method: got %s want POST", request.Method)
		}
		if request.URL.Path != "/api/v1/responses" {
			t.Errorf("path: got %s", request.URL.Path)
		}
		if request.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("accept: got %s", request.Header.Get("Accept"))
		}
		if request.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization header missing")
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if string(body) != `{"a":2,"z":1}` {
			t.Errorf("body: got %s", body)
		}
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = writer.Write([]byte("id: event-1\nevent: delta\ndata: hello\n\n"))
	}))
	t.Cleanup(server.Close)

	client := newTestClient(t, server.URL+"/api/v1")

	stream, err := client.StreamSSE(context.Background(), SSERequest{
		Path:    "responses",
		Headers: map[string]string{"Authorization": "Bearer test-key"},
		Body:    body,
	}, StreamOptions{IdleTimeout: time.Second})
	if err != nil {
		t.Fatalf("stream SSE: %v", err)
	}

	message := <-stream
	if message.Event == nil || message.Event.ID != "event-1" || message.Event.Name != "delta" || message.Event.Data != "hello" {
		t.Fatalf("unexpected SSE message: %#v", message)
	}
	terminal := <-stream
	if !errors.Is(terminal.Err, io.EOF) {
		t.Fatalf("terminal error: got %v want EOF", terminal.Err)
	}
}

func TestStreamSSEDecodesGzipIncrementally(t *testing.T) {
	releaseTail := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !strings.Contains(request.Header.Get("Accept-Encoding"), "gzip") {
			t.Error("request did not negotiate gzip")
		}
		compressed := flushGzipSSE(t, writer, "id: first\nevent: delta\ndata: 你好\n\n")
		select {
		case <-releaseTail:
		case <-request.Context().Done():
			return
		}
		if _, err := io.WriteString(compressed, "id: next\nevent: end\ndata: done\n\n"); err != nil {
			t.Errorf("write remaining gzip frame: %v", err)
		}
		if err := compressed.Close(); err != nil {
			t.Errorf("close gzip stream: %v", err)
		}
	}))
	t.Cleanup(server.Close)
	client := newTestClient(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := client.StreamSSE(ctx, SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, DefaultMaxRequestBytes)}, StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if first := awaitSSEMessage(t, ctx, stream); first.Err != nil || first.Event == nil ||
		*first.Event != (SSEEvent{ID: "first", Name: "delta", Data: "你好"}) {
		t.Fatalf("first compressed frame: %#v", first)
	}
	close(releaseTail)
	if next := awaitSSEMessage(t, ctx, stream); next.Err != nil || next.Event == nil ||
		*next.Event != (SSEEvent{ID: "next", Name: "end", Data: "done"}) {
		t.Fatalf("remaining compressed frame: %#v", next)
	}
	if terminal := awaitSSEMessage(t, ctx, stream); terminal.Event != nil || !errors.Is(terminal.Err, io.EOF) {
		t.Fatalf("gzip terminal: %#v", terminal)
	}
	assertSSEClosed(t, ctx, stream)
}

func TestStreamSSEHTTPErrorDoesNotLeakSecret(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		if request.URL.Path == "/redirect" {
			writer.Header().Set("Location", "/top-secret")
			writer.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		writer.WriteHeader(http.StatusUnauthorized)
		_, _ = writer.Write([]byte(`{"error":"top-secret"}`))
	}))
	t.Cleanup(server.Close)
	client := newTestClient(t, server.URL)
	body := mustCanonical(t, map[string]string{"secret": "top-secret"}, DefaultMaxRequestBytes)
	for path, status := range map[string]string{"responses": "401", "redirect": "307"} {
		_, err := client.StreamSSE(context.Background(), SSERequest{
			Path: path, Headers: map[string]string{"Authorization": "Bearer top-secret"}, Body: body,
		}, StreamOptions{})
		if err == nil || strings.Contains(err.Error(), "top-secret") || !strings.Contains(err.Error(), status) {
			t.Fatalf("expected safe status %s, got %v", status, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("transport followed a redirect or retried")
	}
}

func TestProbeRejectsBeforeDecoding(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		switch r.URL.Path {
		case "/proxy":
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(http.StatusProxyAuthRequired)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case "/redirect":
			w.Header().Set("Location", "/private")
			w.WriteHeader(307)
			return
		case "/html":
			w.Header().Set("Content-Type", "text/html")
		case "/conflict":
			w.Header()["Content-Type"] = []string{"text/event-stream", "application/json"}
		case "/missing":
			w.Header()["Content-Type"] = nil
		}
		_, _ = io.WriteString(w, "data: ok\n\n")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	c := newTestClient(t, server.URL)
	request := SSERequest{Body: mustCanonical(t, struct{}{}, 1024)}
	for path, status := range map[string]int{"proxy": 407, "html": 200, "conflict": 200, "redirect": 307, "missing": 200} {
		var probe HTTPProbe
		request.Path = path
		stream, err := c.StreamSSE(ctx, request, StreamOptions{Probe: &probe})
		if !probe.Attempted() || probe.Status() != status || ctx.Err() != nil {
			t.Fatalf("%s: missing response evidence", path)
		}
		if path == "missing" {
			if err != nil {
				t.Fatal(err)
			}
			if message := awaitSSEMessage(t, ctx, stream); message.Event == nil || message.Event.Data != "ok" {
				t.Fatal("missing media type rejected")
			}
			for range stream {
			}
		} else if stream != nil || err == nil || (status == 200) != errors.Is(err, errProbeResponse) {
			t.Fatalf("%s: unexpected handoff", path)
		}
	}
	request.Path = "html"
	stream, err := c.StreamSSE(ctx, request, StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if message := awaitSSEMessage(t, ctx, stream); message.Event == nil || message.Event.Data != "ok" || calls.Load() != 6 {
		t.Fatal("ordinary request changed or probe repeated")
	}
	for range stream {
	}
}

func TestParseSSERepresentativeChunkBoundaries(t *testing.T) {
	input := ": heartbeat\r\nid: first\r\nevent: delta\r\ndata: 你好，world\r\ndata: next\r\n\r\ndata: done\n\n"
	want := []SSEEvent{{ID: "first", Name: "delta", Data: "你好，world\nnext"}, {Data: "done"}}
	// 单字节与整块覆盖 UTF-8 分断和聚合读取，固定预期同时验证两种行尾及多行字段。
	for _, reader := range []io.Reader{iotest.OneByteReader(strings.NewReader(input)), strings.NewReader(input)} {
		got, err := collectParsedEvents(context.Background(), reader, DefaultMaxEventBytes)
		if !errors.Is(err, io.EOF) || !slices.Equal(got, want) {
			t.Fatalf("reader %T: got %#v, error %v", reader, got, err)
		}
	}
}

func TestParseSSERejectsOversizedEvent(t *testing.T) {
	_, err := collectParsedEvents(context.Background(), strings.NewReader("data: 123456789\n\n"), 8)
	if !IsEventTooLarge(err) {
		t.Fatalf("error: got %v want event too large", err)
	}
}

func TestStreamSSECanBeCancelled(t *testing.T) {
	requestStarted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/event-stream")
		if flusher, ok := writer.(http.Flusher); ok {
			flusher.Flush()
		}
		close(requestStarted)
		<-request.Context().Done()
	}))
	t.Cleanup(server.Close)

	client := newTestClient(t, server.URL)

	ctx, cancel := context.WithCancel(context.Background())
	body := mustCanonical(t, struct{}{}, DefaultMaxRequestBytes)
	stream, err := client.StreamSSE(ctx, SSERequest{Path: "responses", Body: body}, StreamOptions{IdleTimeout: time.Second})
	if err != nil {
		t.Fatalf("stream SSE: %v", err)
	}
	<-requestStarted
	cancel()

	select {
	case message, open := <-stream:
		if open && !errors.Is(message.Err, context.Canceled) {
			t.Fatalf("cancel result: %#v", message)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled stream did not exit")
	}
}

type gzipOpeningProbe struct {
	http.RoundTripper
	armed <-chan *time.Timer
}

func (probe gzipOpeningProbe) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := probe.RoundTripper.RoundTrip(r)
	if err == nil {
		resp.Body = &partialHeader{ReadCloser: resp.Body, timer: <-probe.armed}
	}
	return resp, err
}

type partialHeader struct {
	io.ReadCloser
	timer *time.Timer
	read  bool
}

func (body *partialHeader) Read(p []byte) (int, error) {
	if body.read {
		body.timer.Reset(0)
	}
	n, err := body.ReadCloser.Read(p)
	body.read = n > 0
	return n, err
}

func checkOpeningTimeout(t *testing.T, compressed bool) {
	armed := make(chan *time.Timer, 1)
	ended := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		_, _ = io.Copy(io.Discard, r.Body)
		if compressed {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write([]byte{31})
			w.(http.Flusher).Flush()
		} else {
			(<-armed).Reset(0)
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	client.afterFunc = func(d time.Duration, expire func()) *time.Timer {
		timer := time.AfterFunc(d, expire)
		armed <- timer
		return timer
	}
	if compressed {
		client.http.SetTransport(gzipOpeningProbe{client.http.Client().Transport, armed})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stream, err := client.StreamSSE(ctx, SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, 1024)}, StreamOptions{})
	if stream != nil || !errors.Is(err, errOpeningTimeout) || errors.Is(err, context.Canceled) || ctx.Err() != nil || len(client.active) != 0 {
		t.Fatalf("unexpected opening result: %v", err)
	}
	<-ended
}

func TestStreamSSEIdleTimeout(t *testing.T) {
	t.Run("headers", func(t *testing.T) { checkOpeningTimeout(t, false) })
	t.Run("gzip-header", func(t *testing.T) { checkOpeningTimeout(t, true) })
	for _, name := range []string{"identity", "gzip"} {
		t.Run(name, func(t *testing.T) {
			compressed := name == "gzip"
			requestEnded := make(chan struct{})
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if requests.Add(1) == 1 {
					defer close(requestEnded)
				}
				if compressed {
					// 保持 gzip 成员未关闭，直到实际 HTTP 请求被取消。
					flushGzipSSE(t, writer, "data: first\n\n")
				} else {
					writer.Header().Set("Content-Type", "text/event-stream")
					writer.(http.Flusher).Flush()
				}
				<-request.Context().Done()
			}))
			t.Cleanup(server.Close)
			client := newTestClient(t, server.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			stream, err := client.StreamSSE(ctx, SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, DefaultMaxRequestBytes)},
				StreamOptions{IdleTimeout: 30 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			if compressed {
				if first := awaitSSEMessage(t, ctx, stream); first.Err != nil || first.Event == nil || first.Event.Data != "first" {
					t.Fatalf("first compressed frame: %#v", first)
				}
			}
			if terminal := awaitSSEMessage(t, ctx, stream); terminal.Event != nil || !IsIdleTimeout(terminal.Err) {
				t.Fatalf("idle result: %#v", terminal)
			}
			assertSSEClosed(t, ctx, stream)
			select {
			case <-requestEnded:
				if count := requests.Load(); count != 1 {
					t.Fatalf("idle stream issued %d HTTP requests", count)
				}
			case <-ctx.Done():
				t.Fatal("idle stream did not cancel the HTTP request")
			}
		})
	}
}

func flushGzipSSE(t *testing.T, writer http.ResponseWriter, text string) *gzip.Writer {
	t.Helper()
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Content-Encoding", "gzip")
	compressed := gzip.NewWriter(writer)
	if _, err := io.WriteString(compressed, text); err != nil {
		t.Errorf("write gzip frame: %v", err)
	}
	if err := compressed.Flush(); err != nil {
		t.Errorf("flush gzip frame: %v", err)
	}
	writer.(http.Flusher).Flush()
	return compressed
}

func awaitSSEMessage(t *testing.T, ctx context.Context, stream <-chan SSEMessage) SSEMessage {
	t.Helper()
	select {
	case message, open := <-stream:
		if !open {
			t.Fatal("SSE stream closed before the expected message")
		}
		return message
	case <-ctx.Done():
		t.Fatal("SSE stream did not deliver the expected message")
		return SSEMessage{}
	}
}

func assertSSEClosed(t *testing.T, ctx context.Context, stream <-chan SSEMessage) {
	t.Helper()
	select {
	case message, open := <-stream:
		if open {
			t.Fatalf("unexpected message after SSE terminal: %#v", message)
		}
	case <-ctx.Done():
		t.Fatal("SSE stream did not close after its terminal")
	}
}

func TestStreamSSESendsCanonicalSnapshotAfterInputMutation(t *testing.T) {
	raw := []byte(`{"a":2,"z":1}`)
	body, err := codec.ParseCanonical(raw, DefaultMaxRequestBytes)
	if err != nil {
		t.Fatal(err)
	}
	raw[2] = 'x'
	checkSSERequest(t, body)
}

func collectParsedEvents(ctx context.Context, reader io.Reader, maxEventBytes int) ([]SSEEvent, error) {
	activity := make(chan struct{}, 128)
	parsed := make(chan parsedSSEMessage, 128)
	err := parseSSE(ctx, reader, StreamOptions{MaxEventBytes: maxEventBytes}, activity, parsed)
	close(parsed)
	events := make([]SSEEvent, 0)
	for message := range parsed {
		if message.event != nil {
			events = append(events, *message.event)
		}
	}
	return events, err
}

func newTestClient(t *testing.T, baseURL string) *Client {
	t.Helper()
	client, err := NewClient(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeClient(t, client) })
	return client
}

func closeClient(t *testing.T, client *Client) {
	t.Helper()
	if err := client.Close(); err != nil {
		t.Errorf("close client: %v", err)
	}
}

func mustCanonical(t *testing.T, value any, maxBytes int) codec.CanonicalJSON {
	t.Helper()
	canonical, err := codec.MarshalCanonical(value, maxBytes)
	if err != nil {
		t.Fatalf("marshal canonical JSON: %v", err)
	}
	return canonical
}
