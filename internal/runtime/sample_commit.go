package runtime

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
)

// sampleBatch 将同一次采样的原生记录、用量和缓存观测绑定在一起。
// 调用方只追加各自的回合终态、工具调用、异步上下文或 Stop 计划。
type sampleBatch struct {
	sample      *provider.PreparedSample
	usage       domain.SampleUsage
	observation protocol.CacheObservationPayload
	drafts      []session.RecordDraft
}

func (r *Runtime) prepareSampleBatch(turn domain.TurnID, sample *provider.PreparedSample, usage domain.SampleUsage, extra int) (sampleBatch, error) {
	observation, err := r.sampleObservation(sample, usage)
	if err != nil {
		return sampleBatch{}, err
	}
	envelope, err := sample.Envelope()
	if err != nil {
		return sampleBatch{}, fault.Wrap(fault.CodeStreamProtocol, "provider prepared sample is invalid", err)
	}
	native, err := session.NewProviderNativeCommitDraft(turn, session.NativeCommitPayload{
		Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(),
	})
	if err != nil {
		return sampleBatch{}, fault.Wrap(fault.CodeStreamProtocol, "provider native commit is invalid", err)
	}
	used, err := session.NewSampleUsageDraft(turn, usage)
	if err != nil {
		return sampleBatch{}, fault.Wrap(fault.CodeStreamProtocol, "sample usage is invalid", err)
	}
	drafts := make([]session.RecordDraft, 0, 2+extra)
	return sampleBatch{sample: sample, usage: usage, observation: observation, drafts: append(drafts, native, used)}, nil
}

// commitSampleBatch 在同一个提交点安装原生历史并累计观测。写入或安装失败都不能继续采样。
func (r *Runtime) commitSampleBatch(ctx context.Context, batch *sampleBatch, writeFailure string) ([]session.Record, error) {
	records, err := r.journal.AppendBatch(context.WithoutCancel(ctx), batch.drafts)
	if err != nil {
		r.sampleWriteFailed()
		r.poisoned.Store(true)
		return nil, fault.Wrap(fault.CodeSessionWrite, writeFailure, err)
	}
	if err := r.sampleDurable(records[0].Sequence); err != nil {
		r.poisoned.Store(true)
		return nil, fault.Wrap(fault.CodeStreamProtocol, "durable sample identity is invalid", err)
	}
	if err := batch.sample.Finalize(); err != nil {
		r.poisoned.Store(true)
		return nil, fault.Wrap(fault.CodeStreamProtocol, "finalize prepared sample failed", err)
	}
	r.recordCommittedSample(batch)
	return records, nil
}

// recordCommittedSample 只在普通采样或异步续轮的联合候选完成安装后调用一次。
func (r *Runtime) recordCommittedSample(batch *sampleBatch) {
	// 控制循环可能仍持有上一份窗口及统计，不能原地覆盖。
	next := *r.threadUsage
	next.Samples.Add(batch.usage)
	r.threadUsage = &next
	r.commitSampleObservation(batch.observation)
}
