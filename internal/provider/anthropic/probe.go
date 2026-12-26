package anthropic

import (
	"context"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
)

type probeRequest struct {
	Model     string          `json:"model"`
	Messages  []nativeMessage `json:"messages"`
	MaxTokens uint64          `json:"max_tokens"`
	Stream    bool            `json:"stream"`
}

// Probe 复用 Messages 的鉴权和事件归并，不构造普通会话请求或缓存断点。
func (instance *Provider) Probe(ctx context.Context) provider.ProbeResult {
	body, err := codec.MarshalCanonical(probeRequest{
		Model: instance.config.Model, Messages: []nativeMessage{newUserMessage(provider.ProbePrompt)},
		MaxTokens: provider.ProbeLimit(instance.config.Inference), Stream: true,
	}, maxMessagesRequestBytes)
	if err != nil {
		return provider.ProbeNotStarted(ctx)
	}
	exchange := newProbeReducer()
	return exchange.HTTP(ctx, func(run context.Context, evidence *transport.HTTPProbe) (<-chan transport.SSEMessage, error) {
		return instance.streamMessages(run, body, evidence)
	})
}

// 只计入已闭合的文本增量。块结束后仍须等待最终停止原因和 message_stop。
func newProbeReducer() provider.ProbeExchange {
	reducer := newStreamReducer()
	text := false
	return func(event transport.SSEEvent) provider.ProbeReduction {
		block, err := reducer.reduce(event)
		result := provider.ProbeReduction{Started: reducer.messageStarted}
		switch {
		case err != nil:
			result.Outcome = provider.ProbeNativeError(err)
		case block.native != nil && block.native.Type == blockTypeText:
			text = text || strings.TrimSpace(block.native.Text) != ""
		case block.complete:
			stop := reducer.metadata.StopReason
			result.Outcome = provider.ProbeIncomplete
			switch {
			case text && (!stop.Known || stop.Value == "end_turn"):
				result.Outcome = provider.ProbeOK
			case stop.Value == "max_tokens":
				result.Reason = provider.ProbeOutputLimit
			case stop.Value == "refusal":
				result.Reason = provider.ProbeRestricted
			}
		}
		return result
	}
}
