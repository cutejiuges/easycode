package openai

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

const (
	responsesWire = domain.OpenAIResponsesWire
)

type nativeHistoryCommit struct {
	AgentInput           *NativeItem                    `json:"subagent_input,omitempty"`
	AgentDelivery        *domain.AgentDelivery          `json:"subagent_delivery,omitempty"`
	AsyncInput           *NativeItem                    `json:"async_input,omitempty"`
	AsyncDelivery        *domain.AsyncHookDelivery      `json:"async_delivery,omitempty"`
	SessionStartInput    *NativeItem                    `json:"session_start_input,omitempty"`
	SessionStartMetadata *provider.SessionStartMetadata `json:"session_start_metadata,omitempty"`
	FeedbackInput        *NativeItem                    `json:"feedback_input,omitempty"`
	FeedbackMetadata     *provider.HookFeedbackMetadata `json:"feedback_metadata,omitempty"`
	Kind                 nativeHistoryEntryKind         `json:"kind"`
	UserInputs           []NativeItem                   `json:"user_inputs,omitempty"`
	InputMetadata        *provider.InputMetadata        `json:"input_metadata,omitempty"`
	Outputs              []NativeItem                   `json:"outputs,omitempty"`
	ToolOutputs          []NativeItem                   `json:"tool_outputs,omitempty"`
	Usage                *rawUsageCommit                `json:"usage,omitempty"`
}

type optionalUintCommit = provider.OptionalUintCommit

type rawUsageCommit struct {
	InputTokens           optionalUintCommit `json:"input_tokens"`
	CachedInputTokens     optionalUintCommit `json:"cached_input_tokens"`
	CacheWriteTokens      optionalUintCommit `json:"cache_write_tokens"`
	OutputTokens          optionalUintCommit `json:"output_tokens"`
	ReasoningOutputTokens optionalUintCommit `json:"reasoning_output_tokens"`
}

func encodeNativeCommit(entry nativeHistoryEntry) (provider.NativeCommitEnvelope, error) {
	cloned := entry.clone()
	if err := validateNativeHistoryEntry(cloned); err != nil {
		return provider.NativeCommitEnvelope{}, err
	}
	commit := nativeHistoryCommit{
		Kind:       cloned.Kind,
		AgentInput: cloned.AgentInput, AgentDelivery: cloned.AgentDelivery,
		AsyncInput: cloned.AsyncInput, AsyncDelivery: cloned.AsyncDelivery,
		UserInputs: cloned.UserInputs, InputMetadata: cloned.InputMetadata,
		FeedbackInput: cloned.FeedbackInput, FeedbackMetadata: cloned.FeedbackMetadata,
		SessionStartInput: cloned.SessionStartInput, SessionStartMetadata: cloned.SessionStartMetadata,
		Outputs: cloned.Outputs, ToolOutputs: cloned.ToolOutputs,
	}
	if cloned.Kind == nativeHistorySample {
		commit.Usage = encodeRawUsage(cloned.Usage)
	}
	payload, err := codec.MarshalStable(commit)
	if err != nil {
		return provider.NativeCommitEnvelope{}, fmt.Errorf("encode OpenAI native commit: %w", err)
	}
	if len(payload) > provider.MaxNativeCommitBytes {
		return provider.NativeCommitEnvelope{}, fmt.Errorf("OpenAI native commit exceeds size limit")
	}
	return provider.NewNativeCommitEnvelope(
		domain.ProviderOpenAI, responsesWire, payload,
	)
}

func decodeNativeCommit(envelope provider.NativeCommitEnvelope) (nativeHistoryEntry, error) {
	if envelope.Family() != domain.ProviderOpenAI || envelope.Wire() != responsesWire {
		return nativeHistoryEntry{}, fmt.Errorf("OpenAI native commit boundary is incompatible")
	}
	payload := envelope.Payload()
	if len(payload) == 0 || len(payload) > provider.MaxNativeCommitBytes {
		return nativeHistoryEntry{}, fmt.Errorf("OpenAI native commit size is invalid")
	}
	var commit nativeHistoryCommit
	if err := codec.UnmarshalRecord(payload, &commit); err != nil {
		return nativeHistoryEntry{}, fmt.Errorf("decode native commit: %w", err)
	}
	// 只有对应角色可以声明这些数组，空数组也不能跨角色出现。
	if commit.Kind != nativeHistoryUserInputs && commit.UserInputs != nil ||
		commit.Kind != nativeHistorySample && commit.Outputs != nil ||
		commit.Kind != nativeHistoryToolOutputs && commit.ToolOutputs != nil {
		return nativeHistoryEntry{}, fmt.Errorf("OpenAI native commit contains unrelated items")
	}
	entry := nativeHistoryEntry{
		Kind: commit.Kind, Outputs: commit.Outputs,
		ToolOutputs: commit.ToolOutputs,
	}
	entry.FeedbackInput = commit.FeedbackInput
	entry.SessionStartInput = commit.SessionStartInput
	entry.SessionStartMetadata = commit.SessionStartMetadata
	entry.TurnID = entry.NativeSessionStartTarget().TurnID
	entry.AgentDelivery, entry.AgentInput = commit.AgentDelivery, commit.AgentInput
	if entry.AgentDelivery != nil {
		entry.TurnID = entry.AgentDelivery.TurnID
	}
	entry.AsyncDelivery, entry.AsyncInput = commit.AsyncDelivery, commit.AsyncInput
	if entry.AsyncDelivery != nil {
		entry.TurnID = entry.AsyncDelivery.TurnID
	}
	entry.FeedbackMetadata = commit.FeedbackMetadata
	entry.UserInputs = commit.UserInputs
	entry.InputMetadata = commit.InputMetadata
	if commit.InputMetadata != nil {
		entry.TurnID = commit.InputMetadata.TurnID
	}

	if commit.Kind == nativeHistorySample {
		usage, err := decodeRawUsage(commit.Usage)
		if err != nil {
			return nativeHistoryEntry{}, err
		}
		entry.Usage = usage
	} else if commit.Usage != nil {
		return nativeHistoryEntry{}, fmt.Errorf("OpenAI tool outputs must not contain usage")
	}
	if err := validateNativeHistoryEntry(entry); err != nil {
		return nativeHistoryEntry{}, err
	}
	return entry, nil
}

func validateNativeHistoryEntry(entry nativeHistoryEntry) error {
	if entry.Kind != domain.NativeCommitAgentReport && (entry.AgentDelivery != nil || entry.AgentInput != nil) {
		return fmt.Errorf("unrelated subagent context")
	}
	if entry.Kind != nativeHistoryAsyncContext && (entry.AsyncInput != nil || entry.AsyncDelivery != nil) {
		return fmt.Errorf("unrelated async hook context fields")
	}
	if entry.Kind != nativeHistorySessionStart && (entry.SessionStartInput != nil || entry.SessionStartMetadata != nil) {
		return fmt.Errorf("unrelated session start context fields")
	}
	if entry.Kind != nativeHistoryHookFeedback && (entry.FeedbackInput != nil || entry.FeedbackMetadata != nil) {
		return fmt.Errorf("unrelated hook feedback fields")
	}
	switch entry.Kind {
	case nativeHistorySessionStart, nativeHistoryAsyncContext, domain.NativeCommitAgentReport:
		if len(entry.UserInputs) != 0 || entry.InputMetadata != nil || len(entry.Outputs) != 0 || len(entry.ToolOutputs) != 0 || entry.Usage != (rawUsage{}) {
			return fmt.Errorf("session start context contains unrelated fields")
		}
		if entry.Kind == domain.NativeCommitAgentReport {
			if entry.AgentDelivery == nil || entry.AgentDelivery.TurnID != entry.TurnID || entry.AgentInput == nil || len(entry.AgentInput.Content) != 1 || validateUserItem(*entry.AgentInput) != nil {
				return fmt.Errorf("invalid subagent report")
			}
			return entry.NativeAgentContext().Validate()
		}
		if entry.Kind == nativeHistoryAsyncContext {
			if entry.AsyncDelivery == nil || entry.TurnID != entry.AsyncDelivery.TurnID || entry.AsyncInput == nil || validateUserItem(*entry.AsyncInput) != nil {
				return fmt.Errorf("invalid async hook context")
			}
			return entry.NativeAsyncContext().Validate()
		}
		if _, err := entrySessionStartContext(entry); err != nil {
			return err
		}
	case nativeHistoryHookFeedback:
		if len(entry.UserInputs) != 0 || entry.InputMetadata != nil || len(entry.Outputs) != 0 || len(entry.ToolOutputs) != 0 || entry.Usage != (rawUsage{}) {
			return fmt.Errorf("hook feedback contains unrelated fields")
		}
		if _, err := entryStopFeedback(entry); err != nil {
			return err
		}
	case nativeHistoryUserInputs:
		if entry.InputMetadata == nil || len(entry.UserInputs) == 0 || len(entry.Outputs) != 0 || len(entry.ToolOutputs) != 0 {
			return fmt.Errorf("user input entry fields are invalid")
		}
		a, err := entry.InputMetadata.Association()
		if err != nil {
			return err
		}
		if len(a.IDs()) != len(entry.UserInputs) {
			return fmt.Errorf("user input count does not match metadata")
		}
		for i, input := range entry.UserInputs {
			if len(input.Content) == 0 {
				return fmt.Errorf("user input content is required")
			}
			expected, err := entry.InputMetadata.TextBlocks(entry.InputMetadata.InputIDs[i], input.Content[0].Text)
			if err != nil {
				return err
			}
			if len(input.Content) != len(expected) {
				return fmt.Errorf("input attachment count mismatch")
			}
			for index, text := range expected {
				if input.Content[index].Text != text {
					return fmt.Errorf("input attachment content mismatch")
				}
			}
			if err := validateUserItem(input); err != nil {
				return err
			}
		}

	case nativeHistorySample:
		if len(entry.Outputs) == 0 || len(entry.ToolOutputs) != 0 {
			return fmt.Errorf("OpenAI sample entry fields are invalid")
		}
		if len(entry.UserInputs) != 0 || entry.InputMetadata != nil {
			return fmt.Errorf("sample contains user input fields")
		}

		seenCallIDs := make(map[string]struct{})
		seenItemIDs := make(map[string]struct{})
		for _, item := range entry.Outputs {
			if err := validateOutputItem(item); err != nil {
				return err
			}
			if item.ID != "" && knownOutputKind(item.Type) {
				if _, exists := seenItemIDs[item.ID]; exists {
					return fmt.Errorf("OpenAI native output item ID is duplicated")
				}
				seenItemIDs[item.ID] = struct{}{}
			}
			if item.Type == "function_call" || item.Type == "custom_tool_call" {
				if _, exists := seenCallIDs[item.CallID]; exists {
					return fmt.Errorf("OpenAI function call ID is duplicated")
				}
				seenCallIDs[item.CallID] = struct{}{}
			}
		}
		if _, err := entry.Usage.normalized(); err != nil {
			return fmt.Errorf("OpenAI native commit usage is invalid: %w", err)
		}
	case nativeHistoryToolOutputs:
		if len(entry.UserInputs) != 0 || entry.InputMetadata != nil || len(entry.Outputs) != 0 || len(entry.ToolOutputs) == 0 {
			return fmt.Errorf("OpenAI tool outputs entry fields are invalid")
		}
		for _, item := range entry.ToolOutputs {
			if (item.Type != "function_call_output" && item.Type != "custom_tool_call_output") || item.CallID == "" || !codec.Valid([]byte(item.Output)) {
				return fmt.Errorf("OpenAI tool call output item is invalid")
			}
		}
	default:
		return fmt.Errorf("OpenAI native commit kind is unsupported")
	}
	return nil
}

func validateUserItem(item NativeItem) error {
	// 各角色已按关联验证块数，这里验证有序文本类型。opaque 扩展仅允许模型输出持有。
	encoded, err := codec.MarshalStable(item)
	if err != nil {
		return fmt.Errorf("user input encoding is invalid")
	}
	var current struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := codec.UnmarshalRecord(encoded, &current); err != nil {
		return fmt.Errorf("user input shape is invalid")
	}
	if current.Role != "user" || current.Type != "message" || len(current.Content) < 1 {
		return fmt.Errorf("user input content is invalid")
	}
	for _, part := range current.Content {
		if part.Type != "input_text" {
			return fmt.Errorf("user input block type is invalid")
		}
	}
	return domain.ValidateUserText(current.Content[0].Text)
}

func validateOutputItem(item NativeItem) error {
	if item.Type == "" {
		return fmt.Errorf("OpenAI native commit output item type is required")
	}
	if len(item.Raw) > 0 && !codec.Valid(item.Raw) {
		return fmt.Errorf("OpenAI native commit output item raw JSON is invalid")
	}
	if item.Type == "message" && item.Role != "assistant" {
		return fmt.Errorf("OpenAI native commit message role is invalid")
	}
	if item.Type == "function_call" {
		if item.Name == "request_user_input" {
			if _, err := tool.DecodeQuestionInput([]byte(item.Arguments)); err != nil {
				return fmt.Errorf("invalid native question input")
			}
		}
		if item.Name == "Write" {
			if _, err := tool.DecodeNativeCall(domain.ProviderOpenAI, item.Name, tool.WireStructured, tool.ProviderCallID(item.CallID), []byte(item.Arguments)); err != nil && !tool.IsCorrectable(err) {
				return fmt.Errorf("invalid native Write input")
			}
		}
		if item.CallID == "" || item.Name == "" || item.Arguments == "" || !codec.Valid([]byte(item.Arguments)) {
			return fmt.Errorf("OpenAI function call item is invalid")
		}
	}
	if item.Type == "custom_tool_call" {
		if item.ID == "" || item.CallID == "" || item.Name != "apply_patch" || item.Input == "" || len(item.Input) > tool.MaxPatchInputBytes {
			return fmt.Errorf("OpenAI custom tool call item is invalid")
		}
		if _, err := tool.DecodeNativeCall(domain.ProviderOpenAI, item.Name, tool.WireCustomFreeform, tool.ProviderCallID(item.CallID), []byte(item.Input)); err != nil && !tool.IsCorrectable(err) {
			return fmt.Errorf("OpenAI custom tool call input is invalid")
		}
	}
	return nil
}

func encodeRawUsage(usage rawUsage) *rawUsageCommit {
	return &rawUsageCommit{
		InputTokens:           usage.InputTokens.Commit(),
		CachedInputTokens:     usage.CachedInputTokens.Commit(),
		CacheWriteTokens:      usage.CacheWriteTokens.Commit(),
		OutputTokens:          usage.OutputTokens.Commit(),
		ReasoningOutputTokens: usage.ReasoningOutputTokens.Commit(),
	}
}

func decodeRawUsage(commit *rawUsageCommit) (rawUsage, error) {
	if commit == nil {
		return rawUsage{}, fmt.Errorf("OpenAI native commit usage is required")
	}
	fields := [...]optionalUintCommit{
		commit.InputTokens, commit.CachedInputTokens, commit.CacheWriteTokens,
		commit.OutputTokens, commit.ReasoningOutputTokens,
	}
	for _, field := range fields {
		if field.Known != (field.Value != nil) {
			return rawUsage{}, fmt.Errorf("OpenAI native commit usage state is invalid")
		}
	}
	usage := rawUsage{
		InputTokens:           commit.InputTokens.OptionalUint(),
		CachedInputTokens:     commit.CachedInputTokens.OptionalUint(),
		CacheWriteTokens:      commit.CacheWriteTokens.OptionalUint(),
		OutputTokens:          commit.OutputTokens.OptionalUint(),
		ReasoningOutputTokens: commit.ReasoningOutputTokens.OptionalUint(),
	}
	if _, err := usage.normalized(); err != nil {
		return rawUsage{}, fmt.Errorf("OpenAI native commit usage is invalid: %w", err)
	}
	return usage, nil
}

func cloneNativeItems(items []NativeItem) []NativeItem {
	cloned := make([]NativeItem, 0, len(items))
	for _, item := range items {
		cloned = append(cloned, item.clone())
	}
	return cloned
}
