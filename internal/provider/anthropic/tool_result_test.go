package anthropic

import (
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider/testsupport"
	"easycode/internal/tool"
)

func TestPrepareToolOutputsPairsResultsInModelOrder(t *testing.T) {
	const arguments = `{"file_path":"README.md"}`
	input, _ := tool.DecodeReadInput([]byte(arguments))
	callID, _ := tool.ParseProviderCallID("toolu-1")
	ready, _ := tool.NewReadReadyCall(callID, input)
	invocationID, _ := tool.GenerateInvocationID()
	invocation, _ := tool.NewReadInvocation(invocationID, ready)
	result := tool.NewReadErrorResult(invocation, tool.ResultError, "read_failed", "cannot read file", ".")
	history := testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, newUserMessage("read it")), {
		Kind: nativeHistorySample,
		Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{
			Type: blockTypeToolUse, ID: "toolu-1", Name: "Read", Input: []byte(arguments),
		}, {Type: blockTypeToolUse, ID: "call-2", Name: "Read", Input: []byte(arguments)}}},
		Metadata: messageMetadata{ID: "msg-1", Model: "claude-test"},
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
	if entry.Kind != nativeHistoryToolOutputs || entry.ToolOutputs.Role != roleUser ||
		len(entry.ToolOutputs.Content) != 2 || entry.ToolOutputs.Content[1].ToolUseID != "call-2" || entry.ToolOutputs.Content[0].ToolUseID != "toolu-1" ||
		entry.ToolOutputs.Content[0].Content != "cannot read file" || !entry.ToolOutputs.Content[0].IsError {
		t.Fatalf("tool outputs = %#v", entry)
	}
	if err := validateNativeHistory(append(history, entry)); err != nil {
		t.Fatalf("history is invalid: %v", err)
	}
}
