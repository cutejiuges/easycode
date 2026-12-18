package runtime

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

func (tg *toolTurnState) persistToolResult(ctx context.Context, turnID domain.TurnID, target *tool.InvocationResult) error {
	runtime := tg.session
	result, err := tg.freezeResult(*target)
	if err != nil {
		return err
	}
	*target = result
	if page, ok := result.ArtifactPage(); ok {
		d, exists := runtime.artifactReferences.Lookup(page.ID())
		if !exists || d.ThreadID() != runtime.threadID || uint64(d.SavedBytes()) != page.SavedBytes() || d.Complete() != page.SourceComplete() {
			runtime.poisoned.Store(true)
			return fault.New(fault.CodeStreamProtocol, "artifact page has no matching committed reference")
		}
	}
	if runtime.artifactReferences != nil && runtime.artifactReferences.ValidatePending(result) != nil {
		runtime.poisoned.Store(true)
		return fault.New(fault.CodeStreamProtocol, "invalid artifact references")
	}
	for _, d := range result.ArtifactDescriptors() {
		if d.ThreadID() != runtime.threadID || runtime.artifactReferences == nil {
			runtime.poisoned.Store(true)
			return fault.New(fault.CodeStreamProtocol, "artifact thread mismatch")
		}
	}
	draft, err := session.NewToolCallResultDraft(turnID, result)
	if err != nil {
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeStreamProtocol, "tool result is invalid", err)
	}
	writeContext := context.WithoutCancel(ctx)
	if result.Capability() == tool.CapabilityTaskProgress && result.Status() == tool.ResultSuccess {
		writeContext = ctx
	}
	records, appendErr := runtime.journal.AppendBatch(writeContext, []session.RecordDraft{draft})
	if appendErr != nil {
		if result.Capability() == tool.CapabilityTaskProgress && result.Status() == tool.ResultSuccess && (errors.Is(appendErr, context.Canceled) || errors.Is(appendErr, context.DeadlineExceeded)) && !runtime.journal.Poisoned() {
			call := tg.toolCalls[result.InvocationID()]
			if call == nil {
				return fault.New(fault.CodeStreamProtocol, "task result has no source")
			}
			*target = tool.NewInvocationErrorResult(call.original, tool.ResultCancelled, "cancelled", "Task update cancelled before commit")
			return tg.persistToolResult(context.WithoutCancel(ctx), turnID, target)
		}
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeSessionWrite, "persist tool result failed", appendErr)
	}
	if len(records) != 1 || records[0].Sequence == 0 {
		runtime.poisoned.Store(true)
		return fault.New(fault.CodeSessionWrite, "tool result has no unique durable sequence")
	}
	if runtime.artifactReferences != nil {
		if err := runtime.artifactReferences.AuthorizeCommitted(result); err != nil {
			runtime.poisoned.Store(true)
			return fault.New(fault.CodeSessionWrite, "artifact authorization failed")
		}
	}
	if err := tg.commitResultBudget(result, resultRecordSequence(records)); err != nil {
		runtime.poisoned.Store(true)
		return err
	}
	return tg.notifyToolResult(turnID, result, resultRecordSequence(records))
}

func (tg *toolTurnState) commitToolOutputs(ctx context.Context, turnID domain.TurnID, results []tool.InvocationResult) error {
	runtime := tg.session
	preparer := runtime.providerOperations.toolOutputs
	outputs := make([]tool.ModelOutput, len(results))
	for i, result := range results {
		evidence, evidenceErr := tg.resultEvidence(result)
		if evidenceErr != nil {
			return evidenceErr
		}
		call := tg.toolCalls[result.InvocationID()]
		var output tool.ModelOutput
		var err error
		if post := call.post; post != nil {
			if post.terminal == nil {
				return fault.New(fault.CodeStreamProtocol, "post hooks are incomplete")
			}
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
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeStreamProtocol, "prepare provider tool outputs failed", err)
	}
	envelope, err := prepared.Envelope()
	if err != nil {
		_ = prepared.Discard()
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeStreamProtocol, "provider tool outputs are invalid", err)
	}
	draft, err := session.NewProviderNativeCommitDraft(turnID, session.NativeCommitPayload{
		Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(),
	})
	if err != nil {
		_ = prepared.Discard()
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeStreamProtocol, "provider tool outputs are invalid", err)
	}
	records, err := runtime.journal.AppendBatch(context.WithoutCancel(ctx), []session.RecordDraft{draft})
	if err != nil {
		_ = prepared.Discard()
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeSessionWrite, "persist provider tool outputs failed", err)
	}
	if err := prepared.Finalize(); err != nil {
		runtime.poisoned.Store(true)
		return fault.Wrap(fault.CodeStreamProtocol, "finalize provider tool outputs failed", err)
	}
	if runtime.toolHistory != nil {
		if err := runtime.toolHistory.NativeCommitted(records[0].Sequence, nil); err != nil {
			runtime.poisoned.Store(true)
			return err
		}
	}
	runtime.emitTranscriptCommit(tg.emit, turnID, records[0].Sequence)
	if !runtime.poisoned.Load() {
		runtime.readObservations.activate()
	} else {
		runtime.readObservations.clear()
	}
	return nil
}
