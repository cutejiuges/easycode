package openai

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/tool"
)

type functionOutputPayload struct {
	Status  tool.ResultStatus `json:"status"`
	Code    string            `json:"code"`
	Content string            `json:"content"`
}

func rejectedOutputs(entry nativeHistoryEntry, scope tool.RejectionScope) (*provider.NativeRejection[nativeHistoryEntry], error) {
	return provider.PrepareRejection(scope, domain.ProviderOpenAI, functionCalls(entry.Outputs), nativeCallEvidence, func(calls []tool.RejectedCall) (nativeHistoryEntry, error) {
		items := make([]NativeItem, len(calls))
		for i, c := range calls {
			kind := "function_call_output"
			if c.Wire == tool.WireCustomFreeform {
				kind = "custom_tool_call_output"
			}
			payload, err := codec.MarshalStable(functionOutputPayload{Status: tool.ResultError, Code: string(c.Reason), Content: c.Preview})
			if err != nil {
				return nativeHistoryEntry{}, err
			}
			items[i] = NativeItem{Type: kind, CallID: string(c.ID), Output: string(payload)}
		}
		return nativeHistoryEntry{Kind: nativeHistoryToolOutputs, TurnID: entry.TurnID, ToolOutputs: items}, nil
	})
}

func prepareToolOutputs(window nativeWindowSnapshot, results []tool.ModelOutput) (nativeHistoryEntry, error) {
	turn, calls, err := provider.PendingNativeCalls(window, nativeSequenceRules(), pendingCallsUnavailable)
	if err != nil {
		return nativeHistoryEntry{}, err
	}
	return toolOutputsEntry(turn, calls, results)
}

func toolOutputsEntry(turn domain.TurnID, calls []NativeItem, results []tool.ModelOutput) (nativeHistoryEntry, error) {
	items, err := provider.EncodeNativeToolOutputs(calls, results, "OpenAI tool result count does not match pending calls", encodeToolResult)
	if err != nil {
		return nativeHistoryEntry{}, err
	}
	entry := nativeHistoryEntry{Kind: nativeHistoryToolOutputs, TurnID: turn, ToolOutputs: items}
	if err := validateNativeHistoryEntry(entry); err != nil {
		return nativeHistoryEntry{}, err
	}
	return entry, nil
}

func nativeSequenceRules() provider.NativeSequenceRules[nativeHistoryEntry, NativeItem] {
	return provider.NativeSequenceRules[nativeHistoryEntry, NativeItem]{
		ValidateEntry: validateNativeHistoryEntry,
		Calls:         func(entry nativeHistoryEntry) []NativeItem { return functionCalls(entry.Outputs) },
		MatchOutputs: func(calls []NativeItem, entry nativeHistoryEntry) error {
			return matchFunctionOutputs(calls, entry.ToolOutputs)
		},
		Feedback: entryStopFeedback,
	}
}

func validateNativeHistory(entries []nativeHistoryEntry) error {
	return provider.ValidateNativeSequence(entries, nativeSequenceRules())
}

const pendingCallsUnavailable = "OpenAI native history has no pending tool calls"

func functionCalls(items []NativeItem) []NativeItem {
	calls := make([]NativeItem, 0)
	for _, item := range items {
		if item.Type == "function_call" || item.Type == "custom_tool_call" {
			calls = append(calls, item.clone())
		}
	}
	return calls
}

func nativeToolCallInput(call NativeItem) (tool.ProviderWireKind, string) {
	if call.Type == "custom_tool_call" {
		return tool.WireCustomFreeform, call.Input
	}
	return tool.WireStructured, call.Arguments
}

func matchFunctionOutputs(calls []NativeItem, outputs []NativeItem) error {
	if len(calls) != len(outputs) {
		return fmt.Errorf("OpenAI function output count does not match pending calls")
	}
	seen := make(map[string]struct{}, len(outputs))
	for index, output := range outputs {
		wantType := "function_call_output"
		if calls[index].Type == "custom_tool_call" {
			wantType = "custom_tool_call_output"
		}
		if output.Type != wantType || output.CallID != calls[index].CallID {
			return fmt.Errorf("OpenAI tool output order does not match pending calls")
		}
		if _, exists := seen[output.CallID]; exists {
			return fmt.Errorf("OpenAI function output call ID is duplicated")
		}
		if calls[index].Name == "request_user_input" {
			input, err := tool.DecodeQuestionInput([]byte(calls[index].Arguments))
			if err != nil {
				return err
			}
			var payload functionOutputPayload
			if codec.UnmarshalRecord([]byte(output.Output), &payload) != nil || !payload.Status.Valid() {
				return fmt.Errorf("invalid native question output")
			}
			if payload.Status == tool.ResultSuccess {
				if payload.Code != "ok" {
					return fmt.Errorf("invalid question success code")
				}
				if _, err := tool.DecodeQuestionPreview(input, []byte(payload.Content)); err != nil {
					return err
				}
			}
		}
		seen[output.CallID] = struct{}{}
	}
	return nil
}
