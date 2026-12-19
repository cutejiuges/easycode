package openai

import (
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/tool"
)

func testNativeInvocation(t *testing.T, item NativeItem, id tool.InvocationID, callID tool.ProviderCallID) tool.Invocation {
	t.Helper()
	arguments := []byte(item.Arguments)
	if item.Type == "custom_tool_call" {
		arguments = []byte(item.Input)
	}
	ready, err := testsupport.ToolCatalog(t).DecodeReadyCall(domain.ProviderOpenAI, item.Name, callID, arguments)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := tool.NewInvocation(id, ready)
	if err != nil {
		t.Fatal(err)
	}
	return invocation
}
func testModelOutputs(t *testing.T, history []nativeHistoryEntry, results ...tool.InvocationResult) []tool.ModelOutput {
	t.Helper()
	_, calls, err := provider.PendingNativeCalls(testHistoryWindow(history), nativeSequenceRules(), pendingCallsUnavailable)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]tool.ModelOutput, len(results))
	for i, result := range results {
		if i >= len(calls) {
			t.Fatal("missing native fixture input")
		}
		invocation := testNativeInvocation(t, calls[i], result.InvocationID(), result.ProviderCallID())
		out[i] = testsupport.ExecutedModelOutput(t, invocation, result, uint64(i+1))
	}
	return out
}

func testHistoryWindow(entries []nativeHistoryEntry) nativeWindowSnapshot {
	return nativeWindowSnapshot{Entries: entries, Revision: uint64(len(entries))}
}

func prepareToolOutputsEntry(history []nativeHistoryEntry, results []tool.ModelOutput) (nativeHistoryEntry, error) {
	return prepareToolOutputs(testHistoryWindow(history), results)
}
