package openai

import (
	"bytes"
	"slices"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

func TestSteeringInputsPreviewCommitRestoreAndRequestEquivalence(t *testing.T) {
	instance, err := New(Config{BaseURL: "https://example.invalid", APIKey: secret.New("fixture-key"), Model: "fixture-model"})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	conversation := testConversation(t, instance)
	turnID := domain.TurnID("01900000-0000-7000-8000-000000000010")
	ids := []domain.InputID{"01900000-0000-7000-8000-000000000011", "01900000-0000-7000-8000-000000000012", "01900000-0000-7000-8000-000000000013"}
	texts := []string{"inspect", "  preserve 中文\n", "also test\t"}
	values := make([]domain.UserInput, len(ids))
	for i, id := range ids {
		values[i], err = domain.NewUserInput(id, texts[i])
		if err != nil {
			t.Fatal(err)
		}
	}
	initial := testsupport.InputAssociation(t, turnID, domain.InputInitial, 0, ids[:1])
	prepared, err := conversation.PrepareUserInputs(initial, values[:1])
	if err != nil {
		t.Fatal(err)
	}
	preview, _, err := prepared.Preview()
	if err != nil || len(preview.History().Turns) != 1 || len(conversation.ProjectHistory().Turns) != 0 {
		t.Fatal("candidate leaked into committed history")
	}
	if err := prepared.Discard(); err != nil {
		t.Fatal(err)
	}
	if len(conversation.historySnapshot()) != 0 {
		t.Fatal("discard committed input")
	}
	prepared, err = conversation.PrepareUserInputs(initial, values[:1])
	if err != nil {
		t.Fatal(err)
	}
	if err := prepared.Finalize(); err != nil {
		t.Fatal(err)
	}
	sample := nativeHistoryEntry{Kind: nativeHistorySample, TurnID: turnID, Outputs: []NativeItem{
		{Type: "reasoning", ID: "private", EncryptedContent: "opaque"},
		{Type: "message", Role: "assistant", Phase: "commentary", Content: []ContentPart{{Type: "output_text", Text: "checking"}}},
		{Type: "function_call", CallID: "call-read", Name: "Read", Arguments: `{ "file_path": "a" }`},
	}}
	for phase, want := range map[string]domain.AssistantPresentation{"final_answer": domain.AssistantAnswer, "": domain.AssistantNeutral, "other": domain.AssistantNeutral} {
		message := sample.Outputs[1]
		message.Phase = phase
		items, err := appendSampleTranscript(nil, nativeHistoryEntry{TurnID: turnID, Outputs: []NativeItem{sample.Outputs[1], message}}, 1)
		if err != nil || len(items) != 2 || items[1].Presentation != want || items[0].Text != items[1].Text || items[1].Position.Item != 1 {
			t.Fatal(items, err)
		}
	}
	conversation.history.Append(sample)
	steering := testsupport.InputAssociation(t, turnID, domain.InputSteering, 1, ids[1:])
	if candidate, err := conversation.PrepareUserInputs(steering, values[1:]); err == nil {
		candidate.Discard()
		t.Fatal("steering accepted before complete tool outputs")
	}
	conversation.history.Append(nativeHistoryEntry{Kind: nativeHistoryToolOutputs, TurnID: turnID, ToolOutputs: []NativeItem{{Type: "function_call_output", CallID: "call-read", Output: `{"status":"success","code":"ok","content":"done"}`}}})
	before := testsupport.Footprint(t, conversation)
	prepared, err = conversation.PrepareUserInputs(steering, values[1:])
	if err != nil {
		t.Fatal(err)
	}
	sampling := testsupport.DefaultSamplingInput(t, conversation.provider.config.Inference)
	if err := prepared.CheckRequest(sampling); err != nil {
		t.Fatal(err)
	}
	preview, candidateFootprint, err := prepared.Preview()
	if err != nil || len(preview.History().Turns) != 1 || len(preview.History().Turns[0].Messages) != 4 || preview.History().Turns[0].Messages[2].InputID != ids[1] || candidateFootprint.Revision() != before.Revision()+1 {
		t.Fatal("candidate association or footprint changed")
	}
	if len(conversation.ProjectHistory().Turns[0].Messages) != 2 {
		t.Fatal("steering became visible before finalize")
	}
	if err := prepared.Finalize(); err != nil {
		t.Fatal(err)
	}
	var envelopes []provider.NativeCommitEnvelope
	for _, entry := range conversation.historySnapshot() {
		envelope, err := encodeNativeCommit(entry)
		if err != nil {
			t.Fatal(err)
		}
		envelopes = append(envelopes, envelope)
	}
	records := testRestoreRecords(t, envelopes, []tool.ModelOutput{testsupport.ReadOutput(t, "call-read", "a", "done")})
	restoredValue, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", records)
	if err != nil {
		t.Fatal(err)
	}
	restored := restoredValue.(*Conversation)
	liveTranscript := testsupport.RestoredTranscript(t, conversation, restored)
	if len(liveTranscript.Items) != 6 || liveTranscript.Items[2].Presentation != domain.AssistantProgress || liveTranscript.Items[1].Kind != domain.TranscriptReasoning || liveTranscript.Items[3].Kind != domain.TranscriptCall || liveTranscript.Items[4].InputID != ids[1] || liveTranscript.Items[5].InputID != ids[2] || liveTranscript.Items[4].Position.Entry != 3 || liveTranscript.Items[4].TurnID != turnID {
		t.Fatalf("steering transcript order changed: %#v", liveTranscript)
	}

	liveBytes, err := compileResponsesRequest("fixture-model", conversation.historySnapshot(), nil, testOpenAIToolView(t))
	if err != nil {
		t.Fatal(err)
	}
	restoredBytes, err := compileResponsesRequest("fixture-model", restored.historySnapshot(), nil, testOpenAIToolView(t))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(liveBytes.Bytes(), restoredBytes.Bytes()) {
		t.Fatal("restored request differs from uninterrupted request")
	}
	if testsupport.Footprint(t, conversation) != testsupport.Footprint(t, restored) {
		t.Fatal("restored footprint changed")
	}
	shape := buildResponsesRequest("fixture-model", conversation.historySnapshot(), nil, testOpenAIToolView(t))
	if len(shape.Input) != 7 || shape.Input[4].Type != "function_call_output" || shape.Input[5].Content[0].Text != texts[1] || shape.Input[6].Content[0].Text != texts[2] || shape.Input[1].EncryptedContent != "opaque" || shape.Input[2].Phase != "commentary" {
		t.Fatal("native steering order or opaque content changed")
	}
	// 输入身份只参与恢复关联，不得进入 Provider wire 或缓存内容。
	changed := conversation.historySnapshot()
	changed[len(changed)-1].InputMetadata.InputIDs[0] = "01900000-0000-7000-8000-000000000099"
	changedBytes, err := compileResponsesRequest("fixture-model", changed, nil, testOpenAIToolView(t))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(liveBytes.Bytes(), changedBytes.Bytes()) {
		t.Fatal("input identity polluted request bytes")
	}
	assertCompactionAfterToolSteering(t, conversation, sampling, records)
	wrong, err := domain.NewInputAssociation(turnID, domain.InputSteering, 2, ids[1:])
	if err != nil {
		t.Fatal(err)
	}
	forged := slices.Clone(records)
	forged[len(forged)-1], err = provider.NewInputRestoreRecord(wrong, envelopes[len(envelopes)-1])
	if err != nil {
		t.Fatal(err)
	}
	if value, err := testRestoreAfterPreview(t, instance, "01900000-0000-7000-8000-000000000001", forged); err == nil || value != nil {
		t.Fatal("mismatched restore association accepted")
	}
}
