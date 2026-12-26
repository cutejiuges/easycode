package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"github.com/coder/websocket"
)

// WSFrameInfo 是 Provider 对事件边界的纯解析结果。
type WSFrameInfo struct {
	Name     string
	Terminal bool
	Reusable bool
}

// WSFrameClassifier 只解析有界事件，不执行外部操作。
type WSFrameClassifier func([]byte) (WSFrameInfo, error)

// WSClient 持有实例级连接登记和最终关闭信号。
type WSClient struct {
	mu         sync.Mutex
	endpoint   string
	entries    map[*WSConnection]struct{}
	work       sync.WaitGroup
	closed     bool
	done       chan struct{}
	err        error
	deadline   func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	httpClient *http.Client
}

// WSConnection 是由单个 Conversation 拥有的连接和活动请求状态。
type WSConnection struct {
	mu          sync.Mutex
	client      *WSClient
	raw         *websocket.Conn
	opening     context.CancelFunc
	cancel      context.CancelFunc
	activeDone  chan struct{}
	closed      bool
	done        chan struct{}
	finishOnce  sync.Once
	socketClose closeGate
	closeErr    error
}

var (
	errWSWrite        = errors.New("websocket request write failed")
	errWSWriteTimeout = errors.New("websocket request write timed out")
	errWSFrame        = errors.New("websocket event is invalid")
	errWSClose        = errors.New("websocket close failed")
)

type wsOpenError struct {
	evidence  Failure
	fallback  domain.CacheFallbackReason
	cancelled error
}

func (e *wsOpenError) Error() string { return "websocket connection failed" }
func (e *wsOpenError) Unwrap() error { return e.cancelled }

// WebSocketFallback 返回仅在生成请求写入前允许的回退原因。
func WebSocketFallback(err error) domain.CacheFallbackReason {
	var failure *wsOpenError
	if errors.As(err, &failure) {
		return failure.fallback
	}
	return domain.FallbackNone
}

// NewWSClient 只校验并构造连接登记，不打开网络。
func NewWSClient(baseURL string) (*WSClient, error) {
	parsed, err := parseBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme == "https" {
		parsed.Scheme = "wss"
	} else {
		parsed.Scheme = "ws"
	}
	// 握手失败时库会读完短响应。禁止将这条 HTTP 连接交回进程共享池。
	// 升级成功后由 WSConnection 独占底层连接，会话仍可复用该连接。
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return &WSClient{
		endpoint: appendEndpoint(parsed, "responses"),
		entries:  make(map[*WSConnection]struct{}),
		done:     make(chan struct{}),
		deadline: context.WithTimeout,
		httpClient: &http.Client{
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				DialContext:         dialer.DialContext,
				TLSHandshakeTimeout: 10 * time.Second,
				DisableKeepAlives:   true,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// 每次升级独立取证。net/http 在调用 CheckRedirect 前就会解析 Location，
// 格式错误会丢掉整份响应。这里只保留拒绝状态，不读取诊断正文。
type wsUpgradeTransport struct {
	next http.RoundTripper
	conn *WSConnection
}

func (t wsUpgradeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	local := *resp
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		local.Header = resp.Header.Clone()
		local.Header.Del("Location")
	}
	if resp.Body != nil {
		body := observeClose(resp.Body, t.conn.recordClose)
		local.Body = body
		// 升级校验需要真实的双向流。不能为只读的错误响应伪造写入能力。
		if socket, ok := resp.Body.(io.ReadWriteCloser); ok && resp.StatusCode == http.StatusSwitchingProtocols {
			local.Body = struct {
				io.ReadCloser
				io.Writer
			}{body, socket}
		}
	}
	return &local, nil
}

// Open 显式建立并登记一条可取消的连接。
func (client *WSClient) Open(ctx context.Context, headers http.Header) (*WSConnection, error) {
	if ctx == nil {
		return nil, fmt.Errorf("websocket context is required")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	dialCtx, cancel := client.deadline(ctx, 30*time.Second)
	conn := &WSConnection{client: client, opening: cancel, done: make(chan struct{})}
	client.mu.Lock()
	if client.closed {
		client.mu.Unlock()
		cancel()
		return nil, fmt.Errorf("websocket client is closed")
	}
	client.entries[conn] = struct{}{}
	client.work.Add(1)
	client.mu.Unlock()
	httpClient := *client.httpClient
	httpClient.Transport = wsUpgradeTransport{httpClient.Transport, conn}
	raw, response, err := websocket.Dial(dialCtx, client.endpoint, &websocket.DialOptions{
		HTTPClient: &httpClient, HTTPHeader: headers.Clone(), CompressionMode: websocket.CompressionDisabled,
	})
	dialErr := dialCtx.Err()
	cancel()
	if err == nil {
		raw.SetReadLimit(DefaultMaxEventBytes)
	}
	// 连接返回和取消可能同时发生。已过期的升级不能移交给后续写入。
	callerErr := ctx.Err()
	conn.mu.Lock()
	conn.raw = raw
	conn.opening = nil
	conn.closed = conn.closed || err != nil || dialErr != nil || callerErr != nil
	closed := conn.closed
	conn.mu.Unlock()
	if closed {
		conn.closeSocket()
		conn.finish()
		return nil, upgradeFailure(response, err, dialErr, callerErr)
	}
	return conn, nil
}

func upgradeFailure(response *http.Response, err, dialErr, callerErr error) error {
	failure := &wsOpenError{fallback: domain.FallbackNone, evidence: Failure{Kind: failureKind(err)}, cancelled: callerErr}
	if response != nil {
		failure.evidence.UpgradeStatus = response.StatusCode
		switch response.StatusCode {
		case 404, 405, 426:
			failure.fallback = domain.FallbackHandshake
		default:
			if response.StatusCode < 300 {
				failure.evidence.Kind = FailureProtocol
			}
		}
	} else if connectionUnavailable(err) {
		failure.fallback = domain.FallbackConnect
	}
	if dialErr != nil {
		failure.evidence.Kind = failureKind(dialErr)
	} else if err == nil {
		failure.evidence.Kind = FailureCancelled
	}
	if callerErr != nil || dialErr == context.Canceled {
		failure.fallback = domain.FallbackNone
	}
	return failure
}

func (conn *WSConnection) finish() {
	conn.finishOnce.Do(func() {
		conn.mu.Lock()
		err := conn.closeErr
		conn.mu.Unlock()

		// 结果与注销一并发布，单连接完成后不再改动登记表。
		client := conn.client
		client.mu.Lock()
		if client.err == nil {
			client.err = err
		}
		delete(client.entries, conn)
		client.mu.Unlock()
		close(conn.done)
		client.work.Done()
	})
}
func (conn *WSConnection) closeSocket() {
	conn.mu.Lock()
	raw := conn.raw
	conn.mu.Unlock()
	if raw == nil {
		return
	}
	conn.socketClose.run(func() {
		conn.recordClose(raw.CloseNow())
	})
}

func (conn *WSConnection) recordClose(err error) {
	if err == nil || alreadyClosedSocket(err) {
		return
	}
	conn.mu.Lock()
	conn.closeErr = errWSClose
	conn.mu.Unlock()
}

// 对端已发关闭帧时 CloseNow 可能只返回带包装的 net.ErrClosed。
// 只穿透单因包装，组合错误仍须报告。
func alreadyClosedSocket(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if err == net.ErrClosed {
			return true
		}
	}
	return false
}

// requestStop 只发取消并判定空闲连接的退役责任，物理关闭可在整批取消后执行。
func (conn *WSConnection) requestStop() bool {
	conn.mu.Lock()
	if conn.closed {
		conn.mu.Unlock()
		return false
	}
	conn.closed = true
	opening, cancel, active := conn.opening, conn.cancel, conn.activeDone
	conn.mu.Unlock()
	if opening != nil {
		opening()
	}
	if cancel != nil {
		cancel()
	}
	return opening == nil && active == nil
}

func (conn *WSConnection) stop() {
	idle := conn.requestStop()
	conn.closeSocket()
	if idle {
		conn.finish()
	}
}

// Close 请求取消底层读写，等待原 owner 完成，并保留最终结果。
func (conn *WSConnection) Close() error {
	if conn == nil {
		return nil
	}
	conn.stop()
	<-conn.done
	conn.mu.Lock()
	err := conn.closeErr
	conn.mu.Unlock()
	return err
}

// Closed 返回有界内存状态，不访问网络。
func (conn *WSConnection) Closed() bool {
	if conn == nil {
		return true
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return conn.closed
}

// Close 先取消所有登记资源，再等待既有最终完成信号。
func (client *WSClient) Close() error {
	client.mu.Lock()
	if client.closed {
		done := client.done
		client.mu.Unlock()
		<-done
		return client.err
	}
	client.closed = true
	type entry struct {
		conn *WSConnection
		idle bool
	}
	entries := make([]entry, 0, len(client.entries))
	for conn := range client.entries {
		entries = append(entries, entry{conn: conn})
	}
	client.mu.Unlock()
	for i := range entries {
		entries[i].idle = entries[i].conn.requestStop()
	}
	for _, e := range entries {
		e.conn.closeSocket()
		if e.idle {
			e.conn.finish()
		}
	}
	// 停止接纳后计数只减不增，也覆盖已注销、尚未通知单连接等待者的窗口。
	client.work.Wait()
	client.httpClient.CloseIdleConnections()
	close(client.done)
	return client.err
}

// Stream 由唯一请求 owner 发送一条生成请求并读取到原生终态。
func (conn *WSConnection) Stream(ctx context.Context, body codec.CanonicalJSON, idle time.Duration, classify WSFrameClassifier) (<-chan SSEMessage, error) {
	if ctx == nil || classify == nil {
		return nil, fmt.Errorf("websocket stream input is invalid")
	}
	if err := body.Validate(DefaultMaxRequestBytes); err != nil {
		return nil, fmt.Errorf("websocket request is invalid")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	conn.mu.Lock()
	if conn.closed || conn.raw == nil || conn.activeDone != nil {
		conn.mu.Unlock()
		cancel()
		return nil, fmt.Errorf("websocket connection is unavailable")
	}
	conn.cancel = cancel
	conn.activeDone = done
	raw := conn.raw
	conn.mu.Unlock()
	output := make(chan SSEMessage, 1)
	go conn.exchange(runCtx, cancel, raw, body, idle, classify, done, output)
	return output, nil
}
func (conn *WSConnection) exchange(ctx context.Context, cancel context.CancelFunc, raw *websocket.Conn, body codec.CanonicalJSON, idle time.Duration, classify WSFrameClassifier, done chan struct{}, output chan<- SSEMessage) {
	reusable := false
	defer func() {
		cancel()
		conn.mu.Lock()
		if !reusable {
			conn.closed = true
		}
		closed := conn.closed
		conn.mu.Unlock()
		if closed {
			conn.closeSocket()
		}
		conn.mu.Lock()
		conn.cancel = nil
		conn.activeDone = nil
		close(output)
		close(done)
		closed = conn.closed
		conn.mu.Unlock()
		if closed {
			conn.closeSocket()
			conn.finish()
		}
	}()

	emitError := func(err error) {
		select {
		case output <- SSEMessage{Err: err}:
		case <-ctx.Done():
		}
	}
	writeCtx, stopWrite := conn.client.deadline(ctx, 30*time.Second)
	err := writeCtx.Err()
	if err == nil {
		err = raw.Write(writeCtx, websocket.MessageText, body.Bytes())
	}
	writeExpired := writeCtx.Err() == context.DeadlineExceeded
	stopWrite()
	if err != nil || writeExpired {
		if writeExpired || failureKind(err) == FailureTimeout {
			err = errWSWriteTimeout
		} else {
			err = errWSWrite
		}
		// 写失败是唯一的首条消息，缓冲位必定空闲。取消时也留给排空方判断阶段。
		output <- SSEMessage{Err: err}
		return
	}
	for {
		readCtx, stopRead := conn.client.deadline(ctx, idle)
		kind, data, readErr := raw.Read(readCtx)
		timedOut := readCtx.Err() == context.DeadlineExceeded
		stopRead()
		if readErr != nil {
			if timedOut && ctx.Err() == nil {
				emitError(errIdleTimeout)
			} else if errors.Is(readErr, websocket.ErrMessageTooBig) {
				emitError(errWSFrame)
			} else {
				emitError(fmt.Errorf("websocket stream read failed"))
			}
			return
		}
		if kind != websocket.MessageText || len(data) > DefaultMaxEventBytes || !utf8.Valid(data) || codec.ValidateJSON(data) != nil {
			emitError(errWSFrame)
			return
		}
		info, err := classify(data)
		if err != nil {
			emitError(errWSFrame)
			return
		}
		if info.Terminal {
			reusable = info.Reusable
		}
		select {
		case output <- SSEMessage{Event: &SSEEvent{Name: info.Name, Data: string(data)}}:
		case <-ctx.Done():
			reusable = false
			return
		}
		if info.Terminal {
			return
		}
	}
}
