package transport

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type blockedBody struct {
	entered chan struct{}
	closed  chan struct{}
	closes  atomic.Int32
	release chan struct{}
	reads   atomic.Int32
}

func (body *blockedBody) Read([]byte) (int, error) {
	if body.reads.Add(1) == 1 {
		close(body.entered)
	}
	<-body.closed
	return 0, io.EOF
}
func (body *blockedBody) Close() error {
	if body.closes.Add(1) == 1 {
		close(body.closed)
	}
	if body.release != nil {
		<-body.release
		return errors.New("private detail")
	}
	return nil
}

type fixedRoundTripper struct {
	body     io.ReadCloser
	encoding string
	calls    atomic.Int32
	idle     atomic.Int32
}

func (transport *fixedRoundTripper) CloseIdleConnections() { transport.idle.Add(1) }

func (transport *fixedRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	transport.calls.Add(1)
	headers := make(http.Header)
	if transport.encoding != "" {
		headers.Set("Content-Encoding", transport.encoding)
	}
	return &http.Response{StatusCode: 200, Header: headers, Body: transport.body, Request: request}, nil
}

// 延迟向派生上下文传递取消，让响应恰好落在调用者结束和子请求取消之间。
type delayedParent struct {
	context.Context
	release <-chan struct{}
}

func (p delayedParent) Value(any) any { return nil }
func (p delayedParent) AfterFunc(f func()) func() bool {
	return context.AfterFunc(p.Context, func() {
		<-p.release
		f()
	})
}

func TestStreamSSERejectsResponseAfterParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	release := make(chan struct{})
	defer close(release)
	client := newTestClient(t, server.URL)
	request := SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, 1024)}
	stream, err := client.StreamSSE(delayedParent{ctx, release}, request, StreamOptions{})
	if stream != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("response handed off after caller cancellation: stream=%v, err=%v", stream != nil, err)
	}
}

func TestCloseCancelsActualBlockedBody(t *testing.T) {
	client, err := NewClient("https://example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	body := &blockedBody{entered: make(chan struct{}), closed: make(chan struct{}), release: make(chan struct{})}
	transport := &fixedRoundTripper{body: struct {
		io.Reader
		io.Closer
	}{io.MultiReader(strings.NewReader("data: first\n\n"), body), body}}
	client.http.SetTransport(transport)
	request := SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, 1024)}
	messages, err := client.StreamSSE(context.Background(), request, StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-body.entered
	client.BeginClose()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- client.Close() }()
	}
	<-body.closed
	select {
	case <-results:
		t.Fatal("close returned before body cleanup")
	default:
	}
	close(body.release)
	first := <-results
	if first == nil || first != <-results || first != client.Close() || strings.Contains(first.Error(), "private") {
		t.Fatal("expected one safe cleanup failure")
	}
	for range messages {
	}
	if _, err := client.StreamSSE(context.Background(), request, StreamOptions{}); err == nil {
		t.Fatal("closed transport admitted request")
	}
	if body.closes.Load() != 1 || transport.calls.Load() != 1 || transport.idle.Load() != 1 {
		t.Fatal("unexpected request, body close or idle release count")
	}
}

func TestStreamSSEClosesBodyOnGzipDecoderError(t *testing.T) {
	client := newTestClient(t, "https://example.invalid")
	closer := &blockedBody{closed: make(chan struct{})}
	client.http.SetTransport(&fixedRoundTripper{encoding: "gzip", body: struct {
		io.Reader
		io.Closer
	}{strings.NewReader("invalid gzip body"), closer}})
	request := SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, 1024)}
	stream, err := client.StreamSSE(context.Background(), request, StreamOptions{})
	if stream != nil || !errors.Is(err, gzip.ErrHeader) {
		t.Fatalf("invalid gzip started a stream or returned the wrong error: %v", err)
	}
	if closer.closes.Load() != 1 {
		t.Fatal("expected exactly one body close after decoder failure")
	}
}

func TestSSESealDeliversBufferedFramesAndClosesBody(t *testing.T) {
	client := newTestClient(t, "https://example.invalid")
	blocked := &blockedBody{entered: make(chan struct{}), closed: make(chan struct{})}
	reader := io.MultiReader(strings.NewReader("data: terminal\r\n\r\ndata: tail\r\n\r\ndata: incomplete\r\n"), blocked)
	client.http.SetTransport(&fixedRoundTripper{body: struct {
		io.Reader
		io.Closer
	}{reader, blocked}})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	messages, err := client.StreamSSE(ctx, SSERequest{Path: "responses", Body: mustCanonical(t, struct{}{}, 1024)}, StreamOptions{
		SealAfter: func(event SSEEvent) bool { return event.Data == "terminal" },
	})
	if err != nil {
		t.Fatal(err)
	}
	var delivered []string
	for message := range messages {
		if message.Event == nil || message.Err != nil {
			t.Fatalf("seal message = %#v", message)
		}
		delivered = append(delivered, message.Event.Data)
	}
	if strings.Join(delivered, ",") != "terminal,tail" || blocked.reads.Load() != 0 {
		t.Fatalf("seal delivered %q and made %d further reads", delivered, blocked.reads.Load())
	}
	select {
	case <-blocked.closed:
	default:
		t.Fatal("seal closed output before closing the body")
	}
}
