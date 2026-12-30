package runtime

import (
	"context"
	"sync/atomic"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
)

// HandoffIntent 区分共享空闲许可的恢复、分支和新根入口。
type HandoffIntent uint8

const (
	HandoffResume HandoffIntent = iota + 1
	HandoffBranch
	HandoffFresh
	hookAdministration
	mcpAdministration
	mcpRetirement
)

// 分支生成与接管共享一个接收点。失败的生成只能释放，不能再尝试接管。
const (
	permitUnheld uint32 = iota
	permitReady
	permitGenerating
	permitGenerated
	permitFailed
	permitAccepting
)

// ResumePermit 将一次交接绑定到源控制实例和意图，保持到释放获确认或源关闭。
type ResumePermit struct {
	source   *ChatSession
	intent   HandoffIntent
	phase    atomic.Uint32
	accepted chan struct{}
}

// Valid 报告此许可是否仍由健康的源控制实例持有。
func (p *ResumePermit) Valid() bool {
	return p != nil && p.phase.Load() != permitUnheld && p.source.Live()
}

// Matches 核对当前许可是否属于同一个活跃源和交接意图。
func (p *ResumePermit) Matches(source *ChatSession, intent HandoffIntent) bool {
	return p != nil && p.source == source && p.intent == intent && p.Valid()
}

// AcceptHandoff 只在宿主接受候选的临界区内调用，与关闭竞争唯一退役原因。
func (p *ResumePermit) AcceptHandoff() bool {
	if !p.Valid() {
		return false
	}
	var reason string
	switch p.intent {
	case HandoffFresh:
		reason = "clear"
	case HandoffBranch:
		reason = "branch"
	case HandoffResume:
		reason = "resume"
	default:
		return false
	}
	if !p.phase.CompareAndSwap(permitReady, permitAccepting) && !p.phase.CompareAndSwap(permitGenerated, permitAccepting) {
		return false
	}
	if !p.source.runtime.retireHooks(reason) {
		p.phase.CompareAndSwap(permitAccepting, permitFailed)
		return false
	}
	// 接管已不可撤销。源会话仍由原宿主关闭，但不能再为旧挂载建立观察。
	close(p.accepted)
	return true
}

// Release 在交接未被接受时，等待 owner 确认释放此许可。
func (p *ResumePermit) Release(ctx context.Context) error {
	if p == nil || p.source == nil || signalClosed(p.accepted) {
		return nil
	}
	if p.phase.Load() != permitUnheld {
		if err := p.source.loop.requestResume(ctx, p, true); err != nil {
			return err
		}
	}
	p.source.clearResumeAdmission(p)
	return nil
}

// Live 报告交互控制实例已启动且未进入终态，供宿主核对候选生命周期。
func (session *ChatSession) Live() bool {
	session.mu.Lock()
	live := session.runningLocked() && session.interactive
	session.mu.Unlock()
	return live && !session.runtime.executionUnavailable()
}

// ReserveHandoff 在处理输入或接纳指定交接之间确定唯一顺序。
func (session *ChatSession) ReserveHandoff(ctx context.Context, intent HandoffIntent) (*ResumePermit, error) {
	if ctx == nil {
		return nil, fault.New(fault.CodeInvalidInput, "handoff context is required")
	}
	if intent != HandoffResume && intent != HandoffBranch && intent != HandoffFresh {
		return nil, fault.New(fault.CodeInvalidInput, "handoff intent is invalid")
	}
	return session.reserveIdle(ctx, intent)
}

func (session *ChatSession) reserveIdle(ctx context.Context, intent HandoffIntent) (*ResumePermit, error) {
	if err := ctx.Err(); err != nil {
		return nil, fault.Wrap(fault.CodeUserCancelled, "session handoff admission was cancelled", err)
	}
	permit := &ResumePermit{source: session, intent: intent}
	if intent != hookAdministration && intent != mcpAdministration && intent != mcpRetirement {
		permit.accepted = make(chan struct{})
	}
	session.mu.Lock()
	if !session.runningLocked() || !session.interactive {
		session.mu.Unlock()
		return nil, fault.New(fault.CodeTurnFailed, "interactive session is not running")
	}
	if session.resumePermit != nil || session.appendAdmissions != 0 || session.workModePending {
		session.mu.Unlock()
		return nil, fault.New(fault.CodeSessionBusy, "session is not idle for handoff")
	}
	session.resumePermit = permit
	loop := session.loop
	session.mu.Unlock()
	if err := loop.requestResume(ctx, permit, false); err != nil {
		session.clearResumeAdmission(permit)
		return nil, err
	}
	return permit, nil
}

func (session *ChatSession) beginAppend() error {
	session.mu.Lock()
	defer session.mu.Unlock()
	if !session.runningLocked() || !session.interactive {
		return fault.New(fault.CodeTurnFailed, "interactive session is not running")
	}
	if session.resumePermit != nil {
		return fault.New(fault.CodeSessionBusy, "session is reserved for handoff")
	}
	if session.workModePending {
		return fault.New(fault.CodeSessionBusy, "work mode change is pending")
	}
	session.appendAdmissions++
	return nil
}

func (session *ChatSession) finishAppend() {
	session.mu.Lock()
	session.appendAdmissions--
	session.mu.Unlock()
}

func (session *ChatSession) clearResumeAdmission(permit *ResumePermit) {
	session.mu.Lock()
	if session.resumePermit == permit {
		session.resumePermit = nil
	}
	session.mu.Unlock()
}

type resumeRequest struct {
	permit    *ResumePermit
	release   bool
	cancelled <-chan struct{}
	result    chan error
}

func (loop *AgentLoop) requestResume(ctx context.Context, permit *ResumePermit, release bool) error {
	if ctx == nil {
		return fault.New(fault.CodeInvalidInput, "handoff context is required")
	}
	if err := ctx.Err(); err != nil {
		return fault.Wrap(fault.CodeUserCancelled, "session handoff admission was cancelled", err)
	}
	request := resumeRequest{permit: permit, release: release, cancelled: ctx.Done(), result: make(chan error, 1)}
	select {
	case loop.resume <- request:
		// owner 必须返回确定结果，即使调用方已取消等待。
		return <-request.result
	case <-ctx.Done():
		return fault.Wrap(fault.CodeUserCancelled, "session handoff admission was cancelled", ctx.Err())
	case <-loop.done:
		if release {
			return nil
		}
		return fault.New(fault.CodeTurnFailed, "interactive session is not running")
	}
}

func (state *agentLoopRunState) handleResume(request resumeRequest) error {
	if request.release {
		if state.resumePermit == request.permit {
			p := state.resumePermit
			phase := p.phase.Load()
			if phase == permitGenerating || phase == permitAccepting || !p.phase.CompareAndSwap(phase, permitUnheld) {
				return fault.New(fault.CodeSessionBusy, "handoff is still active")
			}
			state.resumePermit = nil
		}
		return nil
	}
	if state.mode != loopModeAccepting || state.loop.runtime.executionUnavailable() {
		return fault.New(fault.CodeTurnFailed, "interactive session is not available")
	}
	if state.loop.runtime.agents.busy() {
		return fault.New(fault.CodeSessionBusy, "wait for the background agent or stop it in Ctrl+O")
	}
	if state.loop.runtime.commands.busy() {
		return fault.New(fault.CodeSessionBusy, "wait for the background command or stop it in /ps")
	}
	if state.resumePermit != nil || state.active != nil || state.compaction != nil || len(state.queue) != 0 {
		return fault.New(fault.CodeSessionBusy, "session is not idle for handoff")
	}
	cancelled := func() bool {
		return signalClosed(request.cancelled) || state.hostClosed(state.loop.interactiveStopped)
	}
	if request.permit.intent == mcpAdministration && state.selectedProfile.WorkMode() != domain.WorkModeDefault {
		return fault.New(fault.CodeSessionBusy, "MCP changes are disabled in Plan mode")
	}
	if request.permit.intent == hookAdministration || request.permit.intent == mcpAdministration || request.permit.intent == mcpRetirement {
		if state.noticeDone != nil || state.loop.runtime.hookWorkBusy() {
			return fault.New(fault.CodeSessionBusy, "hook work is still active")
		}
	} else if !cancelled() {
		state.closeNotice()
		// 纯观察不写结束记录，已排空的队列仍可能有未确认的进程清理。
		r := state.loop.runtime
		if err := r.quiesceHookWork(); err != nil || r.hooks.cleanupUncertain.Load() {
			r.blockExecution()
			state.mode = loopModeClosing
			state.runErr = fault.Wrap(fault.CodeSessionWrite, "session handoff cleanup is uncertain", err)
			return state.runErr
		}
	}
	// 接收点只检查完成信号并安装许可。未获接收的请求不会留下许可。
	if cancelled() {
		return fault.Wrap(fault.CodeUserCancelled, "session handoff admission was cancelled", context.Canceled)
	}
	state.resumePermit = request.permit
	state.resumePermit.phase.Store(permitReady)
	return nil
}

func (state *agentLoopRunState) clearResumePermit() {
	if state.compaction != nil && state.compaction.fork != nil {
		return
	}
	if state.resumePermit != nil {
		state.resumePermit.phase.Store(permitUnheld)
		state.resumePermit = nil
	}
}

func allowsCommandDuringResume(kind protocol.CommandKind) bool {
	switch kind {
	case protocol.CommandQueryCache, protocol.CommandQueryContext, protocol.CommandQueryEffort, protocol.CommandQueryTasks,
		protocol.CommandQueryStatus, protocol.CommandWatchStatus, protocol.CommandWatchBackgroundAgent, protocol.CommandWatchCommands, protocol.CommandShutdown:
		return true
	default:
		return false
	}
}

func signalClosed(signal <-chan struct{}) bool {
	select {
	case <-signal:
		return true
	default:
		return false
	}
}
