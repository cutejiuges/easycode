package provider

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
)

// HistorySource 描述已存储历史的身份，不携带连接信息。
type HistorySource struct {
	ThreadID domain.ThreadID
	Family   domain.ProviderFamily
	Wire     string
	Model    string
}

// Validate 检查离线投影来源的完整性。
func (source HistorySource) Validate() error {
	if !source.ThreadID.Valid() || !source.Family.Valid() || strings.TrimSpace(source.Wire) == "" || strings.TrimSpace(source.Model) == "" || !utf8.ValidString(source.Model) {
		return fmt.Errorf("history source is invalid")
	}
	return nil
}

// StoredHistoryReader 将原生记录单向投影为可见文本，并独立校验用量证据。
type StoredHistoryReader interface {
	ProjectStoredHistory(context.Context, HistorySource, []RestoreRecord, StoredUsageCheck) (domain.SemanticHistoryView, error)
	SampleUsageValidator
	CompactionUsageValidator
}

// ImportedSummaryReader 仅以目标协议处理独立历史参考，不依赖源服务或任何在线资源。
type ImportedSummaryReader interface {
	EncodeImportedSummary(domain.ContextSummary) (NativeCommitEnvelope, error)
	ReadImportedSummary(NativeCommitEnvelope, string) (domain.ContextSummary, error)
	PreviewImportedSummary(HistorySource, TurnInput, domain.CachePolicy, domain.ContextSummary) (domain.ActiveContextView, domain.NativeHistoryFootprint, error)
}

// StoredUsageCheck 在离线回放前按 journal 顺序校验计量证据。
type StoredUsageCheck func(CheckpointReader) error
