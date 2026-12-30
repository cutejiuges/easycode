package runtime

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// ChatSession 把交互与一次性宿主操作统一交给 AgentLoop 单 owner。
type ChatSession struct {
	runtime      *Runtime
	loop         *AgentLoop
	started      bool
	closed       bool
	cancel       context.CancelFunc
	runCancelled <-chan struct{}
	stop         chan struct{}
	done         chan struct{}
	runErr       error
	nextID       atomic.Uint64
	interrupts   chan domain.TurnID
	interactive  bool
	outputs      chan protocol.ControlItem

	mu               sync.Mutex
	streams          map[protocol.RequestID]chan protocol.Event
	activeTurnID     domain.TurnID
	appendAdmissions int
	resumePermit     *ResumePermit
	workModePending  bool
}

// NewChatSession 只构造 AgentLoop 的宿主适配器；Start 显式取得运行所有权。
func NewChatSession(runtimeValue *Runtime) *ChatSession {
	return &ChatSession{runtime: runtimeValue, outputs: make(chan protocol.ControlItem), streams: make(map[protocol.RequestID]chan protocol.Event), stop: make(chan struct{}), done: make(chan struct{}), interrupts: make(chan domain.TurnID, 1)}
}

// StartInteractive 显式选择长期控制输出并启动会话。
func (session *ChatSession) StartInteractive(ctx context.Context) error {
	session.mu.Lock()
	if session.started || session.closed {
		session.mu.Unlock()
		return fmt.Errorf("session already started or closed")
	}
	session.interactive = true
	session.mu.Unlock()
	return session.Start(ctx)
}

// Outputs 返回交互宿主独占消费的长期控制流。
func (session *ChatSession) Outputs() <-chan protocol.ControlItem { return session.outputs }

// Append 向 owner 提交可在安全边界领取的输入。
func (session *ChatSession) Append(ctx context.Context, draft domain.InputDraft) (protocol.CommandResult, error) {
	if err := session.beginAppend(); err != nil {
		return protocol.CommandResult{}, err
	}
	defer session.finishAppend()
	command, err := protocol.NewSubmitConversationalInputDraftCommand(session.requestID("host-append"), draft)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	command, err = session.runtime.PrepareInput(ctx, command)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// Retract 原子取回尚未领取的指定输入。
func (session *ChatSession) Retract(ctx context.Context, ids []domain.InputID) (protocol.CommandResult, error) {
	command, err := protocol.NewRetractInputsCommand(session.requestID("host-retract"), ids)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// RenameSession 在交互控制流内提交当前 root 会话的标题更新。
func (session *ChatSession) RenameSession(ctx context.Context, requestID protocol.RequestID, title domain.SessionTitle) (protocol.CommandResult, error) {
	command, err := protocol.NewRenameSessionCommand(requestID, title)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// runningLocked 区分已经发起启动和真正取得会话控制权。调用方持有 session.mu。
func (session *ChatSession) runningLocked() bool {
	return session.started && !session.closed && session.loop.state.Load() == agentLoopRunning &&
		signalClosed(session.loop.ready) && !signalClosed(session.runCancelled) && !signalClosed(session.loop.hostLifetimeDone)
}

func (session *ChatSession) submitInteractive(ctx context.Context, command protocol.Command) (protocol.CommandResult, error) {
	session.mu.Lock()
	live, loop := session.runningLocked() && session.interactive, session.loop
	session.mu.Unlock()
	if !live {
		return protocol.CommandResult{}, fmt.Errorf("interactive session is not running")
	}
	return loop.submit(ctx, command, session.stop)
}

// Start 显式启动唯一控制循环与输出分发器，返回前确认启动或完成清理。
func (session *ChatSession) Start(ctx context.Context) error {
	if ctx == nil {
		return fault.New(fault.CodeTurnFailed, "session context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return fault.New(fault.CodeTurnFailed, "session already started or closed")
	}
	if session.started {
		session.mu.Unlock()
		return session.waitStarted(ctx)
	}
	loop, err := NewAgentLoop(session.runtime, DefaultAgentLoopConfig())
	if err != nil {
		session.mu.Unlock()
		return err
	}
	runContext, cancel := context.WithCancel(ctx)
	if session.interactive {
		loop.interactiveStopped = session.stop
		// 父生命周期可能先于子循环结束，接纳和交接都以同一份信号为准。
		loop.hostLifetimeDone = ctx.Done()
	}
	session.started = true
	session.loop = loop
	session.cancel = cancel
	session.runCancelled = runContext.Done()
	session.mu.Unlock()
	go func() {
		runDone := make(chan error, 1)
		controlsDone := make(chan struct{})
		go func() { defer close(controlsDone); session.runInterrupts(runContext) }()
		go func() { runDone <- loop.Run(runContext) }()
		session.dispatchOutputs()
		session.runErr = <-runDone
		cancel()
		<-controlsDone
		if session.runErr == context.Canceled {
			session.runErr = nil
		}
		close(session.done)
	}()
	if err := session.waitStarted(ctx); err != nil {
		cancel()
		<-session.done
		return err
	}
	return nil
}

// waitStarted 只观察这次启动。重复调用者取消等待不会取消原 owner。
// Ready 在退出后仍是关闭的，不能单凭它向后来的调用者报告启动成功。
func (session *ChatSession) waitStarted(ctx context.Context) error {
	select {
	case <-session.loop.Ready():
		session.mu.Lock()
		live := session.runningLocked()
		session.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if !live {
			return fault.New(fault.CodeTurnFailed, "session is closed")
		}
		return nil
	case <-session.done:
		if err := ctx.Err(); err != nil {
			return err
		}
		return errorsOrTurnFailure(session.runErr, "session loop did not start")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func errorsOrTurnFailure(err error, message string) error {
	if err != nil {
		return err
	}
	return fault.New(fault.CodeTurnFailed, message)
}

func (session *ChatSession) requestID(prefix string) protocol.RequestID {
	value, _ := protocol.ParseRequestID(fmt.Sprintf("%s-%d", prefix, session.nextID.Add(1)))
	return value
}

func (session *ChatSession) Submit(ctx context.Context, text string) (<-chan protocol.Event, error) {
	if ctx == nil {
		return nil, fault.New(fault.CodeTurnFailed, "turn context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, fault.Wrap(fault.CodeUserCancelled, "turn was cancelled", err)
	}
	session.mu.Lock()
	live, interactive := session.runningLocked(), session.interactive
	session.mu.Unlock()
	if !live {
		return nil, fault.New(fault.CodeTurnFailed, "session is not running")
	}
	if interactive {
		return nil, fault.New(fault.CodeTurnFailed, "host already has an active input")
	}

	requestID := session.requestID("host-input")
	command, err := protocol.NewSubmitInputCommand(requestID, text)
	if err != nil {
		return nil, fault.New(fault.CodeInvalidInput, "host input is invalid")
	}
	command, err = session.runtime.PrepareInput(ctx, command)
	if err != nil {
		return nil, err
	}
	// 宿主适配层直接背压，避免在 Provider 和 AgentLoop 之外重复排队正文。
	events := make(chan protocol.Event)
	session.mu.Lock()
	if len(session.streams) != 0 || !session.runningLocked() {
		session.mu.Unlock()
		return nil, fault.New(fault.CodeTurnFailed, "host already has an active input")
	}
	session.streams[requestID] = events
	session.mu.Unlock()
	result, err := session.loop.Submit(ctx, command)
	if err != nil || result.Status() != protocol.CommandStatusAccepted {
		session.mu.Lock()
		delete(session.streams, requestID)
		session.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return nil, fault.New(fault.CodeTurnFailed, "host input was rejected")
	}
	return events, nil
}

func (session *ChatSession) ResolveApproval(ctx context.Context, turnID domain.TurnID, request protocol.ToolApprovalRequestedPayload, decision protocol.ApprovalDecision, feedback string) error {
	command, err := protocol.NewResolveToolApprovalCommand(
		session.requestID("host-approval"), turnID, request.RequestID, request.InvocationID,
		request.Fingerprint, decision, feedback,
	)
	if err != nil {
		return fault.New(fault.CodeInvalidInput, "host approval response is invalid")
	}
	result, err := session.loop.Submit(ctx, command)
	if err != nil {
		return err
	}
	if result.Status() != protocol.CommandStatusAccepted {
		return fault.New(fault.CodeInvalidInput, "host approval response was rejected")
	}
	return nil
}

func (session *ChatSession) Interrupt() {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.queueInterrupt(session.activeTurnID)
}

// InterruptTurn 只提交与宿主显示的 turn 身份匹配的停止请求。
func (session *ChatSession) InterruptTurn(turnID domain.TurnID) {
	session.mu.Lock()
	defer session.mu.Unlock()
	session.queueInterrupt(turnID)
}

func (session *ChatSession) queueInterrupt(turnID domain.TurnID) {
	if !turnID.Valid() || turnID != session.activeTurnID {
		return
	}
	// 只保留最新目标，避免旧 turn 的未交付请求占住当前 turn 的中断槽。
	select {
	case <-session.interrupts:
	default:
	}
	select {
	case session.interrupts <- turnID:
	default:
	}
}

func (session *ChatSession) dispatchOutputs() {
	defer close(session.outputs)
	for item := range session.loop.Outputs() {
		event, ok := item.TurnEvent()
		if !ok {
			if session.interactive {
				select {
				case session.outputs <- item:
				case <-session.stop:
				}
			}
			continue
		}
		session.mu.Lock()
		stream := session.streams[item.RequestID()]
		if event.Kind == protocol.EventTurnStarted {
			session.activeTurnID = event.TurnID
		}
		terminal := event.Kind == protocol.EventTurnCompleted || event.Kind == protocol.EventTurnFailed
		if terminal {
			delete(session.streams, item.RequestID())
			if session.activeTurnID == event.TurnID {
				session.activeTurnID = ""
			}
		}
		session.mu.Unlock()
		if event.Kind == protocol.EventAgentProgress {
			if session.interactive {
				tryProgress(session.outputs, item)
			}
			if stream != nil {
				tryProgress(stream, event)
			}
			continue
		}
		if session.interactive {
			select {
			case session.outputs <- item:
			case <-session.stop:
			}
		}
		if stream != nil && event.Kind != protocol.EventUserInputCommitted {
			select {
			case stream <- event:
			case <-session.stop:
			}
			if terminal {
				close(stream)
			}
		}
	}
	session.mu.Lock()
	for requestID, stream := range session.streams {
		close(stream)
		delete(session.streams, requestID)
	}
	session.activeTurnID = ""
	session.mu.Unlock()
}

// Shutdown 停止宿主投递并取消控制循环；超时仍由固定 owner 持有清理职责。
func (session *ChatSession) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return fault.New(fault.CodeTurnFailed, "shutdown context is required")
	}
	session.mu.Lock()
	if !session.closed {
		session.closed = true
		close(session.stop)
	}
	cancel := session.cancel
	started := session.started
	session.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if !started {
		return nil
	}
	select {
	case <-session.done:
		return session.runErr
	default:
	}
	select {
	case <-session.done:
		return session.runErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Done 在控制循环和分发器均完成后关闭。
func (session *ChatSession) Done() <-chan struct{} { return session.done }

// runInterrupts 独占中断交付，宿主无需等待有背压的控制 admission 即可继续排空事件。
func (session *ChatSession) runInterrupts(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case turnID := <-session.interrupts:
			requestID := session.requestID("host-interrupt")
			command, err := protocol.NewInterruptCommand(requestID, turnID)
			if session.interactive {
				command, err = protocol.NewStopTurnCommand(requestID, turnID)
			}
			if err == nil {
				_, _ = session.loop.Submit(ctx, command)
			}
		}
	}
}

// QueryCache 查询单 owner 保存的最近 durable 缓存证据。
func (session *ChatSession) QueryCache(ctx context.Context, requestID protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewQueryCacheCommand(requestID)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// QueryContext 查询单 owner 保存的最近已提交上下文快照。
func (session *ChatSession) QueryContext(ctx context.Context, requestID protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewQueryContextCommand(requestID)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// ProjectInstructionSources 按注入顺序返回冻结快照保留的相对路径及整体截断状态。
func (session *ChatSession) ProjectInstructionSources() ([]string, bool) {
	snapshot := session.runtime.projectInstructions
	documents := snapshot.Documents()
	sources := make([]string, len(documents))
	for i, document := range documents {
		sources[i] = document.Source()
	}
	return sources, snapshot.Truncated()
}

// CompactContext 请求空闲时执行手动压缩。
func (session *ChatSession) CompactContext(ctx context.Context, instructions string) (protocol.CommandResult, error) {
	command, err := protocol.NewCompactContextCommand(session.requestID("host-compact"), instructions)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// CancelCompaction 取消指定压缩操作，不影响后来的 turn 或压缩。
func (session *ChatSession) CancelCompaction(ctx context.Context, id domain.CompactionID) (protocol.CommandResult, error) {
	command, err := protocol.NewCancelCompactionCommand(session.requestID("host-cancel-compaction"), id)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// ResolveQuestion 通过唯一控制 owner 提交完整问卷，不创建新 turn。
func (session *ChatSession) ResolveQuestion(ctx context.Context, turnID domain.TurnID, request protocol.UserQuestionRequestedPayload, answers protocol.QuestionAnswerSet) error {
	response, err := protocol.NewUserQuestionResponse(request.RequestID, request.InvocationID, request.Fingerprint, answers)
	if err != nil {
		return err
	}
	command, err := protocol.NewResolveUserQuestionCommand(session.requestID("host-question"), turnID, response)
	if err != nil {
		return err
	}
	result, err := session.submitInteractive(ctx, command)
	if err != nil {
		return err
	}
	if rejected, ok := result.Error(); ok {
		return fmt.Errorf("%s: %s", rejected.Code(), rejected.Message())
	}
	return nil
}

// QueryTasks 通过既有控制 owner 查询当前线程任务，不创建普通回合。
func (session *ChatSession) QueryTasks(ctx context.Context, requestID protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewQueryTasksCommand(requestID)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// QueryEffort 通过既有控制 owner 查询进程设置。
func (session *ChatSession) QueryEffort(ctx context.Context, requestID protocol.RequestID) (protocol.CommandResult, error) {
	command, err := protocol.NewQueryEffortCommand(requestID)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}

// SetEffort 通过既有控制 owner 更新后续操作策略。
func (session *ChatSession) SetEffort(ctx context.Context, requestID protocol.RequestID, choice domain.EffortChoice) (protocol.CommandResult, error) {
	command, err := protocol.NewSetEffortCommand(requestID, choice)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	return session.submitInteractive(ctx, command)
}
