package session

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"easycode/internal/domain"
)

// SummaryFork 将本次授权的目标包装绑定到经过验证的源操作。它不授予发布许可。
type SummaryFork struct {
	Tip            TransferTip
	RootThreadID   domain.ThreadID
	SourceProvider domain.ProviderFamily
	Origin         SummaryOrigin
	CompactionID   domain.CompactionID
	SummarySHA256  string
	NativeSummary  json.RawMessage
}

// Preflight 在内存中核对首批的完整编码和大小，不创建目标。未冻结时间时按最长精度预检。
func (fork SummaryFork) Preflight(target domain.ThreadID, config RootJournalConfig) error {
	if config.CreatedAt.IsZero() {
		config.CreatedAt = time.Unix(0, 999999999)
	}
	_, err := fork.encode(target, config)
	return err
}

func (fork SummaryFork) encode(target domain.ThreadID, config RootJournalConfig) ([]byte, error) {
	tip := fork.Tip
	if tip.source == nil || tip.root != fork.RootThreadID || tip.window.family != fork.SourceProvider ||
		tip.cwd != config.CreationCWD || tip.origin != fork.Origin || tip.operation != fork.CompactionID ||
		tip.origin == SummaryFromGeneration && tip.summarySHA256 != fork.SummarySHA256 {
		return nil, errHistoricalCutStale
	}
	if !target.Valid() || target == tip.root || target == tip.ThreadID() {
		return nil, fmt.Errorf("invalid summary branch identity")
	}
	draft, err := NewThreadSummaryForkedDraft(tip.ThreadID(), ThreadSummaryForkedPayload{
		RootThreadID: tip.root, CreationCWD: config.CreationCWD, Provider: config.Provider, ProviderWire: config.ProviderWire,
		Model: config.Model, ServiceID: config.ServiceID, Title: summaryBranchTitle,
		SourceProvider: tip.window.family, SourceSequence: tip.sequence, SourceBytes: tip.bytes, SourceSHA256: tip.digest,
		Origin: tip.origin, CompactionID: tip.operation, SummarySHA256: fork.SummarySHA256, NativeSummary: fork.NativeSummary,
	})
	if err != nil {
		return nil, err
	}
	id := Identity{SessionID: tip.source.identity.SessionID, ThreadID: target}
	_, data, err := encodeJournalBatch(id, 1, []RecordDraft{draft}, func() time.Time { return config.CreatedAt })
	return data, err
}

// PrepareSummaryFork 在同一活动 writer 上复核来源，候选仅写入目标自己的独立首批。
func (repository *Repository) PrepareSummaryFork(ctx context.Context, source *JournalWriter, target domain.ThreadID, config RootJournalConfig, fork SummaryFork) (*JournalStage, LoadResult, error) {
	if err := contextError(ctx); err != nil {
		return nil, LoadResult{}, err
	}
	if source == nil || source != fork.Tip.source {
		return nil, LoadResult{}, errHistoricalCutStale
	}
	if config.CreatedAt.IsZero() {
		config.CreatedAt = time.Now()
	}
	data, err := fork.encode(target, config)
	if err != nil {
		return nil, LoadResult{}, err
	}
	if err := fork.Tip.Verify(ctx); err != nil {
		return nil, LoadResult{}, err
	}
	return repository.stageJournal(ctx, target, func(stage *JournalStage) error {
		file, _, err := stage.lease.beginIO()
		if err != nil {
			return err
		}
		defer stage.lease.endIO()
		// 授权字节必须先于任何目标读写确定，不能信任回读文件提供的校验值。
		stage.expected = &journalWitness{bytes: int64(len(data)), digest: domain.ContentFingerprint(data)}
		return writeStagedBytes(ctx, file, data)
	})
}
