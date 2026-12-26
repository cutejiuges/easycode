package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
)

// ForkSummaryRequest 绑定已确认的选择。目标资料仅供准入，不传给源请求或检查。
type ForkSummaryRequest struct {
	PreparationID uint64
	HostDone      <-chan struct{}
	Tip           session.TransferTip
	Source        provider.CompactionSource
	TargetFamily  domain.ProviderFamily
	TargetService domain.ServiceID
	TargetModel   string
	TargetProfile string
}

// ForkSummaryPhase 是本次交接私有的前台进度。
type ForkSummaryPhase uint8

const (
	ForkSummaryChecking ForkSummaryPhase = iota + 1
	ForkSummaryGenerating
)

// ForkSummaryResult 只在源端收口后交给发起者，正文不能作为普通压缩结果安装。
type ForkSummaryResult struct {
	Summary  domain.ContextSummary
	Observed bool
	Code     protocol.CompactionFailureCode
	Err      error
}

// ForkSummaryRun 只属于本次许可。进度和唯一结果均不阻塞控制循环退出。
type ForkSummaryRun struct {
	ID       domain.CompactionID
	Progress <-chan ForkSummaryPhase
	Done     <-chan ForkSummaryResult
}

// forkSummaryAdmission 仅通过无缓冲通道交付，请求自身不进入长期状态。
type forkSummaryAdmission struct {
	permit  *ResumePermit
	request ForkSummaryRequest
	caller  context.Context
	reply   chan forkSummaryReply
}

type forkSummaryReply struct {
	run *ForkSummaryRun
	err error
}

// StartForkSummary 单独提交已获同意的生成。取消 ctx 只影响本次操作，收口以 Done 为准。
func (p *ResumePermit) StartForkSummary(ctx context.Context, request ForkSummaryRequest) (*ForkSummaryRun, error) {
	if ctx == nil || p == nil || p.intent != HandoffBranch || !p.Valid() {
		return nil, fault.New(fault.CodeInvalidInput, "current branch permit is required")
	}
	if ctx.Err() != nil {
		return nil, fault.New(fault.CodeUserCancelled, "branch summary admission cancelled")
	}
	call := forkSummaryAdmission{p, request, ctx, make(chan forkSummaryReply, 1)}
	loop := p.source.loop
	select {
	case loop.forkSummaries <- call:
		reply := <-call.reply
		return reply.run, reply.err
	case <-ctx.Done():
		return nil, fault.New(fault.CodeUserCancelled, "branch summary admission cancelled")
	case <-loop.done:
		return nil, fault.New(fault.CodeTurnFailed, "interactive session is closed")
	}
}

// forkSummaryWork 由前台 worker 写入结果。控制 owner 只在收到 finished 后读取。
type forkSummaryWork struct {
	cancelled <-chan struct{}
	hostDone  <-chan struct{}
	stop      context.CancelFunc
	progress  chan ForkSummaryPhase
	done      chan ForkSummaryResult
	result    ForkSummaryResult
}

// closing 区分用户放弃和宿主退出。后者还要禁止新的取消收尾观察。
func (work *forkSummaryWork) closing(cleanup context.Context) bool {
	return cleanup.Err() != nil || signalClosed(work.hostDone)
}

func (state *agentLoopRunState) startForkSummary(ctx context.Context, call forkSummaryAdmission) (*ForkSummaryRun, error) {
	r, p, selection := state.loop.runtime, call.permit, call.request
	if state.resumePermit != p || p.phase.Load() != permitReady || state.compaction != nil ||
		state.active != nil || len(state.queue) != 0 || state.mode != loopModeAccepting {
		return nil, fault.New(fault.CodeSessionBusy, "branch summary is not available")
	}
	if selection.PreparationID == 0 || !selection.TargetFamily.Valid() || selection.TargetFamily == state.selectedProfile.Family() ||
		!selection.TargetService.Valid() || selection.TargetProfile == "" || selection.TargetModel == "" ||
		selection.Tip.ThreadID() != r.threadID || !selection.Tip.ForkSummaryNeeded() || r.providerOperations.forkSummary == nil {
		return nil, fault.New(fault.CodeInvalidInput, "branch summary selection is invalid")
	}
	admission, _, code := r.preflightSummaryFor(state.selectedProfile, "")
	if code != "" {
		return nil, fault.New(fault.CodeInvalidInput, string(code))
	}
	if selection.Source != admission.preview.Source() || !selection.Tip.MatchesWindow(selection.Source) {
		return nil, fault.New(fault.CodeInvalidInput, "branch summary source changed")
	}
	id, err := domain.GenerateCompactionID()
	if err != nil {
		return nil, fault.New(fault.CodeTurnFailed, "cannot allocate branch summary identity")
	}
	// 有界接纳点之后由 owner 负责等待写入和清理。磁盘前缀复核留给 worker。
	if call.caller.Err() != nil || signalClosed(selection.HostDone) || state.hostClosed(state.loop.interactiveStopped) {
		return nil, fault.New(fault.CodeUserCancelled, "branch summary admission cancelled")
	}
	if !p.Valid() || !p.phase.CompareAndSwap(permitReady, permitGenerating) {
		return nil, fault.New(fault.CodeSessionBusy, "branch permit no longer available")
	}
	cleanup, stop := context.WithCancel(ctx)
	work := &forkSummaryWork{
		cancelled: call.caller.Done(), hostDone: selection.HostDone, stop: stop,
		progress: make(chan ForkSummaryPhase, 2), done: make(chan ForkSummaryResult, 1),
	}
	tip := selection.Tip
	worker := startLoopWorker(call.caller, r, admission.profile, func(ctx context.Context, op *operation) error {
		work.result = op.runForkSummary(ctx, cleanup, id, tip, admission, work)
		return work.result.Err
	})
	state.compaction = &activeLoopCompaction{fork: work, id: id, worker: worker, profile: admission.profile, selectionRevision: state.selectionRevision}
	state.status.dirty = true
	return &ForkSummaryRun{ID: id, Progress: work.progress, Done: work.done}, nil
}

func (state *agentLoopRunState) forkSummaryCancellation() <-chan struct{} {
	if c := state.compaction; c != nil && c.fork != nil && !c.worker.cancelRequested {
		return c.fork.cancelled
	}
	return nil
}

func (state *agentLoopRunState) finishForkSummary() {
	work := state.compaction.fork
	work.stop()
	state.compaction = nil
	state.status.dirty = true
	result := work.result
	if state.loop.runtime.executionUnavailable() {
		state.runErr = fault.New(fault.CodeSessionWrite, "session cannot continue after branch summary")
		state.mode = loopModeClosing
		state.discardQueue(protocol.ControlErrorSessionFailed)
	}
	if state.mode != loopModeAccepting || signalClosed(work.hostDone) || state.hostClosed(state.loop.interactiveStopped) {
		result.Summary = domain.ContextSummary{}
		if result.Err == nil {
			result.Err = fault.New(fault.CodeTurnFailed, "source session closed")
		}
	}
	if result.Err == nil {
		state.resumePermit.phase.Store(permitGenerated)
	} else {
		state.resumePermit.phase.Store(permitFailed)
	}
	close(work.progress)
	work.done <- result
	close(work.done)
}
