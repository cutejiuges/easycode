package headless

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

type scriptedStreamLoop struct {
	mu                   sync.Mutex
	closed               bool
	ready                chan struct{}
	done                 chan struct{}
	outputs              chan protocol.ControlItem
	finish               chan struct{}
	once                 sync.Once
	failTurn             bool
	preparing, cancelled chan struct{}
}

func newScriptedStreamLoop(failTurn bool) *scriptedStreamLoop {
	return &scriptedStreamLoop{
		ready: make(chan struct{}), done: make(chan struct{}), outputs: make(chan protocol.ControlItem, 32),
		finish: make(chan struct{}), failTurn: failTurn,
	}
}

func (loop *scriptedStreamLoop) Run(ctx context.Context) error {
	close(loop.ready)
	select {
	case <-loop.finish:
	case <-ctx.Done():
	}
	loop.mu.Lock()
	loop.closed = true
	close(loop.outputs)
	loop.mu.Unlock()
	close(loop.done)
	return nil
}

func (loop *scriptedStreamLoop) Ready() <-chan struct{} { return loop.ready }
func (loop *scriptedStreamLoop) Done() <-chan struct{}  { return loop.done }
func (loop *scriptedStreamLoop) Outputs() <-chan protocol.ControlItem {
	return loop.outputs
}

func (loop *scriptedStreamLoop) Submit(ctx context.Context, command protocol.Command) (protocol.CommandResult, error) {
	if loop.preparing != nil && command.RequestID() == "next" {
		close(loop.preparing)
		<-ctx.Done()
		close(loop.cancelled)
		return protocol.CommandResult{}, ctx.Err()
	}
	loop.mu.Lock()
	defer loop.mu.Unlock()
	if loop.closed {
		return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "scripted loop is closed")
	}
	disposition := protocol.CommandDispositionStarting
	if command.Kind() == protocol.CommandInterrupt {
		disposition = protocol.CommandDispositionInterrupting
	}
	if command.Kind() == protocol.CommandShutdown {
		disposition = protocol.CommandDispositionClosing
	}
	result, err := protocol.NewAcceptedCommandResult(command, disposition)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	item, _ := protocol.NewCommandResultItem(result)
	loop.outputs <- item
	if command.Kind() == protocol.CommandSubmitInput {
		loop.outputs <- mustScriptedTurnItem(command.RequestID(), protocol.NewTurnStarted())
		if loop.failTurn {
			failed, _ := protocol.NewTurnFailed(string(fault.CodeProviderRequest), "provider request failed", false)
			loop.outputs <- mustScriptedTurnItem(command.RequestID(), failed)
		} else {
			completed, _ := protocol.NewTurnCompleted(testHeadlessUsageForScript())
			loop.outputs <- mustScriptedTurnItem(command.RequestID(), completed)
		}
	}
	if command.Kind() == protocol.CommandShutdown {
		loop.stop()
	}
	return result, nil
}

func (loop *scriptedStreamLoop) CloseInput(context.Context) error {
	loop.stop()
	return nil
}

func (loop *scriptedStreamLoop) Stop(context.Context) error {
	loop.stop()
	<-loop.done
	return nil
}

func (loop *scriptedStreamLoop) stop() { loop.once.Do(func() { close(loop.finish) }) }

type bufferWriteCloser struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	closed chan struct{}
	wrote  chan struct{}
	once   sync.Once
}

func newBufferWriteCloser() *bufferWriteCloser {
	return &bufferWriteCloser{closed: make(chan struct{}), wrote: make(chan struct{}, 1)}
}

func (writer *bufferWriteCloser) Write(content []byte) (int, error) {
	writer.mu.Lock()
	written, err := writer.buffer.Write(content)
	writer.mu.Unlock()
	select {
	case writer.wrote <- struct{}{}:
	default:
	}
	return written, err
}

func (writer *bufferWriteCloser) String() string {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.buffer.String()
}

func (writer *bufferWriteCloser) Close() error {
	writer.once.Do(func() { close(writer.closed) })
	return nil
}

type failAfterWriter struct {
	bytes.Buffer
	writes        int
	allowed       int
	beforeFailure <-chan struct{}
	closed        chan struct{}
	once          sync.Once
}

func (writer *failAfterWriter) Write(content []byte) (int, error) {
	writer.writes++
	if writer.writes > writer.allowed {
		if writer.beforeFailure != nil {
			<-writer.beforeFailure
		}
		return 0, io.ErrClosedPipe
	}
	return writer.Buffer.Write(content)
}

func (writer *failAfterWriter) Close() error {
	writer.once.Do(func() { close(writer.closed) })
	return nil
}

type blockingWriteCloser struct {
	started chan struct{}
	closed  chan struct{}
	once    sync.Once
}

type earlyFailureStreamLoop struct {
	ready   chan struct{}
	done    chan struct{}
	outputs chan protocol.ControlItem
}

func newEarlyFailureStreamLoop() *earlyFailureStreamLoop {
	return &earlyFailureStreamLoop{
		ready: make(chan struct{}), done: make(chan struct{}), outputs: make(chan protocol.ControlItem),
	}
}

func (loop *earlyFailureStreamLoop) Run(context.Context) error {
	close(loop.outputs)
	close(loop.done)
	return fault.New(fault.CodeTurnFailed, "stream loop failed before ready")
}

func (loop *earlyFailureStreamLoop) Ready() <-chan struct{} { return loop.ready }
func (loop *earlyFailureStreamLoop) Done() <-chan struct{}  { return loop.done }
func (loop *earlyFailureStreamLoop) Outputs() <-chan protocol.ControlItem {
	return loop.outputs
}
func (*earlyFailureStreamLoop) Submit(context.Context, protocol.Command) (protocol.CommandResult, error) {
	return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "stream loop is unavailable")
}
func (*earlyFailureStreamLoop) CloseInput(context.Context) error { return nil }
func (*earlyFailureStreamLoop) Stop(context.Context) error       { return nil }

func (writer *blockingWriteCloser) Write([]byte) (int, error) {
	writer.once.Do(func() { close(writer.started) })
	<-writer.closed
	return 0, io.ErrClosedPipe
}

func (writer *blockingWriteCloser) Close() error {
	select {
	case <-writer.closed:
	default:
		close(writer.closed)
	}
	return nil
}

func TestStreamRunnerCleanEOFAndShutdownExitSuccessfully(t *testing.T) {
	for _, test := range []struct {
		name string
		wire string
	}{
		{name: "EOF drain", wire: `{"version":1,"type":"input.submit","request_id":"input-1","text":"hello"}` + "\n"},
		{name: "explicit shutdown without newline", wire: `{"version":1,"type":"session.shutdown","request_id":"shutdown-1"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := io.NopCloser(strings.NewReader(test.wire))
			output := newBufferWriteCloser()
			loop := newScriptedStreamLoop(false)
			runner := newTestStreamRunner(t, loop, input, output, output)
			result := runner.Run(context.Background())
			if !result.Completed || result.Failure.Code != "" {
				t.Fatalf("Run() result = %#v", result)
			}
			if !strings.Contains(output.String(), `"type":"thread.started"`) ||
				!strings.Contains(output.String(), `"type":"control.response"`) {
				t.Fatalf("stream output = %s", output.String())
			}
			if test.name == "EOF drain" && !strings.Contains(output.String(), `"type":"turn.completed"`) {
				t.Fatalf("EOF did not drain turn: %s", output.String())
			}
		})
	}
}

func TestStreamRunnerRejectsUnsettledDraftAtEOF(t *testing.T) {
	loop := newScriptedStreamLoop(false)
	loop.outputs <- mustScriptedTurnItem("input-1", protocol.NewTurnStarted())
	loop.outputs <- mustScriptedTurnItem("input-1", runtimePatchDraft(t, protocol.PatchDraftGenerating))
	output := newBufferWriteCloser()
	runner := newTestStreamRunner(t, loop, io.NopCloser(strings.NewReader("")), output, output)
	result := runner.Run(t.Context())
	wire := output.String()
	if result.Completed || !result.Reported || result.Failure.Code != fault.CodeStreamProtocol ||
		strings.Count(wire, `"type":"error"`) != 1 || strings.Contains(wire, "hidden-change") {
		t.Fatal("stream closed without settling the draft", result)
	}
}

func TestStreamRunnerMalformedInputReportsTerminalErrorAndCleansUp(t *testing.T) {
	inputReader, inputWriter := io.Pipe()
	output := newBufferWriteCloser()
	loop := newScriptedStreamLoop(false)
	runner := newTestStreamRunner(t, loop, inputReader, output, output)
	go func() {
		_, _ = io.WriteString(inputWriter, `{"version":1,"type":"input.submit","request_id":"input-1","text":"private","unknown":true}`+"\n")
		_ = inputWriter.Close()
	}()
	result := runner.Run(context.Background())
	if result.Failure.Code != fault.CodeStreamProtocol || !result.Reported || result.OutputUnavailable {
		t.Fatalf("Run() result = %#v", result)
	}
	if strings.Contains(output.String(), "private") || !strings.HasSuffix(output.String(), "\n") {
		t.Fatalf("unsafe malformed output = %q", output.String())
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if !strings.Contains(lines[len(lines)-1], `"type":"error"`) {
		t.Fatalf("last output is not terminal error: %s", output.String())
	}
	<-loop.Done()
}

type finalErrorPipe struct {
	*io.PipeWriter
	accepted chan struct{}
	returned chan struct{}
	writes   int
}

func (writer *finalErrorPipe) Write(content []byte) (int, error) {
	writer.writes++
	if bytes.Contains(content, []byte(`"type":"error"`)) {
		close(writer.accepted)
		defer close(writer.returned)
	}
	return writer.PipeWriter.Write(content)
}

func TestStreamRunnerCancellationUnblocksFinalError(t *testing.T) {
	stdout, writer := io.Pipe()
	defer stdout.Close()
	output := &finalErrorPipe{PipeWriter: writer, accepted: make(chan struct{}), returned: make(chan struct{})}
	loop := newScriptedStreamLoop(false)
	input := &heldStreamInput{io.NopCloser(strings.NewReader("{malformed}\n")), make(chan struct{}), make(chan struct{})}
	runner := newTestStreamRunner(t, loop, input, output, output)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resultDone := make(chan Result, 1)
	go func() { resultDone <- runner.Run(ctx) }()

	if initial, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || !strings.Contains(initial, `"type":"thread.started"`) {
		t.Fatalf("initial frame = %q, %v", initial, err)
	}
	for _, barrier := range []<-chan struct{}{output.accepted, input.closing} {
		select {
		case <-barrier:
		case <-ctx.Done():
			close(input.release)
			t.Fatal("terminal error write and input close did not overlap")
		}
	}
	cancel()
	select {
	case <-output.returned:
		close(input.release)
	case <-time.After(3 * time.Second):
		close(input.release)
		t.Fatal("input close blocked cancellation of the final error write")
	}
	select {
	case result := <-resultDone:
		if result.Failure.Code != fault.CodeOutput || !result.OutputUnavailable || result.Reported || output.writes != 2 {
			t.Fatalf("Run() result = %#v, writes = %d", result, output.writes)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation did not unblock the terminal error frame")
	}
	select {
	case <-loop.Done():
	default:
		t.Fatal("runner returned before control cleanup")
	}
}

type heldStreamInput struct {
	io.ReadCloser
	closing, release chan struct{}
}

func (input *heldStreamInput) Close() error {
	close(input.closing)
	<-input.release
	return input.ReadCloser.Close()
}

func TestStreamRunnerBrokenOutputStopsWithoutAppendingError(t *testing.T) {
	reader, writer := io.Pipe()
	input := &heldStreamInput{reader, make(chan struct{}), make(chan struct{})}
	loop := newScriptedStreamLoop(false)
	loop.preparing, loop.cancelled = make(chan struct{}), make(chan struct{})
	output := &failAfterWriter{allowed: 1, closed: make(chan struct{}), beforeFailure: loop.preparing}
	runner := newTestStreamRunner(t, loop, input, output, output)
	writerDone := make(chan error, 1)
	go func() {
		// 第二条准备开始说明第一条已取得接纳回执。第三次写入等待真实输入关闭。
		for _, id := range []string{"accepted", "next", "blocked"} {
			if _, err := io.WriteString(writer, `{"version":1,"type":"input.submit","request_id":"`+id+`","text":"hello"}`+"\n"); err != nil {
				writerDone <- err
				return
			}
		}
		writerDone <- nil
	}()
	done := make(chan Result, 1)
	go func() { done <- runner.Run(context.Background()) }()
	for _, ch := range []<-chan struct{}{input.closing, loop.cancelled, loop.Done(), output.closed} {
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			close(input.release)
			t.Fatal("blocked input close stalled preparation cancellation or stop")
		}
	}
	select {
	case <-done:
		t.Fatal("returned before input closed")
	default:
	}
	close(input.release)
	result := <-done
	if !result.OutputUnavailable || result.Failure.Code != fault.CodeOutput || len(loop.outputs) != 0 {
		t.Fatalf("Run() result = %#v, pending output = %d", result, len(loop.outputs))
	}
	if err := <-writerDone; err == nil {
		t.Fatal("input writer was not unblocked by transport close")
	}
	if output.writes != 2 {
		t.Fatalf("writer calls = %d, runner appended after failure", output.writes)
	}
}

func TestStreamRunnerCancellationUnblocksInitialOutputAndStdin(t *testing.T) {
	t.Run("blocked initial stdout", func(t *testing.T) {
		output := &blockingWriteCloser{started: make(chan struct{}), closed: make(chan struct{})}
		input := io.NopCloser(strings.NewReader(""))
		runner := newTestStreamRunner(t, newScriptedStreamLoop(false), input, output, output)
		ctx, cancel := context.WithCancel(context.Background())
		resultDone := make(chan Result, 1)
		go func() { resultDone <- runner.Run(ctx) }()
		<-output.started
		cancel()
		select {
		case result := <-resultDone:
			if !result.OutputUnavailable {
				t.Fatalf("Run() result = %#v", result)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("blocked stdout was not unblocked")
		}
	})

	t.Run("blocked stdin", func(t *testing.T) {
		inputReader, inputWriter := io.Pipe()
		defer inputWriter.Close()
		output := newBufferWriteCloser()
		loop := newScriptedStreamLoop(false)
		runner := newTestStreamRunner(t, loop, inputReader, output, output)
		ctx, cancel := context.WithCancel(context.Background())
		resultDone := make(chan Result, 1)
		go func() { resultDone <- runner.Run(ctx) }()
		waitForOutputContains(t, output, `"type":"thread.started"`)
		cancel()
		select {
		case result := <-resultDone:
			if result.Failure.Code == "" {
				t.Fatalf("Run() result = %#v", result)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("blocked stdin was not unblocked")
		}
		<-loop.Done()
	})
}

func TestStreamRunnerHandlesLoopFailureBeforeReady(t *testing.T) {
	t.Parallel()
	input := io.NopCloser(strings.NewReader(""))
	output := newBufferWriteCloser()
	loop := newEarlyFailureStreamLoop()
	runner := newTestStreamRunner(t, loop, input, output, output)
	result := runner.Run(context.Background())
	if result.Failure.Code != fault.CodeTurnFailed || !result.Reported || result.OutputUnavailable {
		t.Fatalf("Run() result = %#v", result)
	}
	if !strings.Contains(output.String(), `"type":"error"`) {
		t.Fatalf("stream output = %s", output.String())
	}
	<-loop.Done()
}

func newTestStreamRunner(
	t *testing.T,
	loop StreamControlLoop,
	input io.ReadCloser,
	output io.Writer,
	outputCloser io.Closer,
) *StreamRunner {
	t.Helper()
	runner, err := NewStreamRunner(loop, StreamRunConfig{
		SessionID: testSessionID, ThreadID: testThreadID,
		Input: input, Output: output, OutputCloser: outputCloser,
	})
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func mustScriptedTurnItem(requestID protocol.RequestID, event protocol.Event) protocol.ControlItem {
	event.SessionID, event.ThreadID, event.TurnID = testSessionID, testThreadID, testTurnID
	item, _ := protocol.NewCorrelatedTurnItem(requestID, event)
	return item
}

func testHeadlessUsageForScript() domain.SampleUsage {
	usage, _ := domain.NewSampleUsage(
		domain.KnownUsageMetric(0), domain.UnknownUsageMetric(), domain.NotApplicableUsageMetric(),
		domain.KnownUsageMetric(1), domain.NotApplicableUsageMetric(),
	)
	return usage
}

func waitForOutputContains(t *testing.T, output *bufferWriteCloser, want string) {
	t.Helper()
	for {
		if strings.Contains(output.String(), want) {
			return
		}
		select {
		case <-output.wrote:
		case <-time.After(3 * time.Second):
			t.Fatalf("output never contained %q: %s", want, output.String())
		}
	}
}
