// Package transport 封装 Resty v3 的 HTTP 和 SSE 基础设施。
package transport

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"resty.dev/v3"

	"easycode/internal/codec"
	"easycode/internal/secret"
)

const (
	// DefaultMaxRequestBytes 限制单个已编译 JSON 请求正文的最大字节数。
	DefaultMaxRequestBytes = 16 << 20
	// DefaultMaxEventBytes 限制单个 SSE event 占用的最大字节数。
	DefaultMaxEventBytes = 4 << 20
	// DefaultIdleTimeout 限制已经建立的流长时间没有任何数据或心跳。
	DefaultIdleTimeout = 5 * time.Minute
)

// Client 统一持有 Resty HTTP 客户端和经过校验的 base URL。
type Client struct {
	baseURL         *url.URL
	http            *resty.Client
	mu              sync.Mutex
	active          map[*streamLifetime]struct{}
	closed          bool
	work            sync.WaitGroup
	bodyCloseFailed bool
	afterFunc       func(time.Duration, func()) *time.Timer
	closeDone       chan struct{}
	closeErr        error
}

// SSERequest 描述一条返回 SSE 流的 HTTP 请求。
type SSERequest struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    codec.CanonicalJSON
}

// StreamOptions 约束单条 SSE 请求的读取边界。
type StreamOptions struct {
	MaxEventBytes int
	IdleTimeout   time.Duration
	// SealAfter 标记候选结束帧，只交付已读入缓冲区的完整尾帧。
	SealAfter func(SSEEvent) bool
	// Probe 非空时收集独立探测证据，禁止重建请求正文。
	Probe *HTTPProbe
}

// NewClient 创建 Resty v3 客户端并校验 base URL。
func NewClient(baseURL string) (*Client, error) {
	parsedBaseURL, err := parseBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	httpClient := resty.New().SetRetryCount(0).SetRedirectPolicy(resty.RedirectNoPolicy())
	httpClient.SetTransport(probeTransport{httpClient.Transport()})
	return &Client{
		baseURL:   parsedBaseURL,
		http:      httpClient,
		active:    make(map[*streamLifetime]struct{}),
		afterFunc: time.AfterFunc,
	}, nil
}

// StreamSSE 发起流式请求并返回单一 owner 管理的有序消息 channel。
func (client *Client) StreamSSE(
	ctx context.Context,
	request SSERequest,
	options StreamOptions,
) (<-chan SSEMessage, error) {
	resolvedURL, err := client.resolveURL(request.Path)
	if err != nil {
		return nil, err
	}

	method := request.Method
	if method == "" {
		method = http.MethodPost
	}
	if err := request.Body.Validate(DefaultMaxRequestBytes); err != nil {
		return nil, fmt.Errorf("streaming request body is invalid: %w", err)
	}
	body := request.Body.Bytes()

	streamCtx, life, err := client.track(ctx)
	if err != nil {
		return nil, err
	}
	requestContext, cancelRequest := context.WithCancel(streamCtx)
	restyRequest := client.http.R().
		SetContext(requestContext).
		SetResponseDoNotParse(true).
		SetRetryCount(0).
		SetBody(bytes.NewReader(body))

	if options.Probe != nil {
		life.probe = options.Probe
		restyRequest.SetContext(context.WithValue(requestContext, probeKey{}, options.Probe)).SetLogger(secret.DiscardLogger{})
	}

	headerNames := make([]string, 0, len(request.Headers))
	for name := range request.Headers {
		headerNames = append(headerNames, name)
	}
	sort.Strings(headerNames)
	for _, name := range headerNames {
		restyRequest.SetHeader(name, request.Headers[name])
	}
	if restyRequest.Header.Get("Content-Type") == "" {
		restyRequest.SetHeader("Content-Type", "application/json")
	}
	if restyRequest.Header.Get("Accept") == "" {
		restyRequest.SetHeader("Accept", "text/event-stream")
	}

	response, err := life.open(ctx, cancelRequest, restyRequest, method, resolvedURL)
	if err != nil {
		cancelRequest()
		var closeErr error
		if response != nil && response.Body != nil {
			closeErr = response.Body.Close()
		}
		life.unregister(closeErr)
		client.work.Done()
		return nil, err
	}
	if options.Probe != nil {
		response.Body = probeDecodedBody{response.Body}
	}
	return superviseSSE(streamCtx, response.Body, normalizeOptions(options), cancelRequest, life), nil
}

func parseBaseURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsedURL, err := url.Parse(trimmed)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" || parsedURL.Hostname() == "" {
		return nil, fmt.Errorf("base URL is invalid")
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("base URL scheme must be http or https")
	}
	if parsedURL.User != nil || strings.ContainsAny(trimmed, "?#") {
		return nil, fmt.Errorf("base URL must not include user info, query, or fragment")
	}
	return parsedURL, nil
}

func (client *Client) resolveURL(endpoint string) (string, error) {
	trimmedEndpoint := strings.TrimSpace(endpoint)
	parsedEndpoint, err := url.Parse(trimmedEndpoint)
	if err != nil || parsedEndpoint.IsAbs() || parsedEndpoint.Host != "" {
		return "", fmt.Errorf("request endpoint must be a relative path")
	}
	if strings.ContainsAny(trimmedEndpoint, "?#") {
		return "", fmt.Errorf("request endpoint must not include query or fragment")
	}
	endpointPath := strings.Trim(parsedEndpoint.EscapedPath(), "/")
	if endpointPath == "" {
		return "", fmt.Errorf("request endpoint is required")
	}

	return appendEndpoint(client.baseURL, endpointPath), nil
}

// 只去掉路径分隔符。解码后再拼接会把租户前缀中的 %2F 变成新的路径层级。
func appendEndpoint(base *url.URL, escapedPath string) string {
	return strings.TrimRight(base.String(), "/") + "/" + escapedPath
}

func normalizeOptions(options StreamOptions) StreamOptions {
	if options.MaxEventBytes <= 0 {
		options.MaxEventBytes = DefaultMaxEventBytes
	}
	if options.IdleTimeout <= 0 {
		options.IdleTimeout = DefaultIdleTimeout
	}
	return options
}
