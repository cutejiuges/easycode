package anthropic

import (
	"context"
	"encoding/json"
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
)

var _ provider.CompactionKernel = (*Conversation)(nil)
var _ provider.ForkSummaryGenerator = (*Conversation)(nil)

type checkpointPayload struct {
	Summary      nativeMessage            `json:"summary"`
	TaskProgress domain.TaskProgressState `json:"task_progress"`
	Generation   json.RawMessage          `json:"generation"`
}

func (conversation *Conversation) compactionSource(window nativeWindowSnapshot) (provider.CompactionSource, error) {
	return nativeCompactionSource(window, conversation.provider.config.Model)
}

func (conversation *Conversation) verifiedCompactionSource(window nativeWindowSnapshot) (provider.VerifiedCompactionSource, error) {
	return provider.VerifyCompactionSource(window, conversation.provider.config.Model, nativeSequenceRules(), nativeCompactionSourceChecked)
}

func nativeCompactionSource(snapshot nativeWindowSnapshot, model string) (provider.CompactionSource, error) {
	return nativeCompactionSourceChecked(snapshot, model, func() error { return validateNativeHistory(snapshot.Entries) })
}

func nativeCompactionSourceChecked(snapshot nativeWindowSnapshot, model string, validate func() error) (provider.CompactionSource, error) {
	entries, offset := snapshot.Entries, snapshot.Offset
	last, found := provider.LastNativeConversationEntry(entries[offset:])
	if !found {
		return provider.CompactionSource{}, provider.NewCompactionError(provider.CompactionNothing)
	}
	if err := validate(); err != nil {
		return provider.CompactionSource{}, err
	}
	if last.Kind == nativeHistorySample && len(toolUses(last.Assistant.Content)) != 0 {
		return provider.CompactionSource{}, fmt.Errorf("compaction cannot cover pending tool calls")
	}
	items := make([]nativeMessage, 0, max(len(entries)-offset, 0))
	for _, entry := range snapshot.RequestEntries() {
		for message := range nativeRequestMessages(entry) {
			items = append(items, message)
		}
	}
	canonical, err := codec.MarshalCanonical(items, provider.MaxNativeCommitBytes)
	if err != nil {
		return provider.CompactionSource{}, err
	}
	return snapshot.CompactionSource(domain.ProviderAnthropic, messagesWire, model, canonical.SHA256())
}

func (conversation *Conversation) compileCompactionRequest(window nativeWindowSnapshot, input provider.CompactionInput) (codec.CanonicalJSON, error) {
	plan, err := conversation.planCompactionRequest(window, input)
	if err != nil {
		return codec.CanonicalJSON{}, err
	}
	return plan.body(conversation.provider.config.CachePolicy.Anthropic())
}

func (conversation *Conversation) planCompactionRequest(window nativeWindowSnapshot, input provider.CompactionInput) (samplingRequestPlan, error) {
	if err := input.Validate(); err != nil {
		return samplingRequestPlan{}, err
	}
	t := input.Sampling().InferenceSettings().Thinking()
	if t.Mode() == domain.ThinkingEnabled && t.BudgetTokens() >= input.OutputTokens() {
		return samplingRequestPlan{}, provider.NewCompactionError(provider.CompactionBudgetExceeded)
	}
	plan, err := conversation.planWindowSamplingRequest(input.Sampling(), domain.RequestSummary, window.RequestEntries)
	if err != nil {
		return samplingRequestPlan{}, err
	}
	plan.request.ToolChoice = &summaryToolChoice{Type: "none"}
	plan.request.MaxTokens = int(input.OutputTokens())
	plan.request.Messages = append(plan.request.Messages, newUserMessage(provider.CompactionPrompt(input.Instructions())))
	return plan, nil
}

// PreflightCompaction 只编译和估算当前完整有效窗口，不产生副作用。
func (conversation *Conversation) PreflightCompaction(input provider.CompactionInput) (provider.CompactionPreview, provider.ContextWindowProjection, error) {
	return provider.PreflightCompaction(input, &conversation.operations, conversation.history.Snapshot, conversation.compactionSource, conversation.compileCompactionRequest, projectContextWindow)
}

// ForkSummarySource 从完整已提交窗口复核本次生成绑定的来源。
func (conversation *Conversation) ForkSummarySource() (provider.CompactionSource, error) {
	return conversation.compactionSource(conversation.history.Snapshot())
}

func (conversation *Conversation) summaryExecution() provider.SummaryExecution[nativeHistoryEntry] {
	return provider.SummaryExecution[nativeHistoryEntry]{
		Operations: &conversation.operations, Snapshot: conversation.history.Snapshot,
		VerifySource: conversation.verifiedCompactionSource, OpenStream: conversation.openCompaction,
	}
}

// RunForkSummary 只生成供本次审阅的摘要，不建立待提交的 checkpoint。
func (conversation *Conversation) RunForkSummary(ctx context.Context, id domain.CompactionID, preview provider.CompactionPreview) (provider.ForkSummaryResult, error) {
	return conversation.summaryExecution().RunForkSummary(ctx, id, preview)
}

// RunCompaction 独立消费摘要流，不发普通 turn 事件，也不调用工具调度器。
func (conversation *Conversation) RunCompaction(ctx context.Context, id domain.CompactionID, preview provider.CompactionPreview) (*provider.PreparedCompaction, error) {
	return conversation.summaryExecution().RunCompaction(ctx, id, preview)
}

func (conversation *Conversation) openCompaction(ctx context.Context, window nativeWindowSnapshot, input provider.CompactionInput) (provider.CompactionStream, error) {
	plan, err := conversation.planCompactionRequest(window, input)
	if err != nil {
		return provider.CompactionStream{}, err
	}
	request, err := plan.compile(conversation.provider.config.CachePolicy.Anthropic())
	if err != nil {
		return provider.CompactionStream{}, provider.NewCompactionError(provider.CompactionRequestFailed)
	}
	evidence, err := plan.evidence()
	if err != nil {
		return provider.CompactionStream{}, err
	}
	streamCtx, cancel := context.WithCancel(ctx)
	stream, err := conversation.startRequest(streamCtx, request.body)
	if err != nil {
		err = provider.CompactionNetworkError(ctx)
		cancel()
		return provider.CompactionStream{}, err
	}
	catalog, _, _ := input.Sampling().ToolCatalog()
	reducer := newStreamReducer(catalog)
	var validForFork bool
	generation := func() nativeHistoryEntry {
		return nativeHistoryEntry{Kind: nativeHistorySample, Assistant: reducer.assistantMessage(), Metadata: reducer.messageMetadata()}
	}
	return provider.CompactionStream{
		Messages: stream, Cancel: cancel,
		Reduce: func(event transport.SSEEvent) (bool, error) {
			started := reducer.messageStarted
			result, err := reducer.reduce(event)
			if err != nil || (result.native != nil && result.native.Type == blockTypeToolUse) {
				return false, provider.NewCompactionError(provider.CompactionInvalidResponse)
			}
			if !started && reducer.messageStarted {
				validForFork = validForkStart(event)
			}
			// 普通归并器保留最后一次终止原因，交接不能让后续帧覆盖此前明确的拒答或截断。
			if reason := reducer.metadata.StopReason; reason.Known && reason.Value != "end_turn" {
				validForFork = false
			}
			return result.complete, nil
		},
		ForkSummary: func(source provider.CompactionSource) (provider.ForkSummaryResult, error) {
			entry := generation()
			if !validForFork || !entry.Metadata.StopReason.Known || entry.Metadata.StopReason.Value != "end_turn" {
				return provider.ForkSummaryResult{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
			}
			return provider.CompleteForkSummary(source, entry.Metadata.Usage.normalized, entry.compactionUsage, func() (domain.ContextSummary, error) {
				return compactionSummary(entry)
			})
		},
		Checkpoint: func(id domain.CompactionID, source provider.VerifiedCompactionSource) (*provider.PreparedCompaction, error) {
			receipt, err := conversation.describeRequest(request, evidence, plan.purpose)
			if err != nil {
				return nil, err
			}
			return conversation.prepareCheckpoint(input.Scope(), id, source, generation(), receipt, input.TaskProgress())
		},
	}, nil
}

// 起始元数据不得与助手身份冲突。正文只能来自逐项闭合的块，不能夹带未归并的内容。
func validForkStart(event transport.SSEEvent) bool {
	var start struct {
		Message struct {
			Type    *string           `json:"type"`
			Role    *string           `json:"role"`
			Content []json.RawMessage `json:"content"`
		} `json:"message"`
	}
	return codec.UnmarshalExactFields([]byte(event.Data), &start) == nil && len(start.Message.Content) == 0 &&
		(start.Message.Type == nil || *start.Message.Type == "message") &&
		(start.Message.Role == nil || *start.Message.Role == roleAssistant)
}

func (entry nativeHistoryEntry) compactionUsage() ([]byte, error) {
	return codec.MarshalStable(encodeMetadata(entry.Metadata).Usage)
}

func compactionSummary(generation nativeHistoryEntry) (domain.ContextSummary, error) {
	if err := validateNativeHistoryEntry(generation); err != nil {
		return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	if !generation.Metadata.StopReason.Known || generation.Metadata.StopReason.Value != "end_turn" {
		return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	for _, block := range generation.Assistant.Content {
		switch block.Type {
		case blockTypeText, blockTypeThinking, blockTypeRedactedThinking:
		default:
			return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
		}
	}
	summary, err := domain.NewContextSummary(projectMessageText(generation.Assistant, roleAssistant))
	if err != nil {
		return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	return summary, nil
}

func (conversation *Conversation) prepareCheckpoint(scope domain.CompactionScope, id domain.CompactionID, source provider.VerifiedCompactionSource, generation nativeHistoryEntry, receipt domain.RequestReceipt, tasks domain.TaskProgressState) (*provider.PreparedCompaction, error) {
	summary, err := compactionSummary(generation)
	if err != nil {
		return nil, err
	}
	encoded, err := encodeNativeCommit(generation)
	if err != nil {
		return nil, err
	}
	wrapped, err := provider.WrapScopedTaskContextSummary(summary, scope, tasks)
	if err != nil {
		return nil, err
	}
	native := newUserMessage(wrapped)
	payload, err := codec.MarshalStable(checkpointPayload{Summary: native, Generation: encoded.Payload(), TaskProgress: tasks.Clone()})
	if err != nil {
		return nil, err
	}
	summaryEntry := nativeHistoryEntry{Kind: nativeHistoryUserInputs, UserInputs: []nativeMessage{native}}
	return provider.PrepareCheckpoint(scope, id, source, receipt, &conversation.operations, provider.CheckpointCandidate{
		Family: conversation.Family(), Payload: payload, Summary: summary,
		Usage: generation.Metadata.Usage.normalized,
		Footprint: func(revision uint64) (domain.NativeHistoryFootprint, error) {
			return historyFootprint([]nativeHistoryEntry{summaryEntry}, revision)
		},
		EncodeUsage: generation.compactionUsage,
		Install: func(checkpoint provider.NativeCheckpoint) {
			conversation.baseline = provider.RequestBaseline{}
			conversation.nextReason = domain.ResetCompacted
			conversation.history.InstallCheckpoint(checkpoint, summaryEntry, summary)
		},
	})
}

// SelectForkSummary 只返回已验证的 end_turn 助手正文，不携带私有思考和任务包装。
func (*HistoryReader) SelectForkSummary(checkpoint provider.CheckpointEnvelope) (domain.ContextSummary, error) {
	evidence, err := decodeCheckpoint(checkpoint)
	return evidence.Summary, err
}

func decodeCheckpoint(checkpoint provider.CheckpointEnvelope) (provider.DecodedCheckpoint[nativeHistoryEntry], error) {
	var evidence provider.DecodedCheckpoint[nativeHistoryEntry]
	if checkpoint.Source().Family() != domain.ProviderAnthropic || checkpoint.Source().Wire() != messagesWire {
		return evidence, fmt.Errorf("checkpoint boundary is incompatible")
	}
	var payload checkpointPayload
	if err := codec.DecodeObject(checkpoint.Payload(), &payload, "summary", "generation", "task_progress"); err != nil {
		return evidence, fmt.Errorf("checkpoint payload is invalid")
	}
	evidence.Tasks = payload.TaskProgress
	if err := evidence.Tasks.Validate(); err != nil {
		return evidence, fmt.Errorf("checkpoint task progress is invalid")
	}
	envelope, err := provider.NewNativeCommitEnvelope(domain.ProviderAnthropic, messagesWire, payload.Generation)
	if err != nil {
		return evidence, err
	}
	generation, err := decodeNativeCommit(envelope)
	if err != nil {
		return evidence, err
	}
	summary, err := compactionSummary(generation)
	if err != nil {
		return evidence, fmt.Errorf("checkpoint summary does not match generation")
	}
	wrapped, err := provider.WrapScopedTaskContextSummary(summary, checkpoint.Scope(), payload.TaskProgress)
	if err != nil {
		return evidence, err
	}
	expected, err := codec.MarshalCanonical(newUserMessage(wrapped), provider.MaxNativeCommitBytes)
	if err != nil {
		return evidence, err
	}
	actual, err := codec.MarshalCanonical(payload.Summary, provider.MaxNativeCommitBytes)
	if err != nil || string(expected.Bytes()) != string(actual.Bytes()) {
		return evidence, fmt.Errorf("checkpoint native summary is invalid")
	}
	usage, err := generation.Metadata.Usage.normalized()
	if err != nil {
		return evidence, err
	}
	evidence.Replacement = nativeHistoryEntry{Kind: nativeHistoryUserInputs, UserInputs: []nativeMessage{payload.Summary.clone()}}
	evidence.Summary, evidence.Usage = summary, usage
	return evidence, nil
}

func validateCompactionUsage(envelope provider.NativeCommitEnvelope, expected domain.SampleUsage) error {
	payload, err := provider.CompactionUsagePayload(envelope, domain.ProviderAnthropic, messagesWire)
	if err != nil {
		return err
	}
	var record rawUsageCommit
	if err := codec.UnmarshalRecord(payload, &record); err != nil {
		return fmt.Errorf("compaction usage encoding is invalid")
	}
	if err := validateRawUsageCommit(record); err != nil {
		return fmt.Errorf("compaction raw usage state is invalid")
	}
	raw := decodeMetadata(messageMetadataCommit{Usage: record}).Usage
	normalized, err := raw.normalized()
	if err != nil || normalized != expected {
		return fmt.Errorf("compaction usage does not match provenance")
	}
	return nil
}
