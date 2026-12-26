package transport

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"easycode/internal/codec"

	"github.com/coder/websocket"
)

func wsTestClassifier(data []byte) (WSFrameInfo, error) {
	return WSFrameInfo{Name: "test", Terminal: true, Reusable: true}, nil
}
func wsTestBody(t *testing.T) codec.CanonicalJSON {
	t.Helper()
	body, err := codec.MarshalCanonical(struct {
		Type string `json:"type"`
	}{"response.create"}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return body
}
func TestWSClientFramesLimitsAndClose(t *testing.T) {
	for _, test := range []struct {
		name     string
		kind     websocket.MessageType
		data     []byte
		valid    bool
		fragment bool
	}{
		{"text", websocket.MessageText, []byte(`{"text":"中文"}`), true, false},
		{"fragmented", websocket.MessageText, []byte(`{"text":"中文"}`), true, true},
		{name: "peer-close"},
		{"binary", websocket.MessageBinary, []byte(`{}`), false, false},
		{"utf8", websocket.MessageText, []byte{'"', 0xff, '"'}, false, false},
		{"json", websocket.MessageText, []byte(`{"a":`), false, false},
		{"oversized", websocket.MessageText, []byte(`"` + strings.Repeat("a", DefaultMaxEventBytes) + `"`), false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			sent := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer conn.CloseNow()
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
				if test.name == "peer-close" {
					_ = conn.Close(websocket.StatusNormalClosure, "private")
				} else if test.fragment {
					writer, err := conn.Writer(r.Context(), test.kind)
					if err == nil {
						for _, b := range test.data {
							_, _ = writer.Write([]byte{b})
						}
						_ = writer.Close()
					}
				} else {
					_ = conn.Write(r.Context(), test.kind, test.data)
				}
				close(sent)
				_, _, _ = conn.Read(r.Context())
			}))
			defer server.Close()
			client, err := NewWSClient(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			conn, err := client.Open(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := conn.Stream(context.Background(), wsTestBody(t), time.Minute, wsTestClassifier)
			if err != nil {
				t.Fatal(err)
			}
			var event bool
			var failure error
			for message := range stream {
				event = event || message.Event != nil
				if message.Err != nil {
					failure = message.Err
				}
			}
			<-sent
			if test.valid && (!event || failure != nil || conn.Closed()) {
				t.Fatalf("valid frame failed: %v", failure)
			}
			if !test.valid && (failure == nil || !conn.Closed()) {
				t.Fatal("invalid frame was accepted")
			}
			if !test.valid {
				f := InspectFailure(failure)
				if f.Write || (f.Kind == FailureProtocol) != (test.name != "peer-close") || strings.Contains(failure.Error(), "private") {
					t.Fatal("invalid read evidence")
				}
			}
			if first := conn.Close(); first != nil || conn.Close() != first || client.Close() != nil {
				t.Fatal("normal retirement reported a cleanup failure")
			}
		})
	}
}
func TestWSClientActiveCloseAndIdleReuse(t *testing.T) {
	requests := make(chan struct{}, 3)
	release := make(chan struct{})
	handlerDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for n := 0; n < 2; n++ {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
			requests <- struct{}{}
			if n == 0 {
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{}`))
			} else {
				<-release
			}
		}
	}))
	defer server.Close()
	client, _ := NewWSClient(server.URL)
	conn, err := client.Open(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := conn.Stream(context.Background(), wsTestBody(t), time.Minute, wsTestClassifier)
	if err != nil {
		t.Fatal(err)
	}
	for range stream {
	}
	<-requests
	if conn.Closed() {
		t.Fatal("successful sample closed idle connection")
	}
	stream, err = conn.Stream(context.Background(), wsTestBody(t), time.Minute, wsTestClassifier)
	if err != nil {
		t.Fatal(err)
	}
	<-requests
	if _, err := conn.Stream(context.Background(), wsTestBody(t), time.Minute, wsTestClassifier); err == nil {
		t.Fatal("concurrent reader admitted")
	}
	_ = client.Close()
	for range stream {
	}
	select {
	case <-conn.done:
	default:
		t.Fatal("owner did not complete")
	}
	_ = client.Close()
	close(release)
	<-handlerDone
	if _, err := client.Open(context.Background(), nil); err == nil {
		t.Fatal("closed client reopened")
	}
}
func TestWSClientDeadlinesAreInjected(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, _, _ = conn.Read(r.Context())
		close(started)
		<-release
	}))
	defer server.Close()
	client, _ := NewWSClient(server.URL)
	defer client.Close()
	conn, err := client.Open(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	expired := make(chan struct{})
	client.deadline = func(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		if d == 37*time.Second {
			<-started
			close(expired)
			ctx, cancel := context.WithDeadline(parent, time.Unix(0, 0))
			return ctx, cancel
		}
		if d != 30*time.Second {
			t.Errorf("wrong deadline: %s", d)
		}
		return context.WithCancel(parent)
	}
	stream, err := conn.Stream(context.Background(), wsTestBody(t), 37*time.Second, wsTestClassifier)
	if err != nil {
		t.Fatal(err)
	}
	var failure error
	for m := range stream {
		failure = m.Err
	}
	<-expired
	close(release)
	if !IsIdleTimeout(failure) {
		t.Fatalf("idle timeout not reported: %v", failure)
	}
}

func TestWSUpgradeAndWriteFailures(t *testing.T) {
	expire := func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithDeadline(ctx, time.Unix(0, 0))
	}
	rejected := make(chan struct{})
	firstClosed := sync.OnceFunc(func() { close(rejected) })
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/responses":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case "/redirect/responses":
			w.Header().Set("Location", "/private%")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		// 只返回状态，缺失升级头。立即结束响应，避免依赖等待诊断正文。
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusSwitchingProtocols)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			firstClosed()
		}
	}
	server.Start()
	defer server.Close()
	refused, _ := NewWSClient(server.URL)
	if _, err := refused.Open(t.Context(), nil); InspectFailure(err).UpgradeStatus != 401 || refused.Close() != nil {
		t.Fatal("lost rejection")
	}
	select {
	case <-rejected:
	case <-time.After(3 * time.Second):
		t.Fatal("rejected upgrade left an idle connection")
	}

	redirect, _ := NewWSClient(server.URL + "/redirect")
	if _, err := redirect.Open(t.Context(), nil); InspectFailure(err).UpgradeStatus != 307 || redirect.Close() != nil {
		t.Fatal("malformed redirect obscured the upgrade status")
	}

	client, _ := NewWSClient(server.URL + "/private")
	_, err := client.Open(t.Context(), nil)
	if InspectFailure(err) != (Failure{Kind: FailureProtocol, UpgradeStatus: 101}) || strings.Contains(err.Error(), "private") {
		t.Fatal("invalid handshake accepted")
	}
	client.deadline = expire
	_, err = client.Open(t.Context(), nil)
	if InspectFailure(err).Kind != FailureTimeout || client.Close() != nil || len(client.entries) != 0 {
		t.Fatal("upgrade timeout lost")
	}

	client, _ = NewWSClient("https://example.invalid")
	body := &blockedUpgrade{entered: make(chan struct{}), closed: make(chan struct{})}
	client.httpClient.Transport = upgradeRoundTrip{body}
	conn, err := client.Open(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	client.deadline = expire
	stream, err := conn.Stream(t.Context(), wsTestBody(t), time.Minute, wsTestClassifier)
	if err != nil {
		t.Fatal(err)
	}
	if f := InspectFailure((<-stream).Err); f != (Failure{Kind: FailureTimeout, Write: true}) {
		t.Fatal("write timeout lost")
	}
	// 替身即使收到已过期的上下文也返回有效 101，交接点必须自行拒绝。
	late := &blockedUpgrade{closed: make(chan struct{})}
	client.httpClient.Transport = upgradeRoundTrip{late}
	if conn, err := client.Open(t.Context(), nil); conn != nil || InspectFailure(err) != (Failure{Kind: FailureTimeout, UpgradeStatus: 101}) {
		t.Fatal("late upgrade handed off to writer")
	}
	if client.Close() != nil || len(client.entries) != 0 || body.closes != 1 || late.closes != 1 {
		t.Fatal("upgrade not retired")
	}
}

type blockedUpgrade struct {
	entered   chan struct{}
	closed    chan struct{}
	writeOnce sync.Once
	closeOnce sync.Once
	failure   error
	closes    int
}

func (b *blockedUpgrade) Read([]byte) (int, error) { <-b.closed; return 0, net.ErrClosed }
func (b *blockedUpgrade) Write([]byte) (int, error) {
	b.writeOnce.Do(func() { close(b.entered) })
	<-b.closed
	return 0, net.ErrClosed
}
func (b *blockedUpgrade) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	b.closes++
	return b.failure
}

type upgradeRoundTrip struct{ body *blockedUpgrade }

func (r upgradeRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	sum := sha1.Sum([]byte(req.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	headers := make(http.Header)
	headers.Set("Connection", "Upgrade")
	headers.Set("Upgrade", "websocket")
	headers.Set("Sec-WebSocket-Accept", base64.StdEncoding.EncodeToString(sum[:]))
	return &http.Response{StatusCode: 101, Header: headers, Body: r.body}, nil
}
func TestWSClientRetiredCloseFailure(t *testing.T) {
	client, _ := NewWSClient("https://example.invalid")
	for _, mode := range []string{"cancel-write", "idle-failure", "idle-success"} {
		body := &blockedUpgrade{closed: make(chan struct{}), entered: make(chan struct{})}
		if mode != "idle-success" {
			body.failure = errors.New("private")
		}
		client.httpClient = &http.Client{Transport: upgradeRoundTrip{body}}
		conn, err := client.Open(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "cancel-write" {
			ctx, cancel := context.WithCancel(t.Context())
			stream, err := conn.Stream(ctx, wsTestBody(t), time.Minute, wsTestClassifier)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			<-body.entered
			cancel()
			<-conn.done
			if !InspectFailure((<-stream).Err).Write {
				t.Fatal("cancellation lost the blocked write")
			}
		}
		err = conn.Close()
		if (err == nil) != (body.failure == nil) || err != nil && err.Error() != "websocket close failed" || conn.Close() != err || body.closes != 1 {
			t.Fatal("unstable or unsafe connection close")
		}
	}
	err := client.Close()
	if err == nil || err.Error() != "websocket close failed" || client.Close() != err || len(client.entries) != 0 {
		t.Fatal("retired close failure was lost")
	}
}

func TestWSClientCloseUnblocksOriginalWriteOwner(t *testing.T) {
	body := &blockedUpgrade{entered: make(chan struct{}), closed: make(chan struct{})}
	client, _ := NewWSClient("https://example.invalid")
	client.httpClient = &http.Client{Transport: upgradeRoundTrip{body: body}}
	conn, err := client.Open(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := conn.Stream(context.Background(), wsTestBody(t), time.Minute, wsTestClassifier)
	if err != nil {
		t.Fatal(err)
	}
	<-body.entered
	if err := client.Close(); err != nil || len(client.entries) != 0 {
		t.Fatal("client returned before writer retirement")
	}
	for range stream {
	}
	select {
	case <-conn.done:
	default:
		t.Fatal("write owner was abandoned")
	}
	select {
	case <-body.closed:
	default:
		t.Fatal("underlying connection was not closed")
	}
	_ = client.Close()
}
