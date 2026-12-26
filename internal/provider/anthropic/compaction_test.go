package anthropic

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func TestImportedSummaryWindow(t *testing.T) {
	policy := testCachePolicy(t, domain.AnthropicCache1h)
	instance, err := New(Config{CachePolicy: policy, BaseURL: "https://example.invalid", APIKey: secret.New("fixture-key"), Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	testsupport.CheckImportedSummary(t, testConversation(t, instance), NewHistoryReader(), testsupport.DefaultSamplingInput(t, instance.config.Inference), policy, `{"role":"user","content":[{"type":"text","text":"BODY"}]}`)
}

func TestCheckpointWindowAndRestoredRequest(t *testing.T) {
	auto := testsupport.AutoCompactionScope(t, "01900000-0000-7000-8000-000000000099", 1)
	for _, scope := range []domain.CompactionScope{domain.ManualCompactionScope(), auto} {
		for _, mode := range []domain.AnthropicCacheMode{domain.AnthropicCacheDisabled, domain.AnthropicCache5m, domain.AnthropicCache1h} {
			policy := testCachePolicy(t, mode)
			t.Run(string(scope.Trigger)+"/"+string(mode), func(t *testing.T) { testCheckpointWindowAndRestoredRequest(t, scope, policy) })
		}
	}
}

func testCheckpointWindowAndRestoredRequest(t *testing.T, scope domain.CompactionScope, policy domain.CachePolicy) {
	instance, err := New(Config{CachePolicy: policy, BaseURL: "https://example.invalid", APIKey: secret.New("fixture-key"), Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	conversation := testConversation(t, instance)
	entries := testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, newUserMessage(strings.Repeat("archived work ", 100))), compactionTestGeneration("old answer", "old-opaque")})
	envelopes := make([]provider.NativeCommitEnvelope, 0)
	for _, entry := range entries {
		conversation.history.Append(entry)
		envelope, err := encodeNativeCommit(entry)
		if err != nil {
			t.Fatal(err)
		}
		envelopes = append(envelopes, envelope)
	}
	records := testRestoreRecords(t, envelopes)
	input := testsupport.DefaultSamplingInput(t, instance.config.Inference)
	compactInput := testsupport.CompactionInput(t, input, "preserve test failures", 4096)
	request, err := conversation.compileCompactionRequest(conversation.history.Snapshot(), compactInput)
	if err != nil {
		t.Fatal(err)
	}
	goldenPath := "testdata/compaction_request.golden.json"
	if policy != domain.DefaultCachePolicy() {
		goldenPath = "testdata/cache_" + string(policy.Anthropic()) + "_compaction_request.golden.json"
	}
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(request.Bytes(), bytes.TrimSpace(golden)) {
		t.Fatal("compaction request golden mismatch")
	}

	var wire messagesRequest
	if err := codec.Unmarshal(request.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.ToolChoice == nil || wire.ToolChoice.Type != "none" || wire.MaxTokens != 4096 || len(wire.Tools) != 10 || !strings.Contains(string(request.Bytes()), "preserve test failures") {
		t.Fatal("summary request protection or sources missing")
	}
	testsupport.CheckCheckpointWindow(t, conversation, scope, input, compactInput, records, func(prepared *provider.PreparedCompaction, checkpoint provider.CheckpointEnvelope) {
		testOfflineUsageEvidence(t, instance, prepared, checkpoint)
	})
}

func compactionTestGeneration(text, opaque string) nativeHistoryEntry {
	return nativeHistoryEntry{Kind: nativeHistorySample, Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{Type: blockTypeThinking, Thinking: "thinking", Signature: opaque}, {Type: blockTypeRedactedThinking, RedactedData: "redacted"}, {Type: blockTypeText, Text: text}}}, Metadata: messageMetadata{ID: "message-summary", Model: "model", StopReason: optionalString{Known: true, Value: "end_turn"}}}
}

func assertCompactionAfterToolSteering(t *testing.T, conversation *Conversation, sampling provider.TurnInput, records []provider.RestoreRecord) {
	t.Helper()
	records = testsupport.CompactToolHistory(t, conversation, sampling, records)

	// 两次压缩之后，工具闭环的同轮 steering 仍按原生顺序追加。
	initial := testInputEntry(t, newUserMessage("post checkpoint input"))
	tail := []nativeHistoryEntry{initial, nativeHistoryEntry{Kind: nativeHistorySample, TurnID: initial.TurnID, Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{Type: blockTypeToolUse, ID: "call-next", Name: "Read", Input: []byte(`{"file_path":"next"}`)}}}, Metadata: messageMetadata{ID: "next-message", Model: "fixture-model"}}, nativeHistoryEntry{Kind: nativeHistoryToolOutputs, TurnID: initial.TurnID, ToolOutputs: nativeMessage{Role: roleUser, Content: []NativeItem{{Type: blockTypeToolResult, ToolUseID: "call-next", Content: `{"status":"success","code":"ok","content":"done"}`}}}}}
	for _, entry := range tail {
		conversation.history.Append(entry)
	}
	inputID := domain.InputID("01900000-0000-7000-8000-000000000090")
	association := testsupport.InputAssociation(t, initial.TurnID, domain.InputSteering, 1, []domain.InputID{inputID})
	value, err := domain.NewUserInput(inputID, "post checkpoint steering")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := conversation.PrepareUserInputs(association, []domain.UserInput{value})
	if err != nil {
		t.Fatal(err)
	}
	if err := prepared.Finalize(); err != nil {
		t.Fatal(err)
	}
	entries := conversation.history.Entries()
	tail = append(tail, entries[len(entries)-1])
	var tailEnvelopes []provider.NativeCommitEnvelope
	for _, entry := range tail {
		envelope, err := encodeNativeCommit(entry)
		if err != nil {
			t.Fatal(err)
		}
		tailEnvelopes = append(tailEnvelopes, envelope)
	}
	records = append(records, testRestoreRecords(t, tailEnvelopes, []tool.ModelOutput{testsupport.ReadOutput(t, "call-next", "next", `{"status":"success","code":"ok","content":"done"}`)})...)
	testsupport.CheckPostCheckpointSteering(t, conversation, sampling, records)
}
