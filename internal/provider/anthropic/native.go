package anthropic

import (
	"easycode/internal/provider"
	"encoding/json"
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const (
	blockTypeText             = "text"
	blockTypeThinking         = "thinking"
	blockTypeRedactedThinking = "redacted_thinking"
	blockTypeToolUse          = "tool_use"
	blockTypeToolResult       = "tool_result"

	roleUser      = "user"
	roleAssistant = "assistant"
)

// NativeItem 保存 Anthropic Messages 的完成 content block。
// Raw 仅用于在 Anthropic 包内无损回放服务端返回的 opaque block。
type NativeItem struct {
	Type         string          `json:"-"`
	Text         string          `json:"-"`
	Thinking     string          `json:"-"`
	Signature    string          `json:"-"`
	RedactedData string          `json:"-"`
	ID           string          `json:"-"`
	Name         string          `json:"-"`
	Input        json.RawMessage `json:"-"`
	ToolUseID    string          `json:"-"`
	Content      string          `json:"-"`
	IsError      bool            `json:"-"`
	Raw          json.RawMessage `json:"-"`
}

type nativeItemWire struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Data      string          `json:"data,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// MarshalJSON 生成 Messages request 可直接回放的 content block。
func (item NativeItem) MarshalJSON() ([]byte, error) {
	if len(item.Raw) > 0 {
		return append([]byte(nil), item.Raw...), nil
	}
	switch item.Type {
	case blockTypeText:
		return codec.MarshalStable(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{Type: item.Type, Text: item.Text})
	case blockTypeThinking:
		return codec.MarshalStable(struct {
			Type      string `json:"type"`
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
		}{Type: item.Type, Thinking: item.Thinking, Signature: item.Signature})
	case blockTypeRedactedThinking:
		return codec.MarshalStable(struct {
			Type string `json:"type"`
			Data string `json:"data"`
		}{Type: item.Type, Data: item.RedactedData})
	case blockTypeToolUse:
		return codec.MarshalStable(struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}{Type: item.Type, ID: item.ID, Name: item.Name, Input: append(json.RawMessage(nil), item.Input...)})
	case blockTypeToolResult:
		return codec.MarshalStable(struct {
			Type      string `json:"type"`
			ToolUseID string `json:"tool_use_id"`
			Content   string `json:"content"`
			IsError   bool   `json:"is_error,omitempty"`
		}{Type: item.Type, ToolUseID: item.ToolUseID, Content: item.Content, IsError: item.IsError})
	case "":
		return nil, fmt.Errorf("anthropic content block type is required")
	default:
		return nil, fmt.Errorf("anthropic content block type is unsupported")
	}
}

// UnmarshalJSON 解码已知字段并保留完整原始 block。
func (item *NativeItem) UnmarshalJSON(data []byte) error {
	var wire nativeItemWire
	if err := codec.Unmarshal(data, &wire); err != nil {
		return fmt.Errorf("decode Anthropic content block: %w", err)
	}
	if wire.Type == "" {
		return fmt.Errorf("anthropic content block type is required")
	}
	*item = NativeItem{
		Type:         wire.Type,
		Text:         wire.Text,
		Thinking:     wire.Thinking,
		Signature:    wire.Signature,
		RedactedData: wire.Data,
		ID:           wire.ID,
		Name:         wire.Name,
		Input:        append(json.RawMessage(nil), wire.Input...),
		ToolUseID:    wire.ToolUseID,
		Content:      wire.Content,
		IsError:      wire.IsError,
		Raw:          append(json.RawMessage(nil), data...),
	}
	return nil
}

func (item NativeItem) clone() NativeItem {
	item.Input = append(json.RawMessage(nil), item.Input...)
	item.Raw = append(json.RawMessage(nil), item.Raw...)
	return item
}

// nativeMessage 保存下一次 Messages request 使用的原生消息边界。
type nativeMessage struct {
	Role    string       `json:"role"`
	Content []NativeItem `json:"content"`
}

func newUserMessage(text string) nativeMessage {
	return nativeMessage{
		Role: roleUser,
		Content: []NativeItem{{
			Type: blockTypeText,
			Text: text,
		}},
	}
}

func (message nativeMessage) clone() nativeMessage {
	cloned := nativeMessage{Role: message.Role, Content: make([]NativeItem, 0, len(message.Content))}
	for _, item := range message.Content {
		cloned.Content = append(cloned.Content, item.clone())
	}
	return cloned
}

type optionalUint = provider.OptionalUint

// optionalString 区分服务端给出的字符串与缺失字段。
type optionalString struct {
	Value string
	Known bool
}

// rawUsage 原样保存当前文本切片关心的 Anthropic usage 字段。
type rawUsage struct {
	InputTokens              optionalUint
	CacheCreationInputTokens optionalUint
	CacheReadInputTokens     optionalUint
	OutputTokens             optionalUint
	ThinkingTokens           optionalUint
}

func (usage rawUsage) normalized() (domain.SampleUsage, error) {
	if usage.OutputTokens.Known && usage.ThinkingTokens.Known && usage.ThinkingTokens.Value > usage.OutputTokens.Value {
		return domain.SampleUsage{}, fmt.Errorf("thinking usage exceeds output tokens")
	}
	return domain.NewSampleUsage(
		usage.InputTokens.Metric(),
		usage.CacheReadInputTokens.Metric(),
		usage.CacheCreationInputTokens.Metric(),
		usage.OutputTokens.Metric(),
		usage.ThinkingTokens.Metric(),
	)
}

// messageMetadata 保存 response message 自身的信息，不参与下一轮 content 编译。
type messageMetadata struct {
	ID         string
	Model      string
	StopReason optionalString
	Usage      rawUsage
}

type nativeHistoryEntryKind = domain.NativeCommitRole

const (
	nativeHistoryHookFeedback = domain.NativeCommitHookFeedback
	nativeHistorySessionStart = domain.NativeCommitSessionStartContext
	nativeHistoryAsyncContext = domain.NativeCommitAsyncHookContext
	nativeHistorySample       = domain.NativeCommitSample
	nativeHistoryUserInputs   = domain.NativeCommitUserInputs
	nativeHistoryToolOutputs  = domain.NativeCommitToolOutputs
)

// nativeHistoryEntry 是 Messages 原生历史唯一的当前内存模型。
type nativeHistoryEntry struct {
	AgentInput           *nativeMessage
	AgentDelivery        *domain.AgentDelivery
	AsyncInput           *nativeMessage
	AsyncDelivery        *domain.AsyncHookDelivery
	SessionStartInput    *nativeMessage
	SessionStartMetadata *provider.SessionStartMetadata
	FeedbackInput        *nativeMessage
	FeedbackMetadata     *provider.HookFeedbackMetadata
	Kind                 nativeHistoryEntryKind
	TurnID               domain.TurnID
	UserInputs           []nativeMessage
	InputMetadata        *provider.InputMetadata
	Assistant            nativeMessage
	ToolOutputs          nativeMessage
	Metadata             messageMetadata
}

func (entry nativeHistoryEntry) clone() nativeHistoryEntry {
	cloned := nativeHistoryEntry{
		Kind: entry.Kind, Assistant: entry.Assistant.clone(),
		ToolOutputs: entry.ToolOutputs.clone(), Metadata: entry.Metadata,
	}
	cloned.TurnID = entry.TurnID
	if entry.AgentInput != nil {
		input := entry.AgentInput.clone()
		cloned.AgentInput = &input
	}
	if entry.AgentDelivery != nil {
		delivery := *entry.AgentDelivery
		cloned.AgentDelivery = &delivery
	}
	if entry.AsyncInput != nil {
		input := entry.AsyncInput.clone()
		cloned.AsyncInput = &input
	}
	if entry.AsyncDelivery != nil {
		delivery := entry.AsyncDelivery.Clone()
		cloned.AsyncDelivery = &delivery
	}
	if entry.SessionStartInput != nil {
		input := entry.SessionStartInput.clone()
		cloned.SessionStartInput = &input
	}
	if entry.SessionStartMetadata != nil {
		metadata := entry.SessionStartMetadata.Clone()
		cloned.SessionStartMetadata = &metadata
	}
	if entry.FeedbackInput != nil {
		v := entry.FeedbackInput.clone()
		cloned.FeedbackInput = &v
	}
	if entry.FeedbackMetadata != nil {
		v := *entry.FeedbackMetadata
		cloned.FeedbackMetadata = &v
	}
	cloned.UserInputs = make([]nativeMessage, len(entry.UserInputs))
	for i, input := range entry.UserInputs {
		cloned.UserInputs[i] = input.clone()
	}
	if entry.InputMetadata != nil {
		m := entry.InputMetadata.Clone()
		cloned.InputMetadata = &m
	}

	return cloned
}

// CloneNativeEntry 隔离历史持有的可变原生内容。
func (entry nativeHistoryEntry) CloneNativeEntry() nativeHistoryEntry { return entry.clone() }

// NativeRole 返回原生条目在提交时序中的职责。
func (entry nativeHistoryEntry) NativeRole() domain.NativeCommitRole { return entry.Kind }

// NativeTurn 返回提交关联的回合。
func (entry nativeHistoryEntry) NativeTurn() domain.TurnID { return entry.TurnID }

// NativeInputMetadata 返回只读流程消费的输入元数据。
func (entry nativeHistoryEntry) NativeInputMetadata() *provider.InputMetadata {
	return entry.InputMetadata
}

// WithNativeTurn 绑定回放证据中的回合标识。
func (entry nativeHistoryEntry) WithNativeTurn(turn domain.TurnID) nativeHistoryEntry {
	entry.TurnID = turn
	return entry
}

// NativeSessionStartTarget 返回上下文的封闭作用域。
func (entry nativeHistoryEntry) NativeSessionStartTarget() domain.SessionStartTarget {
	if entry.SessionStartMetadata == nil {
		return domain.SessionStartTarget{}
	}
	return entry.SessionStartMetadata.Target
}
