package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/transport"
)

var _ provider.CompactionKernel = (*Conversation)(nil)
var _ provider.ForkSummaryGenerator = (*Conversation)(nil)

type checkpointPayload struct {
	Summary      NativeItem               `json:"summary"`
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
	if last.Kind == nativeHistorySample && len(functionCalls(last.Outputs)) != 0 {
		return provider.CompactionSource{}, fmt.Errorf("compaction cannot cover pending tool calls")
	}
	items := make([]NativeItem, 0, max(len(entries)-offset, 0))
	for _, entry := range snapshot.RequestEntries() {
		for item := range nativeRequestItems(entry) {
			items = append(items, item)
		}
	}
	canonical, err := codec.MarshalCanonical(items, provider.MaxNativeCommitBytes)
	if err != nil {
		return provider.CompactionSource{}, err
	}
	return snapshot.CompactionSource(domain.ProviderOpenAI, responsesWire, model, canonical.SHA256())
}

func (conversation *Conversation) compileCompactionRequest(window nativeWindowSnapshot, input provider.CompactionInput) (codec.CanonicalJSON, error) {
	plan, err := conversation.planCompactionRequest(window, input)
	if err != nil {
		return codec.CanonicalJSON{}, err
	}
	return plan.preflightFull(conversation.provider.config.CachePolicy.Transport() == domain.OpenAIWebSocketAuto && !conversation.httpFallback.Load())
}

func (conversation *Conversation) planCompactionRequest(window nativeWindowSnapshot, input provider.CompactionInput) (samplingRequestPlan, error) {
	if err := input.Validate(); err != nil {
		return samplingRequestPlan{}, err
	}
	plan, err := conversation.planSamplingRequest(window, input.Sampling())
	if err != nil {
		return samplingRequestPlan{}, err
	}
	plan.purpose = domain.RequestSummary
	plan.request.ToolChoice = "none"
	plan.request.MaxOutputTokens = input.OutputTokens()
	plan.request.Input = append(plan.request.Input, NewUserItem(provider.CompactionPrompt(input.Instructions())))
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
	request, err := plan.body()
	if err != nil {
		return provider.CompactionStream{}, provider.NewCompactionError(provider.CompactionRequestFailed)
	}
	streamCtx, cancel := context.WithCancel(ctx)
	evidence, err := plan.evidence()
	if err != nil {
		cancel()
		return provider.CompactionStream{}, err
	}
	comparison := evidence.Compare(conversation.baseline)
	stream, selection, cleanup, err := conversation.startRequest(streamCtx, plan, request, comparison)
	if err != nil {
		err = provider.CompactionNetworkError(ctx)
		cleanup()
		cancel()
		return provider.CompactionStream{}, err
	}
	catalog, _, _ := input.Sampling().ToolCatalog()
	reducer := newResponsesStreamReducer(catalog)
	var evidenceForFork forkStreamEvidence
	generation := func() nativeHistoryEntry {
		return nativeHistoryEntry{Kind: nativeHistorySample, Outputs: reducer.outputItems(), Usage: reducer.rawUsage()}
	}
	return provider.CompactionStream{
		Messages: stream, Cancel: cancel, Cleanup: cleanup,
		Reduce: func(event transport.SSEEvent) (bool, error) {
			if err := evidenceForFork.observe(event); err != nil {
				return false, err
			}
			result, err := reducer.reduce(event)
			if err != nil || (result.native != nil && (result.native.Type == "function_call" || result.native.Type == "custom_tool_call")) {
				return false, provider.NewCompactionError(provider.CompactionInvalidResponse)
			}
			return result.completed, nil
		},
		ForkSummary: func(source provider.CompactionSource) (provider.ForkSummaryResult, error) {
			entry := generation()
			if !reducer.completionConfirmed || reducer.completionError || validateCompactionGeneration(entry) != nil || !completeForkMessages(entry) || !evidenceForFork.matches(entry) {
				return provider.ForkSummaryResult{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
			}
			return provider.CompleteForkSummary(source, entry.Usage.normalized, entry.compactionUsage, func() (domain.ContextSummary, error) {
				return selectForkSummary(entry)
			})
		},
		Checkpoint: func(id domain.CompactionID, source provider.VerifiedCompactionSource) (*provider.PreparedCompaction, error) {
			receipt, err := conversation.describeRequest(request, evidence, comparison, plan.purpose)
			if err == nil {
				receipt, err = selection.apply(receipt)
			}
			if err != nil {
				return nil, err
			}
			return conversation.prepareCheckpoint(input.Scope(), id, source, generation(), receipt, input.TaskProgress())
		},
	}, nil
}

func (entry nativeHistoryEntry) compactionUsage() ([]byte, error) {
	return codec.MarshalStable(encodeRawUsage(entry.Usage))
}

func validateCompactionGeneration(generation nativeHistoryEntry) error {
	if err := validateNativeHistoryEntry(generation); err != nil {
		return provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	for _, item := range generation.Outputs {
		if !validSummaryOutput(item.Type, item.Content) {
			return provider.NewCompactionError(provider.CompactionInvalidResponse)
		}
	}
	return nil
}

// 起始消息中的拒答不能被后续同一项的正常文本覆盖。空内容留给完成帧补齐。
func validSummaryOutput(kind string, content []ContentPart) bool {
	if kind != "message" {
		return kind == "reasoning"
	}
	for _, part := range content {
		if part.Type != "output_text" {
			return false
		}
	}
	return true
}

// 在线响应和已保存的消息都要检查原始状态。缺失阶段与显式空值不同，损坏的文本段不能静默跳过。
func completeForkMessages(generation nativeHistoryEntry) bool {
	for _, item := range generation.Outputs {
		if item.Type == "reasoning" {
			continue
		}
		var fields struct {
			Status  json.RawMessage `json:"status"`
			Phase   json.RawMessage `json:"phase"`
			Content []struct {
				Text *string `json:"text"`
			} `json:"content"`
		}
		if codec.UnmarshalExactFields(item.Raw, &fields) != nil || !completedStatus(fields.Status) || item.Phase == "" && len(fields.Phase) != 0 {
			return false
		}
		for _, part := range fields.Content {
			if part.Text == nil {
				return false
			}
		}
	}
	return true
}

// 只从已核验完整的原生输出选文，未标注阶段和显式终答不能同时参与。
func selectForkSummary(generation nativeHistoryEntry) (domain.ContextSummary, error) {
	var answer *NativeItem
	for i := range generation.Outputs {
		item := &generation.Outputs[i]
		if item.Type == "reasoning" {
			continue
		}
		switch item.Phase {
		case "commentary", "partial_answer":
			continue
		case "", "final_answer":
		default:
			return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
		}
		if answer != nil {
			return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
		}
		answer = item
	}
	if answer == nil {
		return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	return domain.NewContextSummary(projectItemText(*answer, "assistant", "output_text"))
}

func compactionSummary(generation nativeHistoryEntry) (domain.ContextSummary, error) {
	if err := validateCompactionGeneration(generation); err != nil {
		return domain.ContextSummary{}, err
	}
	summary, err := domain.NewContextSummary(projectAssistantText(generation.Outputs))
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
	native := NewUserItem(wrapped)
	payload, err := codec.MarshalStable(checkpointPayload{Summary: native, Generation: encoded.Payload(), TaskProgress: tasks.Clone()})
	if err != nil {
		return nil, err
	}
	summaryEntry := nativeHistoryEntry{Kind: nativeHistoryUserInputs, UserInputs: []NativeItem{native}}
	return provider.PrepareCheckpoint(scope, id, source, receipt, &conversation.operations, provider.CheckpointCandidate{
		Family: conversation.Family(), Payload: payload, Summary: summary,
		Usage: generation.Usage.normalized,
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

func decodeCheckpoint(checkpoint provider.CheckpointEnvelope) (provider.DecodedCheckpoint[nativeHistoryEntry], error) {
	evidence, _, err := readCheckpoint(checkpoint)
	return evidence, err
}

// SelectForkSummary 先按安装时的完整正文核对包装，再从同一份原生生成选取终答。
func (*HistoryReader) SelectForkSummary(checkpoint provider.CheckpointEnvelope) (domain.ContextSummary, error) {
	_, generation, err := readCheckpoint(checkpoint)
	if err != nil {
		return domain.ContextSummary{}, err
	}
	if !completeForkMessages(generation) {
		return domain.ContextSummary{}, provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	return selectForkSummary(generation)
}

func readCheckpoint(checkpoint provider.CheckpointEnvelope) (provider.DecodedCheckpoint[nativeHistoryEntry], nativeHistoryEntry, error) {
	var evidence provider.DecodedCheckpoint[nativeHistoryEntry]
	if checkpoint.Source().Family() != domain.ProviderOpenAI || checkpoint.Source().Wire() != responsesWire {
		return evidence, nativeHistoryEntry{}, fmt.Errorf("checkpoint boundary is incompatible")
	}
	var payload checkpointPayload
	if err := codec.DecodeObject(checkpoint.Payload(), &payload, "summary", "generation", "task_progress"); err != nil {
		return evidence, nativeHistoryEntry{}, fmt.Errorf("checkpoint payload is invalid")
	}
	evidence.Tasks = payload.TaskProgress
	if err := evidence.Tasks.Validate(); err != nil {
		return evidence, nativeHistoryEntry{}, fmt.Errorf("checkpoint task progress is invalid")
	}
	envelope, err := provider.NewNativeCommitEnvelope(domain.ProviderOpenAI, responsesWire, payload.Generation)
	if err != nil {
		return evidence, nativeHistoryEntry{}, err
	}
	generation, err := decodeNativeCommit(envelope)
	if err != nil {
		return evidence, nativeHistoryEntry{}, err
	}
	summary, err := compactionSummary(generation)
	if err != nil {
		return evidence, nativeHistoryEntry{}, fmt.Errorf("checkpoint summary does not match generation")
	}
	wrapped, err := provider.WrapScopedTaskContextSummary(summary, checkpoint.Scope(), payload.TaskProgress)
	if err != nil {
		return evidence, nativeHistoryEntry{}, err
	}
	expected, err := codec.MarshalCanonical(NewUserItem(wrapped), provider.MaxNativeCommitBytes)
	if err != nil {
		return evidence, nativeHistoryEntry{}, err
	}
	actual, err := codec.MarshalCanonical(payload.Summary, provider.MaxNativeCommitBytes)
	if err != nil || string(expected.Bytes()) != string(actual.Bytes()) {
		return evidence, nativeHistoryEntry{}, fmt.Errorf("checkpoint native summary is invalid")
	}
	usage, err := generation.Usage.normalized()
	if err != nil {
		return evidence, nativeHistoryEntry{}, err
	}
	evidence.Replacement = nativeHistoryEntry{Kind: nativeHistoryUserInputs, UserInputs: []NativeItem{payload.Summary.clone()}}
	evidence.Summary, evidence.Usage = summary, usage
	return evidence, generation, nil
}

func validateCompactionUsage(envelope provider.NativeCommitEnvelope, expected domain.SampleUsage) error {
	payload, err := provider.CompactionUsagePayload(envelope, domain.ProviderOpenAI, responsesWire)
	if err != nil {
		return err
	}
	var record rawUsageCommit
	if err := codec.UnmarshalRecord(payload, &record); err != nil {
		return fmt.Errorf("compaction usage encoding is invalid")
	}
	raw, err := decodeRawUsage(&record)
	if err != nil {
		return err
	}
	normalized, err := raw.normalized()
	if err != nil || normalized != expected {
		return fmt.Errorf("compaction usage does not match provenance")
	}
	return nil
}

// 普通归并器只跟踪已知输出项，且以 output_item.done 为原生事实。跨协议披露还要排除
// 不允许的起始项，以及与已完成项矛盾的终帧快照。这些临时证据不参与本地切窗或持久化。
type forkStreamEvidence struct {
	unsupported bool
	output      json.RawMessage
}

func (e *forkStreamEvidence) observe(event transport.SSEEvent) error {
	var envelope struct {
		Type string `json:"type"`
		Item struct {
			Type    string        `json:"type"`
			Role    string        `json:"role"`
			Content []ContentPart `json:"content"`
		} `json:"item"`
		Part struct {
			Type string `json:"type"`
		} `json:"part"`
		Response struct {
			Status     string          `json:"status"`
			Incomplete json.RawMessage `json:"incomplete_details"`
			Output     json.RawMessage `json:"output"`
		} `json:"response"`
	}
	if codec.UnmarshalExactFields([]byte(event.Data), &envelope) != nil {
		return provider.NewCompactionError(provider.CompactionInvalidResponse)
	}
	switch envelope.Type {
	case "response.output_item.added":
		item := envelope.Item
		if !validSummaryOutput(item.Type, item.Content) || (item.Type == "message" && item.Role != "" && item.Role != "assistant") {
			e.unsupported = true
		}
	case "response.content_part.added", "response.content_part.done":
		if envelope.Part.Type == "refusal" {
			e.unsupported = true
		}
	case "response.refusal.delta", "response.refusal.done", "response.incomplete", "response.failed":
		return provider.NewCompactionError(provider.CompactionInvalidResponse)
	case "response.completed":
		e.output = envelope.Response.Output
		if (envelope.Response.Status != "" && envelope.Response.Status != "completed") || (len(envelope.Response.Incomplete) != 0 && string(envelope.Response.Incomplete) != "null") {
			return provider.NewCompactionError(provider.CompactionInvalidResponse)
		}
	}
	return nil
}

func (e forkStreamEvidence) matches(entry nativeHistoryEntry) bool {
	if e.unsupported || len(e.output) == 0 {
		return !e.unsupported
	}
	snapshot := nativeHistoryEntry{Kind: nativeHistorySample}
	if codec.UnmarshalExactFields(e.output, &snapshot.Outputs) != nil || len(snapshot.Outputs) != len(entry.Outputs) ||
		validateCompactionGeneration(snapshot) != nil || !completeForkMessages(snapshot) {
		return false
	}
	for i, item := range snapshot.Outputs {
		done := entry.Outputs[i]
		if item.Type != done.Type || item.ID != "" && done.ID != "" && item.ID != done.ID {
			return false
		}
		if item.Type == "message" && (item.Phase != done.Phase || !slices.Equal(item.Content, done.Content)) {
			return false
		}
	}
	return true
}
