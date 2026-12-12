package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/session"
)

// asyncSelection 只冻结本次采样点可用的前缀。收口前不会从内存移除候选正文。
type asyncSelection struct {
	change   *provider.PreparedAsyncContext
	items    []domain.AsyncHookItem
	drafts   []session.RecordDraft
	revision uint64
}

type previewAsync func(domain.AsyncHookContext) (*provider.PreparedAsyncContext, error)

// selectAsync 只缩短已选中的后缀，未选项留到下一次合法消费点。
// 有原始候选时预览沿用该候选的提交权；独立的工具后增量则必须先释放才能再次预览。
func (r *Runtime) selectAsync(ctx context.Context, turn domain.TurnID, index uint32, placement domain.AsyncPlacement, base []session.RecordDraft, preview previewAsync) (asyncSelection, error) {
	items := r.readyHookFeedback()
	if len(items) == 0 {
		return asyncSelection{}, nil
	}
	activation, err := r.hookActivation()
	if err != nil {
		return asyncSelection{}, err
	}
	if items[0].ActivationID != activation || preview == nil {
		return asyncSelection{}, domain.HookConfigInvalid
	}
	for len(items) > 0 {
		if err := ctx.Err(); err != nil {
			return asyncSelection{}, err
		}
		value, err := domain.NewAsyncHookContext(turn, index, placement, items)
		if err != nil {
			return asyncSelection{}, err
		}
		candidate, err := preview(value)
		if err == nil {
			selection, errCheck := r.checkAsyncCandidate(candidate, value.Delivery, base)
			if errCheck == nil {
				selection.items = items
				return selection, nil
			}
			if len(base) == 0 {
				if err := candidate.Discard(); err != nil {
					return asyncSelection{}, err
				}
			}
			err = errCheck
		}
		if !sessionStartBudgetRejection(err) {
			return asyncSelection{}, err
		}
		r.resolveHookFeedback(items[len(items)-1:], false)
		items = items[:len(items)-1]
	}
	return asyncSelection{}, nil
}

func (r *Runtime) checkAsyncCandidate(candidate *provider.PreparedAsyncContext, delivery domain.AsyncHookDelivery, base []session.RecordDraft) (asyncSelection, error) {
	view, footprint, err := candidate.Preview()
	if err != nil {
		return asyncSelection{}, err
	}
	sampling, _, err := r.planHistory(view, footprint)
	if err != nil {
		return asyncSelection{}, err
	}
	if err := candidate.CheckRequest(sampling); err != nil {
		return asyncSelection{}, err
	}
	envelope, err := candidate.Envelope()
	if err != nil {
		return asyncSelection{}, err
	}
	native, err := session.NewProviderNativeCommitDraft(delivery.TurnID, session.NativeCommitPayload{
		Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(), Async: &delivery,
	})
	if err != nil {
		return asyncSelection{}, err
	}
	drafts := make([]session.RecordDraft, 0, len(base)+1)
	if delivery.Placement == domain.AsyncContinuation {
		drafts = append(drafts, base...)
		drafts = append(drafts, native)
	} else {
		drafts = append(drafts, native)
		drafts = append(drafts, base...)
	}
	if err := session.ValidateDraftBatchSize(drafts); err != nil {
		return asyncSelection{}, err
	}
	return asyncSelection{change: candidate, drafts: drafts, revision: view.Revision()}, nil
}

// commitAsyncAfterTools 仅在工具输出已独立提交、没有真实追加时执行。
func (r *Runtime) commitAsyncAfterTools(ctx context.Context, turn domain.TurnID, index uint32) error {
	if err := r.drainHookWork(ctx); err != nil {
		return err
	}
	var preview previewAsync
	if preparer := r.providerOperations.async; preparer != nil {
		preview = preparer.PrepareAsyncContext
	}
	selection, err := r.selectAsync(ctx, turn, index, domain.AsyncAfterTools, nil, preview)
	if err != nil || selection.change == nil {
		return err
	}
	defer func() {
		if !selection.change.Finalized() {
			_ = selection.change.Discard()
		}
	}()
	return r.commitAsyncBatch(ctx, turn, selection, nil)
}

func (r *Runtime) commitAsyncContinuation(ctx context.Context, turn domain.TurnID, index uint32, sample *provider.PreparedSample, usage domain.SampleUsage) (bool, error) {
	if err := r.drainHookWork(ctx); err != nil {
		return false, err
	}
	if len(r.readyHookFeedback()) == 0 {
		return false, nil
	}
	envelope, err := sample.Envelope()
	if err != nil {
		return false, err
	}
	native, err := session.NewProviderNativeCommitDraft(turn, session.NativeCommitPayload{Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload()})
	if err != nil {
		return false, err
	}
	used, err := session.NewSampleUsageDraft(turn, usage)
	if err != nil {
		return false, err
	}
	selection, err := r.selectAsync(ctx, turn, index, domain.AsyncContinuation, []session.RecordDraft{native, used}, sample.PreviewAsync)
	if err != nil || selection.change == nil {
		return false, err
	}
	observation, err := r.sampleObservation(sample)
	if err != nil {
		return false, err
	}
	err = r.commitAsyncBatch(ctx, turn, selection, func(sequence uint64) error {
		if err := r.sampleDurable(sequence); err != nil {
			return err
		}
		r.commitSampleObservation(observation)
		return nil
	})
	return err == nil, err
}

// commitAsyncBatch 使用原 ctx 仲裁接纳。接纳后必须完整安装，即使此时收到取消。
func (r *Runtime) commitAsyncBatch(ctx context.Context, turn domain.TurnID, selection asyncSelection, sampleCommitted func(uint64) error) error {
	records, err := r.journal.AppendBatch(ctx, selection.drafts)
	if err != nil {
		if r.journal.Poisoned() {
			if sampleCommitted != nil {
				r.sampleWriteFailed()
			}
			r.poisoned.Store(true)
		}
		if ctx.Err() != nil && !r.poisoned.Load() {
			return ctx.Err()
		}
		return fault.Wrap(fault.CodeSessionWrite, "persist async context failed", err)
	}
	r.resolveHookFeedback(selection.items, true)
	if err := selection.change.Finalize(); err != nil || len(records) != len(selection.drafts) {
		r.poisoned.Store(true)
		return fault.New(fault.CodeStreamProtocol, "finalize async context failed")
	}
	if sampleCommitted != nil {
		if err := sampleCommitted(records[0].Sequence); err != nil {
			r.poisoned.Store(true)
			return err
		}
	}
	if r.nativeBatchHistory != nil {
		if err := r.nativeBatchHistory.NativeBatchCommitted(nativeSequences(records)); err != nil {
			r.poisoned.Store(true)
			return err
		}
	}
	if sampleCommitted != nil {
		r.emitSampleCommit(turn, records[0].Sequence)
	}
	r.emitTranscriptCommit(turn, records[len(records)-1].Sequence)
	return nil
}

// nativeSequences 按原生候选实际安装顺序挑出游标，跳过 usage 与输入关联行。
func nativeSequences(records []session.Record) []uint64 {
	var sequences []uint64
	for _, record := range records {
		if record.EventKind == session.EventProviderNativeCommit || record.EventKind == session.EventSessionStartHookClosed {
			sequences = append(sequences, record.Sequence)
		}
	}
	return sequences
}
