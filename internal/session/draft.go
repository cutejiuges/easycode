package session

import (
	"encoding/json"
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

// NewSessionMetaDraft 创建已验证并编码的当前 session_meta draft。
func NewSessionMetaDraft(payload SessionMetaPayload) (RecordDraft, error) {
	if err := validateSessionMetaPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventSessionMeta, "", "", payload)
}

// NewThreadMetaDraft 创建已验证并编码的当前 thread_meta draft。
func NewThreadMetaDraft(payload ThreadMetaPayload) (RecordDraft, error) {
	if err := validateThreadMetaPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventThreadMeta, payload.ParentThreadID, "", payload)
}

// NewTurnStartedDraft 创建已验证并编码的当前 turn_started draft。
func NewTurnStartedDraft(turnID domain.TurnID, activation string) (RecordDraft, error) {
	if domain.ValidateUUIDv7(activation) != nil {
		return RecordDraft{}, fmt.Errorf("invalid turn activation")
	}
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventTurnStarted, "", turnID, TurnStartedPayload{ActivationID: activation})
}

// NewProviderNativeCommitDraft 创建已验证并编码的当前 provider_native_commit draft。
func NewProviderNativeCommitDraft(turnID domain.TurnID, payload NativeCommitPayload) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	if payload.Agent != nil && payload.Agent.TurnID != turnID {
		return RecordDraft{}, fmt.Errorf("mismatched subagent delivery turn")
	}
	if payload.Async != nil && payload.Async.TurnID != turnID {
		return RecordDraft{}, fmt.Errorf("mismatched async delivery turn")
	}
	if err := validateNativeCommitPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	payload.Payload = append(json.RawMessage(nil), payload.Payload...)
	return encodeDraft(EventProviderNativeCommit, "", turnID, payload)
}

// NewSampleUsageDraft 创建已验证并编码的当前 sample_usage draft。
func NewSampleUsageDraft(turnID domain.TurnID, usage domain.SampleUsage) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	payload, err := NewSampleUsagePayload(usage)
	if err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventSampleUsage, "", turnID, payload)
}

// NewToolBatchRejectedDraft 不创建任何可执行的工具调用。
func NewToolBatchRejectedDraft(turn domain.TurnID, payload ToolBatchRejectedPayload) (RecordDraft, error) {
	if err := payload.validate(turn); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolBatchRejected, "", turn, payload)
}

// NewToolCallReadyDraft 创建完整参数已经durable前待写入的调用事实。
func NewToolCallReadyDraft(turnID domain.TurnID, invocation tool.Invocation, sampleIndex uint32, callIndex uint32) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	if err := invocation.Validate(); err != nil {
		return RecordDraft{}, fmt.Errorf("tool invocation is invalid: %w", err)
	}
	payload := ToolCallReadyPayload{
		InvocationID: invocation.InvocationID(), ProviderCallID: invocation.ProviderCallID(),
		SampleIndex: sampleIndex, CallIndex: callIndex, Capability: invocation.Capability(), WireKind: invocation.WireKind(),
	}
	switch invocation.Capability() {
	case tool.CapabilityMCP:
		v, _ := invocation.MCP()
		evidence := v.Input().Evidence()
		payload.MCPInput = &evidence
	case tool.CapabilityAgent:
		v, _ := invocation.Agent()
		payload.AgentInput = &v
	case tool.CapabilityTaskProgress:
		v, _ := invocation.Task()
		input := v.Input()
		payload.TaskInput = &input
	case tool.CapabilityQuestion:
		v, _ := invocation.Question()
		input := v.Input()
		payload.QuestionInput = &input
	case tool.CapabilitySkill:
		v, _ := invocation.Skill()
		payload.SkillInput = encodeSkillInput(v.Input())
	case tool.CapabilityReadArtifact:
		v, _ := invocation.ReadArtifact()
		i := v.Input()
		payload.ReadArtifactInput = &ReadArtifactInputPayload{ID: i.ID(), Offset: i.Offset(), Limit: i.Limit()}
	case tool.CapabilityExec:
		value, _ := invocation.Exec()
		input := value.Input()
		payload.ExecInput = &ExecInputPayload{Command: input.Command(), Workdir: input.Workdir(), TimeoutMillis: input.TimeoutMillis()}
	case tool.CapabilityRead:
		value, _ := invocation.Read()
		input := value.Input()
		payload.ReadInput = &ReadInputPayload{FilePath: input.FilePath(), Offset: input.Offset(), Limit: input.Limit()}
	case tool.CapabilityGlob:
		value, _ := invocation.Glob()
		input := value.Input()
		payload.GlobInput = &GlobInputPayload{Pattern: input.Pattern(), Path: input.Path(), Limit: input.Limit()}
	case tool.CapabilityGrep:
		value, _ := invocation.Grep()
		input := value.Input()
		payload.GrepInput = &GrepInputPayload{
			Pattern: input.Pattern(), Path: input.Path(), Glob: input.Glob(), OutputMode: input.OutputMode(),
			CaseInsensitive: input.CaseInsensitive(), BeforeContext: input.BeforeContext(), AfterContext: input.AfterContext(), Limit: input.Limit(),
		}
	case tool.CapabilityWrite:
		value, _ := invocation.Write()
		if input := value.Input(); input.CreateOnly() {
			payload.CreateInput = &CreateInputPayload{Source: input.Source(), FilePath: input.FilePath(), Content: input.Content()}
		} else {
			payload.WriteInput = &WriteInputPayload{FilePath: input.FilePath(), Content: input.Content()}
		}
	case tool.CapabilityPatch:
		value, _ := invocation.Patch()
		input := value.Input()
		replacements := input.Replacements()
		encoded := make([]PatchReplacementPayload, len(replacements))
		for index, replacement := range replacements {
			encoded[index] = PatchReplacementPayload{OldText: replacement.OldText(), NewText: replacement.NewText(), ReplaceAll: replacement.ReplaceAll(), LineBased: replacement.LineBased()}
		}
		payload.PatchInput = &PatchInputPayload{FilePath: input.FilePath(), Replacements: encoded}
	}
	if _, err := payload.Domain(); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolCallReady, "", turnID, payload)
}

// NewToolApprovalDecidedDraft 创建在任何Patch或Exec执行前必须Sync的批准事实。
func NewToolApprovalDecidedDraft(turnID domain.TurnID, payload ToolApprovalDecidedPayload) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	if err := validateToolApprovalDecidedPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolApprovalDecided, "", turnID, payload)
}

// NewToolExecutionStartedDraft 创建executor接收前必须单独Sync的事实。
func NewToolExecutionStartedDraft(turnID domain.TurnID, invocationID tool.InvocationID) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	payload := ToolExecutionStartedPayload{InvocationID: invocationID}
	if err := validateToolExecutionStartedPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolExecutionStarted, "", turnID, payload)
}

// NewToolCallResultDraft 创建冻结模型输出的工具终态事实。
func NewToolCallResultDraft(turnID domain.TurnID, result tool.InvocationResult) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	if err := tool.ValidateFrozenResult(result); err != nil {
		return RecordDraft{}, fmt.Errorf("tool result is invalid: %w", err)
	}
	payload := ToolCallResultPayload{
		PreFeedback:  result.PreFeedback(),
		Budget:       result.Budget(),
		InvocationID: result.InvocationID(), Capability: result.Capability(), WireKind: result.WireKind(), Status: result.Status(), Code: result.Code(), Preview: result.Preview().Text(),
	}
	switch result.Capability() {
	case tool.CapabilityMCP:
		m := result.MCPMetadata()
		payload.MCPMetadata = &m
	case tool.CapabilityAgent:
		v := result.AgentResult()
		payload.AgentMetadata = &v
	case tool.CapabilityTaskProgress:
		payload.TaskMetadata = encodeTaskResult(result)
	case tool.CapabilityQuestion:
		m := result.QuestionMetadata()
		payload.QuestionMetadata = &m
	case tool.CapabilitySkill:
		m := &SkillResultPayload{Input: *encodeSkillInput(result.SkillInput())}
		if a, ok := result.SkillAttachment(); ok {
			m.Attachment = &a
		}
		payload.SkillMetadata = m
	case tool.CapabilityReadArtifact:
		i := result.ReadArtifactInput()
		m := &ReadArtifactResultPayload{Input: ReadArtifactInputPayload{ID: i.ID(), Offset: i.Offset(), Limit: i.Limit()}}
		if page, ok := result.ArtifactPage(); ok {
			m.Page = &page
		}
		payload.ReadArtifactMetadata = m
	case tool.CapabilityExec:
		metadata := execMetadataPayload(result.ExecMetadata())
		payload.ExecMetadata = &metadata
	case tool.CapabilityRead:
		metadata := result.ReadMetadata()
		payload.ReadMetadata = &ReadResultMetadataPayload{
			RelativePath: metadata.RelativePath(), RequestedOffset: metadata.RequestedOffset(),
			RequestedLimit: metadata.RequestedLimit(), StartLine: metadata.StartLine(), EndLine: metadata.EndLine(),
			ReachedEOF: metadata.ReachedEOF(), LongLineTruncated: metadata.LongLineTruncated(),
			OutputTruncated: metadata.OutputTruncated(),
		}
	case tool.CapabilityGlob:
		metadata := result.GlobMetadata()
		payload.GlobMetadata = encodeGlobMetadata(metadata)
		payload.GlobMetadata.Saving = result.SearchSaving()
	case tool.CapabilityGrep:
		metadata := result.GrepMetadata()
		payload.GrepMetadata = encodeGrepMetadata(metadata)
		payload.GrepMetadata.Saving = result.SearchSaving()
	case tool.CapabilityWrite:
		m := result.WriteMetadata()
		payload.WriteMetadata = &WriteResultMetadataPayload{RelativePath: m.RelativePath(), Operation: m.Operation(), Bytes: m.Bytes(), Lines: m.Lines(), CreatedDirectories: m.CreatedDirectories()}
	case tool.CapabilityPatch:
		metadata := result.PatchMetadata()
		payload.PatchMetadata = &PatchResultMetadataPayload{RelativePath: metadata.RelativePath(), ReplacementCount: metadata.ReplacementCount(), AddedLines: metadata.AddedLines(), RemovedLines: metadata.RemovedLines()}
	}
	if err := validateToolCallResultPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolCallResult, "", turnID, payload)
}

// NewTurnCompletedDraft 创建已验证并编码的当前 turn_completed draft。
func NewTurnCompletedDraft(turnID domain.TurnID) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventTurnCompleted, "", turnID, TurnCompletedPayload{})
}

// NewTurnFailedDraft 创建已验证并编码的当前 turn_failed draft。
func NewTurnFailedDraft(turnID domain.TurnID, payload TurnFailedPayload) (RecordDraft, error) {
	if err := validateTurnID(turnID); err != nil {
		return RecordDraft{}, err
	}
	if err := validateTurnFailedPayload(payload); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventTurnFailed, "", turnID, payload)
}

func encodeDraft[T recordPayload](
	kind EventKind,
	parentThreadID domain.ThreadID,
	turnID domain.TurnID,
	payload T,
) (RecordDraft, error) {
	descriptor, exists := descriptorByKind(kind)
	if !exists {
		return RecordDraft{}, fmt.Errorf("unsupported session event kind")
	}
	encoded, err := codec.MarshalStable(payload)
	if err != nil {
		return RecordDraft{}, fmt.Errorf("marshal session payload: %w", err)
	}
	if len(encoded) > MaxRecordBytes {
		return RecordDraft{}, errRecordSizeLimit
	}
	if len(encoded) == 0 {
		return RecordDraft{}, fmt.Errorf("session payload is empty")
	}
	return RecordDraft{
		descriptor: descriptor, parentThreadID: parentThreadID, turnID: turnID,
		payload: append(json.RawMessage(nil), encoded...),
	}, nil
}

func (draft RecordDraft) validate() error {
	descriptor, exists := descriptorByKind(draft.descriptor.Kind)
	if !exists || descriptor != draft.descriptor {
		return fmt.Errorf("session draft descriptor is invalid")
	}
	if len(draft.payload) == 0 || len(draft.payload) > MaxRecordBytes || !codec.Valid(draft.payload) {
		return fmt.Errorf("session draft payload is invalid")
	}
	if err := validateDraftPlacement(draft); err != nil {
		return err
	}
	return validateDraftPayload(draft)
}

func (draft RecordDraft) clone() RecordDraft {
	draft.payload = draft.PayloadBytes()
	return draft
}

func validateDraftPlacement(draft RecordDraft) error {
	switch draft.descriptor.Kind {
	case EventHookRunStarted, EventHookRunFinished:
		if draft.parentThreadID != "" || draft.turnID != "" && !draft.turnID.Valid() {
			return fmt.Errorf("invalid hook run placement")
		}
	case EventSessionStartHookPlanned, EventSessionStartHookStarted, EventSessionStartHookFinished, EventSessionStartHookClosed:
		// 当前 typed payload 核对激活和压缩各自的 turn 规则。
		if draft.parentThreadID != "" {
			return fmt.Errorf("session start draft placement is invalid")
		}
	case EventForkSummaryStarted, EventForkSummaryFinished, EventCompactionStarted, EventPreCompactHookStarted, EventPreCompactHookFinished, EventPreCompactHookDecided, EventCompactionCompleted, EventCompactionFailed,
		EventPostCompactHookStarted, EventPostCompactHookFinished, EventPostCompactHookClosed:
		if draft.turnID != "" || draft.parentThreadID != "" {
			return fmt.Errorf("compaction draft placement is invalid")
		}
	case EventSessionMeta, EventSessionTitleUpdated:
		if draft.parentThreadID != "" || draft.turnID != "" {
			return fmt.Errorf("session metadata draft placement is invalid")
		}
	case EventThreadMeta:
		if draft.turnID != "" {
			return fmt.Errorf("thread metadata draft placement is invalid")
		}
	case EventAgentCreated, EventThreadForked, EventThreadSummaryForked:
		if draft.turnID != "" || !draft.parentThreadID.Valid() {
			return fmt.Errorf("thread fork draft placement is invalid")
		}
	case EventPromptSubmitHookPlanned, EventPromptSubmitHookDecided, EventPromptSubmitHookClosed,
		EventTurnStopHookPlanned, EventTurnStopHookDecided, EventToolPostHookPlanned, EventToolPostHookCompleted, EventToolHookGatePlanned, EventHookExecutionStarted, EventHookExecutionFinished, EventToolHookGateDecided, EventTurnInputsCommitted, EventTurnStarted, EventProviderNativeCommit, EventSampleUsage, EventToolBatchRejected, EventToolCallReady,
		EventToolApprovalDecided, EventToolExecutionStarted, EventToolCallResult, EventBackgroundAgentFinished, EventBackgroundExecFinished, EventAgentFinished, EventTurnCompleted, EventTurnFailed:
		if draft.parentThreadID != "" || !draft.turnID.Valid() {
			return fmt.Errorf("turn draft placement is invalid")
		}
	default:
		return fmt.Errorf("session draft event kind is invalid")
	}
	return nil
}

func validateDraftPayload(draft RecordDraft) error {
	record := Record{
		TurnID:    draft.turnID,
		EventKind: draft.descriptor.Kind, Payload: draft.PayloadBytes(),
	}
	if record.EventKind == EventThreadSummaryForked {
		_, err := decodeSummaryOrigin(record)
		return err
	}
	if record.EventKind == EventThreadForked {
		_, err := decodeThreadForkedPayload(record.Payload)
		return err
	}
	if record.EventKind != EventThreadMeta {
		return decodeKnownRecord(record)
	}
	payload, err := DecodeThreadMetaPayload(record)
	if err == nil && payload.ParentThreadID != draft.parentThreadID {
		return fmt.Errorf("thread metadata parent does not match draft")
	}
	return err
}

func validateTurnID(turnID domain.TurnID) error {
	if !turnID.Valid() {
		return fmt.Errorf("session turn ID is invalid")
	}
	return nil
}

func execMetadataPayload(m tool.ExecResultMetadata) ExecResultMetadataPayload {
	exit, known := m.ExitCode()
	payload := ExecResultMetadataPayload{Workdir: m.Workdir(), ExitCode: exit, ExitKnown: known, DurationMillis: m.DurationMillis(), StdoutObserved: m.Stdout().ObservedBytes(), StdoutRetained: m.Stdout().RetainedBytes(), StderrObserved: m.Stderr().ObservedBytes(), StderrRetained: m.Stderr().RetainedBytes(), TimedOut: m.TimedOut(), Cancelled: m.Cancelled(), Truncated: m.OutputTruncated()}
	payload.StdoutSaving = m.StdoutSaving()
	payload.StderrSaving = m.StderrSaving()
	return payload
}
