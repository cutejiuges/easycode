package provider

import (
	"strings"
	"testing"
	"time"

	"easycode/internal/protocol"
	"easycode/internal/tool"
)

func TestPatchDraftSamplingIntervalAndBudget(t *testing.T) {
	if protocol.MaxPatchDrafts != tool.MaxBudgetCalls || protocol.MaxPatchDraftInputBytes != tool.MaxPatchInputBytes {
		t.Fatal("draft bounds diverge from native limits")
	}
	var p PatchDraftPublisher
	var drafts [3]PatchDraft
	var sequence protocol.PatchDraftStreamState
	now := time.Unix(0, 0)
	send := func(i int, input string, ms int, stage protocol.PatchDraftStage, want bool) {
		t.Helper()
		event, err := p.Snapshot(&drafts[i], input, stage, now.Add(time.Duration(ms)*time.Millisecond), nil)
		if err != nil || (event != nil) != want {
			t.Fatalf("draft %d at %dms, published=%v: %v", i, ms, event != nil, err)
		}
		if event == nil {
			return
		}
		payload, err := protocol.DecodePatchDraftUpdated(*event)
		if err != nil || int(payload.DraftIndex) != i || payload.ReceivedBytes != len(input) || sequence.Accept(payload) != nil {
			t.Fatalf("invalid draft %d at %dms", i, ms)
		}
	}
	const gen = protocol.PatchDraftGenerating
	for i, s := range []string{"", "", "a"} {
		drafts[i].Index = uint32(i)
		send(i, s, 0, gen, true)
	}
	send(1, "a", 0, gen, true)
	send(1, "ab", 199, gen, false)
	send(2, "ab", 200, gen, true)
	send(1, "abc", 201, gen, false)
	send(2, "ab", 400, gen, false)
	send(1, "abc", 401, protocol.PatchDraftCollected, true)

	const width = protocol.MaxPatchDraftLineBytes
	raw := strings.Repeat("\x01", protocol.MaxPatchDraftPathBytes+6*width)
	d := &drafts[0]
	d.Target(0, protocol.MaxPatchDraftPathBytes)
	for i := 0; i < 6; i++ {
		start := protocol.MaxPatchDraftPathBytes + i*width
		kind := protocol.PatchDraftAdd
		if i%2 == 0 {
			kind = protocol.PatchDraftRemove
		}
		d.Line(kind, start, start+width, false)
	}
	send(0, raw, 401, gen, true)
	event, err := p.Snapshot(d, raw, protocol.PatchDraftCollected, now.Add(time.Second), nil)
	if err != nil || event == nil || len(event.Payload) > protocol.MaxPatchDraftPayloadBytes {
		t.Fatal("escaped snapshot exceeded capacity", err)
	}
	bound, _, err := protocol.BindPatchDraftSample(*event, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSemanticStreamEvent(bound); err == nil {
		t.Fatal("provider chose a sample index")
	}
}
