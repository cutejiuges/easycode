package provider

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// AsyncContextPreparer 只处理工具结果之后没有追加输入的独立增量。
type AsyncContextPreparer interface {
	PrepareAsyncContext(domain.AsyncHookContext) (*PreparedModelContext, error)
}

// asyncExtension 在既有候选上预览组合，不取得第二次提交权。
type asyncExtension struct {
	previewAsync func(domain.AsyncHookContext) (*PreparedModelContext, error)
}

func (p asyncExtension) PreviewAsync(value domain.AsyncHookContext) (*PreparedModelContext, error) {
	if p.previewAsync == nil {
		return nil, fmt.Errorf("async context preparation unavailable")
	}
	return p.previewAsync(value)
}

// PreparedModelContext 与被扩展的原候选共用唯一的提交或丢弃裁决。
// 放弃纯预览时仍可选择原候选，不执行任何回调。
type PreparedModelContext struct {
	commit   preparedNativeCommit
	finalize func()
	preview  InputPreview
}

func (p *PreparedModelContext) Finalize() error {
	if p == nil || p.finalize == nil {
		return fmt.Errorf("invalid model context candidate")
	}
	return p.commit.resolution.resolveWith(p.finalize)
}
func (p *PreparedModelContext) Discard() error {
	if p == nil {
		return fmt.Errorf("invalid model context candidate")
	}
	return p.commit.resolve(false)
}
func (p *PreparedModelContext) Finalized() bool { return p != nil && p.commit.resolution.finalized() }
func (p *PreparedModelContext) Envelope() (NativeCommitEnvelope, error) {
	if p == nil {
		return NativeCommitEnvelope{}, fmt.Errorf("invalid model context candidate")
	}
	return p.commit.envelopeCopy()
}
func (p *PreparedModelContext) Revision() uint64 { return p.preview.history.Revision() }
func (p *PreparedModelContext) Preview() (domain.ActiveContextView, domain.NativeHistoryFootprint, error) {
	if p == nil || !p.commit.resolution.pending() {
		return domain.ActiveContextView{}, domain.NativeHistoryFootprint{}, fmt.Errorf("model context is not pending")
	}
	return p.preview.history.Clone(), p.preview.footprint, nil
}
func (p *PreparedModelContext) CheckRequest(input TurnInput) error {
	if p == nil || !p.commit.resolution.pending() {
		return fmt.Errorf("model context is not pending")
	}
	return p.preview.checkRequest(input)
}

func (p NativeInputPreparation[E]) extend(entries []E, sample bool, resolution *preparedResolution, publish func([]E)) asyncExtension {
	return asyncExtension{previewAsync: func(value domain.AsyncHookContext) (*PreparedModelContext, error) {
		if !resolution.pending() || p.Async == nil || sample != (value.Delivery.Placement == domain.AsyncContinuation) {
			return nil, fmt.Errorf("invalid async extension owner")
		}
		async := p.Async(value)
		envelope, err := p.Encode(async)
		if err != nil {
			return nil, err
		}
		candidate := make([]E, 0, len(entries)+1)
		if sample {
			candidate = append(candidate, entries...)
			candidate = append(candidate, async)
		} else {
			candidate = append(candidate, async)
			candidate = append(candidate, entries...)
		}
		window := p.History.ActiveSnapshot()
		if err := p.appendCandidate(&window, candidate); err != nil {
			return nil, err
		}
		preview, err := p.preview(window)
		if err != nil {
			return nil, err
		}
		return &PreparedModelContext{commit: preparedNativeCommit{envelope, resolution}, finalize: func() { publish(candidate) }, preview: preview}, nil
	}}
}

// PrepareAsyncContext 只在完整配对的工具输出之后占有独立的原生提交。
func (p NativeInputPreparation[E]) PrepareAsyncContext(value domain.AsyncHookContext) (*PreparedModelContext, error) {
	if value.Delivery.Placement != domain.AsyncAfterTools {
		return nil, fmt.Errorf("async context requires paired outputs")
	}
	return p.prepareContext(p.Async(value))
}

type AgentContextPreparer interface {
	CheckAgentBase(TurnInput) error
	PrepareAgentContext(domain.AgentContext) (*PreparedModelContext, error)
}

// prepareContext 只共享单条增量的占有、预检和裁决。来源准入由各入口决定。
func (p NativeInputPreparation[E]) prepareContext(entry E) (*PreparedModelContext, error) {
	return prepareNativeCommit(p.Operations, "conversation is active", "conversation has an unresolved commit", func() (*PreparedModelContext, error) {
		envelope, err := p.Encode(entry)
		if err != nil {
			return nil, err
		}
		window := p.History.ActiveSnapshot()
		if err := p.appendCandidate(&window, []E{entry}); err != nil {
			return nil, err
		}
		preview, err := p.preview(window)
		if err != nil {
			return nil, err
		}
		resolve, err := newPreparedResolution(func() { p.publish([]E{entry}) }, p.Operations.ResolvePrepared)
		if err != nil {
			return nil, err
		}
		return &PreparedModelContext{commit: preparedNativeCommit{envelope, resolve}, finalize: resolve.finalize, preview: preview}, nil
	})
}

// PrepareSample 将可选的续轮预览和采样提交绑定到原有流的同一所有者。
func (p NativeInputPreparation[E]) PrepareSample(entry E, rejection *NativeRejection[E], envelope NativeCommitEnvelope, usage domain.SampleUsage, receipt domain.RequestReceipt, presentation domain.SamplePresentation, commitState, discard func(), ready ...tool.ReadyCall) (*PreparedSample, error) {
	if commitState == nil {
		return nil, fmt.Errorf("native sample commit callback is required")
	}
	publish := func(entries []E) {
		commitState()
		p.publish(entries)
	}
	entries := []E{entry}
	var rejected preparedRejection
	if rejection != nil {
		if len(ready) != 0 || len(rejection.calls) == 0 || int(presentation.ItemCount()) < len(rejection.calls) {
			return nil, fmt.Errorf("invalid rejected sample")
		}
		out, err := p.Encode(rejection.output)
		if err != nil {
			return nil, err
		}
		entries = append(entries, rejection.output)
		window := p.History.ActiveSnapshot()
		if err = p.appendCandidate(&window, entries); err != nil {
			return nil, err
		}
		rejected = preparedRejection{calls: rejection.calls, peers: rejection.peers, output: out}
	}
	sample, err := NewPreparedSample(envelope, usage, receipt, presentation, func() { publish(entries) }, discard, ready...)
	if err == nil && rejection != nil {
		sample.rejection = rejected
	} else if err == nil && len(ready) == 0 {
		sample.asyncExtension = p.extend(entries, true, sample.resolution, publish)
	}
	return sample, err
}

func (p NativeInputPreparation[E]) PrepareAgentContext(value domain.AgentContext) (*PreparedModelContext, error) {
	return p.prepareContext(p.Agent(value))
}
