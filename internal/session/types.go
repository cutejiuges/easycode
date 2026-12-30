// Package session 实现 append-only JSONL Session 事实源。
package session

import (
	"encoding/json"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

const (
	// MaxRecordBytes 限制单条 canonical JSON 记录大小。
	MaxRecordBytes = 16 << 20
	// MaxBatchBytes 限制单个逻辑 batch 的总大小。
	MaxBatchBytes = 64 << 20
)

// EventKind 标识 Session 事实记录种类。
type EventKind string

const (
	EventPromptSubmitHookPlanned  EventKind = "user_prompt_submit_hook_planned"
	EventPromptSubmitHookDecided  EventKind = "user_prompt_submit_hook_decided"
	EventPromptSubmitHookClosed   EventKind = "user_prompt_submit_hook_closed"
	EventSessionStartHookPlanned  EventKind = "session_start_hook_planned"
	EventSessionStartHookStarted  EventKind = "session_start_hook_started"
	EventSessionStartHookFinished EventKind = "session_start_hook_finished"
	EventSessionStartHookClosed   EventKind = "session_start_hook_closed"
	EventTurnStopHookPlanned      EventKind = "turn_stop_hook_planned"
	EventTurnStopHookDecided      EventKind = "turn_stop_hook_decided"
	EventToolPostHookPlanned      EventKind = "tool_post_hook_planned"
	EventToolPostHookCompleted    EventKind = "tool_post_hook_completed"
	EventToolHookGatePlanned      EventKind = "tool_hook_gate_planned"
	EventHookRunStarted           EventKind = "hook_run_started"
	EventHookRunFinished          EventKind = "hook_run_finished"
	EventHookExecutionStarted     EventKind = "hook_execution_started"
	EventHookExecutionFinished    EventKind = "hook_execution_finished"
	EventToolHookGateDecided      EventKind = "tool_hook_gate_decided"
	EventForkSummaryStarted       EventKind = "fork_summary_started"
	EventForkSummaryFinished      EventKind = "fork_summary_finished"
	EventAgentCreated             EventKind = "subagent_created"
	EventAgentFinished            EventKind = "subagent_finished"
	EventThreadSummaryForked      EventKind = "thread_summary_forked"
	EventCompactionStarted        EventKind = "compaction_started"
	EventPreCompactHookStarted    EventKind = "pre_compact_hook_started"
	EventPreCompactHookFinished   EventKind = "pre_compact_hook_finished"
	EventPreCompactHookDecided    EventKind = "pre_compact_hook_decided"
	EventPostCompactHookStarted   EventKind = "post_compact_hook_started"
	EventPostCompactHookFinished  EventKind = "post_compact_hook_finished"
	EventPostCompactHookClosed    EventKind = "post_compact_hook_closed"
	EventCompactionCompleted      EventKind = "compaction_completed"
	EventCompactionFailed         EventKind = "compaction_failed"
	EventSessionMeta              EventKind = "session_meta"
	EventThreadMeta               EventKind = "thread_meta"
	EventThreadForked             EventKind = "thread_forked"
	EventSessionTitleUpdated      EventKind = "session_title_updated"
	EventTurnInputsCommitted      EventKind = "turn_inputs_committed"
	EventTurnStarted              EventKind = "turn_started"
	EventProviderNativeCommit     EventKind = "provider_native_commit"
	EventSampleUsage              EventKind = "sample_usage"
	EventToolBatchRejected        EventKind = "tool_batch_rejected"
	EventToolCallReady            EventKind = "tool_call_ready"
	EventToolApprovalDecided      EventKind = "tool_approval_decided"
	EventToolExecutionStarted     EventKind = "tool_execution_started"
	EventBackgroundAgentFinished  EventKind = "background_subagent_finished"
	EventBackgroundExecFinished   EventKind = "background_exec_finished"
	EventToolCallResult           EventKind = "tool_call_result"
	EventTurnCompleted            EventKind = "turn_completed"
	EventTurnFailed               EventKind = "turn_failed"
)

// Record 是一行可独立校验的当前 JSONL 信封。
type Record struct {
	Sequence       uint64           `json:"seq"`
	Timestamp      time.Time        `json:"timestamp"`
	SessionID      domain.SessionID `json:"session_id"`
	ThreadID       domain.ThreadID  `json:"thread_id"`
	ParentThreadID domain.ThreadID  `json:"parent_thread_id,omitempty"`
	TurnID         domain.TurnID    `json:"turn_id,omitempty"`
	EventKind      EventKind        `json:"event_kind"`
	BatchID        uint64           `json:"batch_id"`
	BatchIndex     uint32           `json:"batch_index"`
	BatchSize      uint32           `json:"batch_size"`
	Payload        json.RawMessage  `json:"payload"`
	Checksum       string           `json:"checksum"`
}

// RecordDraft 是尚未由单 writer 分配顺序和 batch 边界的强类型记录。
type RecordDraft struct {
	descriptor     Descriptor
	parentThreadID domain.ThreadID
	turnID         domain.TurnID
	payload        json.RawMessage
}

// EventKind 返回 draft 的已校验事件种类。
func (draft RecordDraft) EventKind() EventKind { return draft.descriptor.Kind }

// ParentThreadID 返回 draft 的父 thread 标识。
func (draft RecordDraft) ParentThreadID() domain.ThreadID { return draft.parentThreadID }

// TurnID 返回 draft 的 turn 标识。
func (draft RecordDraft) TurnID() domain.TurnID { return draft.turnID }

// PayloadBytes 返回 draft 已编码 payload 的独立副本。
func (draft RecordDraft) PayloadBytes() json.RawMessage {
	return append(json.RawMessage(nil), draft.payload...)
}

// Identity 固定一个 thread journal 的不可变身份。
type Identity struct {
	SessionID domain.SessionID
	ThreadID  domain.ThreadID
}

// SessionMetaPayload 保存恢复所需的非敏感根 Session 元数据。
type SessionMetaPayload struct {
	RootThreadID domain.ThreadID       `json:"root_thread_id"`
	CreatedAt    time.Time             `json:"created_at"`
	Provider     domain.ProviderFamily `json:"provider"`
	ProviderWire string                `json:"provider_wire"`
	Model        string                `json:"model"`
	ServiceID    domain.ServiceID      `json:"service_id"`
	CreationCWD  string                `json:"creation_cwd"`
}

// ThreadMetaPayload 保存 thread 与父级的稳定关系。
type ThreadMetaPayload struct {
	Root           bool            `json:"root"`
	ParentThreadID domain.ThreadID `json:"parent_thread_id,omitempty"`
}

// TurnStartedPayload 表示当前文本 turn 已 durable 开始。
type TurnStartedPayload struct {
	ActivationID string `json:"activation_id"`
}

// NativeCommitPayload 保存 Provider-owned opaque 原生历史增量。
type NativeCommitPayload struct {
	Agent    *domain.AgentDelivery     `json:"subagent_delivery,omitempty"`
	Async    *domain.AsyncHookDelivery `json:"async_delivery,omitempty"`
	Provider domain.ProviderFamily     `json:"provider"`
	Wire     string                    `json:"wire"`
	Payload  json.RawMessage           `json:"payload"`
}

// ReadInputPayload 保存可严格恢复的Read输入。
type ReadInputPayload struct {
	FilePath string `json:"file_path"`
	Offset   int    `json:"offset"`
	Limit    int    `json:"limit"`
}

// GlobInputPayload 保存可严格恢复的 Glob 输入。
type GlobInputPayload struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Limit   int    `json:"limit"`
}

// GrepInputPayload 保存可严格恢复的 Grep 输入。
type GrepInputPayload struct {
	Pattern         string              `json:"pattern"`
	Path            string              `json:"path"`
	Glob            string              `json:"glob"`
	OutputMode      tool.GrepOutputMode `json:"output_mode"`
	CaseInsensitive bool                `json:"case_insensitive"`
	BeforeContext   int                 `json:"before_context"`
	AfterContext    int                 `json:"after_context"`
	Limit           int                 `json:"limit"`
}

type PatchReplacementPayload struct {
	OldText    string `json:"old_text"`
	NewText    string `json:"new_text"`
	ReplaceAll bool   `json:"replace_all"`
	LineBased  bool   `json:"line_based"`
}
type PatchInputPayload struct {
	FilePath     string                    `json:"file_path"`
	Replacements []PatchReplacementPayload `json:"replacements"`
}

// ExecInputPayload 保存默认化后的命令输入。
type ExecInputPayload struct {
	Command       string `json:"command"`
	Workdir       string `json:"workdir"`
	TimeoutMillis int    `json:"timeout_ms"`
}

// ToolBatchRejectedPayload 完整记录没有进入执行流程的同一组调用。
type ToolBatchRejectedPayload struct {
	Provider    domain.ProviderFamily `json:"provider"`
	SampleIndex uint32                `json:"sample_index"`
	Calls       []tool.RejectedCall   `json:"calls"`
}

// ToolCallReadyPayload 保存执行前已经durable的完整调用事实。
type ToolCallReadyPayload struct {
	MCPInput          *tool.MCPReadyEvidence    `json:"mcp_input,omitempty"`
	AgentInput        *tool.AgentInput          `json:"agent_input,omitempty"`
	TaskInput         *tool.TaskInput           `json:"task_input,omitempty"`
	QuestionInput     *tool.QuestionInput       `json:"question_input,omitempty"`
	SkillInput        *SkillInputPayload        `json:"skill_input,omitempty"`
	ReadArtifactInput *ReadArtifactInputPayload `json:"read_artifact_input,omitempty"`
	InvocationID      tool.InvocationID         `json:"invocation_id"`
	ProviderCallID    tool.ProviderCallID       `json:"provider_call_id"`
	SampleIndex       uint32                    `json:"sample_index"`
	CallIndex         uint32                    `json:"call_index"`
	Capability        tool.CapabilityID         `json:"capability"`
	WireKind          tool.ProviderWireKind     `json:"wire_kind"`
	ReadInput         *ReadInputPayload         `json:"read_input,omitempty"`
	GlobInput         *GlobInputPayload         `json:"glob_input,omitempty"`
	GrepInput         *GrepInputPayload         `json:"grep_input,omitempty"`
	PatchInput        *PatchInputPayload        `json:"patch_input,omitempty"`
	CreateInput       *CreateInputPayload       `json:"create_input,omitempty"`
	WriteInput        *WriteInputPayload        `json:"write_input,omitempty"`
	ExecInput         *ExecInputPayload         `json:"exec_input,omitempty"`
}

// CreateInputPayload 保留编辑入口独占新建的原始调用约束。
type CreateInputPayload struct {
	Source   tool.FacadeID `json:"source"`
	FilePath string        `json:"file_path"`
	Content  string        `json:"content"`
}

// ToolApprovalDecidedPayload 保存批准决定的durable关联事实。
type ToolApprovalDecidedPayload struct {
	Hook         *ApprovalHookEvidence     `json:"hook,omitempty"`
	RequestID    tool.ApprovalRequestID    `json:"request_id"`
	InvocationID tool.InvocationID         `json:"invocation_id"`
	Fingerprint  tool.CandidateFingerprint `json:"fingerprint"`
	Outcome      tool.ApprovalOutcome      `json:"outcome"`
	Source       ApprovalDecisionSource    `json:"decision_source"`
	Metadata     ApprovalMetadataPayload   `json:"metadata"`
	Feedback     string                    `json:"feedback,omitempty"`
}

// ToolExecutionStartedPayload 标记executor接收调用的线性化点。
type ToolExecutionStartedPayload struct {
	Agent        *domain.AgentLink `json:"agent,omitempty"`
	InvocationID tool.InvocationID `json:"invocation_id"`
}

// ReadResultMetadataPayload 保存不含绝对路径和文件正文的Read结果元数据。
type ReadResultMetadataPayload struct {
	RelativePath      string `json:"relative_path"`
	RequestedOffset   int    `json:"requested_offset"`
	RequestedLimit    int    `json:"requested_limit"`
	StartLine         int    `json:"start_line"`
	EndLine           int    `json:"end_line"`
	ReachedEOF        bool   `json:"reached_eof"`
	LongLineTruncated bool   `json:"long_line_truncated"`
	OutputTruncated   bool   `json:"output_truncated"`
}

type SearchSkipCountsPayload struct {
	Binary      int `json:"binary"`
	InvalidUTF8 int `json:"invalid_utf8"`
	TooLarge    int `json:"too_large"`
	Unreadable  int `json:"unreadable"`
	Unsupported int `json:"unsupported"`
	Disappeared int `json:"disappeared"`
}

type GlobResultMetadataPayload struct {
	ModelOmittedMatches int                         `json:"model_omitted_matches"`
	Saving              tool.ArtifactSaving         `json:"saving"`
	Matches             []string                    `json:"matches"`
	Truncated           bool                        `json:"truncated"`
	OmittedMatches      int                         `json:"omitted_matches"`
	VisitedEntries      int                         `json:"visited_entries"`
	IncompleteReason    tool.SearchIncompleteReason `json:"incomplete_reason"`
	Skipped             SearchSkipCountsPayload     `json:"skipped"`
}

type GrepMatchPayload struct {
	RelativePath string `json:"relative_path"`
	Line         int    `json:"line"`
	Text         string `json:"text"`
	MatchingLine bool   `json:"matching_line"`
	Count        int    `json:"count"`
}

type GrepResultMetadataPayload struct {
	ModelOmittedMatches int                         `json:"model_omitted_matches"`
	Saving              tool.ArtifactSaving         `json:"saving"`
	Mode                tool.GrepOutputMode         `json:"mode"`
	Matches             []GrepMatchPayload          `json:"matches"`
	MatchingLines       int                         `json:"matching_lines"`
	Truncated           bool                        `json:"truncated"`
	OmittedMatches      int                         `json:"omitted_matches"`
	VisitedEntries      int                         `json:"visited_entries"`
	ScannedFiles        int                         `json:"scanned_files"`
	ScannedBytes        int64                       `json:"scanned_bytes"`
	IncompleteReason    tool.SearchIncompleteReason `json:"incomplete_reason"`
	Skipped             SearchSkipCountsPayload     `json:"skipped"`
}

type PatchResultMetadataPayload struct {
	RelativePath     string `json:"relative_path"`
	ReplacementCount int    `json:"replacement_count"`
	AddedLines       int    `json:"added_lines"`
	RemovedLines     int    `json:"removed_lines"`
}

// ToolCallResultPayload 保存无需重新执行即可恢复的冻结结果。
type ToolCallResultPayload struct {
	MCPMetadata          *tool.MCPResultMetadata      `json:"mcp_metadata,omitempty"`
	PreFeedback          *tool.PreFeedbackSection     `json:"pre_feedback,omitempty"`
	AgentMetadata        *tool.AgentResult            `json:"agent_metadata,omitempty"`
	TaskMetadata         *TaskResultPayload           `json:"task_metadata,omitempty"`
	QuestionMetadata     *tool.QuestionResultMetadata `json:"question_metadata,omitempty"`
	SkillMetadata        *SkillResultPayload          `json:"skill_metadata,omitempty"`
	Budget               tool.ResultBudgetMetadata    `json:"budget"`
	ReadArtifactMetadata *ReadArtifactResultPayload   `json:"read_artifact_metadata,omitempty"`
	InvocationID         tool.InvocationID            `json:"invocation_id"`
	Capability           tool.CapabilityID            `json:"capability"`
	WireKind             tool.ProviderWireKind        `json:"wire_kind"`
	Status               tool.ResultStatus            `json:"status"`
	Code                 string                       `json:"code"`
	Preview              string                       `json:"preview"`
	ReadMetadata         *ReadResultMetadataPayload   `json:"read_metadata,omitempty"`
	GlobMetadata         *GlobResultMetadataPayload   `json:"glob_metadata,omitempty"`
	GrepMetadata         *GrepResultMetadataPayload   `json:"grep_metadata,omitempty"`
	PatchMetadata        *PatchResultMetadataPayload  `json:"patch_metadata,omitempty"`
	WriteMetadata        *WriteResultMetadataPayload  `json:"write_metadata,omitempty"`
	ExecMetadata         *ExecResultMetadataPayload   `json:"exec_metadata,omitempty"`
}

// TaskResultPayload 保留原候选，只有成功结果携带完整已应用更新。
type TaskResultPayload struct {
	Input  tool.TaskInput     `json:"input"`
	Update *domain.TaskUpdate `json:"update,omitempty"`
}

// ReadArtifactInputPayload 保存完整默认化范围，不在恢复时重新应用默认值。
type ReadArtifactInputPayload struct {
	ID     tool.ArtifactID `json:"artifact_id"`
	Offset uint64          `json:"offset"`
	Limit  uint64          `json:"limit"`
}

// ReadArtifactResultPayload 的成功页与错误结果通过当前状态标签严格区分。
type ReadArtifactResultPayload struct {
	Input ReadArtifactInputPayload `json:"input"`
	Page  *tool.ArtifactPage       `json:"page,omitempty"`
}

// ExecResultMetadataPayload 是命令的唯一当前持久化摘要，不包含进程标识。
type ExecResultMetadataPayload struct {
	StdoutSaving   tool.ArtifactSaving `json:"stdout_saving"`
	StderrSaving   tool.ArtifactSaving `json:"stderr_saving"`
	Workdir        string              `json:"workdir"`
	ExitCode       int                 `json:"exit_code"`
	ExitKnown      bool                `json:"exit_known"`
	DurationMillis int64               `json:"duration_ms"`
	StdoutObserved int64               `json:"stdout_observed"`
	StdoutRetained int64               `json:"stdout_retained"`
	StderrObserved int64               `json:"stderr_observed"`
	StderrRetained int64               `json:"stderr_retained"`
	TimedOut       bool                `json:"timed_out"`
	Cancelled      bool                `json:"cancelled"`
	Truncated      bool                `json:"truncated"`
}

// TurnCompletedPayload 表示当前文本 turn 已 durable 成功结束。
type TurnCompletedPayload struct{}

// TurnFailedPayload 表示不进入 Provider 原生历史的失败边界。
type TurnFailedPayload struct {
	Code      string `json:"code"`
	Message   string `json:"message,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

type recordPayload interface {
	AgentOrigin | AgentCompletion |
		HookRunStarted | HookRunFinished |
		domain.StopPlan | domain.StopDecision | domain.HookPlan | domain.HookRunIdentity | domain.HookFinished | domain.PostHookPlan | domain.PostHookTerminal | domain.HookGateDecision |
		ForkSummaryFinishedPayload | ThreadSummaryForkedPayload |
		CompactionStartedPayload | CompactionCompletedPayload | CompactionFailedPayload | PreCompactHookFinishedPayload | PreCompactHookDecidedPayload |
		domain.HookRunResult | PostCompactHookClosedPayload | sessionStartPlanWire | SessionStartFinishedPayload | SessionStartClosedPayload |
		TurnInputsPayload | promptSubmitPlanWire | PromptSubmitDecision | promptSubmitClosure |
		SessionMetaPayload | ThreadMetaPayload | ThreadForkedPayload | sessionTitleUpdatedPayload | TurnStartedPayload | NativeCommitPayload |
		SampleUsagePayload | ToolBatchRejectedPayload | ToolCallReadyPayload | ToolExecutionStartedPayload |
		ToolApprovalDecidedPayload | ToolCallResultPayload | BackgroundAgentFinished | BackgroundExecFinished | TurnCompletedPayload | TurnFailedPayload
}
