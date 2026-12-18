package runtime

import (
	"context"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
)

// prepareAutomaticSample 在唯一 turn worker 内冻结候选并最多尝试一次摘要。
func (op *operation) prepareAutomaticSample(ctx context.Context, turn domain.TurnID, index uint32, inputs []domain.UserInput, emit Emitter) error {
	runtime := op.session
	if _, enabled := runtime.autoCompactionPolicy.Threshold(); !enabled {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runtime.autoCompactionFailures >= 3 {
		return nil
	}
	view, footprint, err := runtime.conversation.ProjectContextWindow()
	if err != nil {
		return err
	}
	revision := view.Revision()
	if runtime.autoCompactionFailures > 0 && runtime.autoCompactionFailedRevision == revision {
		return nil
	}
	var next provider.SessionStartContinuation
	if len(inputs) > 0 {
		association, err := inputAssociation(turn, index, inputs)
		if err != nil {
			return nil
		}
		if !runtime.inputEncodingFits(association, inputs) {
			return nil
		}
		preparer := runtime.providerOperations.userInputs
		prepared, err := preparer.PrepareUserInputs(association, inputs)
		if err != nil {
			return nil
		}
		candidate, candidateFootprint, previewErr := prepared.Preview()
		if err := prepared.Discard(); err != nil {
			runtime.poisoned.Store(true)
			return fault.New(fault.CodeStreamProtocol, "discard input candidate failed")
		}
		if previewErr != nil {
			return previewErr
		}
		next, err = provider.NewSessionStartInputContinuation(association, inputs)
		if err != nil {
			return err
		}
		view, footprint = candidate, candidateFootprint
	}
	return op.prepareAutomaticWindow(ctx, turn, index, view, footprint, revision, next, emit)
}

// prepareAutomaticWindow 只接收已丢弃 prepared 的候选投影；摘要仍读取旧提交窗口。
func (op *operation) prepareAutomaticWindow(ctx context.Context, turn domain.TurnID, index uint32, view domain.ActiveContextView, footprint domain.NativeHistoryFootprint, revision uint64, next provider.SessionStartContinuation, emit Emitter) error {
	runtime := op.session
	if _, enabled := runtime.autoCompactionPolicy.Threshold(); !enabled {
		return nil
	}
	if runtime.autoCompactionFailures >= 3 || (runtime.autoCompactionFailures > 0 && runtime.autoCompactionFailedRevision == revision) {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	plan, err := runtime.planWindowFor(op.profile, view, footprint)
	if err != nil {
		return err
	}
	decision, err := runtime.autoCompactionPolicy.Decide(plan.TotalEstimate(), false)
	if err != nil {
		return err
	}
	if decision != contextplan.AutoCompactionEligible {
		return nil
	}
	admission, code := runtime.preflightCompactionFor(op.profile, "")
	if code == protocol.ControlErrorNothingToCompact {
		return nil
	}
	if code != "" {
		if code != protocol.ControlErrorCompactionBudgetExceeded && code != protocol.ControlErrorCompactionBudgetUnknown {
			return fault.New(fault.CodeStreamProtocol, "automatic compaction preflight failed")
		}
		runtime.recordAutoCompactionFailure(revision)
		return nil
	}
	id, err := domain.GenerateCompactionID()
	if err != nil {
		return err
	}
	scope, err := domain.NewAutoCompactionScope(turn, index)
	if err != nil {
		return err
	}
	scopedInput, err := admission.preview.Input().WithScope(scope)
	if err != nil {
		return err
	}
	admission.preview, err = provider.NewCompactionPreview(admission.preview.Source(), scopedInput, admission.preview.Estimate())
	if err != nil {
		return err
	}
	admission.next = next
	failedDurable := false
	observed := func(event protocol.Event) {
		if event.Kind == protocol.EventCompactionFailed {
			payload, err := protocol.DecodeCompactionFailed(event)
			failedDurable = err == nil && payload.Durable && payload.Code != protocol.CompactionFailureSession
		}
		emit(event)
	}
	committed, operationErr := op.runCompactionOwned(ctx, id, admission, scope, observed)
	if committed {
		if operationErr != nil {
			return operationErr
		}
		return ctx.Err()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runtime.poisoned.Load() || runtime.journal.Poisoned() || !failedDurable {
		return operationErr
	}
	// 可恢复失败后仍由普通请求的预算与编码预检决定是否继续。
	return nil
}

func (runtime *Runtime) recordAutoCompactionFailure(revision uint64) {
	runtime.autoCompactionFailedRevision = revision
	if runtime.autoCompactionFailures < 3 {
		runtime.autoCompactionFailures++
	}
}
