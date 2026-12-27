package anthropic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
	"easycode/internal/tool"
)

const maxToolInputBytes = 1 << 20

type messagesEventEnvelope struct {
	Type         string          `json:"type"`
	Index        *int            `json:"index,omitempty"`
	Message      json.RawMessage `json:"message,omitempty"`
	ContentBlock json.RawMessage `json:"content_block,omitempty"`
	Delta        json.RawMessage `json:"delta,omitempty"`
	Usage        json.RawMessage `json:"usage,omitempty"`
}

type messageStartWire struct {
	ID         string         `json:"id"`
	Model      string         `json:"model"`
	StopReason *string        `json:"stop_reason,omitempty"`
	Usage      usageEventWire `json:"usage"`
}

type contentBlockWire struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	Data      string          `json:"data,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
}

type contentDeltaWire struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	Thinking    string `json:"thinking,omitempty"`
	Signature   string `json:"signature,omitempty"`
	PartialJSON string `json:"partial_json,omitempty"`
}

type messageDeltaWire struct {
	StopReason *string `json:"stop_reason,omitempty"`
}

type usageEventWire struct {
	OutputDetails            json.RawMessage `json:"output_tokens_details,omitempty"`
	InputTokens              *uint64         `json:"input_tokens,omitempty"`
	CacheCreationInputTokens *uint64         `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     *uint64         `json:"cache_read_input_tokens,omitempty"`
	OutputTokens             *uint64         `json:"output_tokens,omitempty"`
}

type blockState struct {
	item           NativeItem
	content        strings.Builder
	ready          *tool.ReadyCall
	stopped        bool
	reasoningBlock uint32
}

type reducerResult struct {
	semantic  *protocol.Event
	reasoning provider.ReasoningDrafts
	native    *NativeItem
	complete  bool
}

// streamReducer 只属于单个 turn，按 block index 归并 Messages 事件。
type streamReducer struct {
	rejected        bool
	text            provider.TextTracker
	messageStarted  bool
	completed       bool
	blocks          map[int]*blockState
	edits           map[*blockState]*editDraft
	patchPublisher  provider.PatchDraftPublisher
	metadata        messageMetadata
	catalog         tool.CatalogSnapshot
	reasoningBudget provider.ReasoningBudget
	reasoningCount  uint32
}

func newStreamReducer(catalog ...tool.CatalogSnapshot) *streamReducer {
	reducer := &streamReducer{blocks: make(map[int]*blockState)}
	if len(catalog) == 1 {
		reducer.catalog = catalog[0].Clone()
	}
	return reducer
}

func (reducer *streamReducer) reduce(event transport.SSEEvent) (reducerResult, error) {
	if reducer.completed {
		return reducerResult{}, protocolError("Anthropic event received after message_stop")
	}

	data := []byte(event.Data)
	// 在任何归并前拒绝重复键和有损 Unicode，避免后值覆盖已经失真的计量或调用身份。
	if err := codec.ValidateJSON(data); err != nil {
		return reducerResult{}, protocolError("Anthropic event is invalid JSON")
	}
	var envelope messagesEventEnvelope
	if err := codec.UnmarshalExactFields(data, &envelope); err != nil {
		return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic event is invalid JSON", err)
	}
	if envelope.Type == "" {
		return reducerResult{}, protocolError("Anthropic event type is required")
	}

	switch envelope.Type {
	case "message_start":
		return reducer.reduceMessageStart(envelope.Message)
	case "content_block_start":
		return reducer.reduceBlockStart(envelope.Index, envelope.ContentBlock)
	case "content_block_delta":
		return reducer.reduceBlockDelta(envelope.Index, envelope.Delta)
	case "content_block_stop":
		return reducer.reduceBlockStop(envelope.Index)
	case "message_delta":
		return reducer.reduceMessageDelta(envelope.Delta, envelope.Usage)
	case "message_stop":
		return reducer.reduceMessageStop()
	case "error":
		return reducerResult{}, fault.New(fault.CodeProviderRequest, "provider response failed")
	case "ping":
		return reducerResult{}, nil
	default:
		return reducerResult{}, nil
	}
}

func (reducer *streamReducer) reduceMessageStart(raw json.RawMessage) (reducerResult, error) {
	if reducer.messageStarted {
		return reducerResult{}, protocolError("Anthropic message_start is duplicated")
	}
	if len(raw) == 0 || string(raw) == "null" {
		return reducerResult{}, protocolError("Anthropic message metadata is required")
	}
	var message messageStartWire
	if err := codec.UnmarshalExactFields(raw, &message); err != nil {
		return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic message metadata is invalid", err)
	}
	if message.ID == "" || message.Model == "" {
		return reducerResult{}, protocolError("Anthropic message ID and model are required")
	}
	reducer.messageStarted = true
	reducer.metadata.ID = message.ID
	reducer.metadata.Model = message.Model
	if message.StopReason != nil {
		reducer.metadata.StopReason = optionalString{Value: *message.StopReason, Known: true}
	}
	mergeStartUsage(&reducer.metadata.Usage, message.Usage)
	return reducerResult{}, nil
}

func (reducer *streamReducer) reduceBlockStart(index *int, raw json.RawMessage) (reducerResult, error) {
	if !reducer.messageStarted {
		return reducerResult{}, protocolError("Anthropic content block started before message_start")
	}
	resolved, err := requireBlockIndex(index)
	if err != nil {
		return reducerResult{}, err
	}
	if _, exists := reducer.blocks[resolved]; exists {
		return reducerResult{}, protocolError("Anthropic content block index is duplicated")
	}
	if len(raw) == 0 || string(raw) == "null" {
		return reducerResult{}, protocolError("Anthropic content block is required")
	}
	if err := reducer.reasoningBudget.CheckScratch(len(raw)); err != nil {
		return reducerResult{}, protocolError(err.Error())
	}
	var wire contentBlockWire
	if err := codec.UnmarshalExactFields(raw, &wire); err != nil {
		return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic content block is invalid", err)
	}
	item := NativeItem{Type: wire.Type}
	if wire.Type == blockTypeThinking || wire.Type == blockTypeRedactedThinking {
		if err := reducer.reasoningBudget.ReserveNode(0); err != nil {
			return reducerResult{}, protocolError(err.Error())
		}
	}
	switch wire.Type {
	case blockTypeText:
		// start 中的 text 可能由 SDK/网关在 delta 中重复，统一只累计 delta。
	case blockTypeThinking:
		// thinking 和 signature 同样只由后续 delta 累计。
	case blockTypeRedactedThinking:
		if err := reducer.reasoningBudget.ReplaceSource(0, len(wire.Data)); err != nil {
			return reducerResult{}, protocolError(err.Error())
		}
		if err := reducer.reasoningBudget.ReplaceScratch(0, len(raw)); err != nil {
			return reducerResult{}, protocolError(err.Error())
		}
		item.RedactedData = wire.Data
		item.Raw = append(json.RawMessage(nil), raw...)
	case blockTypeToolUse:
		if wire.ID == "" || wire.Name == "" {
			return reducerResult{}, protocolError("Anthropic tool use identity is invalid")
		}
		for _, state := range reducer.blocks {
			if state.item.Type == blockTypeToolUse && state.item.ID == wire.ID {
				return reducerResult{}, protocolError("Anthropic tool use ID is duplicated")
			}
		}
		item.ID = wire.ID
		item.Name = wire.Name
	default:
		return reducerResult{}, protocolError("Anthropic content block type is unsupported")
	}
	state := &blockState{item: item}
	result := reducerResult{}
	if wire.Type == blockTypeThinking || wire.Type == blockTypeRedactedThinking {
		state.reasoningBlock = reducer.reasoningCount
		reducer.reasoningCount++
		draft, err := provider.NewReasoningStartDraft(state.reasoningBlock, domain.ReasoningAnthropicThinking)
		if err != nil {
			return reducerResult{}, err
		}
		result.reasoning, err = provider.NewReasoningDrafts(draft)
		if err != nil {
			return reducerResult{}, err
		}
	}
	reducer.blocks[resolved] = state
	if wire.Type == blockTypeToolUse && reducer.edits != nil && len(reducer.edits) < protocol.MaxPatchDrafts &&
		reducer.catalog.AdvertisesPatch(domain.ProviderAnthropic, wire.Name, tool.WireStructured) {
		reducer.edits[state] = newEditDraft(uint32(len(reducer.edits)))
		result.semantic, err = reducer.observeEdit(state, protocol.PatchDraftGenerating)
		return result, err
	}
	return result, nil
}

func (reducer *streamReducer) reduceBlockDelta(index *int, raw json.RawMessage) (reducerResult, error) {
	_, state, err := reducer.activeBlock(index)
	if err != nil {
		return reducerResult{}, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return reducerResult{}, protocolError("Anthropic content block delta is required")
	}
	var delta contentDeltaWire
	if err := codec.UnmarshalExactFields(raw, &delta); err != nil {
		return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic content block delta is invalid", err)
	}
	switch delta.Type {
	case "text_delta":
		if state.item.Type != blockTypeText {
			return reducerResult{}, protocolError("Anthropic text delta does not match content block")
		}
		state.content.WriteString(delta.Text)
		if delta.Text == "" {
			return reducerResult{}, nil
		}
		reducer.text.Add(provider.TextPart{Index: *index}, delta.Text)
		semantic, buildErr := protocol.NewAssistantTextDelta(delta.Text)
		if buildErr != nil {
			return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic text delta is invalid", buildErr)
		}
		return reducerResult{semantic: &semantic}, nil
	case "thinking_delta":
		if state.item.Type != blockTypeThinking {
			return reducerResult{}, protocolError("Anthropic thinking delta does not match content block")
		}
		old := state.content.Len()
		if err := reducer.reasoningBudget.ReplaceSource(old, old+len(delta.Thinking)); err != nil {
			return reducerResult{}, protocolError(err.Error())
		}
		state.content.WriteString(delta.Thinking)
		if delta.Thinking == "" {
			return reducerResult{}, nil
		}
		draft, err := provider.NewReasoningTextDraft(state.reasoningBlock, domain.ReasoningAnthropicThinking, uint64(old), delta.Thinking)
		if err != nil {
			return reducerResult{}, err
		}
		drafts, err := provider.NewReasoningDrafts(draft)
		return reducerResult{reasoning: drafts}, err
	case "signature_delta":
		if state.item.Type != blockTypeThinking {
			return reducerResult{}, protocolError("Anthropic signature delta does not match content block")
		}
		if err := reducer.reasoningBudget.ReplaceSource(len(state.item.Signature), len(delta.Signature)); err != nil {
			return reducerResult{}, protocolError(err.Error())
		}
		state.item.Signature = delta.Signature
		return reducerResult{}, nil
	case "input_json_delta":
		if state.item.Type != blockTypeToolUse || delta.PartialJSON == "" ||
			state.content.Len()+len(delta.PartialJSON) > maxToolInputBytes {
			return reducerResult{}, protocolError("Anthropic tool input delta is invalid")
		}
		state.content.WriteString(delta.PartialJSON)
		event, err := reducer.observeEdit(state, protocol.PatchDraftGenerating)
		return reducerResult{semantic: event}, err
	default:
		return reducerResult{}, protocolError("Anthropic content block delta type is unsupported")
	}
}

func (reducer *streamReducer) reduceBlockStop(index *int) (reducerResult, error) {
	_, state, err := reducer.activeBlock(index)
	if err != nil {
		return reducerResult{}, err
	}
	result := reducerResult{native: &state.item}
	switch state.item.Type {
	case blockTypeText:
		state.item.Text = state.content.String()
	case blockTypeThinking:
		state.item.Thinking = state.content.String()
	case blockTypeToolUse:
		input := []byte(state.content.String())
		if len(input) == 0 || !codec.Valid(input) {
			return reducerResult{}, protocolError("Anthropic tool input is incomplete")
		}
		callID, callErr := tool.ParseProviderCallID(state.item.ID)
		if callErr != nil {
			return reducerResult{}, protocolError("Anthropic tool use ID is invalid")
		}
		ready, readyErr := reducer.catalog.DecodeReadyCall(domain.ProviderAnthropic, state.item.Name, tool.WireStructured, callID, input)
		if tool.IsCorrectable(readyErr) {
			reducer.rejected = true
		} else if readyErr != nil {
			if summary, ok := tool.InputSummary(readyErr); ok {
				return reducerResult{}, protocolError(summary)
			}
			return reducerResult{}, protocolError("Anthropic ready call is invalid")
		}
		state.item.Input = input
		if !reducer.rejected {
			state.ready = &ready
		}
		result.semantic, err = reducer.observeEdit(state, protocol.PatchDraftCollected)
		if err != nil {
			return reducerResult{}, err
		}
	}
	state.content.Reset()
	state.stopped = true
	item := &state.item
	if item.Type == blockTypeThinking || item.Type == blockTypeRedactedThinking {
		body, err := reasoningBody(*item)
		if err != nil {
			return reducerResult{}, err
		}
		draft, err := provider.NewReasoningCompletionDraft(state.reasoningBlock, body)
		if err != nil {
			return reducerResult{}, err
		}
		result.reasoning, err = provider.NewReasoningDrafts(draft)
		if err != nil {
			return reducerResult{}, err
		}
	}
	return result, nil
}

func (reducer *streamReducer) reduceMessageDelta(deltaRaw json.RawMessage, usageRaw json.RawMessage) (reducerResult, error) {
	if !reducer.messageStarted {
		return reducerResult{}, protocolError("Anthropic message_delta received before message_start")
	}
	if len(deltaRaw) > 0 && string(deltaRaw) != "null" {
		var delta messageDeltaWire
		if err := codec.UnmarshalExactFields(deltaRaw, &delta); err != nil {
			return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic message delta is invalid", err)
		}
		if delta.StopReason != nil {
			reducer.metadata.StopReason = optionalString{Value: *delta.StopReason, Known: true}
		}
	}
	if len(usageRaw) > 0 && string(usageRaw) != "null" {
		var usage usageEventWire
		if err := codec.UnmarshalExactFields(usageRaw, &usage); err != nil {
			return reducerResult{}, fault.Wrap(fault.CodeStreamProtocol, "Anthropic message usage is invalid", err)
		}
		thinking, err := decodeThinkingUsage(usage.OutputDetails)
		if err != nil {
			return reducerResult{}, protocolError("Anthropic thinking usage is invalid")
		}
		if thinking.Known {
			reducer.metadata.Usage.ThinkingTokens = thinking
		}
		mergeDeltaUsage(&reducer.metadata.Usage, usage)
	}
	return reducerResult{}, nil
}

func (reducer *streamReducer) reduceMessageStop() (reducerResult, error) {
	if !reducer.messageStarted {
		return reducerResult{}, protocolError("Anthropic message_stop received before message_start")
	}
	if len(reducer.blocks) == 0 {
		return reducerResult{}, protocolError("Anthropic message_stop requires a content block")
	}
	for _, state := range reducer.blocks {
		if !state.stopped {
			return reducerResult{}, protocolError("Anthropic message_stop received with an active content block")
		}
	}
	if _, err := reducer.metadata.Usage.normalized(); err != nil {
		return reducerResult{}, protocolError("Anthropic message usage is invalid")
	}
	reducer.completed = true
	return reducerResult{complete: true}, nil
}

func (reducer *streamReducer) activeBlock(index *int) (int, *blockState, error) {
	resolved, err := requireBlockIndex(index)
	if err != nil {
		return 0, nil, err
	}
	state, exists := reducer.blocks[resolved]
	if !exists {
		return 0, nil, protocolError("Anthropic content block has not started")
	}
	if state.stopped {
		return 0, nil, protocolError("Anthropic content block is already stopped")
	}
	return resolved, state, nil
}

func (reducer *streamReducer) assistantMessage() nativeMessage {
	indexes := make([]int, 0, len(reducer.blocks))
	for index := range reducer.blocks {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	message := nativeMessage{Role: roleAssistant, Content: make([]NativeItem, 0, len(indexes))}
	for _, index := range indexes {
		message.Content = append(message.Content, reducer.blocks[index].item.clone())
	}
	return message
}

func (reducer *streamReducer) readyCalls() []tool.ReadyCall {
	if reducer.rejected {
		return nil
	}
	indexes := make([]int, 0, len(reducer.blocks))
	for index, state := range reducer.blocks {
		if state.ready != nil {
			indexes = append(indexes, index)
		}
	}
	sort.Ints(indexes)
	ready := make([]tool.ReadyCall, 0, len(indexes))
	for _, index := range indexes {
		ready = append(ready, reducer.blocks[index].ready.Clone())
	}
	return ready
}

func (reducer *streamReducer) messageMetadata() messageMetadata {
	return reducer.metadata
}

func (reducer *streamReducer) sampleUsage() (domain.SampleUsage, error) {
	if reducer == nil || !reducer.completed {
		return domain.SampleUsage{}, protocolError("Anthropic sample usage is unavailable")
	}
	return reducer.metadata.Usage.normalized()
}

func requireBlockIndex(index *int) (int, error) {
	if index == nil || *index < 0 || *index >= domain.MaxReasoningNodes {
		return 0, protocolError("Anthropic content block index is invalid")
	}
	return *index, nil
}

func mergeStartUsage(target *rawUsage, wire usageEventWire) {
	setKnownInt(&target.InputTokens, wire.InputTokens)
	setKnownInt(&target.CacheCreationInputTokens, wire.CacheCreationInputTokens)
	setKnownInt(&target.CacheReadInputTokens, wire.CacheReadInputTokens)
	setKnownInt(&target.OutputTokens, wire.OutputTokens)
}

func mergeDeltaUsage(target *rawUsage, wire usageEventWire) {
	setPositiveInt(&target.InputTokens, wire.InputTokens)
	setPositiveInt(&target.CacheCreationInputTokens, wire.CacheCreationInputTokens)
	setPositiveInt(&target.CacheReadInputTokens, wire.CacheReadInputTokens)
	setKnownInt(&target.OutputTokens, wire.OutputTokens)
}

func setKnownInt(target *optionalUint, value *uint64) {
	if value != nil {
		*target = optionalUint{Value: *value, Known: true}
	}
}

func setPositiveInt(target *optionalUint, value *uint64) {
	if value != nil && *value > 0 {
		*target = optionalUint{Value: *value, Known: true}
	}
}

func protocolError(message string) error {
	return fault.New(fault.CodeStreamProtocol, message)
}

// presentation 将到达顺序的展示块绑定到排序后的原生位置。
func (reducer *streamReducer) presentation() (domain.SamplePresentation, error) {
	indexes := make([]int, 0, len(reducer.blocks))
	for index := range reducer.blocks {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	bindings := make([]domain.ReasoningBinding, reducer.reasoningCount)
	for ordinal, index := range indexes {
		state := reducer.blocks[index]
		if state.item.Type != blockTypeThinking && state.item.Type != blockTypeRedactedThinking {
			continue
		}
		body, err := reasoningBody(state.item)
		if err != nil {
			return domain.SamplePresentation{}, err
		}
		binding, err := domain.NewReasoningBinding(state.reasoningBlock, uint32(ordinal), body.Source(), body.Availability())
		if err != nil {
			return domain.SamplePresentation{}, err
		}
		bindings[state.reasoningBlock] = binding
	}
	text := reducer.text.Resolve(func(part provider.TextPart) (uint32, uint64, string, bool) {
		ordinal := sort.SearchInts(indexes, part.Index)
		state := reducer.blocks[part.Index]
		if state == nil || !state.stopped || state.item.Type != blockTypeText {
			return 0, 0, "", false
		}
		return uint32(ordinal), 0, state.item.Text, true
	})
	return domain.NewSamplePresentation(uint32(len(indexes)), bindings, text)
}

// decodeThinkingUsage 对已知细分字段严格解码；缺失不擦除先前观测。
func decodeThinkingUsage(raw json.RawMessage) (optionalUint, error) {
	if len(raw) == 0 {
		return optionalUint{}, nil
	}
	members, err := codec.ObjectMembers(raw)
	if err != nil {
		return optionalUint{}, err
	}
	value, present := members["thinking_tokens"]
	if !present {
		return optionalUint{}, nil
	}
	var count uint64
	if string(value) == "null" || codec.Unmarshal(value, &count) != nil {
		return optionalUint{}, fmt.Errorf("thinking tokens must be an unsigned integer")
	}
	return optionalUint{Known: true, Value: count}, nil
}
