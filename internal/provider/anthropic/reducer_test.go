package anthropic

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider/testsupport"
	"easycode/internal/provider/transport"
	"easycode/internal/tool"
)

func TestStreamReducerPreservesThinkingSignatureAndRedactedData(t *testing.T) {
	reducer := newStreamReducer()
	events := []string{
		`{"type":"message_start","message":{"id":"msg-1","model":"claude-test"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"duplicate","signature":"old"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"private"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"opaque-signature"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"opaque-data","future":true}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_stop"}`,
	}
	semanticCount := 0
	for _, data := range events {
		result, err := reduceAnthropicTestEvent(reducer, data)
		if err != nil {
			t.Fatalf("reduce %s: %v", data, err)
		}
		if result.semantic != nil {
			semanticCount++
		}
	}
	blocks := reducer.assistantMessage().Content
	if semanticCount != 0 || len(blocks) != 2 {
		t.Fatalf("semantic=%d blocks=%#v", semanticCount, blocks)
	}
	if blocks[0].Thinking != "private" || blocks[0].Signature != "opaque-signature" {
		t.Fatalf("thinking block: %#v", blocks[0])
	}
	if blocks[1].RedactedData != "opaque-data" || len(blocks[1].Raw) == 0 {
		t.Fatalf("redacted block: %#v", blocks[1])
	}
}

func TestStreamReducerProducesOrderedHeterogeneousReadyCalls(t *testing.T) {
	reducer := newStreamReducer(testsupport.ToolCatalog(t))
	events := []string{
		`{"type":"message_start","message":{"id":"msg-tools","model":"claude-test"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu-0","name":"Glob","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"pattern\":\"**/*.go\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu-1","name":"Grep","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"pattern\":\"TODO\",\"path\":\".\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu-2","name":"Read","input":{}}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"file_path\":\"README.md\"}"}}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_stop"}`,
	}
	for _, event := range events {
		if _, err := reduceAnthropicTestEvent(reducer, event); err != nil {
			t.Fatalf("reduce %s: %v", event, err)
		}
	}
	ready := reducer.readyCalls()
	if len(ready) != 3 || ready[1].GrepInput().Path() != "" || !strings.Contains(string(reducer.assistantMessage().Content[1].Input), `"path":"."`) {
		t.Fatal("lost native root path")
	}
	if ready[0].Capability() != tool.CapabilityGlob || ready[1].Capability() != tool.CapabilityGrep || ready[2].Capability() != tool.CapabilityRead {
		t.Fatalf("异构 ready calls = %#v", ready)
	}
}

func TestStreamReducerRejectsIncompleteToolInput(t *testing.T) {
	reducer := newStreamReducer(testsupport.ToolCatalog(t))
	for _, event := range []string{
		`{"type":"message_start","message":{"id":"msg-tool","model":"claude-test"}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu-1","name":"Read","input":{}}}`,
	} {
		if _, err := reduceAnthropicTestEvent(reducer, event); err != nil {
			t.Fatal(err)
		}
	}
	_, err := reduceAnthropicTestEvent(reducer, `{"type":"content_block_stop","index":0}`)
	assertFaultCode(t, err, fault.CodeStreamProtocol)
	if len(reducer.readyCalls()) != 0 {
		t.Fatalf("incomplete tool input produced ready calls: %#v", reducer.readyCalls())
	}
}

func TestStreamReducerProducesNormalizedUsage(t *testing.T) {
	reducer := newStreamReducer()
	for _, data := range []string{
		`{"type":"message_start","message":{"id":"msg-1","model":"claude-test","usage":{"input_tokens":0,"cache_creation_input_tokens":3,"cache_read_input_tokens":7}}}`,
		textBlockStartEvent(0),
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"answer"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}`,
		`{"type":"message_stop"}`,
	} {
		if _, err := reduceAnthropicTestEvent(reducer, data); err != nil {
			t.Fatalf("reduce %s: %v", data, err)
		}
	}
	usage, err := reducer.sampleUsage()
	if err != nil {
		t.Fatal(err)
	}
	assertAnthropicMetric(t, usage.InputUncached(), domain.UsageMetricKnown, 0, true)
	assertAnthropicMetric(t, usage.CacheRead(), domain.UsageMetricKnown, 7, true)
	assertAnthropicMetric(t, usage.CacheWrite(), domain.UsageMetricKnown, 3, true)
	assertAnthropicMetric(t, usage.Output(), domain.UsageMetricKnown, 0, true)
	assertAnthropicMetric(t, usage.ReasoningOutput(), domain.UsageMetricUnknown, 0, false)
}

func assertAnthropicMetric(t *testing.T, metric domain.UsageMetric, state domain.UsageMetricState, value uint64, hasValue bool) {
	t.Helper()
	got, ok := metric.Value()
	if metric.State() != state || got != value || ok != hasValue {
		t.Fatalf("metric = state %q value %d ok %t, want state %q value %d ok %t", metric.State(), got, ok, state, value, hasValue)
	}
}

func reduceAnthropicTestEvent(reducer *streamReducer, data string) (reducerResult, error) {
	return reducer.reduce(transport.SSEEvent{Data: data})
}

func assertFaultCode(t *testing.T, err error, code fault.Code) {
	t.Helper()
	var faultError *fault.Error
	if !errors.As(err, &faultError) || faultError.Code != code {
		t.Fatalf("error: got %v want code %s", err, code)
	}
}

func textBlockStartEvent(index int) string {
	if index == 0 {
		return `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`
	}
	return `{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`
}

func TestEditDraftInterleavedStrings(t *testing.T) {
	catalog := testsupport.ToolCatalog(t)
	r := newStreamReducer(catalog)
	r.edits = make(map[*blockState]*editDraft)
	feed := func(data string) *protocol.Event {
		t.Helper()
		result, err := reduceAnthropicTestEvent(r, data)
		if err != nil {
			t.Fatal(err)
		}
		return result.semantic
	}
	delta := func(index int, part string) *protocol.Event {
		return feed(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%s}}`, index, quoteExecJSON(t, part)))
	}
	feed(`{"type":"message_start","message":{"id":"m","model":"claude-test"}}`)
	for i := range 2 {
		event := feed(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"call%d","name":"Edit","input":{"file_path":"ignored"}}}`, i, i))
		if p := testsupport.PatchDraft(t, event); p.DraftIndex != uint32(i) || p.ReceivedBytes != 0 || p.Path != "" {
			t.Fatal("edit counted start input")
		}
	}
	const first = `{"new_string":"one\ntwo\nthree\nfour\n","file_\u0070ath":"mai`
	if p := testsupport.PatchDraft(t, delta(0, first)); p.Path != "" || len(p.Lines) != 0 || p.ReceivedBytes != len(first) {
		t.Fatal("partial path disclosed content")
	}
	const single = `{"file_path":"main.go","old_string":"\n","new_string":""}`
	second := testsupport.PatchDraft(t, delta(1, single))
	if second.DraftIndex != 1 || len(second.Lines) != 1 || second.Lines[0].Kind != protocol.PatchDraftRemove || second.Lines[0].Text != "" || second.ReceivedBytes != len(single) {
		t.Fatal("empty replacement or interleaving changed draft")
	}
	path := testsupport.PatchDraft(t, delta(0, `n.go","old_string":"file_path\`))
	if path.Path != "main.go" || len(path.Lines) != 3 || !path.Truncated || path.Lines[0].Text != "one" || path.Lines[1].Text != "three" || !path.Lines[1].GapBefore || path.Lines[2].Text != "four" {
		t.Fatal("late target lost confirmed lines", path)
	}
	for _, part := range []string{`"\\n\uD8`, `3D\uDE`} {
		if event := delta(0, part); event != nil && len(testsupport.PatchDraft(t, event).Lines) != 3 {
			t.Fatal("partial escape became visible")
		}
	}
	both := testsupport.PatchDraft(t, delta(0, `00\u000a`))
	if len(both.Lines) != 4 || both.Lines[0].Text != "file_path\"\\n😀" || both.Lines[0].Kind != protocol.PatchDraftRemove || both.Lines[1].GapBefore || len(r.readyCalls()) != 0 {
		t.Fatal("incorrect scalar, order or readiness", both)
	}
	delta(0, `","replace_all":false}`)
	for _, index := range []int{1, 0} {
		p := testsupport.PatchDraft(t, feed(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, index)))
		if p.Stage != protocol.PatchDraftCollected || p.DraftIndex != uint32(index) {
			t.Fatal("wrong edit collected")
		}
	}
	feed(`{"type":"message_stop"}`)
	if calls := r.readyCalls(); len(calls) != 2 || calls[0].ProviderCallID() != "call0" || calls[1].ProviderCallID() != "call1" {
		t.Fatal("preview reordered native tool calls")
	}
}

func TestEditDraftWithdrawalPreservesStrictDecode(t *testing.T) {
	const prefix = `{"file_path":"main.go","new_string":"b","old_string":"`
	for _, suffix := range []string{`"}`, `a","file_\u0070ath":"other"}`, `a","replace_all":null}`, `a","` + strings.Repeat("x", 256<<10), `a","replace_all":{}}`} {
		r := newStreamReducer(testsupport.ToolCatalog(t))
		r.edits = make(map[*blockState]*editDraft)
		r.messageStarted = true
		index := 0
		if _, err := r.reduceBlockStart(&index, []byte(`{"type":"tool_use","id":"c","name":"Edit"}`)); err != nil {
			t.Fatal(err)
		}
		for i, part := range []string{prefix, suffix} {
			result, err := r.reduceBlockDelta(&index, []byte(fmt.Sprintf(`{"type":"input_json_delta","partial_json":%s}`, quoteExecJSON(t, part))))
			if err == nil && i == 1 && suffix == `"}` && result.semantic == nil {
				continue
			}
			if err != nil || (testsupport.PatchDraft(t, result.semantic).Path != "") != (i == 0 || suffix == `"}`) {
				t.Fatal("invalid edit did not withdraw")
			}
		}
		if _, err := r.reduceBlockStop(&index); suffix == `"}` {
			ready := r.readyCalls()
			if err != nil || len(ready) != 1 || !ready[0].WriteInput().CreateOnly() {
				t.Fatal("explicit creation lost", err)
			}
		} else if err == nil {
			t.Fatal("invalid edit accepted")
		}
	}
	for _, input := range []string{`{"file_path":"a","old_string":"\u0000`, `{"file_path":"` + strings.Repeat("x", 256<<10)} {
		d := newEditDraft(0)
		if d.advance(input) || d.pos > protocol.MaxPatchDraftPathBytes+32 {
			t.Fatal("scanner accepted NUL or scanned an oversized path")
		}
	}
}
