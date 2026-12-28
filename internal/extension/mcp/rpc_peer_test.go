package mcp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"easycode/internal/codec"
)

type testPipes struct {
	in   *io.PipeWriter
	out  *io.PipeReader
	done chan struct{}
}

func (p testPipes) Input() io.WriteCloser { return p.in }
func (p testPipes) Output() io.ReadCloser { return p.out }
func (p testPipes) Stop()                 { p.in.Close(); close(p.done) }
func (p testPipes) Done() <-chan struct{} { return p.done }
func connectTest(t *testing.T) (*rpcPeer, func() message, func(string)) {
	t.Helper()
	input, w := io.Pipe()
	r, output := io.Pipe()
	peer := startPeer(testPipes{in: w, out: r, done: make(chan struct{})})
	t.Cleanup(func() { peer.close(); input.Close(); output.Close(); <-peer.done })
	read := bufio.NewReaderSize(input, 16)
	return peer, func() message {
			t.Helper()
			m, e := readMessage(read)
			if e != nil {
				t.Fatal(e)
			}
			return m
		}, func(body string) {
			t.Helper()
			if _, e := io.WriteString(output, `{"jsonrpc":"2.0",`+body+"}\r\n"); e != nil {
				t.Fatal(e)
			}
		}
}

func TestRPCDiscovery(t *testing.T) {
	peer, read, send := connectTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	type outcome struct {
		list listing
		err  error
	}
	results := make(chan outcome, 1)
	discover := func(initial bool) { l, e := peer.discover(ctx, "test", initial); results <- outcome{l, e} }
	go discover(true)
	init := read()
	if init.method != "initialize" || init.identity != "n1" || !strings.Contains(string(init.Params), negotiatedVersion) {
		t.Fatal("missing handshake")
	}
	for _, id := range []string{"1", `"1"`} {
		send(`"id":` + id + `,"method":"ping"`)
		if reply := read(); string(reply.ID) != id || string(reply.Result) != "{}" {
			t.Fatal("reverse collision")
		}
	}
	send(`"id":0,"method":"sampling/createMessage"`)
	if read().Error == nil {
		t.Fatal("unsupported reverse call")
	}
	send(`"method":"notifications/cancelled","params":{"requestId":1}`)
	send(`"id":1,"result":{"serverInfo":{"name":"demo","version":"1"},"protocolVersion":"2025-11-25","capabilities":{"tools":{"listChanged":false}}}`)
	if read().method != "notifications/initialized" || read().identity != "n2" {
		t.Fatal("initialization order")
	}
	send(`"id":2,"result":{"tools":[],"nextCursor":""}`)
	if m := read(); m.identity != "n3" || string(m.Params) != `{"cursor":""}` {
		t.Fatal("empty cursor lost")
	}
	send(`"id":3,"result":{"tools":[{"name":"lookup","description":"演示"}]}`)
	first := <-results
	if first.err != nil || len(first.list.items) != 1 {
		t.Fatal("discovery", first.err)
	}
	go discover(false)
	if read().identity != "n4" {
		t.Fatal("id reuse")
	}
	<-first.list.changed
	if _, err := peer.discover(ctx, "test", false); err != Busy {
		t.Fatal("refresh reentry")
	}
	send(`"method":"notifications/tools/list_changed"`)
	send(`"id":4,"result":{"tools":[]}`)
	if result := <-results; result.err != DefinitionChanged || len(result.list.items) > 0 {
		t.Fatal("stale discovery")
	}
	go discover(false)
	for i, c := range []string{"a", "b", "a"} {
		if read().method != "tools/list" {
			t.Fatal("pagination")
		}
		send(fmt.Sprintf(`"id":%d,"result":{"tools":[],"nextCursor":%q}`, 5+i, c))
	}
	if result := <-results; result.err != ProtocolFailure {
		t.Fatal("cursor cycle")
	}
	go discover(false)
	if read().identity != "n8" {
		t.Fatal("fresh budget")
	}
	send(`"id":8,"result":{"tools":[]}`)
	latest := <-results
	if latest.err != nil || len(latest.list.items) != 0 {
		t.Fatal("valid empty list")
	}
	send(`"method":"ping","id":1`)
	<-peer.done
}

func TestRPCCompletion(t *testing.T) {
	peer, read, send := connectTest(t)
	peer.mu.Lock()
	peer.connected = true
	peer.mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	progress := make(chan Progress, 4)
	result := make(chan error, 1)
	go func() {
		raw, err := peer.call(ctx, 0, "lookup", []byte(`{"x":1}`), func(p Progress) { progress <- p })
		if err == nil && string(raw) != `{"content":[]}` {
			err = ProtocolFailure
		}
		result <- err
	}()
	req := read()
	var args callParams
	if codec.UnmarshalRecord(req.Params, &args) != nil || string(args.Arguments) != `{"x":1}` || args.Meta.Token == "" {
		t.Fatal("call parameters")
	}
	report := func(token, value string) {
		send(fmt.Sprintf(`"method":"notifications/progress","params":{"progressToken":%q,"progress":%s,"total":4,"message":"private"}`, token, value))
	}
	report("wrong", "1")
	report(args.Meta.Token, "1.5")
	if p := <-progress; p.Value != 1.5 || p.Total != 4 {
		t.Fatal("progress")
	}
	report(args.Meta.Token, "1")
	report(args.Meta.Token, "5")
	report(args.Meta.Token, "4")
	if p := <-progress; p.Value != 4 {
		t.Fatal("invalid progress")
	}
	send(`"method":"notifications/tools/list_changed"`)
	select {
	case <-result:
		t.Fatal("premature completion")
	default:
	}
	send(`"id":1,"result":{"content":[]}`)
	send(`"method":"ping","id":"barrier"`)
	read()
	cancel()
	if err := <-result; err != nil {
		t.Fatal("lost accepted response", err)
	}
	report(args.Meta.Token, "4")
	if len(progress) != 0 {
		t.Fatal("late progress")
	}
	if _, err := peer.call(t.Context(), 0, "lookup", []byte("{}"), nil); err != DefinitionChanged {
		t.Fatal("reused old selection")
	}
	send(`"id":"1","result":{}`)
	<-peer.done
}

func TestRPCCancellation(t *testing.T) {
	// 模拟对端只读了第一个字节，其余写入阻塞在管道中。
	in, w := io.Pipe()
	out, server := io.Pipe()
	defer in.Close()
	defer server.Close()
	peer := startPeer(testPipes{in: w, out: out, done: make(chan struct{})})
	peer.mu.Lock()
	peer.connected = true
	peer.mu.Unlock()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	call := make(chan error, 1)
	go func() { _, err := peer.call(ctx, 0, "lookup", []byte("{}"), nil); call <- err; close(call) }()
	var prefix [1]byte
	if _, err := io.ReadFull(in, prefix[:]); err != nil {
		t.Fatal(err)
	}
	stop()
	if err := <-call; err != Uncertain {
		t.Fatal("partial write was retried", err)
	}
	<-peer.done

	for _, sent := range []bool{false, true} {
		p := &rpcPeer{writes: make(chan writeFrame, 8), stop: make(chan struct{}), changed: make(chan struct{}), connected: true}
		q, e := p.begin(t.Context(), "tools/call", []byte("{}"), 0, "p")
		if e != nil {
			t.Fatal(e)
		}
		frame := <-p.writes
		if sent && !p.acceptWrite(frame) {
			t.Fatal("write admission")
		}
		p.cancel(q)
		<-q.done
		if sent && q.err != Uncertain || !sent && (q.err != BeforeSend || p.acceptWrite(frame)) {
			t.Fatal("wrong cancellation", q.err)
		}
	}
	p := &rpcPeer{writes: make(chan writeFrame, 8)}
	for range 8 {
		if !p.queueLocked(writeFrame{data: []byte("frame")}) {
			t.Fatal("queue")
		}
	}
	if p.queueLocked(writeFrame{}) {
		t.Fatal("overflow")
	}
	for _, s := range []string{`{"jsonrpc":"2.0","id":1,"id":2,"result":{}}` + "\n", `{"jsonrpc":"2.0","id":1,"result":{}}`, strings.Repeat(" ", maxFrame+1) + "\n", `{"jsonrpc":"2.0","method":"ping","params":[` + strings.Repeat("1,", 32768) + "1]}\n"} {
		if _, err := readMessage(bufio.NewReaderSize(strings.NewReader(s), 257)); err == nil {
			t.Fatal("accepted invalid frame")
		}
	}
}
