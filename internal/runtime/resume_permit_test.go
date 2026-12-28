package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

type gatedResumeInput struct {
	entered chan struct{}
	release chan struct{}
}

func (p gatedResumeInput) Prepare(ctx context.Context, command protocol.Command) (protocol.Command, error) {
	p.entered <- struct{}{}
	select {
	case <-p.release:
		return command, nil
	case <-ctx.Done():
		return protocol.Command{}, ctx.Err()
	}
}

func TestResumePermitSerializesPreparationAndDirectControls(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conversation := newControlledConversation()
	journal := &fakeJournal{}
	value := newTestRuntime(t, conversation, journal)
	catalog, err := domain.NewSkillCatalog(nil)
	requireNoError(t, err)
	preparation := gatedResumeInput{entered: make(chan struct{}, 2), release: make(chan struct{})}
	if err := value.InstallInputSources(catalog, preparation); err != nil {
		t.Fatal(err)
	}
	declaration, err := domain.NewHookDeclaration(domain.HookSourceProject, domain.HookPreToolUse, domain.HookFeedbackNone, strings.Repeat("a", 64), "resume-check", 7, "true", 5)
	requireNoError(t, err)
	installRuntimeTestHooks(t, value, &fakeHookRunner{}, "/workspace", []domain.HookDeclaration{declaration})
	value.hooks.trust[declaration.Reference.Key()] = protocol.HookTrustSession
	source := NewChatSession(value)
	if err := source.StartInteractive(ctx); err != nil {
		t.Fatal(err)
	}
	outputDone := make(chan struct{})
	go func() {
		defer close(outputDone)
		for range source.Outputs() {
		}
	}()
	t.Cleanup(func() {
		if err := source.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		<-outputDone
	})

	first, err := source.ReserveHandoff(ctx, HandoffBranch)
	if err != nil || !first.Matches(source, HandoffBranch) || first.Matches(source, HandoffResume) {
		t.Fatalf("idle source did not reserve: %v", err)
	}
	if duplicate, err := source.ReserveHandoff(ctx, HandoffResume); duplicate != nil || fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("repeated reservation: %v", err)
	}
	draft, err := domain.NewInteractiveInputDraft("Inspect the workspace")
	requireNoError(t, err)
	if _, err := source.Append(ctx, draft); fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("reserved append: %v", err)
	}
	if _, err := source.SetWorkMode(ctx, "reserved-work-mode", domain.WorkModePlan); fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("reserved work mode change: %v", err)
	}
	select {
	case <-preparation.entered:
		t.Fatal("reserved source started input preparation")
	default:
	}
	target := protocol.HookControl{Action: protocol.HookReset, Expected: source.HookView().Version, Reference: declaration.Reference}
	direct, err := protocol.NewManageHooksCommand("direct-reserved", target)
	requireNoError(t, err)
	if _, err := source.ManageHooks(ctx, direct); err == nil {
		t.Fatal("direct hook reset bypassed the reservation")
	}
	raw := `{"activation":"` + strings.Repeat("c", 32) + `","server":"` + strings.Repeat("d", 64) + `","expected":1,"action":"revoke"}`
	if _, err := protocol.DecodeManageMCPCommand("mcp-reserved", []byte(`{"command":"echo",`+raw[1:])); err == nil {
		t.Fatal("MCP management accepted a shell command")
	}
	mcp, err := protocol.DecodeManageMCPCommand("mcp-reserved", []byte(raw))
	requireNoError(t, err)
	result, err := source.loop.Submit(ctx, mcp)
	requireNoError(t, err)
	assertRejectedCode(t, result, protocol.ControlErrorSessionBusy)
	result, err = source.loop.Submit(ctx, direct)
	requireNoError(t, err)
	assertRejectedCode(t, result, protocol.ControlErrorSessionBusy)
	if trust := value.hooks.trust[declaration.Reference.Key()]; trust != protocol.HookTrustSession {
		t.Fatalf("reserved hook reset changed trust: %s", trust)
	}
	result, err = source.RenameSession(ctx, "rename-reserved", "New title")
	requireNoError(t, err)
	assertRejectedCode(t, result, protocol.ControlErrorSessionBusy)
	if len(journal.snapshot()) != 0 {
		t.Fatal("reserved rename wrote to the source journal")
	}
	if result, err := source.QueryEffort(ctx, "query-reserved"); err != nil || result.Disposition() != protocol.CommandDispositionQueried {
		t.Fatalf("read-only command did not pass reservation: %v / %v", result.Status(), err)
	}
	if result, err := source.WatchStatus(ctx, "watch"); err != nil || result.Disposition() != protocol.CommandDispositionWatching {
		t.Fatal("read-only observation did not pass reservation", result, err)
	}
	if err := first.Release(ctx); err != nil {
		t.Fatal(err)
	}
	result, err = source.WatchStatus(ctx, "second-watch")
	requireNoError(t, err)
	assertRejectedCode(t, result, protocol.ControlErrorSessionBusy)
	fresh, err := source.ReserveHandoff(ctx, HandoffFresh)
	requireNoError(t, err)
	if !fresh.Matches(source, HandoffFresh) || fresh.Matches(source, HandoffBranch) {
		t.Fatal("fresh permit reused a branch intent")
	}
	if _, err := source.ReserveHandoff(ctx, HandoffResume); fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("resume bypassed fresh reservation: %v", err)
	}
	requireNoError(t, fresh.Release(ctx))
	second, err := source.ReserveHandoff(ctx, HandoffResume)
	requireNoError(t, err)
	if err := first.Release(ctx); err != nil || !second.Valid() {
		t.Fatalf("old release affected the current permit: %v", err)
	}
	if err := second.Release(ctx); err != nil {
		t.Fatal(err)
	}

	appendDone := make(chan error, 1)
	go func() {
		result, err := source.Append(ctx, draft)
		if err == nil && result.Disposition() != protocol.CommandDispositionStarting {
			err = errors.New("append did not start after permit release")
		}
		appendDone <- err
	}()
	select {
	case <-preparation.entered:
	case <-ctx.Done():
		t.Fatal("append failed to enter input preparation")
	}
	if held, err := source.ReserveHandoff(ctx, HandoffBranch); held != nil || fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("in-flight preparation did not prevent reservation: %v", err)
	}
	if _, err := source.SetWorkMode(ctx, "preparing-work-mode", domain.WorkModePlan); fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("work mode changed during preparation: %v", err)
	}
	close(preparation.release)
	if err := <-appendDone; err != nil {
		t.Fatal(err)
	}
	call := receiveInvocation(t, conversation.calls)
	if call.input != draft.Text() {
		t.Fatalf("original pending input did not reach Provider: %q", call.input)
	}
	if held, err := source.ReserveHandoff(ctx, HandoffBranch); held != nil || fault.Project(err).Code != fault.CodeSessionBusy {
		t.Fatalf("active worker did not prevent reservation: %v", err)
	}
	call.release <- completedProviderEvent(t)
}

func TestStatusWatchRejectsRetiredSourceBeforeShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	source := NewChatSession(newTestRuntime(t, newControlledConversation(), &fakeJournal{}))
	requireNoError(t, source.StartInteractive(ctx))
	defer source.Shutdown(context.Background())
	source.runtime.ActivateHooks()
	permit, err := source.ReserveHandoff(ctx, HandoffResume)
	requireNoError(t, err)
	if !permit.AcceptHandoff() {
		t.Fatal("handoff did not retire the source")
	}
	// 迟到的释放不能重新开放来源。真实资源清理尚未启动。
	requireNoError(t, permit.Release(ctx))
	result, err := source.WatchStatus(ctx, "late-watch")
	requireNoError(t, err)
	assertRejectedCode(t, result, protocol.ControlErrorSessionClosing)
}

func TestResumePermitOwnerCancellationAndFinishing(t *testing.T) {
	loop := newControlledAgentLoop(t, newControlledConversation(), &fakeJournal{})
	source := NewChatSession(loop.runtime)
	source.loop, source.started, source.interactive = loop, true, true
	lifetimeDone := make(chan struct{})
	loop.hostLifetimeDone = lifetimeDone
	loop.state.Store(agentLoopRunning)
	close(loop.ready)
	owner := newAgentLoopRunState(context.Background(), loop)
	defer func() {
		owner.clearResumePermit()
		close(loop.done)
	}()

	// 测试控制接收后的 owner 决定和结果投递，避免依赖调度时机。
	type reservationResult struct {
		permit *ResumePermit
		err    error
	}
	reserve := func() (resumeRequest, context.CancelFunc, <-chan reservationResult) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		t.Cleanup(cancel)
		results := make(chan reservationResult, 1)
		go func() {
			permit, err := source.ReserveHandoff(ctx, HandoffBranch)
			results <- reservationResult{permit, err}
		}()
		select {
		case request := <-loop.resume:
			return request, cancel, results
		case result := <-results:
			t.Fatalf("reservation ended before reaching the owner: %v", result.err)
			return resumeRequest{}, nil, nil
		}
	}
	request, cancel, done := reserve()
	cancel()
	request.result <- owner.handleResume(request)
	if result := <-done; result.permit != nil || !errors.Is(result.err, context.Canceled) {
		t.Fatalf("request cancelled before owner decision: %v", result.err)
	}

	owner.active = &activeLoopTurn{
		requestID:    "finishing",
		terminalSeen: true,
		worker:       loopWorker{cancel: func() {}},
	}
	request, cancel, done = reserve()
	request.result <- owner.handleResume(request)
	if result := <-done; result.permit != nil || fault.Project(result.err).Code != fault.CodeSessionBusy {
		t.Fatalf("terminal publication admitted a reservation before cleanup: %v", result.err)
	}
	cancel()
	owner.handleTurnFinished(nil, true)

	request, cancel, done = reserve()
	accepted := owner.handleResume(request)
	cancel()
	request.result <- accepted
	result := <-done
	if result.err != nil || !result.permit.Valid() {
		t.Fatalf("owner-installed permit was lost after caller cancellation: %v", result.err)
	}
	watch, _ := protocol.NewWatchStatusCommand("cancelled")
	registration := loopCommandRequest{command: watch, hostStopped: source.stop, cancelled: request.cancelled, result: make(chan loopCommandResponse, 1)}
	owner.handleCommand(t.Context(), registration)
	if reply := <-registration.result; fault.Project(reply.err).Code != fault.CodeUserCancelled || len(loop.outputs) != 0 {
		t.Fatal("cancelled registration emitted a receipt or status", reply.err)
	}
	// 父生命周期已结束时，子循环仍可能处于运行状态。
	close(lifetimeDone)
	if result.permit.Matches(source, HandoffBranch) {
		t.Fatal("branch permit matched after source lifetime cancellation")
	}
	command, _ := protocol.NewQueryStatusCommand("closed-parent")
	query := loopCommandRequest{command: command, hostStopped: source.stop, result: make(chan loopCommandResponse, 1)}
	owner.handleCommand(t.Context(), query)
	assertRejectedCode(t, (<-query.result).result, protocol.ControlErrorSessionClosing)
	query.command, _ = protocol.NewWatchStatusCommand("closed-watch")
	owner.handleCommand(t.Context(), query)
	assertRejectedCode(t, (<-query.result).result, protocol.ControlErrorSessionClosing)
	if len(loop.outputs) != 2 {
		t.Fatal("closing source published a status")
	}
	releaseCtx, cancelRelease := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelRelease()
	released := make(chan error, 1)
	go func() { released <- result.permit.Release(releaseCtx) }()
	select {
	case request = <-loop.resume:
		request.result <- owner.handleResume(request)
	case err := <-released:
		t.Fatalf("release returned before owner confirmation: %v", err)
	}
	if err := <-released; err != nil {
		t.Fatal(err)
	}
	if result.permit.phase.Load() != permitUnheld || source.resumePermit != nil {
		t.Fatal("acknowledged release left the source reserved")
	}
	permit := &ResumePermit{source: source, intent: hookAdministration}
	if err := owner.handleResume(resumeRequest{permit: permit}); !errors.Is(err, context.Canceled) || permit.phase.Load() != permitUnheld {
		t.Fatal("closed host admitted hook administration")
	}
}
