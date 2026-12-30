package openai

import (
	"bytes"
	"os"
	"reflect"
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
	policy := testCachePolicy(t, domain.OpenAICacheThread, domain.OpenAIWebSocketAuto)
	instance, err := New(Config{CachePolicy: policy, BaseURL: "https://example.invalid", APIKey: secret.New("fixture-key"), Model: "model"})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	testsupport.CheckImportedSummary(t, testConversation(t, instance), NewHistoryReader(), testsupport.DefaultSamplingInput(t, instance.config.Inference), policy, `{"type":"message","role":"user","content":[{"type":"input_text","text":"BODY"}]}`)
}

func TestSummaryPreflightChecksWebSocketEnvelope(t *testing.T) {
	c, input := compactionStreamFixture(t, "https://example.invalid")
	source := c.(*Conversation)
	window := source.history.Snapshot()
	body, err := source.compileCompactionRequest(window, input)
	if err != nil {
		t.Fatal(err)
	}
	// HTTP 正好到达上限，发送同一完整窗口的 response.create 则超限。
	window.Entries[0].UserInputs[0].Content[0].Text += strings.Repeat("x", maxResponsesRequestBytes-body.Len())
	source.provider.config.CachePolicy = testCachePolicy(t, domain.OpenAICacheOmit, domain.OpenAIWebSocketAuto)
	if logical, err := source.compileCompactionRequest(window, input); !codec.IsCanonicalSizeLimit(err) || logical.Len() != maxResponsesRequestBytes {
		t.Fatal("WebSocket summary limit did not distinguish the logical request from the frame")
	}
}

func TestPreparedInputChecksFullWebSocketEnvelope(t *testing.T) {
	c, compact := compactionStreamFixture(t, "https://example.invalid")
	live, input := c.(*Conversation), compact.Sampling()
	window := live.history.Snapshot()
	sample := nativeHistoryEntry{Kind: nativeHistorySample, TurnID: window.Entries[0].TurnID, Outputs: []NativeItem{
		{Type: "reasoning", EncryptedContent: "opaque"},
		{Type: "message", Role: "assistant", Content: []ContentPart{{Type: "output_text", Text: "done"}}},
	}}
	window.Entries = append(window.Entries, sample, testInputEntry(t, NewUserItem("next")))
	plan, err := live.planSamplingRequest(window, input)
	if err != nil {
		t.Fatal(err)
	}
	http, err := plan.body()
	if err != nil {
		t.Fatal(err)
	}
	frame, err := plan.websocketBody("", 0)
	if err != nil || frame.Len() <= http.Len() {
		t.Fatal("expected a larger full frame", err)
	}
	// 同一个历史窗口，短输入恰好填满完整帧，长输入恰好填满 HTTP 请求。
	sample.Outputs[0].EncryptedContent += strings.Repeat("x", maxResponsesRequestBytes-frame.Len())
	live.history.Append(sample)
	live.wsResponseID = "previous"
	auto := testCachePolicy(t, domain.OpenAICacheOmit, domain.OpenAIWebSocketAuto)
	live.provider.config.CachePolicy = auto
	exact := testsupport.PrepareUserInput(t, live, testInputID("next"), "next")
	if err := exact.CheckRequest(input); err != nil {
		t.Fatal(err)
	}
	if err := exact.Discard(); err != nil {
		t.Fatal(err)
	}
	full := testsupport.PrepareUserInput(t, live, testInputID("full"), "next"+strings.Repeat("x", frame.Len()-http.Len()))
	if err := full.CheckRequest(input); !codec.IsCanonicalSizeLimit(err) || live.httpFallback.Load() || live.wsResponseID != "previous" || live.socket != nil {
		t.Fatal("preflight accepted an oversized frame or changed connection state", err)
	}
	live.provider.config.CachePolicy = domain.DefaultCachePolicy()
	if err := full.CheckRequest(input); err != nil {
		t.Fatal("HTTP-only request rejected", err)
	}
	live.provider.config.CachePolicy = auto
	live.httpFallback.Store(true)
	if err := full.CheckRequest(input); err != nil {
		t.Fatal("pinned HTTP request rejected", err)
	}
	if err := full.Discard(); err != nil || live.operations.Busy() || live.history.Snapshot().Revision != 2 {
		t.Fatal("discarded candidate changed history or remained pending", err)
	}
}

func TestForkSourceReplayVerifiesEachClaimOncePerWindow(t *testing.T) {
	c, _ := compactionStreamFixture(t, "https://example.invalid")
	live := testConversation(t, c.(*Conversation).provider)
	adapter := nativeReplayCodec()
	var checks int
	adapter.CompactionSource = func(w nativeWindowSnapshot, model string, validate func() error) (provider.CompactionSource, error) {
		checks++
		return nativeCompactionSourceChecked(w, model, validate)
	}
	var records []provider.RestoreRecord
	for _, text := range []string{"first", "second"} {
		records = append(records, live.TestAppendInput(t, text))
		source, err := live.ForkSummarySource()
		if err != nil {
			t.Fatal(err)
		}
		attempt, err := provider.NewCompactionSourceRestoreRecord(source)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, attempt, attempt)
	}
	var restored nativeHistory
	restore := func() error {
		_, err := provider.RestoreNativeHistory(t.Context(), "model", records, &restored, nativeSequenceRules(), adapter)
		return err
	}
	if err := restore(); err != nil || checks != 2 {
		t.Fatal("unchanged window recomputed or new window skipped", checks, err)
	}
	records[len(records)-1] = records[1]
	if restore() == nil || checks != 4 {
		t.Fatal("stale source accepted or cache escaped replay")
	}
}

func TestCheckpointWindowAndRestoredRequest(t *testing.T) {
	auto := testsupport.AutoCompactionScope(t, "01900000-0000-7000-8000-000000000099", 1)
	for _, scope := range []domain.CompactionScope{domain.ManualCompactionScope(), auto} {
		for _, key := range []domain.OpenAICacheKeyMode{domain.OpenAICacheOmit, domain.OpenAICacheThread} {
			policy := testCachePolicy(t, key, domain.OpenAIHTTPSSE)
			t.Run(string(scope.Trigger)+"/"+string(key), func(t *testing.T) { testCheckpointWindowAndRestoredRequest(t, scope, policy) })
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
	entries := testAssociatedHistory([]nativeHistoryEntry{testInputEntry(t, NewUserItem(strings.Repeat("archived work ", 100))), {Kind: nativeHistorySample, Outputs: []NativeItem{{Type: "reasoning", EncryptedContent: "old-opaque"}, {Type: "message", Role: "assistant", Content: []ContentPart{{Type: "output_text", Text: "old answer"}}}}}})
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
		goldenPath = "testdata/cache_thread_compaction_request.golden.json"
	}
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(request.Bytes(), bytes.TrimSpace(golden)) {
		t.Fatal("compaction request golden mismatch")
	}

	var wire responsesRequest
	if err := codec.Unmarshal(request.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.ToolChoice != "none" || wire.MaxOutputTokens != 4096 || len(wire.Tools) != 11 || !strings.Contains(string(request.Bytes()), "preserve test failures") {
		t.Fatal("summary request protection or sources missing")
	}
	testsupport.CheckCheckpointWindow(t, conversation, scope, input, compactInput, records, func(prepared *provider.PreparedCompaction, checkpoint provider.CheckpointEnvelope) {
		testOfflineUsageEvidence(t, instance, prepared, checkpoint)
	})
}

func assertCompactionAfterToolSteering(t *testing.T, conversation *Conversation, sampling provider.TurnInput, records []provider.RestoreRecord) {
	t.Helper()
	records = testsupport.CompactToolHistory(t, conversation, sampling, records)

	// 两次压缩之后，工具闭环的同轮 steering 仍按原生顺序追加。
	initial := testInputEntry(t, NewUserItem("post checkpoint input"))
	tail := []nativeHistoryEntry{initial, nativeHistoryEntry{Kind: nativeHistorySample, TurnID: initial.TurnID, Outputs: []NativeItem{{Type: "function_call", ID: "fc-next", CallID: "call-next", Name: "Read", Arguments: `{"file_path":"next"}`}}}, nativeHistoryEntry{Kind: nativeHistoryToolOutputs, TurnID: initial.TurnID, ToolOutputs: []NativeItem{{Type: "function_call_output", CallID: "call-next", Output: `{"status":"success","code":"ok","content":"done"}`}}}}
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
	records = append(records, testRestoreRecords(t, tailEnvelopes, []tool.ModelOutput{testsupport.ReadOutput(t, "call-next", "next", "done")})...)
	testsupport.CheckPostCheckpointSteering(t, conversation, sampling, records)
}

func TestStopLimitAcrossPublishedWindows(t *testing.T) {
	c, _, _ := stopTestConversation(t)
	var previous nativeWindowSnapshot
	for i, text := range []string{"first", "second"} {
		source, err := nativeCompactionSource(c.history.Snapshot(), "model")
		if err != nil {
			t.Fatal(err)
		}
		cp, err := c.TestCheckpoint(domain.ManualCompactionScope(), domain.CompactionID(testInputID(text)), source, text, "opaque", domain.NewNoTaskProgress())
		if err != nil || cp.Finalize() != nil {
			t.Fatal("checkpoint failed", err)
		}
		if _, ok := c.samplingHistory(); ok {
			t.Fatal("completed sample became eligible after compaction")
		}
		stop, _ := domain.NewStopFeedbackOnly(testsupport.StopFeedback(t, uint32(i)))
		prepared, err := c.PrepareStopContinuation(stop)
		if err != nil || prepared.Finalize() != nil {
			t.Fatal("lost Stop position", err)
		}
		if i == 0 {
			previous = c.history.ActiveSnapshot()
		}
		c.history.Append(stopTestSample(stopTestTurn, text))
	}
	current := c.history.ActiveSnapshot()
	check := func(w nativeWindowSnapshot) error { return provider.ValidateNativeWindow(w, nativeSequenceRules()) }
	if check(previous) != nil || check(current) != nil || previous.Offset != 0 || previous.Revision != 3 || previous.Count != 1 ||
		current.Revision != 6 || current.Count != 2 || previous.Summary.Text() != "first" || current.Summary.Text() != "second" {
		t.Fatal("mixed checkpoint versions")
	}
	full := c.history.Snapshot()
	if full.Offset != 4 || check(full) == nil {
		t.Fatal("accepted full history as an active suffix")
	}
	if _, _, err := projectContextWindow(full); err != nil || !reflect.DeepEqual(full.RequestEntries(), current.RequestEntries()) {
		t.Fatal("full and active windows produced different requests", err)
	}
	full.Entries, full.Offset = current.Entries, 0
	if check(full) == nil {
		t.Fatal("accepted unverified boundary")
	}
	previous.Checkpoint = current.Checkpoint
	if _, _, err := projectContextWindow(previous); err == nil || check(previous) == nil {
		t.Fatal("accepted a checkpoint from another publication")
	}
	current.RequestEntries()[0].UserInputs[0].Role = "changed"
	current.Entries[1].Outputs[0].EncryptedContent = "changed"
	if next := c.history.ActiveSnapshot(); next.RequestEntries()[0].UserInputs[0].Role == "changed" || next.Entries[1].Outputs[0].EncryptedContent == "changed" {
		t.Fatal("window mutated shared native state")
	}
	for _, index := range []uint32{0, 2} {
		stop, _ := domain.NewStopFeedbackOnly(testsupport.StopFeedback(t, index))
		if _, err := c.PrepareStopContinuation(stop); err == nil {
			t.Fatal("stale or excessive Stop accepted")
		}
	}
}
