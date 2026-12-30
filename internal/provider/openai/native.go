package openai

import (
	"easycode/internal/provider"
	"encoding/json"
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// ContentPart 保存 OpenAI message item 中的文本内容。
type ContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// ReasoningSummaryPart 保存 OpenAI reasoning item 中的 summary 内容。
type ReasoningSummaryPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// NativeItem 保存 OpenAI Responses 的原生 item。
// Raw 只用于无损回放服务端返回的完整 item，不向共享层传播。
type NativeItem struct {
	status           string
	Type             string                 `json:"type"`
	ID               string                 `json:"id,omitempty"`
	CallID           string                 `json:"call_id,omitempty"`
	Name             string                 `json:"name,omitempty"`
	Arguments        string                 `json:"arguments,omitempty"`
	Input            string                 `json:"input,omitempty"`
	Output           string                 `json:"output,omitempty"`
	Role             string                 `json:"role,omitempty"`
	Phase            string                 `json:"phase,omitempty"`
	Content          []ContentPart          `json:"content,omitempty"`
	ReasoningSummary []ReasoningSummaryPart `json:"summary,omitempty"`
	EncryptedContent string                 `json:"encrypted_content,omitempty"`
	Raw              json.RawMessage        `json:"-"`
}

type optionalUint = provider.OptionalUint

// rawUsage 原样保存当前文本切片支持的 Responses usage 字段。
type rawUsage struct {
	InputTokens           optionalUint
	CachedInputTokens     optionalUint
	CacheWriteTokens      optionalUint
	OutputTokens          optionalUint
	ReasoningOutputTokens optionalUint
}

func (usage rawUsage) normalized() (domain.SampleUsage, error) {
	inputUncached := domain.UnknownUsageMetric()
	if usage.InputTokens.Known && usage.CachedInputTokens.Known {
		if usage.CachedInputTokens.Value > usage.InputTokens.Value {
			return domain.SampleUsage{}, fmt.Errorf("OpenAI cached input exceeds total input")
		}
		inputUncached = domain.KnownUsageMetric(usage.InputTokens.Value - usage.CachedInputTokens.Value)
	}
	if usage.OutputTokens.Known && usage.ReasoningOutputTokens.Known &&
		usage.ReasoningOutputTokens.Value > usage.OutputTokens.Value {
		return domain.SampleUsage{}, fmt.Errorf("OpenAI reasoning output exceeds total output")
	}
	return domain.NewSampleUsage(
		inputUncached,
		usage.CachedInputTokens.Metric(),
		usage.CacheWriteTokens.Metric(),
		usage.OutputTokens.Metric(),
		usage.ReasoningOutputTokens.Metric(),
	)
}

type nativeItemWire struct {
	Status           string                 `json:"status,omitempty"`
	Type             string                 `json:"type"`
	ID               string                 `json:"id,omitempty"`
	CallID           string                 `json:"call_id,omitempty"`
	Name             string                 `json:"name,omitempty"`
	Arguments        string                 `json:"arguments,omitempty"`
	Input            string                 `json:"input,omitempty"`
	Output           string                 `json:"output,omitempty"`
	Role             string                 `json:"role,omitempty"`
	Phase            string                 `json:"phase,omitempty"`
	Content          []ContentPart          `json:"content,omitempty"`
	ReasoningSummary []ReasoningSummaryPart `json:"summary,omitempty"`
	EncryptedContent string                 `json:"encrypted_content,omitempty"`
}

// NewUserItem 创建 Responses input 使用的用户文本 item。
func NewUserItem(text string) NativeItem {
	return NativeItem{
		Type: "message",
		Role: "user",
		Content: []ContentPart{{
			Type: "input_text",
			Text: text,
		}},
	}
}

// MarshalJSON 优先回放服务端原始 item，避免未知扩展丢失。
func (item NativeItem) MarshalJSON() ([]byte, error) {
	if len(item.Raw) > 0 {
		return append([]byte(nil), item.Raw...), nil
	}
	return codec.MarshalStable(nativeItemWire{
		Type:             item.Type,
		ID:               item.ID,
		CallID:           item.CallID,
		Name:             item.Name,
		Arguments:        item.Arguments,
		Input:            item.Input,
		Output:           item.Output,
		Role:             item.Role,
		Phase:            item.Phase,
		Content:          item.Content,
		ReasoningSummary: item.ReasoningSummary,
		EncryptedContent: item.EncryptedContent,
	})
}

// UnmarshalJSON 解码已知字段并保留完整原始 item。
func (item *NativeItem) UnmarshalJSON(data []byte) error {
	var wire nativeItemWire
	if err := codec.UnmarshalExactFields(data, &wire); err != nil {
		return fmt.Errorf("decode OpenAI response item: %w", err)
	}
	if wire.Type == "" {
		return fmt.Errorf("OpenAI response item type is required")
	}
	*item = NativeItem{
		status:           wire.Status,
		Type:             wire.Type,
		ID:               wire.ID,
		CallID:           wire.CallID,
		Name:             wire.Name,
		Arguments:        wire.Arguments,
		Input:            wire.Input,
		Output:           wire.Output,
		Role:             wire.Role,
		Phase:            wire.Phase,
		Content:          append([]ContentPart(nil), wire.Content...),
		ReasoningSummary: append([]ReasoningSummaryPart(nil), wire.ReasoningSummary...),
		EncryptedContent: wire.EncryptedContent,
		Raw:              append(json.RawMessage(nil), data...),
	}
	return nil
}

func (item NativeItem) clone() NativeItem {
	item.Content = append([]ContentPart(nil), item.Content...)
	item.ReasoningSummary = append([]ReasoningSummaryPart(nil), item.ReasoningSummary...)
	item.Raw = append(json.RawMessage(nil), item.Raw...)
	return item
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

// nativeHistoryEntry 是 Responses 原生历史唯一的当前内存模型。
type nativeHistoryEntry struct {
	AgentInput           *NativeItem
	AgentDelivery        *domain.AgentDelivery
	AsyncInput           *NativeItem
	AsyncDelivery        *domain.AsyncHookDelivery
	SessionStartInput    *NativeItem
	SessionStartMetadata *provider.SessionStartMetadata
	FeedbackInput        *NativeItem
	FeedbackMetadata     *provider.HookFeedbackMetadata
	Kind                 nativeHistoryEntryKind
	TurnID               domain.TurnID
	UserInputs           []NativeItem
	InputMetadata        *provider.InputMetadata
	Outputs              []NativeItem
	ToolOutputs          []NativeItem
	Usage                rawUsage
}

func (entry nativeHistoryEntry) clone() nativeHistoryEntry {
	cloned := nativeHistoryEntry{
		Kind: entry.Kind, Outputs: cloneNativeItems(entry.Outputs),
		ToolOutputs: cloneNativeItems(entry.ToolOutputs), Usage: entry.Usage,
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
	cloned.UserInputs = make([]NativeItem, len(entry.UserInputs))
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
