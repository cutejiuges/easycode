package anthropic

import (
	"strings"
	"testing"

	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestCompactionStreamFailuresAndUTF8(t *testing.T) {
	testsupport.CheckCompactionStreams(t, compactionStreamFixture, compactionStreamFrames, []string{`"thinking":{"type":"adaptive","display":"omitted"}`, `"output_config":{"effort":"high"}`, `"max_tokens":4096`})
}
func TestCompactionStreamCancellation(t *testing.T) {
	testsupport.CheckCompactionCancellation(t, compactionStreamFixture)
}

func TestForkSummaryFinalAnswer(t *testing.T) {
	reader := NewHistoryReader()
	plain := compactionStreamFrames("success")
	frames := []string{plain[0], plain[1], plain[2], plain[3],
		`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":"","signature":"secret"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"private"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"redacted_thinking","data":"opaque"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":3,"delta":{"type":"text_delta","text":"\r\n完成 "}}`,
		`{"type":"content_block_stop","index":3}`,
		plain[4], plain[5],
	}
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, frames, "修复 Error 后继续\r\n完成 ", true, true)
	// 后续的 end_turn 不能把明确的错误角色、工具调用或拒答变成可信摘要。
	for _, start := range []string{
		strings.Replace(plain[0], `"assistant"`, `"user"`, 1),
		strings.Replace(plain[0], `"content":[]`, `"content":[{"type":"tool_use"}]`, 1),
	} {
		testsupport.CheckForkSummary(t, compactionStreamFixture, reader, append([]string{start}, plain[1:]...), "", false, false)
	}
	refusal := compactionStreamFrames("refusal")
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, append(refusal[:5], plain[4:]...), "", false, false)
	for _, mode := range []string{"empty", "tool", "incomplete", "disconnect"} {
		testsupport.CheckForkSummary(t, compactionStreamFixture, reader, compactionStreamFrames(mode), "", mode == "empty", false)
	}
}

func compactionStreamFrames(mode string) []string {
	events := []string{
		`{"type":"message_start","message":{"id":"summary","type":"message","role":"assistant","model":"model","content":[],"usage":{"input_tokens":100,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"修复 Error 后继续"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10}}`,
		`{"type":"message_stop"}`,
	}
	switch mode {
	case "refusal":
		events[4] = `{"type":"message_delta","delta":{"stop_reason":"refusal"}}`
	case "incomplete":
		events[4] = `{"type":"message_delta","delta":{"stop_reason":"max_tokens"}}`
	case "tool":
		events[1] = `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call","name":"exec_command","input":{}}}`
	case "empty":
		events[2] = `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" "}}`
	case "disconnect":
		events = events[:4]
	}
	return events
}
func compactionStreamFixture(t *testing.T, url string) (testsupport.CompactionConversation, provider.CompactionInput) {
	t.Helper()
	settings := reasoningRestoreSettings(t)
	instance, err := New(Config{Inference: settings, BaseURL: url, APIKey: secret.New("private-secret"), Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := instance.Close(); err != nil {
			t.Error(err)
		}
	})
	conversation := testConversation(t, instance)
	for _, entry := range testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, newUserMessage(strings.Repeat("old history ", 100)))}) {
		conversation.history.Append(entry)
	}
	input := testsupport.DefaultSamplingInput(t, instance.config.Inference)
	compact := testsupport.CompactionInput(t, input, "", 4096)

	return conversation, compact
}
func (conversation *Conversation) TestOperationBusy() bool { return conversation.operations.Busy() }
