package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (tg *toolGroup) persistToolResult(ctx context.Context, turnID domain.TurnID, target *tool.InvocationResult) error {
	result, err := tg.freezeResult(*target)
	if err != nil {
		return err
	}
	*target = result
	return tg.appendFrozenResult(ctx, turnID, target)
}

// appendFrozenResult 只提交已冻结的结果。仅 Task 成功候选允许在接收前改为取消事实。
func (tg *toolGroup) appendFrozenResult(ctx context.Context, turnID domain.TurnID, target *tool.InvocationResult) error {
	runtime := tg.session
	result := *target
	if page, ok := result.ArtifactPage(); ok {
		d, exists := runtime.artifactReferences.Lookup(page.ID())
		if !exists || d.ThreadID() != runtime.threadID || uint64(d.SavedBytes()) != page.SavedBytes() || d.Complete() != page.SourceComplete() {
			runtime.blockExecution()
			return fault.New(fault.CodeStreamProtocol, "artifact page has no matching committed reference")
		}
	}
	if err := runtime.validateResultArtifacts(result); err != nil {
		return err
	}
	for {
		draft, err := session.NewToolCallResultDraft(turnID, result)
		if err != nil {
			runtime.blockExecution()
			return fault.Wrap(fault.CodeStreamProtocol, "tool result is invalid", err)
		}
		writeCtx := context.WithoutCancel(ctx)
		cancellable := result.Capability() == tool.CapabilityTaskProgress && result.Status() == tool.ResultSuccess
		// 在线委派已屏蔽普通取消，仍须保留同批致命中断直至 writer 接收。
		if cancellable || result.Capability() == tool.CapabilityAgent {
			writeCtx = ctx
		}
		records, err := runtime.journal.AppendBatch(writeCtx, []session.RecordDraft{draft})
		if err == nil {
			if len(records) != 1 {
				runtime.blockExecution()
				return fault.New(fault.CodeSessionWrite, "tool result has no unique durable sequence")
			}
			return tg.installResult(turnID, result, records[0].Sequence)
		}
		if !cancellable || runtime.executionUnavailable() || (!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)) {
			runtime.blockExecution()
			return fault.Wrap(fault.CodeSessionWrite, "persist tool result failed", err)
		}
		// writer 确认未接收，原票据仍有效。取消事实不会再次进入此分支。
		call := tg.toolCalls[result.InvocationID()]
		cancelled := tool.NewInvocationErrorResult(call.original, tool.ResultCancelled, "cancelled", "Task update cancelled before commit")
		result, err = tg.freezeResult(cancelled)
		if err != nil {
			return err
		}
		*target = result
	}
}

func (tg *toolGroup) commitToolOutputs(ctx context.Context, turnID domain.TurnID) (failure error) {
	runtime := tg.session
	if tg.phase != groupExecuting || !tg.complete() {
		return fault.New(fault.CodeStreamProtocol, "tool group is incomplete or already submitted")
	}
	tg.phase = groupSubmitting
	defer func() {
		if failure != nil {
			tg.phase = groupIncomplete
			runtime.blockExecution()
		}
	}()
	preparer := runtime.providerOperations.toolOutputs
	outputs := make([]tool.ModelOutput, len(tg.ordered))
	var previous uint64
	for i, call := range tg.ordered {
		if call.origin.TurnID != turnID || int(call.origin.CallIndex) != i || call.resultSequence <= previous || tg.toolCalls[call.original.InvocationID()] != call {
			return fault.New(fault.CodeStreamProtocol, "tool result order mismatch")
		}
		previous = call.resultSequence
		result, evidence, err := call.cachedResult()
		if err != nil {
			return err
		}
		var output tool.ModelOutput
		if post := call.post; post != nil {
			previous = max(previous, post.detailSequence)
			var selection tool.PostHookSelection
			selection, err = tool.NewPostHookSelection(post.plan, call.admission, result)
			if err == nil {
				output, err = tool.NewPostModelOutput(result, evidence, selection, postFeedback(post))
			}
		} else {
			output, err = tool.NewModelOutput(result, evidence)
		}
		if err != nil {
			return err
		}
		outputs[i] = output
	}
	prepared, err := preparer.PrepareToolOutputs(outputs)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "prepare provider tool outputs failed", err)
	}
	// 原生提交确认之前由当前调用释放候选。确认后只能安装一次。
	defer func() {
		if prepared != nil {
			_ = prepared.Discard()
		}
	}()
	envelope, err := prepared.Envelope()
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "provider tool outputs are invalid", err)
	}
	draft, err := session.NewProviderNativeCommitDraft(turnID, session.NativeCommitPayload{
		Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(),
	})
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "provider tool outputs are invalid", err)
	}
	records, err := runtime.journal.AppendBatch(context.WithoutCancel(ctx), []session.RecordDraft{draft})
	if err != nil {
		return fault.Wrap(fault.CodeSessionWrite, "persist provider tool outputs failed", err)
	}
	if !receiptsAfter(records, 1, previous) {
		return fault.New(fault.CodeSessionWrite, "tool outputs have no durable sequence")
	}
	err = prepared.Finalize()
	prepared = nil
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "finalize provider tool outputs failed", err)
	}
	if runtime.toolHistory != nil {
		if err := runtime.toolHistory.NativeCommitted(records[0].Sequence, nil); err != nil {
			return err
		}
	}
	runtime.emitTranscriptCommit(tg.emit, turnID, records[0].Sequence)
	tg.phase = groupPaired
	if !tg.recovery && !runtime.executionUnavailable() {
		tg.activate()
	} else {
		runtime.readObservations.clear()
	}
	return nil
}

func (runtime *Runtime) validateResultArtifacts(result tool.InvocationResult) error {
	if runtime.artifactReferences != nil && runtime.artifactReferences.ValidatePending(result) != nil {
		runtime.blockExecution()
		return fault.New(fault.CodeStreamProtocol, "invalid artifact references")
	}
	for _, d := range result.ArtifactDescriptors() {
		if d.ThreadID() != runtime.threadID || runtime.artifactReferences == nil {
			runtime.blockExecution()
			return fault.New(fault.CodeStreamProtocol, "artifact thread mismatch")
		}
	}
	return nil
}
