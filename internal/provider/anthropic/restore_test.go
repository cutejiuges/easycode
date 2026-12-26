package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func TestRestoreConversationMatchesUninterruptedNextRequest(t *testing.T) {
	t.Parallel()
	instance, err := New(Config{
		BaseURL: "https://example.invalid/v1", APIKey: secret.New("fixture-key"), Model: "claude-test", CachePolicy: testCachePolicy(t, domain.AnthropicCache1h),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	entries := testAssociatedHistory([]nativeHistoryEntry{
		testInputEntry(t, newUserMessage("  中文\n\tcode  \n")), {
			Kind: nativeHistorySample,
			Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{
				{Type: blockTypeThinking, Thinking: "private", Signature: "opaque-signature"},
				{Type: blockTypeText, Text: "answer-1"},
			}},
			Metadata: messageMetadata{ID: "msg-1", Model: "claude-test"},
		},
		testInputEntry(t, newUserMessage("second")), {
			Kind: nativeHistorySample,
			Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{
				Type: "future_block", Raw: json.RawMessage(`{"type":"future_block","opaque":{"value":2}}`),
			}}},
			Metadata: messageMetadata{
				ID: "msg-2", Model: "claude-test",
				Usage: rawUsage{InputTokens: optionalUint{Known: true, Value: 9}},
			},
		},
		testInputEntry(t, newUserMessage("search")), {
			Kind: nativeHistorySample,
			Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{
				{Type: blockTypeToolUse, ID: "toolu-glob", Name: "Glob", Input: json.RawMessage(`{"pattern":"**/*.go"}`)},
				{Type: blockTypeToolUse, ID: "toolu-grep", Name: "Grep", Input: json.RawMessage(`{"pattern":"TODO"}`)},
				{Type: blockTypeToolUse, ID: "toolu-read", Name: "Read", Input: json.RawMessage(`{"file_path":"README.md"}`)},
			}},
			Metadata: messageMetadata{ID: "msg-search", Model: "claude-test"},
		},
		{
			Kind: nativeHistoryToolOutputs,
			ToolOutputs: nativeMessage{Role: roleUser, Content: []NativeItem{
				{Type: blockTypeToolResult, ToolUseID: "toolu-glob", Content: "frozen glob"},
				{Type: blockTypeToolResult, ToolUseID: "toolu-grep", Content: "frozen grep"},
				{Type: blockTypeToolResult, ToolUseID: "toolu-read", Content: "frozen read"},
			}},
		},
		testInputEntry(t, newUserMessage("edit")), {
			Kind: nativeHistorySample,
			Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{
				{Type: blockTypeThinking, Thinking: "private-edit", Signature: "opaque-edit-signature"},
				{Type: blockTypeToolUse, ID: "toolu-edit", Name: "Edit", Input: json.RawMessage(`{"file_path":"main.go","old_string":"old","new_string":"new"}`)},
			}},
			Metadata: messageMetadata{ID: "msg-edit", Model: "claude-test"},
		},
		{Kind: nativeHistoryToolOutputs, ToolOutputs: nativeMessage{Role: roleUser, Content: []NativeItem{{Type: blockTypeToolResult, ToolUseID: "toolu-edit", Content: "frozen patch"}}}},
	})
	entries = append(entries,
		testInputEntry(t, newUserMessage("write")),
		nativeHistoryEntry{Kind: nativeHistorySample, Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{Type: blockTypeToolUse, ID: "toolu-write", Name: "Write", Input: json.RawMessage(`{"file_path":"new/a","content":"中文\r\n"}`)}}}, Metadata: messageMetadata{ID: "msg-write", Model: "claude-test"}},
		nativeHistoryEntry{Kind: nativeHistoryToolOutputs, ToolOutputs: nativeMessage{Role: roleUser, Content: []NativeItem{{Type: blockTypeToolResult, ToolUseID: "toolu-write", Content: "Created new/a (8 bytes, 1 lines, 1 directories created)"}}}},
	)
	entries = testAssociatedHistory(entries)
	uninterrupted := testConversation(t, instance)
	commits := make([]provider.NativeCommitEnvelope, 0, len(entries))
	for _, entry := range entries {
		commit, encodeErr := encodeNativeCommit(entry)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		if entry.Metadata.ID == "msg-edit" {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stream := testConsumeStream(t, uninterrupted, ctx, cancel, nil, testsupport.ToolCatalog(t), testsupport.PatchMessages(editFrames()))
			commit = testsupport.CommitPatchStream(t, stream, commit)
		} else {
			uninterrupted.history.Append(entry)
		}
		commits = append(commits, commit)
	}
	records := testRestoreRecords(t, commits, testsupport.RestoreFixtureOutputs(t, "toolu-", tool.WireStructured)...)
	source := provider.HistorySource{ThreadID: "01900000-0000-7000-8000-000000000001", Family: domain.ProviderAnthropic, Wire: "messages", Model: instance.config.Model}
	for boundary := 1; boundary <= len(records)+2; boundary++ {
		ctx := &testsupport.RecordCancelContext{Context: context.Background(), Remaining: boundary}
		got, err := NewHistoryReader().ProjectStoredHistory(ctx, source, records, nil)
		if err == nil || len(got.Turns) != 0 {
			t.Fatalf("cancellation boundary %d leaked view", boundary)
		}
	}
	restoredValue, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", records)
	if err != nil {
		t.Fatal(err)
	}
	restored := restoredValue.(*Conversation)
	input := testsupport.DefaultSamplingInput(t, instance.config.Inference)
	before, err := uninterrupted.TestRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	after, err := restored.TestRequest(input)
	if err != nil || !before.Equal(after) || !bytes.Contains(after.Bytes(), []byte(`"ttl":"1h"`)) {
		t.Fatal("restored patch changed the TTL request", err)
	}
	_, uninterruptedFootprint, err := uninterrupted.ProjectContextWindow()
	if err != nil {
		t.Fatal(err)
	}
	_, restoredFootprint, err := restored.ProjectContextWindow()
	if err != nil {
		t.Fatal(err)
	}
	if restoredFootprint != uninterruptedFootprint {
		t.Fatalf("restored footprint differs: %#v %#v", restoredFootprint, uninterruptedFootprint)
	}
	uninterruptedView := uninterrupted.ProjectHistory()
	restoredView := restored.ProjectHistory()
	if !reflect.DeepEqual(restoredView, uninterruptedView) {
		t.Fatalf("restored projection differs: %#v %#v", restoredView, uninterruptedView)
	}
	restoredView.Turns[0].Messages[0].Text = "mutated projection"
	next := newUserMessage("third")
	projectInstructions := testAnthropicProjectInstructions(t, "AGENTS.md", "same-startup-snapshot")
	uninterruptedToolView := testAnthropicToolView(t)
	restoredToolView := testAnthropicToolView(t)
	if uninterruptedToolView.Fingerprint() != restoredToolView.Fingerprint() {
		t.Fatal("restored tool catalog fingerprint differs")
	}
	uninterruptedRequest, err := compileMessagesRequest(instance.config.Model, int(instance.config.Inference.MaxOutputTokens()), append(uninterrupted.historySnapshot(), testInputEntry(t, next)), &projectInstructions, uninterruptedToolView)
	if err != nil {
		t.Fatal(err)
	}
	restoredRequest, err := compileMessagesRequest(instance.config.Model, int(instance.config.Inference.MaxOutputTokens()), append(restored.historySnapshot(), testInputEntry(t, next)), &projectInstructions, restoredToolView)
	if err != nil {
		t.Fatal(err)
	}
	uninterruptedBytes := uninterruptedRequest.Bytes()
	restoredBytes := restoredRequest.Bytes()

	golden, err := os.ReadFile(filepath.Join("testdata", "write_continuation.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(golden), restoredBytes) {
		t.Fatalf("Write continuation golden changed: %s", restoredBytes)
	}

	if !bytes.Equal(restoredBytes, uninterruptedBytes) {
		t.Fatalf("restored request differs:\n%s\n%s", restoredBytes, uninterruptedBytes)
	}
	first, err := contextplan.NewSegment("anthropic-messages-request", contextplan.StabilityTurnStable, "v1", uninterruptedRequest)
	if err != nil {
		t.Fatal(err)
	}
	second, err := contextplan.NewSegment("anthropic-messages-request", contextplan.StabilityTurnStable, "v1", restoredRequest)
	if err != nil {
		t.Fatal(err)
	}
	restoredShape := buildMessagesRequest(instance.config.Model, int(instance.config.Inference.MaxOutputTokens()), append(restored.historySnapshot(), testInputEntry(t, next)), &projectInstructions, restoredToolView)
	if first.Fingerprint() != second.Fingerprint() || len(restoredShape.Messages) != 15 ||
		restoredShape.Messages[0].Content[0].Text != projectInstructions.RenderedText() ||
		restoredShape.Messages[4].Content[0].Type != "future_block" ||
		restoredShape.Messages[6].Content[0].ID != "toolu-glob" || restoredShape.Messages[6].Content[1].ID != "toolu-grep" ||
		restoredShape.Messages[6].Content[2].ID != "toolu-read" || restoredShape.Messages[7].Content[0].ToolUseID != "toolu-glob" ||
		restoredShape.Messages[7].Content[1].ToolUseID != "toolu-grep" || restoredShape.Messages[7].Content[2].ToolUseID != "toolu-read" ||
		restoredShape.Messages[7].Content[0].Content != "frozen glob" || restoredShape.Messages[7].Content[1].Content != "frozen grep" ||
		restoredShape.Messages[7].Content[2].Content != "frozen read" || restoredShape.Messages[9].Content[0].Signature != "opaque-edit-signature" ||
		restoredShape.Messages[12].Content[0].Name != "Write" || restoredShape.Messages[13].Content[0].ToolUseID != "toolu-write" ||
		restoredShape.Messages[9].Content[1].Name != "Edit" || restoredShape.Messages[10].Content[0].ToolUseID != "toolu-edit" || restoredShape.Messages[10].Content[0].Content != "frozen patch" {
		t.Fatalf("fingerprints/order differ: %q %q %#v", first.Fingerprint(), second.Fingerprint(), restoredShape.Messages)
	}

	changedProjectInstructions := testAnthropicProjectInstructions(t, "AGENTS.md", "changed-startup-snapshot")
	changedRequest, err := compileMessagesRequest(instance.config.Model, int(instance.config.Inference.MaxOutputTokens()), append(restored.historySnapshot(), testInputEntry(t, next)), &changedProjectInstructions, testAnthropicToolView(t))
	if err != nil {
		t.Fatal(err)
	}
	changedShape := buildMessagesRequest(instance.config.Model, int(instance.config.Inference.MaxOutputTokens()), append(restored.historySnapshot(), testInputEntry(t, next)), &changedProjectInstructions, testAnthropicToolView(t))
	if bytes.Equal(changedRequest.Bytes(), restoredRequest.Bytes()) ||
		!reflect.DeepEqual(changedShape.Messages[1:], restoredShape.Messages[1:]) ||
		changedShape.Messages[0].Content[0].Text == restoredShape.Messages[0].Content[0].Text {
		t.Fatalf("changed project instructions modified native history: %#v %#v", restoredShape.Messages, changedShape.Messages)
	}
	_, changedFootprint, err := restored.ProjectContextWindow()
	if err != nil || changedFootprint != restoredFootprint {
		t.Fatalf("project instruction change modified footprint: %#v, %v", changedFootprint, err)
	}
	originalProjectJSON, err := codec.MarshalCanonical(json.RawMessage(projectInstructions.CanonicalJSON()), contextplan.MaxSegmentBytes)
	if err != nil {
		t.Fatal(err)
	}
	originalProjectSegment, err := contextplan.NewSegment(
		"project_instructions", contextplan.StabilityProjectStable, projectInstructions.Revision(), originalProjectJSON,
	)
	if err != nil {
		t.Fatal(err)
	}
	changedProjectJSON, err := codec.MarshalCanonical(json.RawMessage(changedProjectInstructions.CanonicalJSON()), contextplan.MaxSegmentBytes)
	if err != nil {
		t.Fatal(err)
	}
	changedProjectSegment, err := contextplan.NewSegment(
		"project_instructions", contextplan.StabilityProjectStable, changedProjectInstructions.Revision(), changedProjectJSON,
	)
	if err != nil {
		t.Fatal(err)
	}
	if originalProjectSegment.Fingerprint() == changedProjectSegment.Fingerprint() {
		t.Fatal("changed project instructions did not change the project-stable fingerprint")
	}
	for _, commit := range commits {
		if bytes.Contains(commit.Payload(), []byte("startup-snapshot")) {
			t.Fatalf("native commit contains project instructions: %s", commit.Payload())
		}
	}
}

func TestRestoreConversationRejectsEntireHistoryOnOneBadCommit(t *testing.T) {
	t.Parallel()
	instance, err := New(Config{
		BaseURL: "https://example.invalid/v1", APIKey: secret.New("fixture-key"), Model: "claude-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	valid, err := encodeNativeCommit(nativeHistoryEntry{
		Kind:      nativeHistorySample,
		Assistant: nativeMessage{Role: roleAssistant, Content: []NativeItem{{Type: blockTypeText, Text: "answer"}}},
		Metadata:  messageMetadata{ID: "msg-1", Model: "claude-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, replacement := range []string{`"known":null`, `"Known":false`, `"known":false,"known":true`} {
		payload := strings.Replace(string(valid.Payload()), `"known":false`, replacement, 1)
		invalid, err := provider.NewNativeCommitEnvelope(valid.Family(), valid.Wire(), []byte(payload))
		if err != nil {
			t.Fatal(err)
		}
		restored, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", testSampleRestoreSequence(t, valid, invalid))
		if err == nil || restored != nil {
			t.Fatalf("accepted ambiguous nested usage: %s", replacement)
		}
		if string(invalid.Payload()) != payload {
			t.Fatal("restore rewrote native payload")
		}
	}
	bad, err := provider.NewNativeCommitEnvelope(
		domain.ProviderAnthropic, messagesWire, json.RawMessage(`{"kind":"sample","input":{"role":"assistant","content":[]},"assistant":{"role":"assistant","content":[]},"metadata":{"id":"msg-2","model":"claude-test","stop_reason":{"known":false},"usage":{"input_tokens":{"known":false},"cache_creation_input_tokens":{"known":false},"cache_read_input_tokens":{"known":false},"output_tokens":{"known":false},"thinking_tokens":{"known":false}}}}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", testSampleRestoreSequence(t, valid, bad))
	if err == nil || restored != nil {
		t.Fatalf("RestoreConversation() = %#v, %v", restored, err)
	}
	if strings.Contains(err.Error(), "first") || strings.Contains(err.Error(), "claude-test") {
		t.Fatalf("restore error exposed payload: %v", err)
	}
}

func editFrames() []string {
	return []string{
		`{"type":"message_start","message":{"id":"msg-edit","model":"claude-test"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"private-edit"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"opaque-edit-signature"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu-edit","name":"Edit","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"file_path\":\"main.go\",\"old_string\":\"old\","}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"new_string\":\"new\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_stop"}`,
	}
}
