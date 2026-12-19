package runtime

import (
	"context"
	"errors"
	"testing"

	"easycode/internal/tool"
)

type heldTextCapture struct {
	entered  chan struct{}
	release  chan struct{}
	closed   chan struct{}
	atFinish bool
}

func (c *heldTextCapture) WriteText(string) error {
	if !c.atFinish {
		close(c.entered)
		<-c.release
	}
	return nil
}
func (c *heldTextCapture) Finish(bool, bool) tool.ArtifactSaving {
	if c.atFinish {
		close(c.entered)
		<-c.release
	}
	saving, _ := tool.NewArtifactSaving(tool.ArtifactUnavailable, "sync_failed", tool.ArtifactDescriptor{})
	return saving
}
func (c *heldTextCapture) Close() error { close(c.closed); return nil }

type heldTextStore struct{ capture *heldTextCapture }

func (s heldTextStore) StartTextCapture(context.Context, tool.InvocationID, tool.CapabilityID) (tool.TextOutputCapture, error) {
	return s.capture, nil
}

type capturedGlobExecutor struct{}

func (capturedGlobExecutor) Execute(ctx context.Context, inv tool.GlobInvocation, capture tool.TextOutputCapture) tool.SearchExecution {
	_ = capture.WriteText("a.txt\n")
	metadata, _ := tool.NewGlobResultMetadata([]string{"a.txt"}, false, 0, 1, tool.SearchComplete, tool.SearchSkipCounts{})
	preview, _ := tool.NewModelPreview("a.txt\n")
	result, _ := tool.NewGlobInvocationResult(inv, tool.ResultSuccess, "ok", preview, metadata)
	execution, _ := tool.NewSearchExecution(result, false)
	return execution
}

func TestGrepModeMismatchDoesNotPublishCapture(t *testing.T) {
	input, err := tool.NewGrepInput("x", "", "", tool.GrepOutputContent, false, 0, 0, 1)
	requireNoError(t, err)
	ready, err := tool.NewGrepReadyCall("grep", input)
	requireNoError(t, err)
	inv, err := tool.NewInvocation(testRuntimeInvocationIDs(t, 1)[0], ready)
	requireNoError(t, err)
	grep, _ := inv.Grep()
	m, _ := tool.NewGrepResultMetadata(tool.GrepOutputCount, nil, 0, false, 0, 0, 0, 0, tool.SearchComplete, tool.SearchSkipCounts{})
	preview, _ := tool.NewModelPreview("no matches")
	candidate, err := tool.NewGrepInvocationResult(grep, tool.ResultSuccess, "ok", preview, m)
	requireNoError(t, err)
	execution, err := tool.NewSearchExecution(candidate, false)
	requireNoError(t, err)
	material, err := tool.NewSearchMaterial(execution)
	requireNoError(t, err)
	capture := &heldTextCapture{atFinish: true, entered: make(chan struct{}), release: make(chan struct{})}
	close(capture.release)
	job := readJob{invocation: inv, material: material, capture: capture}
	result, observation := job.finalize(tool.MaxSearchPreviewBytes)
	select {
	case <-capture.entered:
		t.Fatal("invalid search capture was published")
	default:
	}
	if tool.ValidateResultInput(inv, result) != nil || result.Code() != "invalid_tool_result" || observation.Kind() == tool.ReadObservationComplete || len(result.ArtifactDescriptors()) != 0 {
		t.Fatal("foreign search material escaped")
	}
}

func TestSearchOwnerRetainsCaptureAcrossCancellationAndBlockedPublication(t *testing.T) {
	for _, phase := range []string{"write", "finish", "blocked"} {
		t.Run(phase, func(t *testing.T) {
			capture := &heldTextCapture{entered: make(chan struct{}), release: make(chan struct{}), closed: make(chan struct{}), atFinish: phase != "write"}
			journal := &fakeJournal{failAt: 2, definiteFailure: true}
			rt := newTestRuntime(t, &fakeConversation{}, journal)
			rt.textOutputStore = heldTextStore{capture}
			rt.tools.Glob = capturedGlobExecutor{}
			input, _ := tool.NewGlobInput("*.txt", "", 10)
			ready, _ := tool.NewGlobReadyCall("search", input)
			id, _ := tool.GenerateInvocationID()
			inv, _ := tool.NewInvocation(id, ready)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := executeReadyFixtureCalls(t, &toolGroup{session: rt}, ctx, runtimeTurnID, []tool.Invocation{inv})
				done <- err
			}()
			<-capture.entered
			if phase == "blocked" {
				rt.blockExecution()
			}
			cancel()
			select {
			case <-capture.closed:
				t.Fatal("blocked capture was abandoned")
			default:
			}
			select {
			case <-done:
				t.Fatal("owner returned before blocked operation finished")
			default:
			}
			close(capture.release)
			if err := <-done; err == nil || errors.Is(err, context.Canceled) {
				t.Fatal("durable failure was hidden")
			}
			if phase == "blocked" && journal.calls != 1 {
				t.Fatal("appended a result after execution was blocked during publication")
			}
			select {
			case <-capture.closed:
			default:
				t.Fatal("capture cleanup incomplete at return")
			}
		})
	}
}
