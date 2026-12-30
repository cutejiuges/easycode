package session

import (
	"fmt"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// DecodeToolCallResultPayload 严格解码结果并验证行内证据。
func DecodeToolCallResultPayload(record Record) (ToolCallResultPayload, error) {
	payload, err := decodeKnownPayload[ToolCallResultPayload](record, EventToolCallResult)
	if err != nil {
		return ToolCallResultPayload{}, err
	}
	if err := validateToolCallResultPayload(payload); err != nil {
		return ToolCallResultPayload{}, err
	}
	var savings []tool.ArtifactSaving
	switch payload.Capability {
	case tool.CapabilityMCP:
		savings = []tool.ArtifactSaving{payload.MCPMetadata.Saving}
	case tool.CapabilityExec:
		savings = []tool.ArtifactSaving{payload.ExecMetadata.StdoutSaving, payload.ExecMetadata.StderrSaving}
	case tool.CapabilityGlob:
		savings = []tool.ArtifactSaving{payload.GlobMetadata.Saving}
	case tool.CapabilityGrep:
		savings = []tool.ArtifactSaving{payload.GrepMetadata.Saving}
	}
	for _, saving := range savings {
		if d, ok := saving.Descriptor(); ok && record.ThreadID != "" && d.ThreadID() != record.ThreadID {
			return ToolCallResultPayload{}, fmt.Errorf("artifact thread does not match result")
		}
	}
	return payload, nil
}

// fields 是单行解码和真实调用还原的共同入口。逐个核对分支是否恰好属于声明的能力。
func (p ToolCallResultPayload) fields() (tool.ModelPreview, error) {
	c := p.Capability
	if (p.AgentMetadata != nil) != (c == tool.CapabilityAgent) || (p.MCPMetadata != nil) != (c == tool.CapabilityMCP) || (p.TaskMetadata != nil) != (c == tool.CapabilityTaskProgress) ||
		(p.QuestionMetadata != nil) != (c == tool.CapabilityQuestion) ||
		(p.SkillMetadata != nil) != (c == tool.CapabilitySkill) ||
		(p.ReadArtifactMetadata != nil) != (c == tool.CapabilityReadArtifact) ||
		(p.ReadMetadata != nil) != (c == tool.CapabilityRead) ||
		(p.GlobMetadata != nil) != (c == tool.CapabilityGlob) ||
		(p.GrepMetadata != nil) != (c == tool.CapabilityGrep) ||
		(p.ExecMetadata != nil) != (c == tool.CapabilityExec) ||
		(p.WriteMetadata != nil) != (c == tool.CapabilityWrite) ||
		(p.PatchMetadata != nil) != (c == tool.CapabilityPatch) {
		return tool.ModelPreview{}, fmt.Errorf("tool result metadata does not match capability")
	}
	success := p.Status == tool.ResultSuccess
	if p.TaskMetadata != nil && (p.TaskMetadata.Update != nil) != success ||
		p.SkillMetadata != nil && (p.SkillMetadata.Attachment != nil) != success ||
		p.ReadArtifactMetadata != nil && (p.ReadArtifactMetadata.Page != nil) != success {
		return tool.ModelPreview{}, fmt.Errorf("tool result content does not match status")
	}
	preview, err := tool.NewModelPreview(p.Preview)
	if err != nil {
		return tool.ModelPreview{}, err
	}
	return preview, tool.ValidateResultFields(p.InvocationID, c, p.WireKind, p.Status, p.Code, preview, p.Budget, p.PreFeedback)
}

// validateToolCallResultPayload 仅检查行内证据。没有 ready 时不构造领域调用或授权引用。
func validateToolCallResultPayload(p ToolCallResultPayload) error {
	preview, err := p.fields()
	if err != nil {
		return err
	}
	switch p.Capability {
	case tool.CapabilityMCP:
		return p.MCPMetadata.Validate(p.InvocationID, p.Status, p.Code, preview)
	case tool.CapabilityAgent:
		return p.AgentMetadata.Validate(p.Status, p.Code, preview, p.Budget)
	case tool.CapabilityTaskProgress:
		return tool.ValidateTaskResultShape(p.TaskMetadata.Input, p.TaskMetadata.applied(), p.Status, preview)
	case tool.CapabilityQuestion:
		return tool.ValidateQuestionResultShape(p.Status, preview, *p.QuestionMetadata, p.Budget.Reason())
	case tool.CapabilitySkill:
		input, err := p.SkillMetadata.Input.Domain()
		if err != nil {
			return err
		}
		return tool.ValidateSkillResultShape(input, p.SkillMetadata.attachment(), p.Status, preview)
	case tool.CapabilityReadArtifact:
		input, err := p.ReadArtifactMetadata.input()
		if err != nil {
			return err
		}
		return tool.ValidateArtifactResultShape(input, p.ReadArtifactMetadata.page(), p.Status, preview)
	case tool.CapabilityRead:
		_, err = p.ReadMetadata.domain()
	case tool.CapabilityPatch:
		_, err = p.PatchMetadata.domain()
	case tool.CapabilityWrite:
		m, err := p.WriteMetadata.domain()
		if err != nil {
			return err
		}
		return m.ValidateOutcome(p.Status)
	case tool.CapabilityExec:
		m, err := p.ExecMetadata.domain()
		if err != nil {
			return err
		}
		return m.ValidateOutcome(p.InvocationID, p.Status, p.Code)
	case tool.CapabilityGlob:
		m, err := p.GlobMetadata.domain()
		if err != nil {
			return err
		}
		if err = m.ValidateVisible(preview); err != nil {
			return err
		}
		return tool.ValidateSearchSaving(p.InvocationID, p.GlobMetadata.Saving)
	case tool.CapabilityGrep:
		m, err := p.GrepMetadata.domain()
		if err != nil {
			return err
		}
		if err = m.ValidateVisible(preview); err != nil {
			return err
		}
		return tool.ValidateSearchSaving(p.InvocationID, p.GrepMetadata.Saving)
	default:
		return fmt.Errorf("invalid tool result capability")
	}
	return err
}

// Domain 只接受真实选定的调用。构造器会带入调用输入，必须先比较行内携带的原值。
func (p ToolCallResultPayload) Domain(inv tool.Invocation) (tool.InvocationResult, error) {
	if inv.Validate() != nil || inv.InvocationID() != p.InvocationID || inv.Capability() != p.Capability || inv.WireKind() != p.WireKind {
		return tool.InvocationResult{}, fmt.Errorf("tool result invocation mismatch")
	}
	preview, err := p.fields()
	if err != nil {
		return tool.InvocationResult{}, err
	}
	result, err := p.bindResult(inv, preview)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	result, err = result.WithBudget(p.Budget)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	if p.PreFeedback != nil {
		result, err = result.WithPreFeedback(p.PreFeedback)
		if err != nil {
			return tool.InvocationResult{}, err
		}
	}
	if err = tool.ValidateFrozenResult(result); err != nil {
		return tool.InvocationResult{}, err
	}
	if err = tool.ValidateResultInput(inv, result); err != nil {
		return tool.InvocationResult{}, err
	}
	return result, nil
}

func (p ToolCallResultPayload) bindResult(inv tool.Invocation, preview tool.ModelPreview) (tool.InvocationResult, error) {
	switch p.Capability {
	case tool.CapabilityMCP:
		v, _ := inv.MCP()
		return v.Result(p.Status, p.Code, preview, *p.MCPMetadata)
	case tool.CapabilityAgent:
		return tool.RestoreAgentResult(inv, *p.AgentMetadata, p.Status, p.Code, preview, p.Budget)
	case tool.CapabilityTaskProgress:
		v, _ := inv.Task()
		if !v.Input().Equal(p.TaskMetadata.Input) {
			return tool.InvocationResult{}, fmt.Errorf("task result input mismatch")
		}
		return tool.RestoreTaskInvocationResult(v, p.Status, p.Code, preview, p.TaskMetadata.applied())
	case tool.CapabilityQuestion:
		v, _ := inv.Question()
		return tool.RestoreQuestionInvocationResult(v, p.Status, p.Code, preview, *p.QuestionMetadata)
	case tool.CapabilitySkill:
		v, _ := inv.Skill()
		input, err := p.SkillMetadata.Input.Domain()
		if err != nil || input != v.Input() {
			return tool.InvocationResult{}, fmt.Errorf("skill result input mismatch")
		}
		return tool.NewSkillInvocationResult(v, p.Status, p.Code, preview, p.SkillMetadata.attachment())
	case tool.CapabilityReadArtifact:
		v, _ := inv.ReadArtifact()
		input, err := p.ReadArtifactMetadata.input()
		if err != nil || input != v.Input() {
			return tool.InvocationResult{}, fmt.Errorf("artifact result range mismatch")
		}
		return tool.NewReadArtifactInvocationResult(v, p.Status, p.Code, preview, p.ReadArtifactMetadata.page())
	case tool.CapabilityRead:
		v, _ := inv.Read()
		m, err := p.ReadMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return tool.NewReadInvocationResult(v, p.Status, p.Code, preview, m)
	case tool.CapabilityPatch:
		v, _ := inv.Patch()
		m, err := p.PatchMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return tool.NewPatchInvocationResult(v, p.Status, p.Code, preview, m)
	case tool.CapabilityWrite:
		v, _ := inv.Write()
		m, err := p.WriteMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return tool.NewWriteInvocationResult(v, p.Status, p.Code, preview, m)
	case tool.CapabilityExec:
		v, _ := inv.Exec()
		m, err := p.ExecMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return tool.NewExecInvocationResult(v, p.Status, p.Code, preview, m)
	case tool.CapabilityGlob:
		v, _ := inv.Glob()
		m, err := p.GlobMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		result, err := tool.NewGlobInvocationResult(v, p.Status, p.Code, preview, m)
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return result.WithSearchSaving(p.GlobMetadata.Saving)
	case tool.CapabilityGrep:
		v, _ := inv.Grep()
		m, err := p.GrepMetadata.domain()
		if err != nil {
			return tool.InvocationResult{}, err
		}
		result, err := tool.NewGrepInvocationResult(v, p.Status, p.Code, preview, m)
		if err != nil {
			return tool.InvocationResult{}, err
		}
		return result.WithSearchSaving(p.GrepMetadata.Saving)
	default:
		return tool.InvocationResult{}, fmt.Errorf("invalid tool result capability")
	}
}

func (m *ReadResultMetadataPayload) domain() (tool.ReadResultMetadata, error) {
	return tool.RestoreReadResultMetadata(m.RelativePath, m.RequestedOffset, m.RequestedLimit, m.StartLine, m.EndLine, m.ReachedEOF, m.LongLineTruncated, m.OutputTruncated)
}
func (m *PatchResultMetadataPayload) domain() (tool.PatchResultMetadata, error) {
	return tool.NewPatchResultMetadata(m.RelativePath, m.ReplacementCount, m.AddedLines, m.RemovedLines)
}
func (m *WriteResultMetadataPayload) domain() (tool.WriteResultMetadata, error) {
	return tool.NewWriteResultMetadata(m.RelativePath, m.Operation, m.Bytes, m.Lines, m.CreatedDirectories)
}
func (m *ExecResultMetadataPayload) domain() (tool.ExecResultMetadata, error) {
	stdout, err := tool.NewExecStreamStats(m.StdoutObserved, m.StdoutRetained)
	if err != nil {
		return tool.ExecResultMetadata{}, err
	}
	stderr, err := tool.NewExecStreamStats(m.StderrObserved, m.StderrRetained)
	if err != nil {
		return tool.ExecResultMetadata{}, err
	}
	meta, err := tool.NewExecResultMetadata(m.Workdir, m.ExitCode, m.ExitKnown, m.DurationMillis, stdout, stderr, m.TimedOut, m.Cancelled, m.Truncated)
	if err != nil {
		return tool.ExecResultMetadata{}, err
	}
	// 持久化的是捕获省略与预览截断的合并结果，恢复时不能把矛盾的 false 静默改为 true。
	if meta.OutputTruncated() != m.Truncated {
		return tool.ExecResultMetadata{}, fmt.Errorf("exec truncation contradicts stream counts")
	}
	return meta.WithOutputSaving(m.StdoutSaving, m.StderrSaving)
}

func (m *ReadArtifactResultPayload) input() (tool.ReadArtifactInput, error) {
	return tool.NewReadArtifactInput(m.Input.ID, m.Input.Offset, m.Input.Limit)
}
func (m *ReadArtifactResultPayload) page() tool.ArtifactPage {
	if m.Page == nil {
		return tool.ArtifactPage{}
	}
	return *m.Page
}
func (m *SkillResultPayload) attachment() domain.SkillAttachment {
	if m.Attachment == nil {
		return domain.SkillAttachment{}
	}
	return *m.Attachment
}
func (m *TaskResultPayload) applied() domain.TaskUpdate {
	if m.Update == nil {
		return domain.TaskUpdate{}
	}
	return m.Update.Clone()
}

func (m *GlobResultMetadataPayload) domain() (tool.GlobResultMetadata, error) {
	skipped, err := decodeSkipCounts(m.Skipped)
	if err != nil {
		return tool.GlobResultMetadata{}, err
	}
	metadata, err := tool.NewGlobResultMetadata(
		m.Matches, m.Truncated, m.OmittedMatches,
		m.VisitedEntries, m.IncompleteReason, skipped,
	)
	if err != nil {
		return tool.GlobResultMetadata{}, err
	}
	return metadata.WithModelOmissions(m.ModelOmittedMatches)
}

func (m *GrepResultMetadataPayload) domain() (tool.GrepResultMetadata, error) {
	skipped, err := decodeSkipCounts(m.Skipped)
	if err != nil {
		return tool.GrepResultMetadata{}, err
	}
	matches := make([]tool.GrepMatch, len(m.Matches))
	for index, match := range m.Matches {
		switch m.Mode {
		case tool.GrepOutputContent:
			if match.Count != 0 {
				return tool.GrepResultMetadata{}, fmt.Errorf("grep content match contains count")
			}
			matches[index], err = tool.NewGrepContentMatch(match.RelativePath, match.Line, match.Text, match.MatchingLine)
		case tool.GrepOutputFilesWithMatches:
			if match.Line != 0 || match.Text != "" || match.MatchingLine || match.Count != 0 {
				err = fmt.Errorf("grep file match payload is invalid")
			} else {
				matches[index], err = tool.NewGrepFileMatch(match.RelativePath)
			}
		case tool.GrepOutputCount:
			if match.Line != 0 || match.Text != "" || match.MatchingLine {
				err = fmt.Errorf("grep count match payload is invalid")
			} else {
				matches[index], err = tool.NewGrepCountMatch(match.RelativePath, match.Count)
			}
		default:
			err = fmt.Errorf("grep output mode is invalid")
		}
		if err != nil {
			return tool.GrepResultMetadata{}, err
		}
	}
	metadata, err := tool.NewGrepResultMetadata(
		m.Mode, matches, m.MatchingLines, m.Truncated,
		m.OmittedMatches, m.VisitedEntries, m.ScannedFiles,
		m.ScannedBytes, m.IncompleteReason, skipped,
	)
	if err != nil {
		return tool.GrepResultMetadata{}, err
	}
	return metadata.WithModelOmissions(m.ModelOmittedMatches)
}
