package tool

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
)

const maxReadLineCodePoints = 2000

// ResultStatus 是工具调用的封闭终态。
type ResultStatus string

const (
	ResultSuccess          ResultStatus = "success"
	ResultDenied           ResultStatus = "denied"
	ResultConflict         ResultStatus = "conflict"
	ResultError            ResultStatus = "error"
	ResultCancelled        ResultStatus = "cancelled"
	ResultBackgrounded     ResultStatus = "backgrounded"
	ResultOutcomeUncertain ResultStatus = "outcome_uncertain"
)

// Valid 判断结果状态是否受支持。
func (status ResultStatus) Valid() bool {
	switch status {
	case ResultBackgrounded, ResultSuccess, ResultDenied, ResultConflict, ResultError, ResultCancelled, ResultOutcomeUncertain:
		return true
	default:
		return false
	}
}

// ModelPreview 保存冻结且有界的模型可见 UTF-8 文本。
type ModelPreview struct{ text string }

// NewModelPreview 构造模型可见结果。
func NewModelPreview(text string) (ModelPreview, error) {
	if !utf8.ValidString(text) || len(text) > MaxModelPreviewBytes {
		return ModelPreview{}, errors.New("model preview is invalid or exceeds 256 KiB")
	}
	return ModelPreview{text: text}, nil
}

// Text 返回不可变字符串。
func (preview ModelPreview) Text() string { return preview.text }

// Validate 验证结果预算和编码。
func (preview ModelPreview) Validate() error {
	_, err := NewModelPreview(preview.text)
	return err
}

// ReadResultMetadata 保存不含文件正文和绝对路径的恢复元数据。
type ReadResultMetadata struct {
	relativePath      string
	requestedOffset   int
	requestedLimit    int
	startLine         int
	endLine           int
	reachedEOF        bool
	longLineTruncated bool
	outputTruncated   bool
}

// NewReadResultMetadata 构造 Read 结果元数据。
func NewReadResultMetadata(relativePath string, input ReadInput, startLine int, endLine int, reachedEOF bool, longLineTruncated bool, outputTruncated bool) (ReadResultMetadata, error) {
	return RestoreReadResultMetadata(relativePath, input.Offset(), input.Limit(), startLine, endLine, reachedEOF, longLineTruncated, outputTruncated)
}

// RestoreReadResultMetadata 只使用结果记录自带的区间，真实请求另行关联。
func RestoreReadResultMetadata(relativePath string, offset, limit, startLine, endLine int, reachedEOF, longLineTruncated, outputTruncated bool) (ReadResultMetadata, error) {
	metadata := ReadResultMetadata{
		relativePath: relativePath, requestedOffset: offset, requestedLimit: limit,
		startLine: startLine, endLine: endLine, reachedEOF: reachedEOF,
		longLineTruncated: longLineTruncated, outputTruncated: outputTruncated,
	}
	if err := metadata.Validate(); err != nil {
		return ReadResultMetadata{}, err
	}
	return metadata, nil
}

func (metadata ReadResultMetadata) Validate() error {
	// Read 使用工作区规范化后的斜杠路径。没有可信路径的错误可用单个点表示。
	if !fs.ValidPath(metadata.relativePath) || strings.IndexByte(metadata.relativePath, 0) >= 0 || metadata.relativePath == "." && metadata.startLine != 0 {
		return errors.New("read result relative path is invalid")
	}
	if metadata.requestedOffset < 1 || metadata.requestedLimit < 1 || metadata.requestedLimit > maxReadLines {
		return errors.New("read result request range is invalid")
	}
	// 空文件、越过末尾或未保留正文时使用空区间。用差值比较避免偏移相加溢出。
	if (metadata.startLine != 0 || metadata.endLine != 0) && (metadata.startLine != metadata.requestedOffset || metadata.endLine < metadata.startLine || metadata.endLine-metadata.startLine >= metadata.requestedLimit) {
		return errors.New("read result line range is invalid")
	}
	return nil
}

func (metadata ReadResultMetadata) RelativePath() string    { return metadata.relativePath }
func (metadata ReadResultMetadata) RequestedOffset() int    { return metadata.requestedOffset }
func (metadata ReadResultMetadata) RequestedLimit() int     { return metadata.requestedLimit }
func (metadata ReadResultMetadata) StartLine() int          { return metadata.startLine }
func (metadata ReadResultMetadata) EndLine() int            { return metadata.endLine }
func (metadata ReadResultMetadata) ReachedEOF() bool        { return metadata.reachedEOF }
func (metadata ReadResultMetadata) LongLineTruncated() bool { return metadata.longLineTruncated }
func (metadata ReadResultMetadata) OutputTruncated() bool   { return metadata.outputTruncated }

// InvocationResult 是可直接持久化并交给 Provider result codec 的冻结结果。
type InvocationResult struct {
	agent            AgentResult
	mcpInput         MCPInput
	mcpMetadata      MCPResultMetadata
	preFeedback      *PreFeedbackSection
	taskInput        TaskInput
	taskUpdate       domain.TaskUpdate
	questionInput    QuestionInput
	questionMetadata QuestionResultMetadata
	skillInput       SkillInput
	skillAttachment  domain.SkillAttachment
	searchSaving     ArtifactSaving
	budget           ResultBudgetMetadata
	artifactInput    ReadArtifactInput
	artifactPage     ArtifactPage
	invocationID     InvocationID
	providerCallID   ProviderCallID
	capability       CapabilityID
	wireKind         ProviderWireKind
	status           ResultStatus
	code             string
	preview          ModelPreview
	readMetadata     ReadResultMetadata
	globMetadata     GlobResultMetadata
	grepMetadata     GrepResultMetadata
	patchMetadata    PatchResultMetadata
	writeMetadata    WriteResultMetadata
	execMetadata     ExecResultMetadata
}

// NewReadInvocationResult 构造完整 Read 结果。
func NewReadInvocationResult(invocation ReadInvocation, status ResultStatus, code string, preview ModelPreview, metadata ReadResultMetadata) (InvocationResult, error) {
	result := InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityRead, wireKind: WireStructured, status: status, code: code, preview: preview, readMetadata: metadata,
	}
	return initializeResultBudget(result)
}

// NewGlobInvocationResult 构造完整 Glob 结果。
func NewGlobInvocationResult(invocation GlobInvocation, status ResultStatus, code string, preview ModelPreview, metadata GlobResultMetadata) (InvocationResult, error) {
	result := InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityGlob, wireKind: WireStructured, status: status, code: code, preview: preview, globMetadata: metadata,
	}
	return initializeResultBudget(result)
}

// NewGrepInvocationResult 构造完整 Grep 结果。
func NewGrepInvocationResult(invocation GrepInvocation, status ResultStatus, code string, preview ModelPreview, metadata GrepResultMetadata) (InvocationResult, error) {
	result := InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityGrep, wireKind: WireStructured, status: status, code: code, preview: preview, grepMetadata: metadata,
	}
	return initializeResultBudget(result)
}

// NewPatchInvocationResult 构造完整Patch结果并保留原生wire kind。
func NewPatchInvocationResult(invocation PatchInvocation, status ResultStatus, code string, preview ModelPreview, metadata PatchResultMetadata) (InvocationResult, error) {
	result := InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityPatch, wireKind: invocation.wireKind, status: status, code: code, preview: preview, patchMetadata: metadata,
	}
	return initializeResultBudget(result)
}

func (result InvocationResult) InvocationID() InvocationID       { return result.invocationID }
func (result InvocationResult) ProviderCallID() ProviderCallID   { return result.providerCallID }
func (result InvocationResult) Capability() CapabilityID         { return result.capability }
func (result InvocationResult) WireKind() ProviderWireKind       { return result.wireKind }
func (result InvocationResult) Status() ResultStatus             { return result.status }
func (result InvocationResult) Code() string                     { return result.code }
func (result InvocationResult) Preview() ModelPreview            { return result.preview }
func (result InvocationResult) ReadMetadata() ReadResultMetadata { return result.readMetadata }
func (result InvocationResult) GlobMetadata() GlobResultMetadata { return result.globMetadata }
func (result InvocationResult) GrepMetadata() GrepResultMetadata { return result.grepMetadata }
func (result InvocationResult) PatchMetadata() PatchResultMetadata {
	return result.patchMetadata
}

func (result InvocationResult) WriteMetadata() WriteResultMetadata { return result.writeMetadata }

// ValidateResultFields 核对不依赖 Provider 调用身份的公共字段。能力专属元数据由各类型校验。
func ValidateResultFields(id InvocationID, capability CapabilityID, wire ProviderWireKind, status ResultStatus, code string, preview ModelPreview, budget ResultBudgetMetadata, pre *PreFeedbackSection) error {
	if !id.Valid() || !wire.Valid() || capability != CapabilityPatch && capability != CapabilityWrite && wire != WireStructured {
		return errors.New("tool result identity or wire kind is invalid")
	}
	if !status.Valid() || code == "" || !validResultCode(code) || status == ResultSuccess && code != "ok" {
		return errors.New("tool result status or code is invalid")
	}
	if err := preview.Validate(); err != nil {
		return err
	}
	if status == ResultBackgrounded {
		shell := capability == CapabilityExec && code == "user_backgrounded" && validHandoffPreview(preview.Text())
		agent := capability == CapabilityAgent && code == "subagent_backgrounded" && domain.ValidAgentHandoff(preview.Text())
		if budget.Reason() != BudgetPreserved || !shell && !agent {
			return errors.New("invalid background handoff")
		}
	} else if code == "user_backgrounded" || code == "subagent_backgrounded" {
		return errors.New("invalid background handoff")
	}
	limit, err := resultPreviewLimit(capability)
	if err != nil {
		return err
	}
	if budget.Validate() != nil || budget.actual != len(preview.text) || budget.allowance > limit {
		return errors.New("invalid tool result budget")
	}
	if pre != nil && (!acceptsPreFeedback(capability, status, budget) || pre.Validate() != nil) {
		return errors.New("unexpected pre feedback section")
	}
	return nil
}

// Validate 真实结果必须有 Provider 身份，且只有所属能力可以持有对应的非零元数据。
func (result InvocationResult) Validate() error {
	if !result.providerCallID.Valid() {
		return errors.New("tool result identity is invalid")
	}
	c := result.capability
	if err := ValidateResultFields(result.invocationID, c, result.wireKind, result.status, result.code, result.preview, result.budget, result.preFeedback); err != nil {
		return err
	}
	if c != CapabilityAgent && result.agent != (AgentResult{}) || c != CapabilityMCP && (result.mcpInput.data != nil || result.mcpMetadata != (MCPResultMetadata{})) || c != CapabilityTaskProgress && (!result.taskInput.IsZero() || !result.taskUpdate.IsZero()) ||
		c != CapabilityQuestion && (result.questionInput != (QuestionInput{}) || result.questionMetadata != (QuestionResultMetadata{})) ||
		c != CapabilitySkill && (result.skillInput != (SkillInput{}) || result.skillAttachment != (domain.SkillAttachment{})) ||
		c != CapabilityReadArtifact && (result.artifactInput != (ReadArtifactInput{}) || result.artifactPage != (ArtifactPage{})) ||
		c != CapabilityExec && result.execMetadata != (ExecResultMetadata{}) ||
		c != CapabilityWrite && result.writeMetadata != (WriteResultMetadata{}) ||
		c != CapabilityPatch && !result.patchMetadata.zero() ||
		c != CapabilityRead && result.readMetadata != (ReadResultMetadata{}) ||
		c != CapabilityGlob && !result.globMetadata.zero() ||
		c != CapabilityGrep && !result.grepMetadata.zero() ||
		c != CapabilityGlob && c != CapabilityGrep && result.searchSaving != (ArtifactSaving{}) {
		return errors.New("tool result contains mismatched metadata")
	}
	switch c {
	case CapabilityMCP:
		if err := result.mcpInput.Validate(); err != nil {
			return err
		}
		return result.mcpMetadata.Validate(result.invocationID, result.status, result.code, result.preview)
	case CapabilityAgent:
		return result.agent.Validate(result.status, result.code, result.preview, result.budget)
	case CapabilityTaskProgress:
		return ValidateTaskResultShape(result.taskInput, result.taskUpdate, result.status, result.preview)
	case CapabilityQuestion:
		return result.validateQuestionResult()
	case CapabilitySkill:
		return ValidateSkillResultShape(result.skillInput, result.skillAttachment, result.status, result.preview)
	case CapabilityReadArtifact:
		return ValidateArtifactResultShape(result.artifactInput, result.artifactPage, result.status, result.preview)
	case CapabilityExec:
		return result.execMetadata.ValidateOutcome(result.invocationID, result.status, result.code)
	case CapabilityRead:
		return result.readMetadata.Validate()
	case CapabilityGlob, CapabilityGrep:
		if err := ValidateSearchSaving(result.invocationID, result.searchSaving); err != nil {
			return err
		}
		if c == CapabilityGlob {
			return result.globMetadata.Validate()
		}
		return result.grepMetadata.Validate()
	case CapabilityPatch:
		return result.patchMetadata.Validate()
	case CapabilityWrite:
		return result.writeMetadata.ValidateOutcome(result.status)
	default:
		return errors.New("tool result capability is invalid")
	}
}

func validResultCode(code string) bool {
	if len(code) > 128 {
		return false
	}
	for _, character := range code {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
			return false
		}
	}
	return true
}

// RenderReadSuccess 以稳定行号、长行上限和总预算渲染 Read 成功结果。
func RenderReadSuccess(invocation ReadInvocation, relativePath string, lines []string, totalLines int) InvocationResult {
	input := invocation.input
	start := input.offset
	if start > totalLines {
		start = 0
	}
	end := 0
	if len(lines) > 0 {
		end = input.offset + len(lines) - 1
	}
	reachedEOF := end >= totalLines || totalLines == 0 || input.offset > totalLines
	var builder strings.Builder
	longTruncated := false
	budgetTruncated := false
	for index, original := range lines {
		line, truncated := truncateRunes(original, maxReadLineCodePoints)
		longTruncated = longTruncated || truncated
		if truncated {
			line += "… [line truncated]"
		}
		encoded := strconv.Itoa(input.offset+index) + "\t" + line + "\n"
		if builder.Len()+len(encoded) > MaxModelPreviewBytes {
			budgetTruncated = true
			reachedEOF = false
			end = input.offset + index - 1
			break
		}
		builder.WriteString(encoded)
	}
	if budgetTruncated {
		marker := "[output truncated]\n"
		if builder.Len()+len(marker) <= MaxModelPreviewBytes {
			builder.WriteString(marker)
		}
	}
	preview, _ := NewModelPreview(builder.String())
	metadata, metadataErr := NewReadResultMetadata(relativePath, input, start, end, reachedEOF, longTruncated, budgetTruncated)
	if metadataErr != nil {
		return invalidInternalResult(invocation, relativePath)
	}
	result, resultErr := NewReadInvocationResult(invocation, ResultSuccess, "ok", preview, metadata)
	if resultErr != nil {
		return invalidInternalResult(invocation, relativePath)
	}
	return result
}

// NewReadErrorResult 生成不泄漏底层 cause 的确定错误结果。
func NewReadErrorResult(invocation ReadInvocation, status ResultStatus, code string, message string, relativePath string) InvocationResult {
	if status == ResultSuccess || !status.Valid() {
		status = ResultError
	}
	preview, previewErr := NewModelPreview(message)
	metadata, metadataErr := NewReadResultMetadata(relativePath, invocation.input, 0, 0, false, false, false)
	if previewErr != nil || metadataErr != nil {
		return invalidInternalResult(invocation, ".")
	}
	result, err := NewReadInvocationResult(invocation, status, code, preview, metadata)
	if err != nil {
		return invalidInternalResult(invocation, ".")
	}
	return result
}

// NewInvocationErrorResult 按真实调用生成不泄漏底层错误的确定结果。
func NewInvocationErrorResult(invocation Invocation, status ResultStatus, code string, message string) InvocationResult {
	switch invocation.Capability() {
	case CapabilityMCP:
		v, _ := invocation.MCP()
		return v.failure(status, code, message)
	case CapabilityAgent:
		return agentError(invocation, status, code)
	case CapabilityTaskProgress:
		v, _ := invocation.Task()
		return newTaskErrorResult(v, status, code, message)
	case CapabilityQuestion:
		v, _ := invocation.Question()
		return newQuestionErrorResult(v, status, code, message)
	case CapabilitySkill:
		v, _ := invocation.Skill()
		p, _ := NewModelPreview(message)
		r, _ := NewSkillInvocationResult(v, status, code, p, domain.SkillAttachment{})
		return r
	case CapabilityReadArtifact:
		v, _ := invocation.ReadArtifact()
		p, _ := NewModelPreview(message)
		r, _ := NewReadArtifactInvocationResult(v, status, code, p, ArtifactPage{})
		return r
	case CapabilityExec:
		value, _ := invocation.Exec()
		return NewExecErrorResult(value, status, code, message)
	case CapabilityRead:
		value, _ := invocation.Read()
		return NewReadErrorResult(value, status, code, message, ".")
	case CapabilityGlob:
		value, _ := invocation.Glob()
		preview, _ := NewModelPreview(message)
		metadata, _ := NewGlobResultMetadata([]string{}, false, 0, 0, SearchComplete, SearchSkipCounts{})
		result, err := NewGlobInvocationResult(value, status, code, preview, metadata)
		if err == nil {
			return result
		}
	case CapabilityGrep:
		value, _ := invocation.Grep()
		preview, _ := NewModelPreview(message)
		metadata, _ := NewGrepResultMetadata(value.Input().OutputMode(), []GrepMatch{}, 0, false, 0, 0, 0, 0, SearchComplete, SearchSkipCounts{})
		result, err := NewGrepInvocationResult(value, status, code, preview, metadata)
		if err == nil {
			return result
		}
	case CapabilityWrite:
		value, _ := invocation.Write()
		return NewWriteErrorResult(value, status, code, message)
	case CapabilityPatch:
		value, _ := invocation.Patch()
		return NewPatchErrorResult(value, status, code, message)
	}
	return InvocationResult{}
}

func invalidInternalResult(invocation ReadInvocation, relativePath string) InvocationResult {
	if relativePath == "" {
		relativePath = "."
	}
	preview := ModelPreview{text: "Read failed: internal_error"}
	metadata := ReadResultMetadata{relativePath: relativePath, requestedOffset: invocation.input.offset, requestedLimit: invocation.input.limit}
	result, _ := initializeResultBudget(InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityRead, wireKind: WireStructured, status: ResultError, code: "internal_error", preview: preview, readMetadata: metadata,
	})
	return result
}

// NewPatchSuccessResult 生成稳定且不包含文件正文的Patch成功结果。
func NewPatchSuccessResult(candidate PatchCandidate) InvocationResult {
	metadata := candidate.summary
	message := fmt.Sprintf("Updated %s (%d replacements, +%d -%d lines)", metadata.relativePath, metadata.replacementCount, metadata.addedLines, metadata.removedLines)
	preview, previewErr := NewModelPreview(message)
	invocation := PatchInvocation{
		invocationID: candidate.invocationID, providerCallID: candidate.providerCallID,
		wireKind: candidate.wireKind, input: candidate.input.Clone(),
	}
	if previewErr != nil {
		return invalidPatchInternalResult(invocation)
	}
	result, err := NewPatchInvocationResult(invocation, ResultSuccess, "ok", preview, metadata)
	if err != nil {
		return invalidPatchInternalResult(invocation)
	}
	return result
}

// NewPatchErrorResult 生成稳定Patch拒绝、冲突、取消或错误结果。
func NewPatchErrorResult(invocation PatchInvocation, status ResultStatus, code string, message string) InvocationResult {
	if status == ResultSuccess || !status.Valid() {
		status = ResultError
	}
	preview, previewErr := NewModelPreview(message)
	metadata, metadataErr := NewPatchResultMetadata(invocation.input.filePath, len(invocation.input.replacements), 0, 0)
	if previewErr != nil || metadataErr != nil {
		return invalidPatchInternalResult(invocation)
	}
	result, err := NewPatchInvocationResult(invocation, status, code, preview, metadata)
	if err != nil {
		return invalidPatchInternalResult(invocation)
	}
	return result
}

func invalidPatchInternalResult(invocation PatchInvocation) InvocationResult {
	path := invocation.input.filePath
	if path == "" || validateSearchPath(path) != nil {
		path = ".internal"
	}
	count := len(invocation.input.replacements)
	if count < 1 {
		count = 1
	}
	preview := ModelPreview{text: "Patch failed: internal_error"}
	metadata := PatchResultMetadata{relativePath: path, replacementCount: count}
	result, _ := initializeResultBudget(InvocationResult{
		invocationID: invocation.invocationID, providerCallID: invocation.providerCallID,
		capability: CapabilityPatch, wireKind: invocation.wireKind, status: ResultError,
		code: "internal_error", preview: preview, patchMetadata: metadata,
	})
	return result
}

func truncateRunes(value string, limit int) (string, bool) {
	if utf8.RuneCountInString(value) <= limit {
		return value, false
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index], true
		}
		count++
	}
	return value, false
}

// SearchSaving 返回搜索文本的冻结保存状态。
func (result InvocationResult) SearchSaving() ArtifactSaving {
	return result.searchSaving
}

// WithSearchSaving 仅在构造或恢复搜索结果时绑定保存事实。
func (result InvocationResult) WithSearchSaving(saving ArtifactSaving) (InvocationResult, error) {
	if saving.Validate() != nil {
		return InvocationResult{}, errors.New("invalid search saving")
	}
	result.searchSaving = saving
	return result, result.Validate()
}
