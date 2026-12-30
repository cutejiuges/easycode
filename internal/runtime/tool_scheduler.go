package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// confirmedToolUncertainty 只标识本次直接返回的来源。额外错误会终止收尾。
type confirmedToolUncertainty struct {
	id    tool.InvocationID
	cause *fault.Error
}

func (e confirmedToolUncertainty) Error() string { return e.cause.Error() }
func (e confirmedToolUncertainty) Unwrap() error { return e.cause }

// groupPhase 只限制组内推进，不能据此判断回合能否补写终态。
type groupPhase uint8

const (
	groupReady groupPhase = iota
	groupExecuting
	groupSubmitting
	groupPaired
	groupIncomplete
)

type toolTurnAction uint8

const (
	keepToolPrefix toolTurnAction = iota
	sealUncertainTurn
	failPairedTurn
	continuePairedTurn
)

type toolTurnDecision struct {
	action toolTurnAction
	cause  error
}

// toolSettlement 只在调度成功时交付。cause 表示配对后仍须报告的首要失败。
type toolSettlement struct {
	cause     error
	uncertain bool
}

func (s toolSettlement) canRecord(r *Runtime) bool {
	return !r.journal.Poisoned() && !r.commands.uncertain.Load() && (s.uncertain || !r.executionBlocked.Load())
}

// preservePrefix 终止尚在执行的组，已经确认配对的组保持原位。
func (tg *toolGroup) preservePrefix(cause error) toolTurnDecision {
	if tg.phase == groupExecuting {
		tg.phase = groupIncomplete
	}
	tg.session.blockExecution()
	return toolTurnDecision{keepToolPrefix, cause}
}

func (tg *toolGroup) run(ctx context.Context, turn domain.TurnID) toolTurnDecision {
	settled, err := tg.executeToolCalls(ctx, turn)
	if err != nil {
		return tg.preservePrefix(err)
	}
	if !settled.canRecord(tg.session) {
		return tg.preservePrefix(settled.failure())
	}
	if err := tg.commitToolOutputs(ctx, turn); err != nil {
		return tg.preservePrefix(err)
	}
	if last := tg.ordered[len(tg.ordered)-1]; last.result.Status() == tool.ResultBackgrounded {
		if last.result.Capability() == tool.CapabilityAgent {
			if err := tg.session.agents.pair(last.resultSequence); err != nil {
				return tg.preservePrefix(err)
			}
		} else {
			tg.session.commands.pair(last.resultSequence)
		}
	}
	if err := tg.session.collectCommand(ctx, false); err != nil {
		return tg.preservePrefix(err)
	}
	switch {
	case !settled.canRecord(tg.session):
		return tg.preservePrefix(settled.failure())
	case settled.uncertain:
		return toolTurnDecision{sealUncertainTurn, settled.cause}
	case tg.resultBudget.BodyExhausted():
		return toolTurnDecision{failPairedTurn, fault.New(fault.CodeToolResultBudgetExceeded, "tool result budget exhausted")}
	case settled.cause != nil:
		return toolTurnDecision{failPairedTurn, settled.cause}
	case ctx.Err() != nil:
		return toolTurnDecision{failPairedTurn, fault.Wrap(fault.CodeUserCancelled, "turn was cancelled", context.Canceled)}
	}
	if tg.turn != nil && tg.turn.canContinue() {
		if err := tg.session.collectAgent(ctx, false); err != nil {
			return tg.preservePrefix(err)
		}
	}
	return toolTurnDecision{action: continuePairedTurn}
}

func (s toolSettlement) failure() error {
	if s.cause != nil {
		return s.cause
	}
	return fault.New(fault.CodeSessionWrite, "tool execution cannot continue")
}

func (tg *toolGroup) complete() bool {
	for _, call := range tg.ordered {
		if !call.complete() {
			return false
		}
	}
	return len(tg.ordered) > 0
}

func (call *toolExecutionCall) complete() bool {
	return call.resultSequence != 0 && !call.running && call.ticket == nil && (call.post == nil || call.post.terminal != nil)
}

func (tg *toolGroup) executeToolCalls(ctx context.Context, turnID domain.TurnID) (toolSettlement, error) {
	if tg.phase != groupReady || tg.recovery || len(tg.ordered) == 0 || tg.ordered[0].origin.TurnID != turnID {
		return toolSettlement{}, fault.New(fault.CodeStreamProtocol, "invalid tool group dispatch")
	}
	tg.phase = groupExecuting
	if err := tg.resultBudget.BeginSample(len(tg.ordered)); err != nil {
		return toolSettlement{}, err
	}
	for _, call := range tg.ordered {
		event, err := protocol.NewToolReady(activityForInvocation(call.original))
		if err != nil {
			return toolSettlement{}, err
		}
		tg.emit(tg.session.decorate(event, turnID))
	}
	return tg.scheduleToolCalls(ctx, turnID)
}

// scheduleToolCalls 只跨连续只读区间并发，独占位置完成收尾后才能开始下一个区间。
func (tg *toolGroup) scheduleToolCalls(ctx context.Context, turnID domain.TurnID) (toolSettlement, error) {
	for index := 0; index < len(tg.ordered); {
		call := tg.ordered[index]
		if err := tg.session.collectBackground(ctx, call.original.Capability().WaitsForWorkspace()); err != nil {
			return toolSettlement{}, err
		}
		if ctx.Err() != nil && tg.session.agents.busy() {
			for _, next := range tg.ordered[index:] {
				result := tool.NewInvocationErrorResult(next.original, tool.ResultCancelled, "cancelled", "Tool cancelled")
				if err := tg.persistToolResult(context.WithoutCancel(ctx), turnID, &result); err != nil {
					return toolSettlement{}, err
				}
			}
			return toolSettlement{cause: ctx.Err()}, nil
		}
		if !call.original.Capability().Exclusive() {
			end := index + 1
			for end < len(tg.ordered) && !tg.ordered[end].original.Capability().Exclusive() {
				end++
			}
			if err := tg.executeReadBatch(ctx, turnID, tg.ordered[index:end]); err != nil {
				return toolSettlement{}, err
			}
			index = end
			continue
		}
		end := index + 1
		var aborted bool
		var err error
		if call.original.Capability() == tool.CapabilityAgent {
			end, err = tg.executeAgents(ctx, turnID, index)
		} else {
			_, aborted, err = tg.executeExclusiveCall(ctx, tg.emit, turnID, call.original)
		}
		settled, stop := tg.settleExclusive(ctx, turnID, tg.ordered[end-1], err)
		if stop != nil {
			return toolSettlement{}, stop
		}
		if settled.cause == nil && !aborted {
			index = end
			continue
		}
		code, message := "cancelled", "Tool cancelled"
		if settled.cause == nil {
			code, message = "user_aborted", "Tool cancelled: user aborted tool approval"
			settled.cause = fault.Wrap(fault.CodeUserCancelled, "turn was aborted", context.Canceled)
		}
		for _, next := range tg.ordered[end:] {
			if !settled.canRecord(tg.session) {
				return toolSettlement{}, settled.failure()
			}
			result := tool.NewInvocationErrorResult(next.original, tool.ResultCancelled, code, message)
			if err := tg.persistToolResult(context.WithoutCancel(ctx), turnID, &result); err != nil {
				return toolSettlement{}, errors.Join(settled.cause, err)
			}
		}
		return settled, nil
	}
	return toolSettlement{}, nil
}

// settleExclusive 在执行已退出后只解释一次直接返回。普通错误没有越过封锁的权限。
func (tg *toolGroup) settleExclusive(ctx context.Context, turn domain.TurnID, call *toolExecutionCall, err error) (toolSettlement, error) {
	s := toolSettlement{cause: err}
	if confirmed, ok := err.(confirmedToolUncertainty); ok {
		if tg.session.journal.Poisoned() || confirmed.id != call.original.InvocationID() || call.resultSequence == 0 {
			return toolSettlement{}, err
		}
		// installResult 已核对输入证据。Pre 拒绝使用原调用的取消结果，没有执行准入。
		switch {
		case call.result.Status() == tool.ResultOutcomeUncertain:
			if err := tg.closeUnselectedPost(ctx, turn, call); err != nil {
				return toolSettlement{}, err
			}
		case call.pre != nil && call.pre.Decision != nil && call.pre.Decision.Status == domain.HookUncertain,
			call.post != nil && call.post.terminal != nil && call.post.terminal.Disposition == domain.PostHookUncertain:
		default:
			return toolSettlement{}, err
		}
		s = toolSettlement{cause: confirmed.cause, uncertain: true}
	}
	if !call.complete() || !s.canRecord(tg.session) {
		return toolSettlement{}, s.failure()
	}
	return s, nil
}

// closeUnselectedPost 此时基础结果已安装，反馈票据须在唯一跳过成功后才归还。
func (tg *toolGroup) closeUnselectedPost(ctx context.Context, turn domain.TurnID, call *toolExecutionCall) error {
	state := call.post
	if state == nil || state.terminal != nil {
		return nil
	}
	route, err := tool.SelectPostHookRoute(call.result, call.admission)
	if err != nil || route != domain.PostHookRouteNone || call.ticket == nil || state.history.Started != nil || len(state.finished) != 0 {
		return fault.New(fault.CodeStreamProtocol, "invalid uncertain post hook state")
	}
	state.route = route
	return tg.skipUnselectedPost(ctx, turn, call.result, state)
}

// cancelledDispatch 保留当前操作的值，派发前即取消，不允许再启动任何外部效果。
func cancelledDispatch(ctx context.Context) context.Context {
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	return cancelled
}
