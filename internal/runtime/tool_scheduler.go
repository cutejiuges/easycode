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

// scheduleToolCalls 以只读批次和独占屏障调度同一 sample，按调用顺序提交结果。
func (tg *toolTurnState) scheduleToolCalls(ctx context.Context, turnID domain.TurnID, invocations []tool.Invocation) ([]tool.InvocationResult, error) {
	runtime := tg.session
	runtime.readObservations.beginGroup()
	results := make([]tool.InvocationResult, len(invocations))
	for index := 0; index < len(invocations); {
		invocation := invocations[index]
		if invocation.Capability().Exclusive() {
			result, aborted, err := tg.executeExclusiveCall(ctx, tg.emit, turnID, invocation)
			results[index] = result
			if err == nil && !aborted {
				index++
				continue
			}

			code, message := "cancelled", "Tool cancelled"
			if err == nil {
				code, message = "user_aborted", "Tool cancelled: user aborted tool approval"
				err = fault.Wrap(fault.CodeUserCancelled, "turn was aborted", context.Canceled)
			}
			call := tg.toolCalls[invocation.InvocationID()]
			// 前序尚未持久收口时，保留可恢复的前缀及触发失败的原始错误。
			if _, confirmed := err.(confirmedToolUncertainty); runtime.poisoned.Load() && !confirmed {
				return nil, err
			}
			if result.Validate() != nil || call == nil || !call.hasResult || (call.post != nil && call.post.terminal == nil) || runtime.journal.Poisoned() {
				return nil, err
			}
			for next := index + 1; next < len(invocations); next++ {
				results[next] = tool.NewInvocationErrorResult(invocations[next], tool.ResultCancelled, code, message)
				if persistErr := tg.persistToolResult(context.WithoutCancel(ctx), turnID, &results[next]); persistErr != nil {
					return nil, errors.Join(err, persistErr)
				}
			}
			return results, err
		}
		end := index + 1
		for end < len(invocations) && !invocations[end].Capability().Exclusive() {
			end++
		}
		batch, err := tg.executeReadBatch(ctx, turnID, invocations[index:end])
		if err != nil {
			return nil, err
		}
		copy(results[index:end], batch)
		index = end
	}
	return results, nil
}

func (tg *toolTurnState) executeToolCalls(ctx context.Context, turnID domain.TurnID, invocations []tool.Invocation) ([]tool.InvocationResult, error) {
	runtime := tg.session
	if err := tg.resultBudget.BeginSample(len(invocations)); err != nil {
		return nil, err
	}
	for _, invocation := range invocations {
		event, err := protocol.NewToolReady(activityForInvocation(invocation))
		if err != nil {
			return nil, err
		}
		tg.emit(runtime.decorate(event, turnID))
	}
	return tg.scheduleToolCalls(ctx, turnID, invocations)
}
