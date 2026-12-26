package openai

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/provider/transport"
	"easycode/internal/secret"
)

func TestForkSummaryDeadlineAtDrain(t *testing.T) {
	initial, input := compactionStreamFixture(t, "https://example.invalid")
	c := initial.(*Conversation)
	preview, _, err := c.PreflightCompaction(input)
	if err != nil {
		t.Fatal(err)
	}
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	for _, early := range []bool{false, true} {
		ctx := &struct{ context.Context }{t.Context()}
		if early {
			ctx.Context = expired
		}
		// 在归并接纳前或进入排空后确定性切换期限，不依靠定时器竞争。
		execution := c.summaryExecution()
		execution.OpenStream = func(context.Context, nativeWindowSnapshot, provider.CompactionInput) (provider.CompactionStream, error) {
			messages := make(chan transport.SSEMessage, 1)
			messages <- transport.SSEMessage{Event: &transport.SSEEvent{}}
			return provider.CompactionStream{Messages: messages, Cancel: sync.OnceFunc(func() {
				ctx.Context = expired
				close(messages)
			}), Reduce: func(transport.SSEEvent) (bool, error) { return true, nil },
				ForkSummary: func(source provider.CompactionSource) (provider.ForkSummaryResult, error) {
					entry := nativeHistoryEntry{}
					return provider.CompleteForkSummary(source, entry.Usage.normalized, entry.compactionUsage, func() (domain.ContextSummary, error) {
						return domain.NewContextSummary(" ")
					})
				},
			}, nil
		}
		result, err := execution.RunForkSummary(ctx, "01900000-0000-7000-8000-000000000010", preview)
		want := provider.CompactionInvalidResponse
		if early {
			want = provider.CompactionTimedOut
		}
		var failure *provider.CompactionError
		if !errors.As(err, &failure) || failure.Code() != want || result.Observed == early || ctx.Err() != context.DeadlineExceeded || c.TestOperationBusy() {
			t.Fatal("network deadline changed terminal ownership", err)
		}
	}
}

func TestCompactionStreamFailuresAndUTF8(t *testing.T) {
	testsupport.CheckCompactionStreams(t, compactionStreamFixture, compactionStreamFrames, []string{`"reasoning":{"effort":"high","summary":"detailed"}`, `"max_output_tokens":4096`})
}
func TestCompactionStreamCancellation(t *testing.T) {
	testsupport.CheckCompactionCancellation(t, compactionStreamFixture)
}

func TestForkSummaryFinalAnswer(t *testing.T) {
	reader := NewHistoryReader()
	plain := compactionStreamFrames("success")
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, plain, "修复 Error 后继续", true, true)
	// 普通兼容流可能省略终帧 output。若提供，它不能掩盖额外工具、拒答或替换实际完成的正文。
	terminal := func(text string) string {
		return `{"type":"response.completed","response":{"id":"summary","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + text + `"}]}]}}`
	}
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, []string{plain[0], plain[1], terminal("修复 Error 后继续")}, "修复 Error 后继续", true, false)
	for _, bad := range [][]string{
		{plain[0], `{"type":"response.output_item.added","item":{"type":"web_search_call","id":"ws"}}`, plain[1], plain[2]},
		{plain[0], `{"type":"response.output_item.added","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"declined"}]}}`, strings.Replace(plain[1], `"item":`, `"output_index":0,"item":`, 1), plain[2]},
		{plain[0], `{"type":"response.content_part.done","part":{"type":"refusal","refusal":"declined"}}`, plain[1], plain[2]},
		{plain[0], plain[1], terminal("different")},
	} {
		testsupport.CheckForkSummary(t, compactionStreamFixture, reader, bad, "", false, false)
	}
	frames := []string{plain[0],
		`{"type":"response.output_item.done","item":{"type":"reasoning","id":"r","encrypted_content":"opaque"}}`,
		`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"progress"}]}}`,
		`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"partial_answer","content":[{"type":"output_text","text":"partial"}]}}`,
		`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","phase":"final_answer","status":"completed","content":[{"type":"output_text","text":" 修复"},{"type":"output_text","text":"\r\n完成 "}]}}`,
		plain[2],
	}
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, frames, " 修复\r\n完成 ", true, true)
	contradiction := strings.Replace(frames[4], `"status":"completed"`, `"status":"incomplete"`, 1)
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, []string{plain[0], contradiction, plain[2]}, "", false, true)
	for _, ambiguous := range []string{plain[1], frames[4]} {
		frames[3] = ambiguous
		testsupport.CheckForkSummary(t, compactionStreamFixture, reader, frames, "", true, true)
	}
	plain[2] = `{"type":"response.completed","response":{"id":"summary","status":"completed","error":{"message":"private"}}}`
	testsupport.CheckForkSummary(t, compactionStreamFixture, reader, plain, "", false, false)
}

func compactionStreamFrames(mode string) []string {
	events := []string{
		`{"type":"response.created","response":{"id":"summary"}}`,
		`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"修复 Error 后继续"}]}}`,
		`{"type":"response.completed","response":{"id":"summary","status":"completed"}}`,
	}
	switch mode {
	case "refusal":
		events[1] = `{"type":"response.refusal.delta","delta":"secret"}`
	case "incomplete":
		events[2] = `{"type":"response.completed","response":{"id":"summary","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`
	case "tool":
		events[1] = `{"type":"response.output_item.done","item":{"type":"function_call","id":"tool","call_id":"call","name":"exec_command","arguments":"{}"}}`
	case "empty":
		events[1] = `{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":" "}]}}`
	case "disconnect":
		events = events[:2]
	}
	return events
}
func compactionStreamFixture(t *testing.T, url string) (testsupport.CompactionConversation, provider.CompactionInput) {
	t.Helper()
	settings, err := domain.NewOpenAIInference("high", "detailed", 32768)
	if err != nil {
		t.Fatalf("create settings: %v", err)
	}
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
	for _, entry := range testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, NewUserItem(strings.Repeat("old history ", 100)))}) {
		conversation.history.Append(entry)
	}
	input := testsupport.DefaultSamplingInput(t, instance.config.Inference)
	compact := testsupport.CompactionInput(t, input, "", 4096)

	return conversation, compact
}
func (conversation *Conversation) TestOperationBusy() bool { return conversation.operations.Busy() }
