package openai

import (
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider/testsupport"
	"easycode/internal/tool"
)

func TestPrepareToolOutputsPairsResultsInModelOrder(t *testing.T) {
	const arguments = `{"file_path":"README.md"}`
	input, err := tool.DecodeReadInput([]byte(arguments))
	if err != nil {
		t.Fatal(err)
	}
	callID, err := tool.ParseProviderCallID("call-1")
	if err != nil {
		t.Fatal(err)
	}
	ready, err := tool.NewReadReadyCall(callID, input)
	if err != nil {
		t.Fatal(err)
	}
	invocationID, err := tool.GenerateInvocationID()
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := tool.NewReadInvocation(invocationID, ready)
	if err != nil {
		t.Fatal(err)
	}
	result := tool.NewReadErrorResult(invocation, tool.ResultError, "read_failed", "cannot read file", ".")
	history := testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, NewUserItem("read it")), {
		Kind: nativeHistorySample,
		Outputs: []NativeItem{{
			Type: "function_call", ID: "fc-1", CallID: "call-1", Name: "Read", Arguments: arguments,
		}, {Type: "function_call", ID: "fc-2", CallID: "call-2", Name: "Read", Arguments: arguments}},
	}})
	c, _, _ := stopTestConversation(t)
	source, err := nativeCompactionSource(c.history.Snapshot(), "model")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := c.TestCheckpoint(domain.ManualCompactionScope(), domain.CompactionID(testInputID("cp")), source, "summary", "opaque", domain.NewNoTaskProgress())
	if err != nil || cp.Finalize() != nil {
		t.Fatal("install checkpoint", err)
	}
	c.history.AppendBatch(history)
	if _, ok := c.samplingHistory(); ok {
		t.Fatal("sampled over pending calls")
	}
	if _, err := nativeCompactionSource(c.history.Snapshot(), "model"); err == nil {
		t.Fatal("compacted pending calls")
	}
	first := testModelOutputs(t, history, result)[0]
	inv, err := tool.NewInvocation(invocationID, ready)
	if err != nil {
		t.Fatal(err)
	}
	testsupport.CheckOrderedReadOutputs(t, c, inv, first)
	entry := c.history.ActiveSnapshot().Entries[2]
	if entry.Kind != nativeHistoryToolOutputs || len(entry.ToolOutputs) != 2 || entry.ToolOutputs[1].CallID != "call-2" ||
		entry.ToolOutputs[0].CallID != "call-1" || !strings.Contains(entry.ToolOutputs[0].Output, `"status":"error"`) {
		t.Fatalf("tool output entry = %#v", entry)
	}
	if err := validateNativeHistory(append(history, entry)); err != nil {
		t.Fatalf("history is invalid: %v", err)
	}
}
