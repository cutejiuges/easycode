package protocol

import (
	"bytes"
	"strings"
	"testing"
)

func TestPatchDraftBindingIsolationAndLimits(t *testing.T) {
	lines := make([]PatchDraftLine, 0, 6)
	for _, kind := range []PatchDraftLineKind{PatchDraftRemove, PatchDraftAdd} {
		for range MaxPatchDraftLinesPerKind {
			lines = append(lines, PatchDraftLine{Kind: kind, Text: strings.Repeat("\x01", MaxPatchDraftLineBytes)})
		}
	}
	p := PatchDraftUpdatedPayload{Stage: PatchDraftGenerating, ReceivedBytes: MaxPatchDraftInputBytes, Path: strings.Repeat("\x02", MaxPatchDraftPathBytes), Lines: lines}
	source, err := NewPatchDraftUpdated(p)
	if err != nil || !IsTransientPresentation(source.Kind) {
		t.Fatal("bounded draft rejected", err)
	}
	event, payload, err := BindPatchDraftSample(source, 3)
	if err != nil || payload.SampleIndex != 3 || event.Timestamp != source.Timestamp || len(event.Payload) > MaxPatchDraftPayloadBytes {
		t.Fatal("wrong bound draft", err)
	}
	event.SessionID, event.ThreadID, event.TurnID = testSessionID, testThreadID, testTurnID
	item, err := NewCorrelatedTurnItem(testRequestID, event)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := item.TurnEvent()
	event.Payload[0], first.Payload[1] = '!', '!'
	second, _ := item.TurnEvent()
	if got, err := DecodePatchDraftUpdated(second); err != nil || got.SampleIndex != 3 || got.Lines[5] != lines[5] {
		t.Fatal("draft payload was shared or damaged", err)
	}
	for _, invalid := range []string{`"lines":null`, `"lines":[],"lines":[]`, `"lines":[],"extra":1`, `"lines":[{"kind":"add","text":"x"}]`} {
		second.Payload = []byte(`{"sample_index":0,"draft_index":0,"received_bytes":100,"stage":"generating","path":"a","truncated":false,` + invalid + `}`)
		if second.Validate() == nil {
			t.Fatal("invalid draft accepted", invalid)
		}
	}
	second.Payload = bytes.Repeat([]byte(" "), MaxPatchDraftPayloadBytes+1)
	if second.Validate() == nil {
		t.Fatal("oversized payload accepted")
	}
}

func TestPatchDraftSequenceAndRetraction(t *testing.T) {
	var state PatchDraftStreamState
	a := PatchDraftUpdatedPayload{Stage: PatchDraftGenerating, ReceivedBytes: 100, Path: "a", Lines: []PatchDraftLine{{Kind: PatchDraftRemove, Text: "old"}}}
	b := a
	b.DraftIndex = 1
	if state.Accept(b) == nil || state.Accept(a) != nil || state.Accept(b) != nil || state.Complete() == nil {
		t.Fatal("invalid interleaved starts")
	}
	for _, invalid := range []PatchDraftUpdatedPayload{
		{Stage: PatchDraftGenerating, ReceivedBytes: 101, Path: "b", Lines: a.Lines},
		{Stage: PatchDraftCollected, ReceivedBytes: 100, Path: "a", Lines: []PatchDraftLine{}},
		{Stage: PatchDraftGenerating, ReceivedBytes: 99, Lines: []PatchDraftLine{}},
		{Stage: PatchDraftGenerating, ReceivedBytes: 101, Path: "a", Lines: []PatchDraftLine{{Kind: PatchDraftAdd, GapBefore: true}}, Truncated: true},
		a,
	} {
		if state.Accept(invalid) == nil {
			t.Fatal("invalid replacement accepted")
		}
	}
	clearContent := PatchDraftUpdatedPayload{Stage: PatchDraftGenerating, ReceivedBytes: 100, Lines: []PatchDraftLine{}}
	a.ReceivedBytes++
	if state.Accept(clearContent) != nil || state.Accept(clearContent) == nil || state.Accept(a) == nil {
		t.Fatal("invalid retraction or target revived")
	}
	b.Stage, clearContent.Stage = PatchDraftCollected, PatchDraftCollected
	if state.Accept(b) != nil || state.Accept(b) == nil || state.Accept(clearContent) != nil || state.Complete() != nil || !state.Pending() {
		t.Fatal("collection must close each item without settling the sample")
	}
}
