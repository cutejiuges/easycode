package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strconv"
	"sync"

	"easycode/internal/codec"
)

// 读端、写端与进程组独立结束，只有连接所有者能关闭管道。
type pipes interface {
	Input() io.WriteCloser
	Output() io.ReadCloser
	Stop()
	Done() <-chan struct{}
}

type outbound struct {
	canceled <-chan struct{}

	id, method, token      string
	revision               uint64
	sent, retireAfterReply bool
	done                   chan struct{}
	response               message
	err                    error
	progress               Progress
	notify                 chan struct{}
}

type writeFrame struct {
	data    []byte
	request *outbound
	reverse string
	written chan struct{}
}

type rpcPeer struct {
	cancelID                        string
	mu                              sync.Mutex
	active                          *outbound
	next, revision                  uint64
	discovering, connected, stopped bool
	changed                         chan struct{}
	stop                            chan struct{}
	done                            chan struct{}
	writes                          chan writeFrame
	queuedBytes                     int
	reverse                         map[string]bool
}

func startPeer(p pipes) *rpcPeer {
	r := &rpcPeer{changed: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{}), writes: make(chan writeFrame, 8), reverse: make(map[string]bool)}
	go r.own(p)
	return r
}

func (r *rpcPeer) own(p pipes) {
	defer close(r.done)
	read, write := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(read)
		defer r.close()
		reader := bufio.NewReaderSize(p.Output(), 32<<10)
		for {
			m, err := readMessage(reader)
			if err != nil || !r.receive(m) {
				return
			}
		}
	}()
	go func() {
		defer close(write)
		defer r.tryCancel(p.Input())
		defer r.close()
		for {
			select {
			case <-r.stop:
				return
			case frame := <-r.writes:
				if !r.acceptWrite(frame) {
					continue
				}
				if n, e := p.Input().Write(frame.data); e != nil || n != len(frame.data) {
					return
				}
				if frame.written != nil {
					close(frame.written)
				}
			}
		}
	}()
	<-r.stop
	p.Stop()
	p.Output().Close()
	<-read
	<-write
	<-p.Done()
}

func (r *rpcPeer) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

// 来源失效与发送接纳使用同一把锁。只给已发出的调用保留一次答复机会，仍沿用原超时和取消。
func (r *rpcPeer) retire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if q := r.active; q != nil && q.sent && q.method == "tools/call" {
		if !q.retireAfterReply {
			q.retireAfterReply = true
			r.invalidateLocked()
		}
		return
	}
	r.stopLocked()
}

func (r *rpcPeer) stopLocked() {
	if r.stopped {
		return
	}
	r.stopped = true
	r.invalidateLocked()
	close(r.stop)
	if q := r.active; q != nil {
		err := Disconnected
		if q.sent && q.method != "initialize" {
			r.cancelID = q.id
		}
		if q.sent && q.method == "tools/call" {
			err = Uncertain
		}
		r.finishLocked(q, message{}, err)
	}
}

func (r *rpcPeer) invalidateLocked() {
	r.revision++
	close(r.changed)
	r.changed = make(chan struct{})
	if q := r.active; q != nil && !q.sent && q.method == "tools/call" {
		r.finishLocked(q, message{}, DefinitionChanged)
	}
}

func (r *rpcPeer) finishLocked(q *outbound, m message, err error) {
	r.active = nil
	q.response, q.err = m, err
	close(q.done)
}

func (r *rpcPeer) queueLocked(f writeFrame) bool {
	if r.stopped || r.queuedBytes+len(f.data) > 2<<20 {
		return false
	}
	select {
	case r.writes <- f:
		r.queuedBytes += len(f.data)
		return true
	default:
		return false
	}
}

// 仅在单写入者即将写管道时接纳。已进入此边界的部分写入也不能重试。
func (r *rpcPeer) acceptWrite(f writeFrame) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queuedBytes -= len(f.data)
	if r.stopped {
		return false
	}
	if f.reverse != "" {
		if !r.reverse[f.reverse] {
			return false
		}
		r.reverse[f.reverse] = false
	}
	if q := f.request; q != nil {
		if r.active != q {
			return false
		}
		select {
		case <-q.canceled:
			r.finishLocked(q, message{}, BeforeSend)
			return false
		default:
		}
		if q.method == "tools/call" && q.revision != r.revision {
			r.finishLocked(q, message{}, DefinitionChanged)
			return false
		}
		q.sent = true
	}
	return true
}

func (r *rpcPeer) receive(m message) bool {
	if m.method != "" && m.ID != nil {
		reply := envelope{ID: m.ID, Result: json.RawMessage("{}")}
		if m.method != "ping" {
			reply.Result = nil
			reply.Error = json.RawMessage(`{"code":-32601,"message":"Method not found"}`)
		}
		data, e := encodeFrame(reply)
		if e != nil {
			return false
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, seen := r.reverse[m.identity]; seen || len(r.reverse) >= 4096 {
			return false
		}
		r.reverse[m.identity] = true
		return r.queueLocked(writeFrame{data: data, reverse: m.identity})
	}
	if m.method != "" {
		return r.notification(m)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	q := r.active
	if q == nil || !q.sent || m.identity != "n"+q.id {
		return false
	}
	select {
	case <-q.canceled:
		r.stopLocked()
		return false
	default:
	}
	var err error
	if m.Error != nil {
		err = RemoteError
	}
	r.finishLocked(q, m, err)
	if q.retireAfterReply {
		r.stopLocked()
	}
	return !r.stopped
}

func (r *rpcPeer) notification(m message) bool {
	switch m.method {
	case "notifications/tools/list_changed":
		if m.Params != nil && m.Params[0] != '{' {
			return false
		}
		r.mu.Lock()
		if !r.stopped {
			r.invalidateLocked()
		}
		r.mu.Unlock()
	case "notifications/cancelled":
		var args struct {
			ID json.RawMessage `json:"requestId"`
		}
		if codec.UnmarshalExactFields(m.Params, &args) == nil {
			key := rpcID(args.ID)
			r.mu.Lock()
			if r.reverse[key] {
				r.reverse[key] = false
			}
			r.mu.Unlock()
		}
	case "notifications/progress":
		token, p, ok := parseProgress(m.Params)
		if !ok {
			return true
		}
		r.mu.Lock()
		if q := r.active; q != nil && q.sent && q.token == token && p.Value > q.progress.Value {
			q.progress = p
			select {
			case q.notify <- struct{}{}:
			default:
			}
		}
		r.mu.Unlock()
	}
	return true
}

func (r *rpcPeer) begin(ctx context.Context, method string, params []byte, revision uint64, token string) (*outbound, error) {
	r.mu.Lock()
	if r.active != nil || r.next >= maxSafeID {
		r.mu.Unlock()
		return nil, Busy
	}
	r.next++
	id := strconv.FormatUint(r.next, 10)
	r.mu.Unlock()
	name, _ := codec.MarshalStable(method)
	data, e := encodeFrame(envelope{ID: json.RawMessage(id), Method: name, Params: params})
	if e != nil {
		return nil, e
	}
	q := &outbound{canceled: ctx.Done(), id: id, method: method, token: token, revision: revision, done: make(chan struct{}), notify: make(chan struct{}, 1), progress: Progress{Value: -1}}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return nil, Disconnected
	}
	if ctx.Err() != nil {
		return nil, BeforeSend
	}
	if r.active != nil || id != strconv.FormatUint(r.next, 10) {
		return nil, Busy
	}
	if r.revision != revision {
		return nil, DefinitionChanged
	}
	if method == "tools/call" && (!r.connected || r.discovering) {
		return nil, Busy
	}
	if !r.queueLocked(writeFrame{request: q, data: data}) {
		r.stopLocked()
		return nil, Disconnected
	}
	r.active = q
	return q, nil
}

func (r *rpcPeer) cancel(q *outbound) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active != q {
		return
	}
	if !q.sent {
		r.finishLocked(q, message{}, BeforeSend)
		return
	}
	r.stopLocked()
}

func (r *rpcPeer) exchange(ctx context.Context, method string, params []byte, revision uint64, token string, progress func(Progress)) (message, error) {
	q, err := r.begin(ctx, method, params, revision, token)
	if err != nil {
		return message{}, err
	}
	for {
		select {
		case <-ctx.Done():
			r.cancel(q)
		case <-q.done:
		case <-q.notify:
			r.mu.Lock()
			latest, active := q.progress, r.active == q
			r.mu.Unlock()
			if active && progress != nil {
				progress(latest)
			}
			continue
		}
		<-q.done
		return q.response, q.err
	}
}

func (r *rpcPeer) initialized(ctx context.Context) error {
	data, e := encodeFrame(envelope{Method: json.RawMessage(`"notifications/initialized"`)})
	if e != nil {
		return e
	}
	sent := make(chan struct{})
	r.mu.Lock()
	ok := r.queueLocked(writeFrame{data: data, written: sent})
	r.mu.Unlock()
	if !ok {
		return Disconnected
	}
	select {
	case <-r.stop:
		return Disconnected
	case <-ctx.Done():
		return ctx.Err()
	case <-sent:
		return nil
	}
}

// 唯一写入者在退出前至多尝试一次。所有者并发关闭输入使阻塞写立即返回。
func (r *rpcPeer) tryCancel(out io.Writer) {
	r.mu.Lock()
	id := r.cancelID
	r.mu.Unlock()
	if id == "" {
		return
	}
	frame, e := encodeFrame(envelope{Method: json.RawMessage(`"notifications/cancelled"`), Params: json.RawMessage(`{"requestId":` + id + "}")})
	if e == nil {
		out.Write(frame)
	}
}
