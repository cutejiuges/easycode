package session

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/secret"
	"easycode/internal/tool"
)

// DecodeSessionMetaPayload 严格解码并验证 session_meta 当前 payload。
func DecodeSessionMetaPayload(record Record) (SessionMetaPayload, error) {
	payload, err := decodeKnownPayload[SessionMetaPayload](record, EventSessionMeta)
	if err != nil {
		return SessionMetaPayload{}, err
	}
	if err := validateSessionMetaPayload(payload); err != nil {
		return SessionMetaPayload{}, err
	}
	return payload, nil
}

// DecodeThreadMetaPayload 严格解码并验证 thread_meta 当前 payload。
func DecodeThreadMetaPayload(record Record) (ThreadMetaPayload, error) {
	payload, err := decodeKnownPayload[ThreadMetaPayload](record, EventThreadMeta)
	if err != nil {
		return ThreadMetaPayload{}, err
	}
	if err := validateThreadMetaPayload(payload); err != nil {
		return ThreadMetaPayload{}, err
	}
	return payload, nil
}

// DecodeTurnStartedPayload 严格解码并验证 turn_started 当前 payload。
func DecodeTurnStartedPayload(record Record) (TurnStartedPayload, error) {
	v, err := decodeKnownPayload[TurnStartedPayload](record, EventTurnStarted)
	if err != nil || domain.ValidateUUIDv7(v.ActivationID) != nil {
		return v, fmt.Errorf("invalid turn activation")
	}
	return v, nil
}

// DecodeNativeCommitPayload 严格解码并验证 provider_native_commit 当前 payload。
func DecodeNativeCommitPayload(record Record) (NativeCommitPayload, error) {
	payload, err := decodeKnownPayload[NativeCommitPayload](record, EventProviderNativeCommit)
	if err != nil {
		return NativeCommitPayload{}, err
	}
	if err := validateNativeCommitPayload(payload); err != nil {
		return NativeCommitPayload{}, err
	}
	if d := payload.Agent; d != nil && (record.TurnID != d.TurnID || record.BatchSize != 0 && (record.BatchSize != 1 || record.BatchIndex != 0 || record.ThreadID != d.Thread || record.Sequence <= d.Finished)) {
		return NativeCommitPayload{}, fmt.Errorf("invalid subagent delivery placement")
	}
	if payload.Async != nil && !validAsyncRecord(record, *payload.Async) {
		return NativeCommitPayload{}, fmt.Errorf("invalid async delivery placement")
	}
	payload.Payload = append(json.RawMessage(nil), payload.Payload...)
	return payload, nil
}

// DecodeSampleUsagePayload 严格解码并验证 sample_usage 当前 payload。
func DecodeSampleUsagePayload(record Record) (SampleUsagePayload, error) {
	payload, err := decodeKnownPayload[SampleUsagePayload](record, EventSampleUsage)
	if err != nil {
		return SampleUsagePayload{}, err
	}
	if _, err := payload.Domain(); err != nil {
		return SampleUsagePayload{}, err
	}
	return payload, nil
}

func (p ToolBatchRejectedPayload) validate(turn domain.TurnID) error {
	sample := domain.AssistantSampleReference{TurnID: turn, SampleIndex: p.SampleIndex}
	if err := sample.Validate(); err != nil {
		return err
	}
	return tool.ValidateRejectedCalls(p.Provider, p.Calls)
}

// DecodeToolBatchRejectedPayload 严格检查成员、索引和封闭的错误模板。
func DecodeToolBatchRejectedPayload(record Record) (ToolBatchRejectedPayload, error) {
	p, err := decodeKnownPayload[ToolBatchRejectedPayload](record, EventToolBatchRejected)
	if err != nil {
		return ToolBatchRejectedPayload{}, err
	}
	return p, p.validate(record.TurnID)
}

// DecodeToolCallReadyPayload 严格解码并验证tool_call_ready payload。
func DecodeToolCallReadyPayload(record Record) (ToolCallReadyPayload, error) {
	payload, err := decodeKnownPayload[ToolCallReadyPayload](record, EventToolCallReady)
	if err != nil {
		return ToolCallReadyPayload{}, err
	}
	if _, err := payload.Domain(); err != nil {
		return ToolCallReadyPayload{}, err
	}
	return payload, nil
}

// Domain 重建已经分配 identity 的强类型工具调用。
func (payload ToolCallReadyPayload) Domain() (tool.Invocation, error) {
	if payload.Capability != tool.CapabilityMCP && payload.MCPInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected MCP input")
	}
	if payload.Capability != tool.CapabilityAgent && payload.AgentInput != nil || payload.Capability != tool.CapabilityTaskProgress && payload.TaskInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected task input")
	}
	if payload.Capability != tool.CapabilityQuestion && payload.QuestionInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected question input")
	}
	if payload.Capability != tool.CapabilitySkill && payload.SkillInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected Skill input")
	}
	if payload.Capability != tool.CapabilityReadArtifact && payload.ReadArtifactInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected artifact input")
	}
	if payload.Capability != tool.CapabilityExec && payload.ExecInput != nil {
		return tool.Invocation{}, fmt.Errorf("unexpected Exec input")
	}
	if !payload.InvocationID.Valid() || !payload.ProviderCallID.Valid() || !payload.WireKind.Valid() || payload.SampleIndex >= 16 || payload.CallIndex >= 64 {
		return tool.Invocation{}, fmt.Errorf("tool call ready payload is invalid")
	}
	if payload.Capability != tool.CapabilityWrite && (payload.WriteInput != nil || payload.CreateInput != nil) {
		return tool.Invocation{}, fmt.Errorf("unexpected Write input")
	}
	var ready tool.ReadyCall
	var err error
	switch payload.Capability {
	case tool.CapabilityMCP:
		if payload.MCPInput == nil || payload.WireKind != tool.WireStructured || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid MCP ready payload")
		}
		input, e := payload.MCPInput.Restore()
		if e != nil {
			return tool.Invocation{}, e
		}
		ready, err = tool.NewMCPReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityAgent:
		if payload.AgentInput == nil || payload.WireKind != tool.WireStructured || payload.QuestionInput != nil || payload.SkillInput != nil || payload.ReadArtifactInput != nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.WriteInput != nil || payload.ExecInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid agent ready")
		}
		ready, err = tool.NewAgentReadyCall(payload.ProviderCallID, *payload.AgentInput)
	case tool.CapabilityTaskProgress:
		if payload.TaskInput == nil || payload.WireKind != tool.WireStructured || payload.QuestionInput != nil || payload.SkillInput != nil || payload.ReadArtifactInput != nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.WriteInput != nil || payload.ExecInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid task input union")
		}
		ready, err = tool.NewTaskReadyCall(payload.ProviderCallID, payload.TaskInput.Clone())
	case tool.CapabilityQuestion:
		if payload.QuestionInput == nil || payload.WireKind != tool.WireStructured || payload.SkillInput != nil || payload.ReadArtifactInput != nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.WriteInput != nil || payload.ExecInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid question input union")
		}
		ready, err = tool.NewQuestionReadyCall(payload.ProviderCallID, *payload.QuestionInput)
	case tool.CapabilitySkill:
		if payload.SkillInput == nil || payload.WireKind != tool.WireStructured || payload.ReadArtifactInput != nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.ExecInput != nil || payload.WriteInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid Skill input union")
		}
		input, e := payload.SkillInput.Domain()
		if e != nil {
			return tool.Invocation{}, e
		}
		ready, err = tool.NewSkillReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityReadArtifact:
		if payload.WireKind != tool.WireStructured || payload.ReadArtifactInput == nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.WriteInput != nil || payload.ExecInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid artifact input union")
		}
		w := payload.ReadArtifactInput
		input, e := tool.NewReadArtifactInput(w.ID, w.Offset, w.Limit)
		if e != nil {
			return tool.Invocation{}, e
		}
		ready, err = tool.NewReadArtifactReadyCall(payload.ProviderCallID, input)

	case tool.CapabilityExec:
		if payload.WireKind != tool.WireStructured || payload.ExecInput == nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil || payload.ExecInput.TimeoutMillis < tool.MinExecTimeoutMillis {
			return tool.Invocation{}, fmt.Errorf("invalid Exec ready payload")
		}
		input, inputErr := tool.NewExecInput(payload.ExecInput.Command, payload.ExecInput.Workdir, payload.ExecInput.TimeoutMillis)
		if inputErr != nil {
			return tool.Invocation{}, inputErr
		}
		ready, err = tool.NewExecReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityRead:
		if payload.WireKind != tool.WireStructured || payload.ReadInput == nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready payload does not match Read capability")
		}
		input, inputErr := tool.NewReadInput(payload.ReadInput.FilePath, payload.ReadInput.Offset, payload.ReadInput.Limit)
		if inputErr != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready Read input is invalid: %w", inputErr)
		}
		ready, err = tool.NewReadReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityGlob:
		if payload.WireKind != tool.WireStructured || payload.GlobInput == nil || payload.ReadInput != nil || payload.GrepInput != nil || payload.PatchInput != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready payload does not match Glob capability")
		}
		input, inputErr := tool.NewGlobInput(payload.GlobInput.Pattern, payload.GlobInput.Path, payload.GlobInput.Limit)
		if inputErr != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready Glob input is invalid: %w", inputErr)
		}
		ready, err = tool.NewGlobReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityGrep:
		if payload.WireKind != tool.WireStructured || payload.GrepInput == nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.PatchInput != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready payload does not match Grep capability")
		}
		value := payload.GrepInput
		input, inputErr := tool.NewGrepInput(value.Pattern, value.Path, value.Glob, value.OutputMode, value.CaseInsensitive, value.BeforeContext, value.AfterContext, value.Limit)
		if inputErr != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready Grep input is invalid: %w", inputErr)
		}
		ready, err = tool.NewGrepReadyCall(payload.ProviderCallID, input)
	case tool.CapabilityPatch:
		if payload.PatchInput == nil || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready payload does not match Patch capability")
		}
		replacements := make([]tool.PatchReplacement, len(payload.PatchInput.Replacements))
		for index, value := range payload.PatchInput.Replacements {
			var replacement tool.PatchReplacement
			var inputErr error
			if value.LineBased {
				oldLines := strings.Split(strings.TrimSuffix(value.OldText, "\n"), "\n")
				var newLines []string
				if value.NewText != "" {
					newLines = strings.Split(strings.TrimSuffix(value.NewText, "\n"), "\n")
				}
				replacement, inputErr = tool.NewPatchLineReplacement(oldLines, newLines)
				if value.ReplaceAll {
					inputErr = fmt.Errorf("line replacement cannot replace all")
				}
			} else {
				replacement, inputErr = tool.NewPatchReplacement(value.OldText, value.NewText, value.ReplaceAll)
			}
			if inputErr != nil {
				return tool.Invocation{}, fmt.Errorf("tool call ready Patch replacement is invalid")
			}
			replacements[index] = replacement
		}
		input, inputErr := tool.NewPatchInput(payload.PatchInput.FilePath, replacements)
		if inputErr != nil {
			return tool.Invocation{}, fmt.Errorf("tool call ready Patch input is invalid")
		}
		ready, err = tool.NewPatchReadyCall(payload.ProviderCallID, payload.WireKind, input)
	case tool.CapabilityWrite:
		if (payload.CreateInput == nil) == (payload.WriteInput == nil) || payload.ReadInput != nil || payload.GlobInput != nil || payload.GrepInput != nil || payload.PatchInput != nil {
			return tool.Invocation{}, fmt.Errorf("invalid Write input union")
		}
		var input tool.WriteInput
		var inputErr error
		if c := payload.CreateInput; c != nil {
			input, inputErr = tool.NewCreateInput(c.Source, c.FilePath, c.Content)
		} else {
			input, inputErr = tool.NewWriteInput(payload.WriteInput.FilePath, payload.WriteInput.Content)
		}
		if inputErr != nil {
			return tool.Invocation{}, inputErr
		}
		ready, err = tool.NewWriteReadyCall(payload.ProviderCallID, input)
	default:
		return tool.Invocation{}, fmt.Errorf("tool call ready capability is invalid")
	}
	if err != nil {
		return tool.Invocation{}, fmt.Errorf("tool call ready identity is invalid: %w", err)
	}
	if ready.WireKind() != payload.WireKind {
		return tool.Invocation{}, fmt.Errorf("tool input wire mismatch")
	}
	return tool.NewInvocation(payload.InvocationID, ready)
}

// DecodeToolApprovalDecidedPayload 严格解码并验证批准事实。
func DecodeToolApprovalDecidedPayload(record Record) (ToolApprovalDecidedPayload, error) {
	payload, err := decodeKnownPayload[ToolApprovalDecidedPayload](record, EventToolApprovalDecided)
	if err != nil {
		return ToolApprovalDecidedPayload{}, err
	}
	if err := validateToolApprovalDecidedPayload(payload); err != nil {
		return ToolApprovalDecidedPayload{}, err
	}
	return payload, nil
}
func validateToolApprovalDecidedPayload(payload ToolApprovalDecidedPayload) error {
	if payload.Metadata.Capability == tool.CapabilityMCP {
		switch payload.Source {
		case ApprovalSourceInteractive:
			if payload.Outcome != tool.ApprovalOutcomeAllowOnce && payload.Outcome != tool.ApprovalOutcomeAbort && payload.Outcome != tool.ApprovalOutcomeDeny || secret.SensitiveText(payload.Feedback) {
				return fmt.Errorf("invalid MCP user decision")
			}
		case ApprovalSourceInterruption:
		case ApprovalSourceMCPInvalidation:
			if payload.Outcome != tool.ApprovalOutcomeDeny || payload.Feedback != "" {
				return fmt.Errorf("invalid MCP invalidation")
			}
		default:
			return fmt.Errorf("invalid MCP approval source")
		}
	} else if payload.Source == ApprovalSourceMCPInvalidation {
		return fmt.Errorf("unexpected MCP invalidation")
	}
	if !payload.validHookSource() || !payload.Source.Valid() || payload.Metadata.Validate() != nil ||
		(payload.Source == ApprovalSourceHeadless && payload.Outcome != tool.ApprovalOutcomeDeny) ||
		(payload.Source == ApprovalSourceInterruption && payload.Outcome != tool.ApprovalOutcomeAbort) ||
		(payload.Source == ApprovalSourceSessionGrant) != (payload.Outcome == tool.ApprovalOutcomeAllowFromSession) ||
		payload.Outcome == tool.ApprovalOutcomeAllowSession && payload.Source != ApprovalSourceInteractive {
		return fmt.Errorf("tool approval source or metadata is invalid")
	}
	if !payload.RequestID.Valid() || !payload.InvocationID.Valid() || !payload.Fingerprint.Valid() || !payload.Outcome.Valid() || len(payload.Feedback) > tool.MaxApprovalFeedbackBytes || !utf8.ValidString(payload.Feedback) || (payload.Outcome != tool.ApprovalOutcomeDeny && payload.Feedback != "") {
		return fmt.Errorf("tool approval decided payload is invalid")
	}
	return nil
}

// DecodeToolExecutionStartedPayload 严格解码并验证tool_execution_started payload。
func DecodeToolExecutionStartedPayload(record Record) (ToolExecutionStartedPayload, error) {
	payload, err := decodeKnownPayload[ToolExecutionStartedPayload](record, EventToolExecutionStarted)
	if err != nil {
		return ToolExecutionStartedPayload{}, err
	}
	if err := validateToolExecutionStartedPayload(payload); err != nil {
		return ToolExecutionStartedPayload{}, err
	}
	return payload, nil
}

func validateToolExecutionStartedPayload(payload ToolExecutionStartedPayload) error {
	if payload.Agent != nil && payload.Agent.Validate() != nil {
		return fmt.Errorf("invalid subagent admission")
	}
	if !payload.InvocationID.Valid() {
		return fmt.Errorf("tool execution started payload is invalid")
	}
	return nil
}

func decodeSkipCounts(payload SearchSkipCountsPayload) (tool.SearchSkipCounts, error) {
	return tool.NewSearchSkipCounts(payload.Binary, payload.InvalidUTF8, payload.TooLarge, payload.Unreadable, payload.Unsupported, payload.Disappeared)
}

func encodeSkipCounts(counts tool.SearchSkipCounts) SearchSkipCountsPayload {
	return SearchSkipCountsPayload{
		Binary: counts.Binary(), InvalidUTF8: counts.InvalidUTF8(), TooLarge: counts.TooLarge(),
		Unreadable: counts.Unreadable(), Unsupported: counts.Unsupported(), Disappeared: counts.Disappeared(),
	}
}

func encodeGlobMetadata(metadata tool.GlobResultMetadata) *GlobResultMetadataPayload {
	return &GlobResultMetadataPayload{ModelOmittedMatches: metadata.ModelOmittedMatches(),
		Matches: metadata.Matches(), Truncated: metadata.Truncated(), OmittedMatches: metadata.OmittedMatches(),
		VisitedEntries: metadata.VisitedEntries(), IncompleteReason: metadata.IncompleteReason(), Skipped: encodeSkipCounts(metadata.Skipped()),
	}
}

func encodeGrepMetadata(metadata tool.GrepResultMetadata) *GrepResultMetadataPayload {
	matches := metadata.Matches()
	payloadMatches := make([]GrepMatchPayload, len(matches))
	for index, match := range matches {
		payloadMatches[index] = GrepMatchPayload{
			RelativePath: match.RelativePath(), Line: match.Line(), Text: match.Text(), MatchingLine: match.MatchingLine(), Count: match.Count(),
		}
	}
	return &GrepResultMetadataPayload{ModelOmittedMatches: metadata.ModelOmittedMatches(),
		Mode: metadata.Mode(), Matches: payloadMatches, MatchingLines: metadata.MatchingLines(),
		Truncated: metadata.Truncated(), OmittedMatches: metadata.OmittedMatches(), VisitedEntries: metadata.VisitedEntries(),
		ScannedFiles: metadata.ScannedFiles(), ScannedBytes: metadata.ScannedBytes(),
		IncompleteReason: metadata.IncompleteReason(), Skipped: encodeSkipCounts(metadata.Skipped()),
	}
}

// DecodeTurnCompletedPayload 严格解码并验证 turn_completed 当前 payload。
func DecodeTurnCompletedPayload(record Record) (TurnCompletedPayload, error) {
	return decodeKnownPayload[TurnCompletedPayload](record, EventTurnCompleted)
}

// DecodeTurnFailedPayload 严格解码并验证 turn_failed 当前 payload。
func DecodeTurnFailedPayload(record Record) (TurnFailedPayload, error) {
	payload, err := decodeKnownPayload[TurnFailedPayload](record, EventTurnFailed)
	if err != nil {
		return TurnFailedPayload{}, err
	}
	if err := validateTurnFailedPayload(payload); err != nil {
		return TurnFailedPayload{}, err
	}
	return payload, nil
}

func decodeKnownPayload[T recordPayload](record Record, kind EventKind) (T, error) {
	var zero T
	_, exists := descriptorByKind(kind)
	if !exists || record.EventKind != kind {
		return zero, fmt.Errorf("session payload declaration is invalid")
	}
	if err := codec.UnmarshalRecord(record.Payload, &zero); err != nil {
		return zero, fmt.Errorf("decode session payload: %w", err)
	}
	return zero, nil
}

func validateSessionMetaPayload(payload SessionMetaPayload) error {
	if payload.CreatedAt.IsZero() || payload.CreatedAt.Location() != time.UTC {
		return fmt.Errorf("session creation timestamp is invalid")
	}
	return validateSessionBinding(payload)
}

func validateSessionBinding(payload SessionMetaPayload) error {
	if !payload.RootThreadID.Valid() ||
		!payload.Provider.Valid() || !payload.ServiceID.Valid() || strings.TrimSpace(payload.ProviderWire) == "" || strings.TrimSpace(payload.Model) == "" {
		return fmt.Errorf("session metadata payload is invalid")
	}
	if !filepath.IsAbs(payload.CreationCWD) || filepath.Clean(payload.CreationCWD) != payload.CreationCWD {
		return fmt.Errorf("session creation cwd is invalid")
	}
	return nil
}

func validateThreadMetaPayload(payload ThreadMetaPayload) error {
	if payload.Root {
		if payload.ParentThreadID != "" {
			return fmt.Errorf("root thread metadata parent must be empty")
		}
		return nil
	}
	if !payload.ParentThreadID.Valid() {
		return fmt.Errorf("child thread metadata parent is invalid")
	}
	return nil
}

func validateNativeCommitPayload(payload NativeCommitPayload) error {
	if payload.Agent != nil && (payload.Async != nil || payload.Agent.Validate() != nil) {
		return fmt.Errorf("invalid subagent delivery metadata")
	}
	if payload.Async != nil && payload.Async.Validate() != nil {
		return fmt.Errorf("invalid async hook delivery")
	}
	if !payload.Provider.Valid() || strings.TrimSpace(payload.Wire) == "" ||
		len(payload.Payload) == 0 || len(payload.Payload) > MaxRecordBytes || !codec.Valid(payload.Payload) {
		return fmt.Errorf("provider native commit payload is invalid")
	}
	return nil
}

func validateTurnFailedPayload(payload TurnFailedPayload) error {
	if strings.TrimSpace(payload.Code) == "" {
		return fmt.Errorf("turn failure code is required")
	}
	return nil
}

func decodeKnownRecord(record Record) error {
	switch record.EventKind {
	case EventAgentCreated:
		_, err := decodeAgentOrigin(record)
		return err
	case EventAgentFinished:
		_, err := decodeAgentCompletion(record)
		return err
	case EventPromptSubmitHookPlanned:
		_, err := DecodePromptSubmitPlanned(record)
		return err
	case EventPromptSubmitHookDecided:
		_, err := DecodePromptSubmitDecided(record)
		return err
	case EventPromptSubmitHookClosed:
		_, err := decodePromptSubmitClosed(record)
		return err
	case EventSessionStartHookPlanned:
		_, err := DecodeSessionStartHookPlanned(record)
		return err
	case EventSessionStartHookStarted:
		_, err := DecodeSessionStartHookStarted(record)
		return err
	case EventSessionStartHookFinished:
		_, err := DecodeSessionStartHookFinished(record)
		return err
	case EventSessionStartHookClosed:
		_, err := DecodeSessionStartHookClosed(record)
		return err
	case EventTurnStopHookPlanned:
		_, err := DecodeTurnStopHookPlanned(record)
		return err
	case EventTurnStopHookDecided:
		_, err := DecodeTurnStopHookDecided(record)
		return err
	case EventToolPostHookPlanned:
		_, err := DecodeToolPostHookPlanned(record)
		return err
	case EventToolPostHookCompleted:
		_, err := DecodeToolPostHookCompleted(record)
		return err
	case EventToolHookGatePlanned:
		_, err := DecodeToolHookGatePlanned(record)
		return err

	case EventHookRunStarted:
		_, err := DecodeHookRunStarted(record)
		return err
	case EventHookRunFinished:
		_, err := DecodeHookRunFinished(record)
		return err
	case EventHookExecutionStarted:
		_, err := DecodeHookExecutionStarted(record)
		return err

	case EventHookExecutionFinished:
		_, err := DecodeHookExecutionFinished(record)
		return err

	case EventToolHookGateDecided:
		_, err := DecodeToolHookGateDecided(record)
		return err

	case EventThreadSummaryForked:
		_, err := DecodeThreadSummaryForkedPayload(record)
		return err
	case EventForkSummaryStarted:
		_, err := DecodeForkSummaryStartedPayload(record)
		return err
	case EventForkSummaryFinished:
		_, err := DecodeForkSummaryFinishedPayload(record)
		return err
	case EventCompactionStarted:
		_, err := DecodeCompactionStartedPayload(record)
		return err
	case EventPreCompactHookStarted:
		_, err := DecodePreCompactHookStartedPayload(record)
		return err
	case EventPreCompactHookFinished:
		_, err := DecodePreCompactHookFinishedPayload(record)
		return err
	case EventPreCompactHookDecided:
		_, err := DecodePreCompactHookDecidedPayload(record)
		return err
	case EventPostCompactHookStarted:
		_, err := DecodePostCompactHookStartedPayload(record)
		return err
	case EventPostCompactHookFinished:
		_, err := DecodePostCompactHookFinishedPayload(record)
		return err
	case EventPostCompactHookClosed:
		_, err := DecodePostCompactHookClosedPayload(record)
		return err
	case EventCompactionCompleted:
		_, err := DecodeCompactionCompletedPayload(record)
		return err
	case EventCompactionFailed:
		_, err := DecodeCompactionFailedPayload(record)
		return err

	case EventTurnInputsCommitted:
		_, err := DecodeTurnInputsPayload(record)
		return err
	case EventSessionMeta:
		_, err := DecodeSessionMetaPayload(record)
		return err
	case EventSessionTitleUpdated:
		_, err := DecodeSessionTitleUpdated(record)
		return err
	case EventThreadMeta:
		_, err := DecodeThreadMetaPayload(record)
		return err
	case EventThreadForked:
		_, err := DecodeThreadForkedPayload(record)
		return err
	case EventTurnStarted:
		_, err := DecodeTurnStartedPayload(record)
		return err
	case EventProviderNativeCommit:
		_, err := DecodeNativeCommitPayload(record)
		return err
	case EventSampleUsage:
		_, err := DecodeSampleUsagePayload(record)
		return err
	case EventToolBatchRejected:
		_, err := DecodeToolBatchRejectedPayload(record)
		return err
	case EventToolCallReady:
		_, err := DecodeToolCallReadyPayload(record)
		return err
	case EventToolExecutionStarted:
		_, err := DecodeToolExecutionStartedPayload(record)
		return err
	case EventToolApprovalDecided:
		_, err := DecodeToolApprovalDecidedPayload(record)
		return err
	case EventBackgroundAgentFinished:
		_, err := DecodeBackgroundAgentFinished(record)
		return err
	case EventBackgroundExecFinished:
		_, err := DecodeBackgroundExecFinished(record)
		return err
	case EventToolCallResult:
		_, err := DecodeToolCallResultPayload(record)
		return err
	case EventTurnCompleted:
		_, err := DecodeTurnCompletedPayload(record)
		return err
	case EventTurnFailed:
		_, err := DecodeTurnFailedPayload(record)
		return err
	default:
		return fmt.Errorf("session event kind is unsupported")
	}
}
