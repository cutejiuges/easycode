package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

const agentLoopOutputBuffer = 16

// AgentLoopConfig 限制单个会话控制循环的非 durable 内存状态。
type AgentLoopConfig struct {
	MaxQueuedInputs int
	MaxQueuedBytes  int
	RecentRequests  int
}

// DefaultAgentLoopConfig 返回 CLI 使用的默认有界配置。
func DefaultAgentLoopConfig() AgentLoopConfig {
	return AgentLoopConfig{
		MaxQueuedInputs: 64,
		MaxQueuedBytes:  16 << 20,
		RecentRequests:  4096,
	}
}

func (config AgentLoopConfig) validate() error {
	if config.MaxQueuedInputs <= 0 {
		return fmt.Errorf("maximum queued inputs must be positive")
	}
	if config.MaxQueuedBytes <= 0 {
		return fmt.Errorf("maximum queued bytes must be positive")
	}
	if config.RecentRequests <= 0 {
		return fmt.Errorf("recent request capacity must be positive")
	}
	return nil
}

// AgentLoop 是一个 Session-bound 的单 owner 输入控制循环。
type AgentLoop struct {
	notices            chan domain.HookObservation
	runtime            *Runtime
	effortSnapshot     func(domain.SessionID, domain.ThreadID, protocol.EffortSnapshotPayload) (protocol.Event, error)
	config             AgentLoopConfig
	interactiveStopped <-chan struct{}
	hostLifetimeDone   <-chan struct{}

	claims        chan inputClaimRequest
	resolutions   chan inputResolution
	requests      chan loopCommandRequest
	lifecycle     chan loopLifecycleRequest
	resume        chan resumeRequest
	forkSummaries chan forkSummaryAdmission
	outputs       chan protocol.ControlItem
	ready         chan struct{}
	done          chan struct{}
	state         atomic.Uint32
}

// NewAgentLoop 只在内存中构造控制器；调用方必须显式调用 Run。
func NewAgentLoop(runtime *Runtime, config AgentLoopConfig) (*AgentLoop, error) {
	if runtime == nil {
		return nil, fault.New(fault.CodeTurnFailed, "runtime is not configured")
	}
	if err := config.validate(); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "agent loop configuration is invalid", err)
	}
	return &AgentLoop{notices: make(chan domain.HookObservation),
		runtime: runtime, config: config, effortSnapshot: protocol.NewEffortSnapshot,
		claims: make(chan inputClaimRequest), resolutions: make(chan inputResolution),
		requests: make(chan loopCommandRequest), lifecycle: make(chan loopLifecycleRequest),
		resume: make(chan resumeRequest), forkSummaries: make(chan forkSummaryAdmission),
		outputs: make(chan protocol.ControlItem, agentLoopOutputBuffer), ready: make(chan struct{}), done: make(chan struct{}),
	}, nil
}

// Ready 返回 Run 已取得 owner 身份后的固定信号。
func (loop *AgentLoop) Ready() <-chan struct{} {
	if loop == nil {
		return nil
	}
	return loop.ready
}

// Outputs 返回由 owner 排序并在 Run 退出时关闭的 control item 流。
func (loop *AgentLoop) Outputs() <-chan protocol.ControlItem {
	if loop == nil {
		return nil
	}
	return loop.outputs
}

// Done 返回在 turn worker 清理且 owner 退出后关闭的固定完成信号。
func (loop *AgentLoop) Done() <-chan struct{} {
	if loop == nil {
		return nil
	}
	return loop.done
}

// Submit 将命令交给 owner，已接纳的命令必须返回确定结果。
func (loop *AgentLoop) Submit(ctx context.Context, command protocol.Command) (protocol.CommandResult, error) {
	return loop.submit(ctx, command, nil)
}

func (loop *AgentLoop) submit(ctx context.Context, command protocol.Command, hostStopped <-chan struct{}) (protocol.CommandResult, error) {
	return loop.submitRequest(ctx, loopCommandRequest{command: command, hostStopped: hostStopped})
}

// RejectInputPreparation 将已解码输入的准备拒绝交给同一个命令 owner。
func (loop *AgentLoop) RejectInputPreparation(ctx context.Context, command protocol.Command) (protocol.CommandResult, error) {
	if command.Kind() != protocol.CommandSubmitInput && command.Kind() != protocol.CommandSubmitConversationalInput {
		return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "only input commands can be rejected during preparation")
	}
	return loop.submitRequest(ctx, loopCommandRequest{command: command, inputRejected: true})
}

func (loop *AgentLoop) submitRequest(ctx context.Context, request loopCommandRequest) (protocol.CommandResult, error) {
	if ctx == nil {
		return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "command context is required")
	}
	if err := ctx.Err(); err != nil {
		return protocol.CommandResult{}, fault.Wrap(fault.CodeUserCancelled, "command admission was cancelled", err)
	}
	validate := request.command.ValidateForAdmission
	if request.inputRejected {
		validate = request.command.Validate
	}
	if err := validate(); err != nil {
		return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "command is invalid")
	}
	switch request.command.Kind() {
	case protocol.CommandRenameSession:
		if request.hostStopped == nil {
			return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "session title control requires an interactive host")
		}
		request.cancelled = ctx.Done()
	case protocol.CommandSetWorkMode:
		if request.hostStopped == nil {
			return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "work mode control requires an interactive host")
		}
		request.cancelled = ctx.Done()
	case protocol.CommandManageMCP, protocol.CommandManageHooks:
		request.cancelled = ctx.Done()
	case protocol.CommandStopForegroundSubagent, protocol.CommandWatchBackgroundAgent, protocol.CommandBackgroundAgent, protocol.CommandStopBackgroundAgent, protocol.CommandWatchCommands, protocol.CommandBackgroundExec, protocol.CommandStopBackgroundExec, protocol.CommandQueryStatus, protocol.CommandWatchStatus, protocol.CommandApprovePlan:
		if loop == nil || request.hostStopped == nil || request.hostStopped != loop.interactiveStopped {
			return protocol.CommandResult{}, fault.New(fault.CodeInvalidInput, "command requires the current interactive host")
		}
		if request.command.Kind() != protocol.CommandQueryStatus {
			request.cancelled = ctx.Done()
		}
	}
	if loop == nil || loop.state.Load() != agentLoopRunning {
		return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "agent loop is not running")
	}
	request.result = make(chan loopCommandResponse, 1)
	select {
	case loop.requests <- request:
		// 需要明确提交点的命令由 owner 另行检查取消。已交付后等待确定结果。
	case <-ctx.Done():
		return protocol.CommandResult{}, fault.Wrap(fault.CodeUserCancelled, "command admission was cancelled", ctx.Err())
	case <-loop.done:
		return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "agent loop is closed")
	}
	return waitLoopCommandResponse(request.result, loop.done)
}

func waitLoopCommandResponse(results <-chan loopCommandResponse, done <-chan struct{}) (protocol.CommandResult, error) {
	select {
	case response := <-results:
		return response.result, response.err
	default:
	}
	select {
	case response := <-results:
		return response.result, response.err
	case <-done:
		select {
		case response := <-results:
			return response.result, response.err
		default:
			return protocol.CommandResult{}, fault.New(fault.CodeTurnFailed, "agent loop closed before command result")
		}
	}
}

// CloseInput 停止新 admission，并让已接受输入排空。
func (loop *AgentLoop) CloseInput(ctx context.Context) error {
	return loop.requestLifecycle(ctx, loopLifecycleDrain, false)
}

// Stop 请求非协议故障清理；调用超时不会夺走 owner 的清理职责。
func (loop *AgentLoop) Stop(ctx context.Context) error {
	return loop.requestLifecycle(ctx, loopLifecycleStop, true)
}

func (loop *AgentLoop) requestLifecycle(ctx context.Context, kind loopLifecycleKind, waitDone bool) error {
	if ctx == nil {
		return fault.New(fault.CodeTurnFailed, "lifecycle context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if loop == nil || loop.state.Load() != agentLoopRunning {
		if loop != nil && loop.state.Load() == agentLoopClosed {
			return nil
		}
		return fault.New(fault.CodeTurnFailed, "agent loop is not running")
	}
	request := loopLifecycleRequest{kind: kind, accepted: make(chan struct{})}
	select {
	case loop.lifecycle <- request:
	case <-ctx.Done():
		return ctx.Err()
	case <-loop.done:
		return nil
	}
	select {
	case <-request.accepted:
	case <-loop.done:
		return nil
	}
	if !waitDone {
		return nil
	}
	select {
	case <-loop.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

const (
	agentLoopNew uint32 = iota
	agentLoopStarting
	agentLoopRunning
	agentLoopClosed
)

type loopCommandRequest struct {
	command       protocol.Command
	result        chan loopCommandResponse
	cancelled     <-chan struct{}
	hostStopped   <-chan struct{}
	inputRejected bool
	mcpChange     *mcpChange
	hookChange    *hookChange
}

type loopCommandResponse struct {
	result protocol.CommandResult
	err    error
}

type loopLifecycleKind uint8

const (
	loopLifecycleDrain loopLifecycleKind = iota + 1
	loopLifecycleStop
)

type loopLifecycleRequest struct {
	kind     loopLifecycleKind
	accepted chan struct{}
}

type loopMode uint8

const (
	loopModeAccepting loopMode = iota
	loopModeDraining
	loopModeClosing
)

type agentLoopRunState struct {
	lastIdle           domain.TurnID
	noticeDone         chan struct{}
	cancelNotice       context.CancelFunc
	title              domain.SessionTitle
	choice             domain.EffortChoice
	selectedProfile    contextplan.ProviderProfile
	selectionRevision  uint64
	status             statusObservation
	agents             commandObservation
	commands           commandObservation
	compaction         *activeLoopCompaction
	cacheSnapshot      protocol.CacheSnapshotPayload
	cacheSnapshotErr   error
	contextSnapshot    protocol.ContextMetricsPayload
	contextSnapshotErr error
	threadUsage        *domain.ThreadUsage
	loop               *AgentLoop
	mode               loopMode
	queue              []queuedInput
	queuedBytes        int
	outstanding        map[protocol.RequestID]struct{}
	recent             recentRequestLedger
	active             *activeLoopTurn
	resumePermit       *ResumePermit
	planReview         protocol.PlanReviewOffer
	runErr             error
	runContextDone     <-chan struct{}
}

func newAgentLoopRunState(ctx context.Context, loop *AgentLoop) *agentLoopRunState {
	return &agentLoopRunState{
		loop: loop, mode: loopModeAccepting,
		title:  loop.runtime.initialSessionTitle,
		choice: domain.NewResetEffortChoice(), selectedProfile: loop.runtime.profile,
		queue:       make([]queuedInput, 0, loop.config.MaxQueuedInputs),
		outstanding: make(map[protocol.RequestID]struct{}, loop.config.MaxQueuedInputs+1),
		recent:      newRecentRequestLedger(loop.config.RecentRequests), runContextDone: ctx.Done(),
	}
}

func (state *agentLoopRunState) shouldExit() bool {
	return state.active == nil && state.compaction == nil && (state.mode == loopModeClosing || (state.mode == loopModeDraining && len(state.queue) == 0))
}

// hostClosed 同时观察交接接管、宿主主动停止、父生命周期结束和控制循环取消。
func (state *agentLoopRunState) hostClosed(stopped <-chan struct{}) bool {
	return signalClosed(stopped) || signalClosed(state.loop.hostLifetimeDone) || signalClosed(state.runContextDone) ||
		state.resumePermit != nil && signalClosed(state.resumePermit.accepted)
}

func (state *agentLoopRunState) acceptInteractiveControl(request loopCommandRequest) bool {
	switch {
	case signalClosed(request.cancelled):
		request.result <- loopCommandResponse{err: fault.New(fault.CodeUserCancelled, "command admission was cancelled")}
		state.completeRequest(request.command.RequestID())
	case state.hostClosed(request.hostStopped):
		state.reject(request, protocol.ControlErrorSessionClosing, true)
	default:
		return true
	}
	return false
}

func (state *agentLoopRunState) handleLifecycle(lifecycle loopLifecycleRequest) {
	state.clearResumePermit()
	switch lifecycle.kind {
	case loopLifecycleDrain:
		if state.compaction != nil && state.compaction.fork != nil {
			state.cancelActive()
		}
		if state.mode == loopModeAccepting {
			state.mode = loopModeDraining
		}
	case loopLifecycleStop:
		state.loop.runtime.agents.cancel("")
		state.loop.runtime.commands.cancelTurn("")
		if state.mode != loopModeClosing {
			state.mode = loopModeClosing
			state.discardQueue(protocol.ControlErrorSessionShutdown)
		}
		state.cancelActive()
	}
	close(lifecycle.accepted)
}

func (state *agentLoopRunState) handleContextDone(ctx context.Context) {
	state.loop.runtime.agents.cancel("")
	state.loop.runtime.commands.cancelTurn("")
	state.clearResumePermit()
	if state.runErr == nil {
		state.runErr = ctx.Err()
	}
	state.runContextDone = nil
	state.mode = loopModeClosing
	state.discardQueue(protocol.ControlErrorSessionShutdown)
	state.cancelActive()
}

// Run 在当前 goroutine 中成为唯一状态 owner，并只为活动 turn 创建一个 worker。
func (loop *AgentLoop) Run(ctx context.Context) error {
	if ctx == nil {
		return fault.New(fault.CodeTurnFailed, "agent loop context is required")
	}
	if loop == nil || loop.runtime == nil {
		return fault.New(fault.CodeTurnFailed, "agent loop is not configured")
	}
	if !loop.state.CompareAndSwap(agentLoopNew, agentLoopStarting) {
		return fault.New(fault.CodeTurnFailed, "agent loop already ran")
	}
	// 从这里起只关闭本循环自己的通道。争用失败者没有会话清理权。
	defer func() {
		loop.state.Store(agentLoopClosed)
		close(loop.outputs)
		close(loop.done)
	}()
	if err := loop.runtime.claimHealthySession(controlRunning); err != nil {
		return err
	}
	defer func() {
		loop.runtime.clearFileState()
		loop.runtime.control.Store(controlRetired)
	}()
	loop.runtime.markSkillsStarted()
	state := newAgentLoopRunState(ctx, loop)
	defer state.clearResumePermit()
	defer state.retireStatus()
	defer state.retireCommands()
	defer state.retireAgents()
	// 即使有序输出被阻塞，宿主取消也要直达已脱离父回合的私有连接。
	if loop.interactiveStopped != nil {
		interrupted := make(chan struct{})
		stop := context.AfterFunc(ctx, func() {
			loop.runtime.agents.cancel("")
			close(interrupted)
		})
		defer func() {
			if !stop() {
				<-interrupted
			}
		}()
	}
	state.refreshContextSnapshot()
	loop.state.Store(agentLoopRunning)
	close(loop.ready)

	for {
		if state.active == nil {
			if state.shouldExit() {
				state.closeNotice()
				if err := errors.Join(loop.runtime.closeAgent(ctx), loop.runtime.closeCommand(ctx), loop.runtime.closeHookOwner()); err != nil {
					return errors.Join(state.runErr, err)
				}
				return state.runErr
			}
			// 前台可能在取消后排空完成通道，回到空闲时仍须推进其他回合的等待项。
			if state.compaction == nil && state.resumePermit == nil {
				if err := loop.runtime.collectBackground(ctx, false); err != nil {
					state.runErr = err
					state.mode = loopModeClosing
					state.discardQueue(protocol.ControlErrorSessionFailed)
					continue
				}
				if err := loop.runtime.drainHookWork(ctx); err != nil {
					state.runErr = err
					state.mode = loopModeClosing
					state.discardQueue(protocol.ControlErrorSessionFailed)
					continue
				}
			}
			state.startNext(ctx)
			if state.shouldExit() {
				continue
			}
		}
		if state.agents.id != "" && (state.mode != loopModeAccepting || state.hostClosed(loop.interactiveStopped)) {
			state.retireAgents()
		}
		if state.commands.id != "" && (state.mode != loopModeAccepting || state.hostClosed(loop.interactiveStopped)) {
			state.retireCommands()
		}
		if err := state.prepareStatus(); err != nil {
			state.runErr = fault.New(fault.CodeStreamProtocol, "runtime emitted an invalid status update")
			state.mode = loopModeClosing
			state.discardQueue(protocol.ControlErrorSessionFailed)
			state.cancelActive()
			continue
		}
		eventChannel, finishedChannel, progressDue := state.activeChannels()
		compactionEvents, compactionFinished := state.compactionChannels()
		var hookDone <-chan hookCompletion
		if state.active == nil && state.compaction == nil {
			hookDone = loop.runtime.background.finished
		}

		var handoffAccepted <-chan struct{}
		if (state.agents.id != "" || state.status.id != "" || state.commands.id != "") && state.resumePermit != nil {
			handoffAccepted = state.resumePermit.accepted
		}
		select {
		case <-loop.runtime.agents.wake:
			if err := state.refreshAgents(); err != nil || loop.runtime.executionBlocked.Load() {
				state.runErr = errors.Join(state.runErr, err, fault.New(fault.CodeSessionWrite, "background agent session failed"))
				state.mode = loopModeClosing
				state.cancelActive()
				state.discardQueue(protocol.ControlErrorSessionFailed)
			}
		case state.agents.send <- state.agents.pending:
			state.sentAgentUpdate()
		case <-loop.runtime.commands.wake:
			if loop.runtime.commands.uncertain.Load() {
				state.cancelActive()
			}
			if err := state.refreshCommands(); err != nil {
				state.runErr = err
				state.mode = loopModeClosing
				state.cancelActive()
				state.discardQueue(protocol.ControlErrorSessionFailed)
			}
		case state.commands.send <- state.commands.pending:
			state.commands.send, state.commands.pending = nil, protocol.ControlItem{}
		case <-handoffAccepted:
			state.retireAgents()
			state.retireStatus()
			state.retireCommands()
		case state.status.send <- state.status.pending:
			state.status.send, state.status.pending = nil, protocol.ControlItem{}
		case o := <-loop.notices:
			state.acceptNotice(ctx, o)
		case <-state.noticeDone:
			state.closeNotice()
		case result := <-hookDone:
			err := loop.runtime.settleHook(ctx, result)

			if err != nil {
				state.runErr = err
				state.mode = loopModeClosing
				state.discardQueue(protocol.ControlErrorSessionFailed)
			}
		case event, open := <-compactionEvents:
			state.handleCompactionEvent(event, open)
		case err, open := <-compactionFinished:
			state.handleCompactionFinished(err, open)
		case request := <-loop.claims:
			state.handleInputClaim(request)
		case resolution := <-loop.resolutions:
			state.handleInputResolution(resolution)
		case request := <-loop.requests:
			state.handleCommand(ctx, request)

		case lifecycle := <-loop.lifecycle:
			state.handleLifecycle(lifecycle)
		case request := <-loop.forkSummaries:
			run, err := state.startForkSummary(ctx, request)
			request.reply <- forkSummaryReply{run, err}
		case <-state.forkSummaryCancellation():
			if work := state.compaction.fork; signalClosed(work.hostDone) {
				work.stop()
			}
			state.compaction.worker.requestCancel()
			state.status.dirty = true
		case request := <-loop.resume:
			request.result <- state.handleResume(request)

		case <-progressDue:
			if state.active.worker.cancelRequested || loop.runtime.executionUnavailable() {
				state.active.progress.clear()
			} else {
				state.active.progress.publish(loop.outputs, time.Now())
			}
		case event, open := <-eventChannel:
			state.handleTurnEvent(event, open)

		case workerErr, open := <-finishedChannel:
			state.handleTurnFinished(workerErr, open)

		case <-state.runContextDone:
			state.handleContextDone(ctx)
		}
	}
}
