package provider

import (
	"context"
	"errors"
	"io"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider/transport"
)

const (
	ProbePrompt = "Reply with OK."
	// MaxProbeOutputTokens 是两种探测共用的计费提示和请求上界。
	MaxProbeOutputTokens = 64
	maxProbeEvents       = 1024
	maxProbeBytes        = 4 << 20
)

// ProbeLimit 只考虑明确配置的输出额度，不使用上下文预留或摘要额度。
func ProbeLimit(settings domain.InferenceSettings) uint64 {
	if configured, ok := settings.ExplicitOutput(); ok {
		return min(configured, MaxProbeOutputTokens)
	}
	return MaxProbeOutputTokens
}

// ProbeOutcome 是经过归类的结论。零值仅供尚未完成的归并使用。
type ProbeOutcome string

const (
	ProbeOK            ProbeOutcome = "completed"
	ProbeConnection    ProbeOutcome = "connection_failed"
	ProbeTLS           ProbeOutcome = "tls_failed"
	ProbeAuth          ProbeOutcome = "authentication_rejected"
	ProbeDenied        ProbeOutcome = "access_denied"
	ProbeProxyAuth     ProbeOutcome = "proxy_authentication_required"
	ProbeNotFound      ProbeOutcome = "target_not_found"
	ProbeMethod        ProbeOutcome = "method_rejected"
	ProbeRedirect      ProbeOutcome = "redirect_rejected"
	ProbeLimited       ProbeOutcome = "request_limited"
	ProbeService       ProbeOutcome = "service_error"
	ProbeRejected      ProbeOutcome = "request_rejected"
	ProbeProviderError ProbeOutcome = "provider_error"
	ProbeProtocol      ProbeOutcome = "protocol_error"
	ProbeInterrupted   ProbeOutcome = "stream_incomplete"
	ProbeIncomplete    ProbeOutcome = "generation_incomplete"
	ProbeTimeout       ProbeOutcome = "timeout"
	ProbeCancelled     ProbeOutcome = "cancelled"
	ProbeFailed        ProbeOutcome = "request_failed"
)

type ProbeStage string

const (
	ProbePrepare ProbeStage = "prepare"
	ProbeUpgrade ProbeStage = "upgrade"
	ProbeHTTP    ProbeStage = "http"
	ProbeWrite   ProbeStage = "write"
	ProbeStream  ProbeStage = "stream"
)

type ProbeReason uint8

const (
	ProbeUnspecified ProbeReason = iota
	ProbeOutputLimit
	ProbeRestricted
)

// ProbeReduction 只传递通过原生校验的开始事实、终态及有限原因。
type ProbeReduction struct {
	// CheckTail 只对传输层已封帧的候选完成事件置位，缺少正文时也须排除多余帧。
	CheckTail bool
	Started   bool
	Outcome   ProbeOutcome
	Reason    ProbeReason
}

// ProbeNativeError 只将原生归并器明确识别的服务失败归为服务错误。
func ProbeNativeError(err error) ProbeOutcome {
	if fault.Project(err).Code == fault.CodeProviderRequest {
		return ProbeProviderError
	}
	return ProbeProtocol
}

// ProbeResult 不持有原始错误、服务数据或鉴权。升级与生成各有独立的响应证据。
type ProbeResult struct {
	Started         bool
	Outcome         ProbeOutcome
	Reason          ProbeReason
	Stage           ProbeStage
	Upgrade         ProbeOutcome
	UpgradeStatus   int
	Transport       domain.RequestTransport
	Fallback        domain.CacheFallbackReason
	HTTPStatus      int
	DeliveryUnknown bool
}

func newProbeResult(stage ProbeStage, outcome ProbeOutcome) ProbeResult {
	return ProbeResult{Stage: stage, Outcome: outcome, Fallback: domain.FallbackNone}
}

// ProbeNotStarted 用于本地编译失败或在网络启动前取消。
func ProbeNotStarted(ctx context.Context) ProbeResult {
	return newProbeResult(ProbePrepare, probeOutcome(ctx.Err(), transport.Failure{}, 0, ProbeFailed))
}

// ProbeUpgradeFailure 只在握手失败时调用。额外的取消、期限及 TLS 限制仅约束本次探测。
func ProbeUpgradeFailure(ctx context.Context, err error) (ProbeResult, domain.CacheFallbackReason) {
	failure := transport.InspectFailure(err)
	result := newProbeResult(ProbeUpgrade, probeOutcome(ctx.Err(), failure, failure.UpgradeStatus, ProbeFailed))
	result.UpgradeStatus = failure.UpgradeStatus
	result.Upgrade = probeOutcome(nil, failure, failure.UpgradeStatus, ProbeFailed)
	switch result.Outcome {
	case ProbeCancelled, ProbeTimeout, ProbeTLS:
		return result, domain.FallbackNone
	}
	return result, transport.WebSocketFallback(err)
}

// ProbeExchange 由适配器绑定单次原生归并。调用方负责退出后退役独立连接。
type ProbeExchange func(transport.SSEEvent) ProbeReduction

// HTTP 只在进入实际委托时记录尝试。响应状态优先于压缩或读取失败。
func (exchange ProbeExchange) HTTP(ctx context.Context, open func(context.Context, *transport.HTTPProbe) (<-chan transport.SSEMessage, error)) ProbeResult {
	run, cancel := context.WithCancel(ctx)
	evidence := &transport.HTTPProbe{}
	messages, err := open(run, evidence)
	result := newProbeResult(ProbeHTTP, ProbeFailed)
	result.HTTPStatus = evidence.Status()
	if evidence.Attempted() {
		result.Transport = domain.TransportHTTP
		result.DeliveryUnknown = result.HTTPStatus == 0
	}
	if err != nil {
		cancel()
		other := ProbeFailed
		if result.HTTPStatus >= 200 && result.HTTPStatus < 300 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
			other = ProbeInterrupted
		}
		result.Outcome = probeOutcome(ctx.Err(), transport.InspectFailure(err), result.HTTPStatus, other)
		return result
	}
	return exchange.consume(ctx, cancel, messages, result)
}

// WebSocket 已取得独立连接。请求被交换方接管后即视为可能送达。
func (exchange ProbeExchange) WebSocket(ctx context.Context, open func(context.Context) (<-chan transport.SSEMessage, error)) ProbeResult {
	run, cancel := context.WithCancel(ctx)
	messages, err := open(run)
	result := newProbeResult(ProbeWrite, ProbeFailed)
	result.Upgrade = ProbeOK
	if err != nil {
		cancel()
		result.Outcome = probeOutcome(ctx.Err(), transport.InspectFailure(err), 0, ProbeFailed)
		return result
	}
	result.Transport = domain.TransportWebSocket
	result.DeliveryUnknown = true
	return exchange.consume(ctx, cancel, messages, result)
}

func (exchange ProbeExchange) consume(ctx context.Context, cancel context.CancelFunc, messages <-chan transport.SSEMessage, result ProbeResult) ProbeResult {
	result.Stage = ProbeStream
	remaining := maxProbeBytes
	events := 0
	result.Outcome = ""
	for result.Outcome == "" {
		message, ok := receiveSampleMessage(ctx, messages)
		if ctx.Err() != nil || !ok || message.Err != nil {
			result.failRead(ctx, message.Err)
			break
		}
		if message.Event == nil {
			continue
		}
		result.DeliveryUnknown = false
		events++
		remaining -= len(message.Event.Data)
		if events > maxProbeEvents || remaining < 0 {
			result.Outcome = ProbeProtocol
			break
		}
		step := exchange(*message.Event)
		result.Started, result.Outcome, result.Reason = step.Started, step.Outcome, step.Reason
		if step.CheckTail {
			tail := receiveTerminalTail(ctx, messages)
			if tail.Err != nil {
				result.failRead(ctx, tail.Err)
			} else if tail.Event != nil {
				result.Outcome = ProbeProtocol
			}
		}
	}
	// 接纳后才开始取消和排空，清理期间的父取消不推翻已确定的结论。
	if ctx.Err() != nil {
		result.Outcome = probeOutcome(ctx.Err(), transport.Failure{}, 0, ProbeFailed)
		result.Reason = ProbeUnspecified
	}
	// 取消先唤醒消费者时，写入方可能还未归还第一条错误。只补全阶段，不改写已接纳的结论。
	if err := stopAndDrain(cancel, messages); err != nil && transport.InspectFailure(err).Write {
		result.Stage = ProbeWrite
	}
	return result
}

func (r *ProbeResult) failRead(ctx context.Context, err error) {
	failure := transport.InspectFailure(err)
	other := ProbeInterrupted
	// 非法数据帧也能证明对端已响应，单独的关闭控制帧不能。
	if r.Transport == domain.TransportWebSocket && failure.Kind == transport.FailureProtocol {
		r.DeliveryUnknown = false
	}
	if failure.Write {
		r.Stage = ProbeWrite
		other = ProbeFailed
	}
	r.Outcome = probeOutcome(ctx.Err(), failure, 0, other)
}

func probeOutcome(parentErr error, failure transport.Failure, status int, other ProbeOutcome) ProbeOutcome {
	switch {
	case parentErr == context.DeadlineExceeded:
		return ProbeTimeout
	case parentErr != nil:
		return ProbeCancelled
	case failure.Kind == transport.FailureCancelled:
		return ProbeCancelled
	case failure.Kind == transport.FailureTimeout:
		return ProbeTimeout
	case status >= 300 && status < 400:
		return ProbeRedirect
	case status == 401:
		return ProbeAuth
	case status == 403:
		return ProbeDenied
	case status == 407:
		return ProbeProxyAuth
	case status == 404:
		return ProbeNotFound
	case status == 405:
		return ProbeMethod
	case status == 429:
		return ProbeLimited
	case status >= 500 && status < 600:
		return ProbeService
	case status == 101 && failure.UpgradeStatus == 101:
		return ProbeProtocol
	case status > 0 && (status < 200 || status >= 300):
		return ProbeRejected
	case failure.Kind == transport.FailureProtocol:
		return ProbeProtocol
	case failure.Kind == transport.FailureTLS:
		return ProbeTLS
	case failure.Kind == transport.FailureConnect:
		return ProbeConnection
	default:
		return other
	}
}
