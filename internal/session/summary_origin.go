package session

import (
	"encoding/json"
	"fmt"
	"time"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
)

// SummaryOrigin 标明转移的可见正文来自已安装的窗口或本次独立生成。
type SummaryOrigin string

const (
	SummaryFromCheckpoint SummaryOrigin       = "checkpoint"
	SummaryFromGeneration SummaryOrigin       = "generated"
	summaryBranchTitle    domain.SessionTitle = "Summary branch"
)

// ThreadSummaryForkedPayload 是独立分支的唯一初始事实。源位置不参与本地编号。
type ThreadSummaryForkedPayload struct {
	RootThreadID   domain.ThreadID       `json:"root_thread_id"`
	CreationCWD    string                `json:"creation_cwd"`
	Provider       domain.ProviderFamily `json:"provider"`
	ProviderWire   string                `json:"provider_wire"`
	Model          string                `json:"model"`
	ServiceID      domain.ServiceID      `json:"service_id"`
	Title          domain.SessionTitle   `json:"title"`
	SourceProvider domain.ProviderFamily `json:"source_provider"`
	SourceSequence uint64                `json:"source_seq"`
	SourceBytes    int64                 `json:"source_bytes"`
	SourceSHA256   string                `json:"source_sha256"`
	Origin         SummaryOrigin         `json:"origin"`
	CompactionID   domain.CompactionID   `json:"compaction_id"`
	SummarySHA256  string                `json:"summary_sha256"`
	NativeSummary  json.RawMessage       `json:"native_summary"`
}

func (p ThreadSummaryForkedPayload) metadata(at time.Time) SessionMetaPayload {
	return SessionMetaPayload{
		RootThreadID: p.RootThreadID, CreatedAt: at, CreationCWD: p.CreationCWD,
		Provider: p.Provider, ProviderWire: p.ProviderWire, Model: p.Model, ServiceID: p.ServiceID,
	}
}

// Validate 检查可独立核验的绑定与见证，原生正文由目标协议的恢复器核对。
func (p ThreadSummaryForkedPayload) Validate() error {
	if err := validateSessionBinding(p.metadata(time.Time{})); err != nil {
		return err
	}
	if p.ProviderWire != p.Provider.Wire() || p.Title != summaryBranchTitle || !p.SourceProvider.Valid() || p.SourceProvider == p.Provider ||
		p.SourceSequence == 0 || p.SourceBytes <= 0 || !domain.ValidFingerprint(p.SourceSHA256) ||
		p.Origin != SummaryFromCheckpoint && p.Origin != SummaryFromGeneration || !p.CompactionID.Valid() || !domain.ValidFingerprint(p.SummarySHA256) {
		return fmt.Errorf("invalid summary branch origin")
	}
	if len(p.NativeSummary) > provider.MaxNativeCommitBytes {
		return errRecordSizeLimit
	}
	if fields, err := codec.ObjectMembers(p.NativeSummary); err != nil || len(fields) == 0 {
		return fmt.Errorf("invalid native summary object")
	}
	return nil
}

// NewThreadSummaryForkedDraft 构造只可经暂存发布的跨协议首批。
func NewThreadSummaryForkedDraft(parent domain.ThreadID, p ThreadSummaryForkedPayload) (RecordDraft, error) {
	if !parent.Valid() {
		return RecordDraft{}, fmt.Errorf("invalid summary branch parent")
	}
	if err := p.Validate(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventThreadSummaryForked, parent, "", p)
}

func validateSummaryOriginEnvelope(record Record) error {
	if record.Sequence != 1 || record.BatchID != 1 || record.BatchSize != 1 || record.BatchIndex != 0 ||
		record.TurnID != "" || !record.ParentThreadID.Valid() || record.ParentThreadID == record.ThreadID {
		return fmt.Errorf("invalid summary branch initial batch")
	}
	return nil
}

func decodeSummaryOrigin(record Record) (ThreadSummaryForkedPayload, error) {
	p, err := decodeKnownPayload[ThreadSummaryForkedPayload](record, EventThreadSummaryForked)
	if err != nil {
		return ThreadSummaryForkedPayload{}, err
	}
	return p, p.Validate()
}

// DecodeThreadSummaryForkedPayload 严格校验独立起点，保留真实的根与直接父身份。
func DecodeThreadSummaryForkedPayload(record Record) (ThreadSummaryForkedPayload, error) {
	if err := validateSummaryOriginEnvelope(record); err != nil {
		return ThreadSummaryForkedPayload{}, err
	}
	p, err := decodeSummaryOrigin(record)
	if err != nil || !record.ThreadID.Valid() || record.ThreadID == p.RootThreadID {
		return ThreadSummaryForkedPayload{}, fmt.Errorf("invalid summary branch payload or identity")
	}
	return p, nil
}
