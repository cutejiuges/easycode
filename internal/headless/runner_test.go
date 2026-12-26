package headless

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

func TestRunTextDiscardsPartialOutputOnFailureAndProtocolError(t *testing.T) {
	failure := runtimeFailure(t, fault.Summary{Code: fault.CodeProviderRequest, Message: "provider request failed"})
	tests := []struct {
		name     string
		events   []protocol.Event
		wantCode fault.Code
	}{
		{name: "turn failure", events: []protocol.Event{runtimeStarted(), runtimeDelta(t, "partial"), failure}, wantCode: fault.CodeProviderRequest},
		{name: "closed early", events: []protocol.Event{runtimeStarted(), runtimeDelta(t, "partial")}, wantCode: fault.CodeStreamProtocol},
		{name: "identity drift", events: []protocol.Event{runtimeStarted(), withWrongThread(runtimeDelta(t, "partial"))}, wantCode: fault.CodeStreamProtocol},
		{name: "bad payload", events: []protocol.Event{runtimeStarted(), malformedDelta()}, wantCode: fault.CodeStreamProtocol},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			result := Run(context.Background(), fixedSession(test.events...), textConfig(&output))
			if result.Completed || result.Failure.Code != test.wantCode || output.Len() != 0 {
				t.Fatalf("result/output = %#v/%q", result, output.String())
			}
		})
	}
}

func runtimePatchDraft(t *testing.T, stage protocol.PatchDraftStage) protocol.Event {
	t.Helper()
	event, err := protocol.NewPatchDraftUpdated(protocol.PatchDraftUpdatedPayload{
		Stage: stage, ReceivedBytes: 96, Path: "draft-only.go",
		Lines: []protocol.PatchDraftLine{{Kind: protocol.PatchDraftAdd, Text: "hidden-change"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return decorateRuntime(event)
}

func TestRunPatchDraftSettlement(t *testing.T) {
	draft := runtimePatchDraft(t, protocol.PatchDraftGenerating)
	commit, _ := protocol.NewSampleTranscriptCommitted(5, 0, domain.EmptySamplePresentation(1))
	commit = decorateRuntime(commit)
	var out bytes.Buffer
	success := fixedSession(runtimeStarted(), draft, runtimePatchDraft(t, protocol.PatchDraftCollected), commit, runtimeDelta(t, "answer"), runtimeCompleted())
	result := Run(t.Context(), success, textConfig(&out))
	if !result.Completed || out.String() != "answer\n" {
		t.Fatal("draft changed the plain text response", result)
	}
	// 取消期间可能只看到生成进度。采样提交之后的工具失败不再携带采样结论。
	events := []protocol.Event{runtimeStarted(), draft, commit}
	failed := runtimeFailure(t, fault.Summary{Code: fault.CodeUserCancelled, Message: "cancelled", Cancelled: true})
	retracted, _ := protocol.NewPatchDraftUpdated(protocol.PatchDraftUpdatedPayload{
		Stage: protocol.PatchDraftGenerating, ReceivedBytes: 96, Lines: []protocol.PatchDraftLine{},
	})
	resolution := func(index uint32) protocol.Event {
		e, _ := protocol.NewTurnSampleFailed(string(fault.CodeUserCancelled), "cancelled", true, protocol.NewUncommittedSampleResolution(index))
		return decorateRuntime(e)
	}
	bad := draft
	bad.CompactionID = domain.CompactionID(testTurnID)
	malformed := draft
	malformed.Payload = []byte("null")
	for _, test := range []struct {
		name   string
		events []protocol.Event
		want   fault.Code
	}{
		{"committed", append(events, failed), fault.CodeUserCancelled},
		{"withdrawn", []protocol.Event{runtimeStarted(), draft, decorateRuntime(retracted), resolution(0)}, fault.CodeUserCancelled},
		{"wrong envelope", []protocol.Event{runtimeStarted(), bad, resolution(0)}, fault.CodeStreamProtocol},
		{"malformed", []protocol.Event{runtimeStarted(), malformed, resolution(0)}, fault.CodeStreamProtocol},
		{"duplicate", []protocol.Event{runtimeStarted(), draft, draft, resolution(0)}, fault.CodeStreamProtocol},
		{"missing commit", []protocol.Event{runtimeStarted(), draft, runtimeCompleted()}, fault.CodeStreamProtocol},
		{"missing resolution", []protocol.Event{runtimeStarted(), draft, decorateRuntime(retracted), failed}, fault.CodeStreamProtocol},
		{"stale sample", append(events, draft, resolution(1)), fault.CodeStreamProtocol},
	} {
		out.Reset()
		result := Run(t.Context(), fixedSession(test.events...), jsonConfig(&out, false))
		if result.Failure.Code != test.want || !result.Reported || bytes.Count(out.Bytes(), []byte("\n")) != 3 ||
			strings.Contains(out.String(), "draft-only") || strings.Contains(out.String(), "hidden-change") {
			t.Fatalf("%s: invalid draft handling: %#v", test.name, result)
		}
	}
}

func TestRunCancellationUsesRuntimeTerminalAndInterruptsOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	session := cancellableSession(t)
	var output bytes.Buffer
	result := Run(ctx, session, jsonConfig(&output, false))
	if result.Failure.Code != fault.CodeUserCancelled || !result.Failure.Cancelled || !result.Reported {
		t.Fatalf("result = %#v", result)
	}
	if session.interrupts.Load() != 1 || strings.Count(output.String(), `"type":"turn.failed"`) != 1 {
		t.Fatalf("interrupts/output = %d/%s", session.interrupts.Load(), output.String())
	}
}

func TestRunCompletionWinsCancellationRace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	session := fixedSession(runtimeStarted(), runtimeCompleted())
	var output bytes.Buffer
	result := Run(ctx, session, textConfig(&output))
	if !result.Completed || session.interrupts.Load() != 0 || output.String() != "\n" {
		t.Fatalf("result/interrupts/output = %#v/%d/%q", result, session.interrupts.Load(), output.String())
	}
}

func TestRunWriterFailureInterruptsAndDrainsActiveTurn(t *testing.T) {
	session := cancellableSession(t)
	session.events <- runtimeDelta(t, "partial")
	writer := &failOnCallWriter{failCall: 3}
	result := Run(context.Background(), session, jsonConfig(writer, false))
	if result.Failure.Code != fault.CodeOutput || !result.OutputUnavailable || session.interrupts.Load() != 1 {
		t.Fatalf("result/interrupts = %#v/%d", result, session.interrupts.Load())
	}
}

type fakeSession struct {
	events     chan protocol.Event
	submitErr  error
	interrupt  func()
	interrupts atomic.Int32
	prompts    []string
	contexts   []context.Context
}

func (session *fakeSession) Submit(ctx context.Context, prompt string) (<-chan protocol.Event, error) {
	session.contexts = append(session.contexts, ctx)
	session.prompts = append(session.prompts, prompt)
	return session.events, session.submitErr
}

func (session *fakeSession) Interrupt() {
	session.interrupts.Add(1)
	if session.interrupt != nil {
		session.interrupt()
	}
}

func fixedSession(events ...protocol.Event) *fakeSession {
	stream := make(chan protocol.Event, len(events))
	for _, event := range events {
		stream <- event
	}
	close(stream)
	return &fakeSession{events: stream}
}

func cancellableSession(t *testing.T) *fakeSession {
	t.Helper()
	stream := make(chan protocol.Event, 4)
	stream <- runtimeStarted()
	session := &fakeSession{events: stream}
	var once sync.Once
	session.interrupt = func() {
		once.Do(func() {
			stream <- runtimeFailure(t, fault.Summary{
				Code: fault.CodeUserCancelled, Message: "turn was cancelled", Cancelled: true,
			})
			close(stream)
		})
	}
	return session
}

func textConfig(output ioWriter) RunConfig {
	return RunConfig{
		Mode: ModeText, Prompt: "hello", SessionID: testSessionID,
		ThreadID: testThreadID, Output: output,
	}
}

func jsonConfig(output ioWriter, resumed bool) RunConfig {
	config := textConfig(output)
	config.Mode = ModeJSON
	config.Resumed = resumed
	return config
}

type ioWriter interface {
	Write([]byte) (int, error)
}

func runtimeStarted() protocol.Event {
	event := protocol.NewTurnStarted()
	return decorateRuntime(event)
}

func runtimeDelta(t *testing.T, text string) protocol.Event {
	t.Helper()
	event, err := protocol.NewAssistantTextDelta(text)
	if err != nil {
		t.Fatal(err)
	}
	return decorateRuntime(event)
}

func runtimeCompleted() protocol.Event {
	usage, err := domain.NewSampleUsage(
		domain.KnownUsageMetric(8),
		domain.KnownUsageMetric(2),
		domain.UnknownUsageMetric(),
		domain.KnownUsageMetric(5),
		domain.NotApplicableUsageMetric(),
	)
	if err != nil {
		panic(err)
	}
	event, err := protocol.NewTurnCompleted(usage)
	if err != nil {
		panic(err)
	}
	return decorateRuntime(event)
}

func runtimeFailure(t *testing.T, failure fault.Summary) protocol.Event {
	t.Helper()
	event, err := protocol.NewTurnFailed(string(failure.Code), failure.Message, failure.Cancelled)
	if err != nil {
		t.Fatal(err)
	}
	return decorateRuntime(event)
}

func decorateRuntime(event protocol.Event) protocol.Event {
	event.SessionID = testSessionID
	event.ThreadID = testThreadID
	event.TurnID = testTurnID
	return event
}

func withWrongThread(event protocol.Event) protocol.Event {
	event.ThreadID = "00000000-0099-7000-8000-000000000099"
	return event
}

func malformedDelta() protocol.Event {
	event := decorateRuntime(protocol.Event{
		Kind:    protocol.EventAssistantTextDelta,
		Payload: []byte(`{"text":"hello","unknown":true}`),
	})
	return event
}

type failOnCallWriter struct {
	calls    int
	failCall int
	buffer   bytes.Buffer
}

func (writer *failOnCallWriter) Write(content []byte) (int, error) {
	writer.calls++
	if writer.calls == writer.failCall {
		return 0, errors.New("fixture writer secret")
	}
	return writer.buffer.Write(content)
}
