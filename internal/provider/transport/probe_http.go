package transport

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

// HTTPProbe 仅供一次独立探测使用。StreamSSE 返回后即可读取建立事实。
type HTTPProbe struct {
	attempted   bool
	status      int
	rejected    bool
	closeFailed bool
}

// Attempted 表示已将生成请求交给实际传输，不代表服务端已接收。
func (p *HTTPProbe) Attempted() bool { return p.attempted }

// Status 返回实际取得的响应状态，零表示没有响应证据。
func (p *HTTPProbe) Status() int { return p.status }

type probeKey struct{}

var errProbeResponse = errors.New("invalid streaming response")

// probeTransport 在 Resty 读取压缩头之前处理拒绝证据。普通请求直接委托。
type probeTransport struct{ next http.RoundTripper }

func (t probeTransport) CloseIdleConnections() {
	if closer, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func (t probeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	p, ok := ctx.Value(probeKey{}).(*HTTPProbe)
	if !ok {
		return t.next.RoundTrip(req)
	}
	if err := ctx.Err(); err != nil {
		_ = req.Body.Close()
		return nil, err
	}
	// bytes.Reader 会让 HTTP/2 在部分流错误后重建正文。保留原长度和字节，只撤掉重建入口。
	once := req.WithContext(ctx)
	once.GetBody = nil
	p.attempted = true
	resp, err := t.next.RoundTrip(once)
	if resp == nil || err != nil {
		return resp, err
	}
	p.status = resp.StatusCode
	local := *resp
	if resp.Body != nil {
		local.Body = observeClose(resp.Body, func(err error) { p.closeFailed = err != nil })
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !validProbeStream(resp) {
		p.rejected = true
		local.Header = resp.Header.Clone()
		local.Header.Del("Location")
		local.Header.Del("Content-Encoding")
	}
	return &local, nil
}

func validProbeStream(resp *http.Response) bool {
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusResetContent {
		return false
	}
	if values := resp.Header.Values("Content-Type"); len(values) > 0 {
		kind, _, err := mime.ParseMediaType(values[0])
		if len(values) != 1 || err != nil || kind != "text/event-stream" {
			return false
		}
	}
	enc := resp.Header.Values("Content-Encoding")
	if len(enc) == 0 {
		return true
	}
	switch strings.ToLower(enc[0]) {
	case "identity", "gzip", "deflate":
		return len(enc) == 1
	}
	return false
}

// 解压器可能同时返回字节和校验失败。不能让缓冲读取先接纳损坏数据里的终态，
// 也不能为了取得未来的校验结果越过封帧边界继续读网络。
type probeDecodedBody struct{ io.ReadCloser }

func (b probeDecodedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && n > 0 && corruptEncoding(err) {
		return 0, err
	}
	return n, err
}
