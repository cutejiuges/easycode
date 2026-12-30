package anthropic

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/provider"
)

// HistoryReader 只验证和投影存储历史，不持有连接或凭据。
type HistoryReader struct{ provider.ImportedSummaryReader }

// NewHistoryReader 创建纯内存的离线读取策略。
func NewHistoryReader() *HistoryReader {
	return &HistoryReader{ImportedSummaryReader: importedSummaryCodec()}
}

// ProjectStoredHistory 严格校验原生历史后返回独立语义快照。
func (*HistoryReader) ProjectStoredHistory(ctx context.Context, source provider.HistorySource, records []provider.RestoreRecord, checkUsage provider.StoredUsageCheck) (domain.SemanticHistoryView, error) {
	return provider.ProjectStoredNativeHistory(ctx, source, domain.ProviderAnthropic, messagesWire, records, checkUsage, nativeSequenceRules(), nativeReplayCodec(), projectHistory)
}

// AgentHistory 使用本族原生编解码和终答选择，不装配在线会话。
func (*HistoryReader) AgentHistory(ctx context.Context, model string, records []provider.RestoreRecord, prompt string) (provider.AgentProjector, error) {
	return provider.RestoreAgentHistory(ctx, model, records, prompt, nativeSequenceRules(), nativeReplayCodec(), userInputEntry, terminalText)
}

// ValidateCompactionUsage 校验失败压缩的用量证据。
func (*HistoryReader) ValidateCompactionUsage(envelope provider.NativeCommitEnvelope, expected domain.SampleUsage) error {
	return validateCompactionUsage(envelope, expected)
}

func nativeReplayCodec() provider.NativeReplayCodec[nativeHistoryEntry, NativeItem] {
	return provider.NativeReplayCodec[nativeHistoryEntry, NativeItem]{
		Name: "Anthropic", PendingUnavailable: pendingCallsUnavailable, Decode: decodeNativeCommit, Encode: encodeNativeCommit,
		SessionStart: entrySessionStartContext,
		Rejection:    rejectedOutputs, ReadyFacts: validateNativeReadyFacts, ToolOutputs: toolOutputsEntry,
		ResultFacts:      validateRestoredOutputs,
		CompactionSource: nativeCompactionSourceChecked, DecodeCheckpoint: decodeCheckpoint,
		DecodeImported: importedSummaryCodec().DecodeImported,
	}
}

// restoreNativeHistory 是联网恢复和离线投影共用的事务式验证步骤。
func restoreNativeHistory(ctx context.Context, model string, commits []provider.RestoreRecord, history *nativeHistory) (provider.CheckpointReader, error) {
	return provider.RestoreNativeHistory(ctx, model, commits, history, nativeSequenceRules(), nativeReplayCodec())
}

func importedSummaryCodec() provider.ImportedSummaryCodec[nativeMessage, nativeHistoryEntry] {
	return provider.ImportedSummaryCodec[nativeMessage, nativeHistoryEntry]{
		Family: domain.ProviderAnthropic, User: newUserMessage, Footprint: historyFootprint,
		Text: func(item nativeMessage) string { return projectMessageText(item, roleUser) },
		Entry: func(item nativeMessage) nativeHistoryEntry {
			return nativeHistoryEntry{Kind: nativeHistoryUserInputs, UserInputs: []nativeMessage{item}}
		},
		CheckRequest: checkImportedRequest,
	}
}
