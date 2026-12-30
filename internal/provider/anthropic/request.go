package anthropic

import (
	"encoding/json"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

const maxMessagesRequestBytes = 16 << 20

type thinkingWire struct {
	Type    domain.ThinkingMode    `json:"type"`
	Budget  uint64                 `json:"budget_tokens,omitempty"`
	Display domain.ThinkingDisplay `json:"display,omitempty"`
}

type outputConfigWire struct {
	Effort domain.AnthropicEffort `json:"effort"`
}

// messagesRequest 保存 Messages 原生请求与缓存断点所需的位置。
type messagesRequest struct {
	Thinking          *thinkingWire      `json:"thinking,omitempty"`
	OutputConfig      *outputConfigWire  `json:"output_config,omitempty"`
	ToolChoice        *summaryToolChoice `json:"tool_choice,omitempty"`
	Model             string             `json:"model"`
	System            string             `json:"system,omitempty"`
	Messages          []nativeMessage    `json:"messages"`
	MaxTokens         int                `json:"max_tokens"`
	Tools             []anthropicTool    `json:"tools"`
	Stream            bool               `json:"stream"`
	prefixMessages    int
	lastSampleMessage int
	builtinTools      int
}

type summaryToolChoice struct {
	Type string `json:"type"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

func buildMessagesRequest(model string, sources provider.SamplingSources[nativeHistoryEntry]) messagesRequest {
	messages := make([]nativeMessage, 0, len(sources.History)*2+2)
	if project := sources.Instructions; project != nil {
		messages = append(messages, newUserMessage(project.RenderedText()))
	}
	if sources.Skills.HasEntries() {
		messages = append(messages, newUserMessage(sources.Skills.RenderedText()))
	}
	prefixMessages := len(messages)
	lastSampleMessage := -1
	// 窗口已经是独立快照。请求只重排外层切片，原生内容保持只读。
	for _, entry := range sources.History {
		for message := range nativeRequestMessages(entry) {
			messages = append(messages, message)
		}
		if entry.Kind == nativeHistorySample {
			lastSampleMessage = len(messages) - 1
		}
	}

	facades := sources.Tools.Facades()
	tools := make([]anthropicTool, 0, len(facades))
	builtin := 0
	for _, facade := range facades {
		if facade.Capability() != tool.CapabilityMCP {
			builtin++
		}
		tools = append(tools, anthropicTool{
			Name: facade.Name(), Description: facade.Description(), InputSchema: json.RawMessage(facade.InputSchema()),
		})
	}
	request := messagesRequest{
		Model:             model,
		Messages:          messages,
		System:            sources.ModeInstructions(),
		Tools:             tools,
		Stream:            true,
		prefixMessages:    prefixMessages,
		lastSampleMessage: lastSampleMessage,
		builtinTools:      builtin,
	}
	request.applyInference(sources.Inference)
	return request
}

func (request *messagesRequest) applyInference(settings domain.InferenceSettings) {
	request.MaxTokens = int(settings.MaxOutputTokens())
	t := settings.Thinking()
	if t.Mode() != domain.ThinkingOmit {
		request.Thinking = &thinkingWire{t.Mode(), t.BudgetTokens(), t.Display()}
	}
	if settings.AnthropicEffort() != "" {
		request.OutputConfig = &outputConfigWire{settings.AnthropicEffort()}
	}
}
