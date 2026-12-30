package protocol

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"easycode/internal/domain"
)

const (
	// MaxInputBytes 是单条 Runtime 文本输入的 UTF-8 字节上限。
	MaxInputBytes = domain.MaxUserInputBytes
	// MaxRequestIDBytes 是进程内关联标识的字节上限。
	MaxRequestIDBytes = 128
)

// CommandKind 描述宿主发送给 Runtime 的命令类型。
type CommandKind string

const (
	CommandResolveHookTrust          CommandKind = "resolve_hook_trust"
	CommandManageMCP                 CommandKind = "manage_mcp"
	CommandManageHooks               CommandKind = "manage_hooks"
	CommandSubmitInput               CommandKind = "submit_input"
	CommandSubmitConversationalInput CommandKind = "submit_conversational_input"
	CommandRetractInputs             CommandKind = "retract_inputs"
	CommandStopForegroundSubagent    CommandKind = "stop_foreground_subagent"
	CommandStopTurn                  CommandKind = "stop_turn"
	CommandInterrupt                 CommandKind = "interrupt"
	CommandQueryCache                CommandKind = "query_cache"
	CommandQueryContext              CommandKind = "query_context"
	CommandQueryEffort               CommandKind = "query_effort"
	CommandQueryTasks                CommandKind = "query_tasks"
	CommandQueryStatus               CommandKind = "query_status"
	CommandWatchStatus               CommandKind = "watch_status"
	CommandSetEffort                 CommandKind = "set_effort"
	CommandSetWorkMode               CommandKind = "set_work_mode"
	CommandApprovePlan               CommandKind = "approve_plan"
	CommandRenameSession             CommandKind = "rename_session"
	CommandCompactContext            CommandKind = "compact_context"
	CommandCancelCompaction          CommandKind = "cancel_compaction"
	CommandShutdown                  CommandKind = "shutdown"
	CommandResolveToolApproval       CommandKind = "resolve_tool_approval"
)

// RequestID 是调用方提供的进程内命令关联标识。
type RequestID string

// ParseRequestID 校验并返回不包含控制字符的 opaque request identity。
func ParseRequestID(value string) (RequestID, error) {
	if value == "" || len(value) > MaxRequestIDBytes || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
		return "", fmt.Errorf("request ID is invalid")
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return "", fmt.Errorf("request ID is invalid")
		}
	}
	return RequestID(value), nil
}

// Valid 判断 request identity 是否满足协议约束。
func (id RequestID) Valid() bool {
	_, err := ParseRequestID(string(id))
	return err == nil
}

// Command 是封闭的 Runtime 输入命令值对象。
type Command struct {
	backgroundAgent  BackgroundTarget
	shell            ShellTarget
	agent            ForegroundTarget
	inputDraft       domain.InputDraft
	files            domain.FileAttachments
	effortChoice     domain.EffortChoice
	questionResponse UserQuestionResponse

	hookTrust            HookTrustResponse
	mcpControl           *MCPControl
	hookControl          HookControl
	skillAttachment      domain.SkillAttachment
	hasSkillAttachment   bool
	instructions         string
	expectedCompactionID domain.CompactionID
	kind                 CommandKind
	requestID            RequestID
	sessionTitle         domain.SessionTitle
	workMode             domain.WorkMode
	planReview           PlanReviewRef
	text                 string
	inputIDs             []domain.InputID
	expectedTurnID       domain.TurnID
	approvalRequestID    string
	invocationID         string
	fingerprint          string
	decision             ApprovalDecision
	feedback             string
}

// NewResolveToolApprovalCommand 创建与活动批准请求完整关联的响应命令。
func NewResolveToolApprovalCommand(requestID RequestID, expectedTurnID domain.TurnID, approvalRequestID, invocationID, fingerprint string, decision ApprovalDecision, feedback string) (Command, error) {
	command := Command{kind: CommandResolveToolApproval, requestID: requestID, expectedTurnID: expectedTurnID, approvalRequestID: approvalRequestID, invocationID: invocationID, fingerprint: fingerprint, decision: decision, feedback: strings.TrimSpace(feedback)}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// NewSubmitInputCommand 创建文本输入命令。
func NewSubmitInputCommand(requestID RequestID, text string) (Command, error) {
	draft, err := domain.NewLiteralInputDraft(text)
	if err != nil {
		return Command{}, err
	}
	command := Command{kind: CommandSubmitInput, requestID: requestID, text: text, inputDraft: draft}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// NewInterruptCommand 创建只针对预期活动 turn 的中断命令。
func NewInterruptCommand(requestID RequestID, expectedTurnID domain.TurnID) (Command, error) {
	command := Command{kind: CommandInterrupt, requestID: requestID, expectedTurnID: expectedTurnID}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// NewShutdownCommand 创建显式关闭命令。
func NewShutdownCommand(requestID RequestID) (Command, error) {
	command := Command{kind: CommandShutdown, requestID: requestID}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// Kind 返回命令类型。
func (command Command) Kind() CommandKind { return command.kind }

// RequestID 返回命令关联标识。
func (command Command) RequestID() RequestID { return command.requestID }

// Text 返回 submit_input 文本；其他 kind 返回空字符串。
func (command Command) Text() string { return command.text }

// ExpectedTurnID 返回 interrupt 的目标；其他 kind 返回零值。
func (command Command) ExpectedTurnID() domain.TurnID      { return command.expectedTurnID }
func (command Command) ApprovalRequestID() string          { return command.approvalRequestID }
func (command Command) InvocationID() string               { return command.invocationID }
func (command Command) Fingerprint() string                { return command.fingerprint }
func (command Command) ApprovalDecision() ApprovalDecision { return command.decision }
func (command Command) Feedback() string                   { return command.feedback }

// Validate 验证命令 kind 和专属 payload。
func (command Command) Validate() error {
	inputKind := command.isInput()
	if inputKind {
		// 草稿构造时已冻结有序引用。正式接纳在 ValidateForAdmission 独立复核。
		if command.inputDraft.Text() != command.text || domain.ValidateUserText(command.text) != nil {
			return fmt.Errorf("invalid input draft")
		}
		if err := command.inputDraft.ValidateFiles(command.files); err != nil {
			return err
		}
		if command.InputByteSize() > MaxInputBytes {
			return fmt.Errorf("input exceeds byte limit")
		}
	} else if command.inputDraft.Text() != "" || command.inputDraft.Interactive() || command.files.Len() != 0 {
		return fmt.Errorf("command contains unrelated file input")
	}
	if command.kind == CommandSetEffort {
		if err := command.effortChoice.Validate(); err != nil {
			return err
		}
	} else if command.effortChoice != (domain.EffortChoice{}) {
		return fmt.Errorf("command contains unrelated effort choice")
	}
	if command.kind != CommandResolveUserQuestion && command.questionResponse != (UserQuestionResponse{}) {
		return fmt.Errorf("unexpected question response")
	}
	if command.kind != CommandRenameSession && command.sessionTitle != "" {
		return fmt.Errorf("command contains an unrelated session title")
	}
	if command.kind != CommandSetWorkMode && command.workMode != "" {
		return fmt.Errorf("command contains an unrelated work mode")
	}
	if command.kind != CommandApprovePlan && command.planReview != (PlanReviewRef{}) {
		return fmt.Errorf("command contains an unrelated plan review")
	}
	if command.kind == CommandBackgroundAgent || command.kind == CommandStopBackgroundAgent {
		if !command.backgroundAgent.valid() || (command.kind == CommandStopBackgroundAgent) != (command.backgroundAgent.Receipt != 0) {
			return fmt.Errorf("invalid subagent target")
		}
	} else if command.backgroundAgent != (BackgroundTarget{}) {
		return fmt.Errorf("unexpected subagent target")
	}
	if command.kind == CommandBackgroundExec || command.kind == CommandStopBackgroundExec {
		if !command.shell.valid() {
			return fmt.Errorf("invalid command target")
		}
	} else if command.shell != (ShellTarget{}) {
		return fmt.Errorf("unexpected command target")
	}
	if command.kind == CommandStopForegroundSubagent {
		t := command.agent
		if !t.Session.Valid() || !t.Parent.Valid() || !t.Turn.Valid() || !validUUIDv7Text(t.Invocation) || !t.Child.Valid() || t.Parent == t.Child {
			return fmt.Errorf("invalid foreground subagent target")
		}
	} else if command.agent != (ForegroundTarget{}) {
		return fmt.Errorf("unexpected foreground subagent target")
	}
	if command.hasSkillAttachment {
		if !inputKind || command.inputDraft.SkillIntent() == domain.InputSkillLiteral || command.skillAttachment.Validate() != nil {
			return fmt.Errorf("invalid Skill attachment")
		}
	} else if command.skillAttachment != (domain.SkillAttachment{}) {
		return fmt.Errorf("unexpected Skill attachment")
	}
	if !command.requestID.Valid() {
		return fmt.Errorf("command request ID is invalid")
	}
	if (command.kind == CommandManageMCP) != (command.mcpControl != nil) {
		return fmt.Errorf("unexpected MCP command payload")
	}
	if command.kind == CommandResolveHookTrust || command.kind == CommandManageHooks || command.kind == CommandManageMCP {
		if command.text != "" || len(command.inputIDs) > 0 || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" || command.instructions != "" || command.expectedCompactionID != "" || command.hasSkillAttachment {
			return fmt.Errorf("hook command contains unrelated payload")
		}
		if command.kind == CommandManageMCP {
			if command.hookControl != (HookControl{}) || command.hookTrust != (HookTrustResponse{}) {
				return fmt.Errorf("unexpected hook evidence")
			}
			return command.mcpControl.Validate()
		}
		if command.kind == CommandResolveHookTrust {
			if command.hookControl != (HookControl{}) {
				return fmt.Errorf("hook response has management payload")
			}
			return command.hookTrust.Validate()
		}
		if command.hookTrust != (HookTrustResponse{}) {
			return fmt.Errorf("hook management command has response payload")
		}
		return command.hookControl.Validate()
	}
	if command.hookTrust != (HookTrustResponse{}) || command.hookControl != (HookControl{}) {
		return fmt.Errorf("command has unrelated hook payload")
	}
	if command.kind != CommandRetractInputs && len(command.inputIDs) != 0 {
		return fmt.Errorf("command contains unrelated input IDs")
	}
	if command.kind != CommandCompactContext && command.instructions != "" {
		return fmt.Errorf("command contains unrelated compaction instructions")
	}
	if command.kind != CommandCancelCompaction && command.expectedCompactionID != "" {
		return fmt.Errorf("command contains unrelated compaction identity")
	}
	switch command.kind {
	case CommandApprovePlan:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("plan approval contains unrelated payload")
		}
		return command.planReview.Validate()
	case CommandSetWorkMode:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("work mode command contains unrelated payload")
		}
		return command.workMode.Validate()
	case CommandRenameSession:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("rename command contains unrelated payload")
		}
		return command.sessionTitle.Validate()
	case CommandResolveUserQuestion:
		if !command.expectedTurnID.Valid() || command.questionResponse.Validate() != nil || command.text != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("invalid question command payload")
		}
	case CommandStopForegroundSubagent, CommandQueryCache, CommandQueryContext, CommandQueryEffort, CommandQueryTasks, CommandQueryStatus, CommandWatchStatus, CommandWatchBackgroundAgent, CommandBackgroundAgent, CommandStopBackgroundAgent, CommandWatchCommands, CommandBackgroundExec, CommandStopBackgroundExec, CommandSetEffort, CommandCompactContext, CommandCancelCompaction:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("context command contains unrelated payload")
		}
		if !utf8.ValidString(command.instructions) || len(command.instructions) > domain.MaxCompactionInstructionsBytes || strings.TrimSpace(command.instructions) != command.instructions {
			return fmt.Errorf("compaction instructions are invalid")
		}
		if command.kind == CommandCancelCompaction && !command.expectedCompactionID.Valid() {
			return fmt.Errorf("compaction cancel target is invalid")
		}

	case CommandSubmitInput, CommandSubmitConversationalInput:
		if command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("submit command contains an interrupt target")
		}
	case CommandInterrupt, CommandStopTurn:
		if command.text != "" || !command.expectedTurnID.Valid() || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("interrupt command payload is invalid")
		}
	case CommandRetractInputs:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" || len(command.inputIDs) == 0 || len(command.inputIDs) > domain.MaxPendingInputs {
			return fmt.Errorf("retract command payload is invalid")
		}
		seen := make(map[domain.InputID]struct{}, len(command.inputIDs))
		for _, id := range command.inputIDs {
			if !id.Valid() {
				return fmt.Errorf("retract input ID is invalid")
			}
			if _, exists := seen[id]; exists {
				return fmt.Errorf("retract input ID is duplicated")
			}
			seen[id] = struct{}{}
		}
	case CommandShutdown:
		if command.text != "" || command.expectedTurnID != "" || command.approvalRequestID != "" || command.invocationID != "" || command.fingerprint != "" || command.decision != "" || command.feedback != "" {
			return fmt.Errorf("shutdown command contains a payload")
		}
	case CommandResolveToolApproval:
		if command.text != "" || !command.expectedTurnID.Valid() || !validUUIDv7Text(command.approvalRequestID) || !validUUIDv7Text(command.invocationID) || !validFingerprint(command.fingerprint) || !command.decision.Valid() || len(command.feedback) > 16<<10 || !utf8.ValidString(command.feedback) || (command.decision != ApprovalDeny && command.feedback != "") {
			return fmt.Errorf("approval command payload is invalid")
		}
	default:
		return fmt.Errorf("command kind is invalid")
	}
	return nil
}

// NewSubmitConversationalInputCommand 创建优先进入工具安全点的自动输入命令。
func NewSubmitConversationalInputCommand(requestID RequestID, text string) (Command, error) {
	draft, err := domain.NewLiteralInputDraft(text)
	if err != nil {
		return Command{}, err
	}
	command := Command{kind: CommandSubmitConversationalInput, requestID: requestID, text: text, inputDraft: draft}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// NewRetractInputsCommand 创建原子取回指定排队输入的命令。
func NewRetractInputsCommand(requestID RequestID, ids []domain.InputID) (Command, error) {
	command := Command{kind: CommandRetractInputs, requestID: requestID, inputIDs: append([]domain.InputID(nil), ids...)}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// NewStopTurnCommand 创建返还未消费自动输入的定向停止命令。
func NewStopTurnCommand(requestID RequestID, turnID domain.TurnID) (Command, error) {
	command := Command{kind: CommandStopTurn, requestID: requestID, expectedTurnID: turnID}
	if err := command.Validate(); err != nil {
		return Command{}, err
	}
	return command, nil
}

// InputIDs 返回独立的取回目标身份副本。
func (command Command) InputIDs() []domain.InputID {
	return append([]domain.InputID(nil), command.inputIDs...)
}

// NewQueryContextCommand 创建只读已提交窗口查询。
func NewQueryContextCommand(requestID RequestID) (Command, error) {
	command := Command{kind: CommandQueryContext, requestID: requestID}
	return command, command.Validate()
}

// NewQueryEffortCommand 创建进程内推理强度查询。
func NewQueryEffortCommand(requestID RequestID) (Command, error) {
	command := Command{kind: CommandQueryEffort, requestID: requestID}
	return command, command.Validate()
}

// NewSetEffortCommand 创建只影响后续操作的推理强度选择。
func NewSetEffortCommand(requestID RequestID, choice domain.EffortChoice) (Command, error) {
	command := Command{kind: CommandSetEffort, requestID: requestID, effortChoice: choice}
	return command, command.Validate()
}

// EffortChoice 返回设置命令的不可变选择。
func (command Command) EffortChoice() domain.EffortChoice { return command.effortChoice }

// NewRenameSessionCommand 创建当前会话的本地标题更新命令。
func NewRenameSessionCommand(requestID RequestID, title domain.SessionTitle) (Command, error) {
	command := Command{kind: CommandRenameSession, requestID: requestID, sessionTitle: title}
	return command, command.Validate()
}

// SessionTitle 返回命名命令的规范标题。
func (command Command) SessionTitle() domain.SessionTitle { return command.sessionTitle }

// NewCompactContextCommand 创建独立摘要请求，不分配输入身份。
func NewCompactContextCommand(requestID RequestID, instructions string) (Command, error) {
	command := Command{kind: CommandCompactContext, requestID: requestID, instructions: strings.TrimSpace(instructions)}
	return command, command.Validate()
}

// NewCancelCompactionCommand 创建定向取消，过期身份不能影响新操作。
func NewCancelCompactionCommand(requestID RequestID, id domain.CompactionID) (Command, error) {
	command := Command{kind: CommandCancelCompaction, requestID: requestID, expectedCompactionID: id}
	return command, command.Validate()
}

// Instructions 返回摘要关注点，其他命令为空。
func (command Command) Instructions() string { return command.instructions }

// ExpectedCompactionID 返回定向取消目标。
func (command Command) ExpectedCompactionID() domain.CompactionID {
	return command.expectedCompactionID
}

// WithSkillAttachment 冻结宿主在接收前准备的技能正文。
func (command Command) WithSkillAttachment(a domain.SkillAttachment) (Command, error) {
	command.skillAttachment = a
	command.hasSkillAttachment = true
	return command, command.Validate()
}

// SkillAttachment 返回只读值副本。
func (command Command) SkillAttachment() (domain.SkillAttachment, bool) {
	return command.skillAttachment, command.hasSkillAttachment
}

// InputByteSize 包含原文和附件的完整预算。
func (command Command) InputByteSize() int {
	return len(command.text) + command.skillAttachment.ByteSize() + command.files.ByteSize()
}

// NewSubmitConversationalInputDraftCommand 明确传递交互意图，不从普通文字推断读取。
func NewSubmitConversationalInputDraftCommand(requestID RequestID, draft domain.InputDraft) (Command, error) {
	command := Command{kind: CommandSubmitConversationalInput, requestID: requestID, text: draft.Text(), inputDraft: draft}
	return command, command.Validate()
}

// InputDraft 返回不可变意图，引用集合只可通过其副本 getter 访问。
func (command Command) InputDraft() domain.InputDraft { return command.inputDraft }

// WithFileAttachments 安装已准备的完整附件，不执行 I/O。
func (command Command) WithFileAttachments(files domain.FileAttachments) (Command, error) {
	command.files = files.Clone()
	return command, command.Validate()
}
func (command Command) FileAttachments() domain.FileAttachments { return command.files.Clone() }

func (command Command) isInput() bool {
	return command.kind == CommandSubmitInput || command.kind == CommandSubmitConversationalInput
}

// ValidateForAdmission 拒绝尚未准备完的交互草稿，普通文字仍保留 literal @ 语义。
func (command Command) ValidateForAdmission() error {
	if err := command.Validate(); err != nil {
		return err
	}
	if command.inputDraft.Interactive() {
		if err := command.inputDraft.Validate(); err != nil {
			return fmt.Errorf("invalid input draft")
		}
		if len(command.inputDraft.FileReferences()) != command.files.Len() {
			return fmt.Errorf("file input has not been prepared")
		}
	}
	if command.inputDraft.SkillIntent() == domain.InputSkillRequired && !command.hasSkillAttachment {
		return fmt.Errorf("skill input has not been prepared")
	}
	return nil
}
