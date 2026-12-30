package headless

import (
	"bytes"
	"os"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

func TestStreamProjectorAndEncoderMatchV1Fixture(t *testing.T) {
	projectorValue, err := NewStreamProjector(testSessionID, testThreadID)
	if err != nil {
		t.Fatal(err)
	}
	events := []StreamEvent{mustStreamThreadStarted(t, true)}
	submit, _ := protocol.NewSubmitInputCommand("input-1", "hello")
	accepted, _ := protocol.NewAcceptedCommandResult(submit, protocol.CommandDispositionStarting)
	events = append(events, projectControlItem(t, projectorValue, mustResultItem(t, accepted)))
	events = append(events, projectControlItem(t, projectorValue, mustTurnItem(t, "input-1", decoratedRuntimeEvent(protocol.NewTurnStarted()))))
	commit, _ := protocol.NewSampleTranscriptCommitted(5, 0, domain.EmptySamplePresentation(1))
	for _, internal := range []protocol.Event{runtimePatchDraft(t, protocol.PatchDraftGenerating), runtimePatchDraft(t, protocol.PatchDraftCollected), decorateRuntime(commit)} {
		if projectControlItem(t, projectorValue, mustTurnItem(t, "input-1", internal)) != nil {
			t.Fatal("internal draft or sample generated an external event")
		}
	}
	delta, _ := protocol.NewAssistantTextDelta("hello")
	events = append(events, projectControlItem(t, projectorValue, mustTurnItem(t, "input-1", decoratedRuntimeEvent(delta))))
	completed, _ := protocol.NewTurnCompleted(testHeadlessUsage(t))
	events = append(events, projectControlItem(t, projectorValue, mustTurnItem(t, "input-1", decoratedRuntimeEvent(completed))))
	interrupt, _ := protocol.NewInterruptCommand("interrupt-1", testTurnID)
	rejected, _ := protocol.NewRejectedCommandResult(interrupt, protocol.ControlErrorTurnMismatch)
	events = append(events, projectControlItem(t, projectorValue, mustResultItem(t, rejected)))
	discard, _ := protocol.NewInputDiscardItem("input-2", protocol.ControlErrorSessionShutdown)
	events = append(events, projectControlItem(t, projectorValue, discard))
	streamError, err := NewStreamErrorEvent(fault.Summary{Code: fault.CodeStreamProtocol, Message: "stream input is invalid"})
	if err != nil {
		t.Fatal(err)
	}
	events = append(events, streamError)

	var output bytes.Buffer
	encoder := NewStreamEncoder(&output)
	badResponse := StreamControlResponseEvent{
		Version: eventVersion, Type: "control.response", RequestID: "context-1", CommandType: "context.query",
		Status: protocol.CommandStatusAccepted, Disposition: protocol.CommandDispositionUpdated,
	}
	if err := encoder.Write(badResponse); err == nil || output.Len() != 0 {
		t.Fatalf("invalid response write = %v, output = %q", err, output.String())
	}
	child, _ := domain.GenerateThreadID()
	stop, _ := protocol.NewStopForegroundSubagentCommand("stop", protocol.ForegroundTarget{Session: testSessionID, Parent: testThreadID, Turn: testTurnID, Invocation: string(testTurnID), Child: child})
	private, _ := protocol.NewRejectedCommandResult(stop, protocol.ControlErrorSubagentMismatch)
	if _, err := projectorValue.Project(mustResultItem(t, private)); err == nil {
		t.Fatal("projected private stop")
	}
	e, _ := private.Error()
	bad := StreamControlError{Code: e.Code(), Message: e.Message()}
	badResponse.CommandType, badResponse.Status, badResponse.Disposition, badResponse.Error = "turn.stop", protocol.CommandStatusRejected, "", &bad
	if encoder.Write(badResponse) == nil || encoder.Write(StreamInputDiscardedEvent{Version: eventVersion, Type: "input.discarded", InputID: "input-2", Error: bad}) == nil {
		t.Fatal("leaked private rejection")
	}
	for _, event := range events {
		if err := encoder.Write(event); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/stream-events-v1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(output.Bytes(), want) {
		t.Fatalf("stream JSONL differs\ngot:\n%s\nwant:\n%s", output.Bytes(), want)
	}
}

func mustStreamThreadStarted(t *testing.T, resumed bool) StreamEvent {
	t.Helper()
	event, err := NewStreamThreadStartedEvent(testSessionID, testThreadID, resumed)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func decoratedRuntimeEvent(event protocol.Event) protocol.Event {
	event.SessionID = testSessionID
	event.ThreadID = testThreadID
	event.TurnID = testTurnID
	return event
}

func mustResultItem(t *testing.T, result protocol.CommandResult) protocol.ControlItem {
	t.Helper()
	item, err := protocol.NewCommandResultItem(result)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func mustTurnItem(t *testing.T, requestID protocol.RequestID, event protocol.Event) protocol.ControlItem {
	t.Helper()
	item, err := protocol.NewCorrelatedTurnItem(requestID, event)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func projectControlItem(t *testing.T, projectorValue *StreamProjector, item protocol.ControlItem) StreamEvent {
	t.Helper()
	event, err := projectorValue.Project(item)
	if err != nil {
		t.Fatal(err)
	}
	return event
}
