package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// confirmedToolUncertainty 只在目标结果及相应检查事实已提交和安装后返回。
// 直接返回该类型才允许继续记账，合并了其他提交错误的失败不再具备此资格。
type confirmedToolUncertainty struct{ cause *fault.Error }

func (e confirmedToolUncertainty) Error() string { return e.cause.Error() }
func (e confirmedToolUncertainty) Unwrap() error { return e.cause }

// groupPhase 描述当前组的唯一推进位置。输出提交一旦开始，任何失败均交由重开处理。
type groupPhase uint8

const (
	groupReady groupPhase = iota
	groupExecuting
	groupSubmitting
	groupPaired
	groupPairedUncertain
	groupIncomplete
)

func (tg *toolGroup) run(ctx context.Context, turn domain.TurnID) (groupPhase, error) {
	err := tg.executeToolCalls(ctx, turn)
	failure, uncertain := err.(confirmedToolUncertainty)
	if err != nil && (!tg.complete() || tg.session.journal.Poisoned() || tg.session.poisoned.Load() && !uncertain) {
		return groupIncomplete, err
	}
	if commitErr := tg.commitToolOutputs(ctx, turn); commitErr != nil {
		return groupIncomplete, commitErr
	}
	if uncertain {
		return groupPairedUncertain, failure.cause
	}
	return groupPaired, err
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

func (tg *toolGroup) executeToolCalls(ctx context.Context, turnID domain.TurnID) error {
	if tg.phase != groupReady || tg.recovery || len(tg.ordered) == 0 || tg.ordered[0].origin.TurnID != turnID {
		return fault.New(fault.CodeStreamProtocol, "invalid tool group dispatch")
	}
	tg.phase = groupExecuting
	if err := tg.resultBudget.BeginSample(len(tg.ordered)); err != nil {
		return err
	}
	for _, call := range tg.ordered {
		event, err := protocol.NewToolReady(activityForInvocation(call.original))
		if err != nil {
			return err
		}
		tg.emit(tg.session.decorate(event, turnID))
	}
	return tg.scheduleToolCalls(ctx, turnID)
}

// scheduleToolCalls 只跨连续只读区间并发，独占位置完成收尾后才能开始下一个区间。
func (tg *toolGroup) scheduleToolCalls(ctx context.Context, turnID domain.TurnID) error {
	runtime := tg.session
	for index := 0; index < len(tg.ordered); {
		call := tg.ordered[index]
		if !call.original.Capability().Exclusive() {
			end := index + 1
			for end < len(tg.ordered) && !tg.ordered[end].original.Capability().Exclusive() {
				end++
			}
			if err := tg.executeReadBatch(ctx, turnID, tg.ordered[index:end]); err != nil {
				return err
			}
			index = end
			continue
		}
		_, aborted, err := tg.executeExclusiveCall(ctx, tg.emit, turnID, call.original)
		if err == nil && !aborted {
			index++
			continue
		}
		code, message := "cancelled", "Tool cancelled"
		if err == nil {
			code, message = "user_aborted", "Tool cancelled: user aborted tool approval"
			err = fault.Wrap(fault.CodeUserCancelled, "turn was aborted", context.Canceled)
		}
		// 仅已安装且收尾成功的不确定结果可以在禁止新副作用后继续记账。
		_, confirmed := err.(confirmedToolUncertainty)
		if !call.complete() || runtime.journal.Poisoned() || runtime.poisoned.Load() && !confirmed {
			return err
		}
		for _, next := range tg.ordered[index+1:] {
			result := tool.NewInvocationErrorResult(next.original, tool.ResultCancelled, code, message)
			if persistErr := tg.persistToolResult(context.WithoutCancel(ctx), turnID, &result); persistErr != nil {
				return errors.Join(err, persistErr)
			}
		}
		return err
	}
	return nil
}

// cancelledDispatch 保留当前操作的值，派发前即取消，不允许再启动任何外部效果。
func cancelledDispatch(ctx context.Context) context.Context {
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	return cancelled
}
