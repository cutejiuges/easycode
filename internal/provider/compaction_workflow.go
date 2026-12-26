package provider

import (
	"context"
	"time"

	"easycode/internal/codec"
	"easycode/internal/context/estimate"
	"easycode/internal/domain"
	"easycode/internal/provider/transport"
)

// CompactionStream 绑定摘要请求的清理、原生归并及 checkpoint 准备。
type CompactionStream struct {
	Messages    <-chan transport.SSEMessage
	Cancel      context.CancelFunc
	Cleanup     func()
	Reduce      func(transport.SSEEvent) (bool, error)
	Checkpoint  func(domain.CompactionID, VerifiedCompactionSource) (*PreparedCompaction, error)
	ForkSummary func(CompactionSource) (ForkSummaryResult, error)
}

// PreflightCompaction 以当前已提交窗口编译并估算摘要请求。
func PreflightCompaction[E nativeClone[E]](
	input CompactionInput,
	operations *ConversationOperations,
	snapshot func() NativeWindow[E],
	sourceFor func(NativeWindow[E]) (CompactionSource, error),
	compile func(NativeWindow[E], CompactionInput) (codec.CanonicalJSON, error),
	project func(NativeWindow[E]) (domain.ActiveContextView, domain.NativeHistoryFootprint, error),
) (CompactionPreview, ContextWindowProjection, error) {
	if operations.Busy() {
		return CompactionPreview{}, nil, NewCompactionError(CompactionBusy)
	}
	window := snapshot()
	source, err := sourceFor(window)
	if err != nil {
		return CompactionPreview{}, nil, err
	}
	request, err := compile(window, input)
	if err != nil {
		return CompactionPreview{}, nil, err
	}
	tokens, err := domain.NewEstimatedTokenEstimate(estimate.MethodByteHeuristic, estimate.ByteCount(uint64(request.Len())))
	if err != nil {
		return CompactionPreview{}, nil, err
	}
	preview, err := NewCompactionPreview(source, input, tokens)
	if err != nil {
		return CompactionPreview{}, nil, err
	}
	return preview, func() (domain.ActiveContextView, domain.NativeHistoryFootprint, error) {
		return project(window)
	}, nil
}

// SummaryExecution 由适配器提供相同的独占操作、窗口读取、来源校验和传输策略。
type SummaryExecution[E nativeClone[E]] struct {
	Operations   *ConversationOperations
	Snapshot     func() NativeWindow[E]
	VerifySource func(NativeWindow[E]) (VerifiedCompactionSource, error)
	OpenStream   func(context.Context, NativeWindow[E], CompactionInput) (CompactionStream, error)
}

// RunCompaction 从已验证的完整前缀准备可安装的 checkpoint。
func (execution SummaryExecution[E]) RunCompaction(ctx context.Context, id domain.CompactionID, preview CompactionPreview) (*PreparedCompaction, error) {
	return runSummary(ctx, id, preview, execution, func(stream CompactionStream, source VerifiedCompactionSource) (*PreparedCompaction, error) {
		if ctx.Err() != nil {
			return nil, CompactionNetworkError(ctx)
		}
		return stream.Checkpoint(id, source)
	})
}

// ForkSummaryGenerator 只生成一次供审阅的摘要，没有安装或提交能力。
type ForkSummaryGenerator interface {
	ForkSummarySource() (CompactionSource, error)
	RunForkSummary(context.Context, domain.CompactionID, CompactionPreview) (ForkSummaryResult, error)
}

// ForkSummaryResult 在正文不可用时仍保留可信计量，不携带原生响应或安装权。
type ForkSummaryResult struct {
	Source     CompactionSource
	Summary    domain.ContextSummary
	Observed   bool
	Usage      domain.SampleUsage
	Provenance NativeCommitEnvelope
}

// RunForkSummary 复用输入冻结和单一传输所有者，成功终态接纳后的网络期限不再改变结果。
func (execution SummaryExecution[E]) RunForkSummary(ctx context.Context, id domain.CompactionID, preview CompactionPreview) (ForkSummaryResult, error) {
	if preview.Input().Scope() != domain.ManualCompactionScope() {
		return ForkSummaryResult{}, NewCompactionError(CompactionInvalidResponse)
	}
	return runSummary(ctx, id, preview, execution, func(stream CompactionStream, source VerifiedCompactionSource) (ForkSummaryResult, error) {
		return stream.ForkSummary(source.Source())
	})
}

// 终态归并、正文选择与清理都属于同一操作，接收帧时一次性裁决网络期限。
func runSummary[E nativeClone[E], R any](ctx context.Context, id domain.CompactionID, preview CompactionPreview, execution SummaryExecution[E],
	finish func(CompactionStream, VerifiedCompactionSource) (R, error),
) (R, error) {
	var zero R
	if !id.Valid() || preview.Validate() != nil {
		return zero, NewCompactionError(CompactionInvalidResponse)
	}
	if execution.Operations.Begin() != ConversationIdle {
		return zero, NewCompactionError(CompactionBusy)
	}
	defer execution.Operations.End()
	window := execution.Snapshot()
	source, err := execution.VerifySource(window)
	if err != nil || source.Source() != preview.Source() {
		return zero, NewCompactionError(CompactionSourceChanged)
	}
	stream, err := execution.OpenStream(ctx, window, preview.Input())
	if err != nil {
		return zero, err
	}
	defer stream.Cancel()
	if stream.Cleanup != nil {
		defer stream.Cleanup()
	}
	defer stopAndDrain(stream.Cancel, stream.Messages)

	deadline, bounded := ctx.Deadline()
	for message := range stream.Messages {
		if bounded && !time.Now().Before(deadline) {
			return zero, NewCompactionError(CompactionTimedOut)
		}
		if message.Err != nil {
			return zero, CompactionNetworkError(ctx)
		}
		if message.Event == nil {
			continue
		}
		complete, err := stream.Reduce(*message.Event)
		if err != nil {
			return zero, err
		}
		if !complete {
			continue
		}
		return finish(stream, source)
	}
	return zero, CompactionNetworkError(ctx)
}

// CompleteForkSummary 在可信终态先冻结独立计量，再选择不可安装的正文。
func CompleteForkSummary(
	source CompactionSource,
	usage func() (domain.SampleUsage, error),
	encodeUsage func() ([]byte, error),
	selectText func() (domain.ContextSummary, error),
) (ForkSummaryResult, error) {
	normalized, err := usage()
	if err != nil {
		return ForkSummaryResult{}, NewCompactionError(CompactionInvalidResponse)
	}
	raw, err := encodeUsage()
	if err != nil || len(raw) > domain.MaxCompactionUsageProvenanceBytes {
		return ForkSummaryResult{}, NewCompactionError(CompactionInvalidResponse)
	}
	provenance, err := NewNativeCommitEnvelope(source.Family(), source.Wire(), raw)
	if err != nil {
		return ForkSummaryResult{}, NewCompactionError(CompactionInvalidResponse)
	}
	result := ForkSummaryResult{Source: source, Usage: normalized, Provenance: provenance, Observed: true}
	summary, err := selectText()
	if err != nil {
		return result, NewCompactionError(CompactionInvalidResponse)
	}
	result.Summary = summary
	return result, nil
}

// CompactionNetworkError 按调用方的上下文分类摘要请求的传输失败。
func CompactionNetworkError(ctx context.Context) error {
	if ctx.Err() == context.DeadlineExceeded {
		return NewCompactionError(CompactionTimedOut)
	}
	if ctx.Err() != nil {
		return NewCompactionError(CompactionCancelled)
	}
	return NewCompactionError(CompactionRequestFailed)
}

// CheckpointCandidate 持有准备 checkpoint 所需的原生证据和安装操作。
type CheckpointCandidate struct {
	Family      domain.ProviderFamily
	Payload     []byte
	Summary     domain.ContextSummary
	Usage       func() (domain.SampleUsage, error)
	Footprint   func(uint64) (domain.NativeHistoryFootprint, error)
	EncodeUsage func() ([]byte, error)
	Install     func(NativeCheckpoint)
}

// PrepareCheckpoint 核对窗口和计量证据后暂存摘要，等待 durable 结果。
func PrepareCheckpoint(scope domain.CompactionScope, id domain.CompactionID, verified VerifiedCompactionSource, receipt domain.RequestReceipt, operations *ConversationOperations, candidate CheckpointCandidate) (*PreparedCompaction, error) {
	source := verified.Source()
	checkpoint, err := NewCheckpointEnvelope(scope, id, source, candidate.Payload)
	if err != nil {
		return nil, err
	}
	usage, err := candidate.Usage()
	if err != nil {
		return nil, err
	}
	view, err := domain.NewActiveContextView(domain.SemanticHistoryView{Provider: candidate.Family, Turns: []domain.SemanticTurn{}}, candidate.Summary, source.ContextRevision()+1)
	if err != nil {
		return nil, err
	}
	footprint, err := candidate.Footprint(view.Revision())
	if err != nil {
		return nil, err
	}
	usageBytes, err := candidate.EncodeUsage()
	if err != nil {
		return nil, err
	}
	provenance, err := NewNativeCommitEnvelope(source.Family(), source.Wire(), usageBytes)
	if err != nil {
		return nil, err
	}
	installed := NativeCheckpoint{envelope: checkpoint, prefix: verified.prefix}
	prepared, err := NewPreparedCompaction(checkpoint, view, footprint, usage, provenance, receipt, func() {
		candidate.Install(installed)
		operations.ResolvePrepared()
	}, operations.ResolvePrepared)
	if err == nil {
		operations.HoldPrepared()
	}
	return prepared, err
}
