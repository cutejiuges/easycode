package openai

import (
	"context"
	"encoding/json"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
)

// 仅列出探测允许发送的字段，避免普通采样的工具、缓存键和推理配置进入请求。
type probeRequest struct {
	Type            string       `json:"type,omitempty"`
	Model           string       `json:"model"`
	Input           []NativeItem `json:"input"`
	MaxOutputTokens uint64       `json:"max_output_tokens"`
	Store           bool         `json:"store"`
	Stream          bool         `json:"stream,omitempty"`
}

// Probe 只发一次全量请求。独立连接不参与对话续写或传输选择记录。
func (instance *Provider) Probe(ctx context.Context) provider.ProbeResult {
	request := probeRequest{Model: instance.config.Model, Input: []NativeItem{NewUserItem(provider.ProbePrompt)}, MaxOutputTokens: provider.ProbeLimit(instance.config.Inference), Stream: true}
	body, err := codec.MarshalCanonical(request, maxResponsesRequestBytes)
	if err != nil {
		return provider.ProbeNotStarted(ctx)
	}
	httpProbe := func() provider.ProbeResult {
		exchange := newProbeReducer(true)
		return exchange.HTTP(ctx, func(run context.Context, evidence *transport.HTTPProbe) (<-chan transport.SSEMessage, error) {
			return instance.streamResponses(run, body, true, evidence)
		})
	}
	if instance.config.CachePolicy.Transport() != domain.OpenAIWebSocketAuto {
		return httpProbe()
	}

	request.Type, request.Stream = "response.create", false
	create, err := codec.MarshalCanonical(request, maxResponsesRequestBytes)
	if err != nil || ctx.Err() != nil {
		return provider.ProbeNotStarted(ctx)
	}
	conn, err := instance.openWebSocket(ctx)
	if err != nil {
		upgrade, reason := provider.ProbeUpgradeFailure(ctx, err)
		if reason == domain.FallbackNone {
			return upgrade
		}
		result := httpProbe()
		result.Upgrade, result.UpgradeStatus = upgrade.Upgrade, upgrade.UpgradeStatus
		if result.Transport == domain.TransportHTTP {
			result.Fallback = reason
		}
		return result
	}
	defer conn.Close()
	exchange := newProbeReducer(false)
	return exchange.WebSocket(ctx, func(run context.Context) (<-chan transport.SSEMessage, error) {
		return conn.Stream(run, create, instance.config.StreamIdleTimeout, classifyWebsocketFrame)
	})
}

// 只观察通过原生归并的助手完成项。增量、进度和推理都不能证明最终文本存在。
func newProbeReducer(seal bool) provider.ProbeExchange {
	reducer := newResponsesStreamReducer()
	var text, conflict bool
	return func(event transport.SSEEvent) provider.ProbeReduction {
		started := reducer.created
		item, err := reducer.reduce(event)
		result := provider.ProbeReduction{Started: reducer.created}
		switch {
		case item.reference != nil && !item.reference.validProbeUsage():
			// 开始元数据本身不合法时，不能将它算作有效的原生开始。
			result.Started = started
			result.Outcome = provider.ProbeProtocol
		case item.incomplete:
			result.Outcome = provider.ProbeIncomplete
			result.Reason = incompleteReason(item.reference.Incomplete)
		case err != nil:
			result.Outcome = provider.ProbeNativeError(err)
		case item.native != nil && item.native.Type == "message" && item.native.Role == "assistant":
			var metadata struct {
				Status json.RawMessage `json:"status"`
				Phase  *string         `json:"phase"`
			}
			if codec.UnmarshalExactFields(item.native.Raw, &metadata) != nil || !completedStatus(metadata.Status) {
				conflict = true
			}
			if metadata.Phase == nil || *metadata.Phase == "final_answer" {
				text = text || strings.TrimSpace(projectItemText(*item.native, "assistant", "output_text")) != ""
			}
		case item.completed:
			switch {
			case conflict || !reducer.completionConfirmed || reducer.completionError:
				result.Outcome = provider.ProbeProtocol
			case !text:
				result.Outcome = provider.ProbeIncomplete
			default:
				result.Outcome = provider.ProbeOK
			}
			result.CheckTail = seal && result.Outcome != provider.ProbeProtocol
		}
		return result
	}
}

// 开始与失败终态都可能提供用量，沿用完成帧的归一化规则，不改变普通采样错误。
func (reference responseReference) validProbeUsage() bool {
	if len(reference.Usage) == 0 {
		return true
	}
	var usage *responsesUsageWire
	if codec.UnmarshalExactFields(reference.Usage, &usage) != nil {
		return false
	}
	_, err := decodeResponsesUsage(usage).normalized()
	return err == nil
}

func incompleteReason(raw json.RawMessage) provider.ProbeReason {
	var details struct {
		Reason string `json:"reason"`
	}
	if len(raw) > 0 && codec.UnmarshalExactFields(raw, &details) == nil {
		switch details.Reason {
		case "max_output_tokens":
			return provider.ProbeOutputLimit
		case "content_filter":
			return provider.ProbeRestricted
		}
	}
	return provider.ProbeUnspecified
}
