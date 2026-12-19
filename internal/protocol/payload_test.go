package protocol

import (
	"bytes"
	"testing"

	"easycode/internal/codec"
)

func TestAssistantTextTracksCurrentBytes(t *testing.T) {
	for _, text := range []string{" \n\t", "中🙂e\u0301\"\\\x00<>&\u2028"} {
		event, err := NewAssistantTextDelta(text)
		raw := Event{Kind: event.Kind, Timestamp: event.Timestamp, Payload: bytes.Clone(event.Payload)}
		got, typedErr := DecodeAssistantTextDelta(event)
		want, rawErr := DecodeAssistantTextDelta(raw)
		a, errA := codec.MarshalStable(event)
		b, errB := codec.MarshalStable(raw)
		if err != nil || event.textDelta == nil || typedErr != nil || rawErr != nil || got != want || got.Text != text || errA != nil || errB != nil || !bytes.Equal(a, b) {
			t.Fatal("typed and strict text differ")
		}
	}
	if _, err := NewAssistantTextDelta(""); err == nil {
		t.Fatal("accepted empty text")
	}
	if invalid, _ := NewAssistantTextDelta("\xff"); invalid.textDelta != nil {
		t.Fatal("invalid UTF-8 acquired a trusted value")
	}
	e, _ := NewAssistantTextDelta("old")
	e.SessionID, e.ThreadID, e.TurnID = testSessionID, testThreadID, testTurnID
	if _, err := NewCorrelatedTurnItem("", e); err == nil {
		t.Fatal("accepted invalid request")
	}
	copy(e.Payload, `{"text":"new"}`)
	if got, err := DecodeAssistantTextDelta(e); err != nil || got.Text != "new" {
		t.Fatal("ignored in-place mutation")
	}
	if item, err := NewCorrelatedTurnItem(testRequestID, e); err != nil || item.event.textDelta != nil {
		t.Fatal("queued text retained a superseded delta", err)
	}
	e.Payload = []byte(`{"text":"\u006eew"}`)
	if got, err := DecodeAssistantTextDelta(e); err != nil || got.Text != "new" {
		t.Fatal("ignored alternate encoding")
	}
	for _, raw := range []string{`{}`, `{"text":""}`, `{"text":"old","unknown":1}`, `{"text":"old","text":"old"}`, `{"text":"\ud800"}`, `{"text":"old"} {}`} {
		e.Payload = []byte(raw)
		if e.Validate() == nil {
			t.Fatal("trusted changed payload", raw)
		}
	}
	e.Payload = []byte(`{"text":"old"}`)
	e.Kind = EventTurnStarted
	if _, err := DecodeAssistantTextDelta(e); err == nil || e.Clone().textDelta != nil {
		t.Fatal("ignored kind")
	}
}
