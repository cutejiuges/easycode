package provider

import (
	"fmt"
	"slices"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// RestoreRecord 将 opaque 原生增量绑定到已校验的 turn 和提交角色。
type RestoreRecord struct {
	agent          *domain.AgentContext
	rejected       []tool.RejectedCall
	feedback       *domain.StopFeedback
	sessionStart   *SessionStartMetadata
	async          *domain.AsyncHookDelivery
	toolOutputs    []tool.ModelOutput
	readyCalls     []tool.Invocation
	readyResults   []tool.InvocationResult
	expectedTask   *domain.TaskProgressState
	source         *CompactionSource
	checkpoint     *CheckpointEnvelope
	importedSHA256 string
	turnID         domain.TurnID
	role           domain.NativeCommitRole
	association    domain.InputAssociation
	envelope       NativeCommitEnvelope
}

// NewImportedSummaryRestoreRecord 创建独立于普通增量和 checkpoint 的初始摘要记录。
func NewImportedSummaryRestoreRecord(envelope NativeCommitEnvelope, digest string) (RestoreRecord, error) {
	if !domain.ValidFingerprint(digest) {
		return RestoreRecord{}, fmt.Errorf("imported summary digest is invalid")
	}
	cloned, err := envelope.Clone()
	if err != nil {
		return RestoreRecord{}, err
	}
	return RestoreRecord{importedSHA256: digest, envelope: cloned}, nil
}

// NewInputRestoreRecord 创建必须具有完整输入关联的恢复记录。
func NewInputRestoreRecord(association domain.InputAssociation, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	if err := association.Validate(); err != nil {
		return RestoreRecord{}, err
	}
	cloned, err := envelope.Clone()
	if err != nil {
		return RestoreRecord{}, err
	}
	return RestoreRecord{turnID: association.TurnID(), role: domain.NativeCommitUserInputs, association: association, envelope: cloned}, nil
}

// NewAgentRestoreRecord 使用父日志重建的来源核对原生正文。
func NewAgentRestoreRecord(value domain.AgentContext, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	record, err := newRestoreRecord(value.Delivery.TurnID, domain.NativeCommitAgentReport, envelope)
	if err != nil {
		return RestoreRecord{}, err
	}
	record.agent = &value
	return record, record.Validate()
}

// NewAsyncRestoreRecord 绑定已验证的交付凭据及真实模型增量。
func NewAsyncRestoreRecord(delivery domain.AsyncHookDelivery, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	record, err := newRestoreRecord(delivery.TurnID, domain.NativeCommitAsyncHookContext, envelope)
	if err != nil {
		return RestoreRecord{}, err
	}
	cloned := delivery.Clone()
	record.async = &cloned
	return record, record.Validate()
}

// NewSampleRestoreRecord 创建模型 sample 的恢复记录。
func NewSampleRestoreRecord(turnID domain.TurnID, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	return newRestoreRecord(turnID, domain.NativeCommitSample, envelope)
}

// NewRejectedRestoreRecord 绑定同一组未执行调用的采样或反馈，拒绝与普通工具事实混用。
func NewRejectedRestoreRecord(turn domain.TurnID, role domain.NativeCommitRole, envelope NativeCommitEnvelope, calls []tool.RejectedCall) (RestoreRecord, error) {
	record, err := newRestoreRecord(turn, role, envelope)
	if err != nil {
		return RestoreRecord{}, err
	}
	if len(calls) == 0 {
		return RestoreRecord{}, fmt.Errorf("missing rejected tool evidence")
	}
	record.rejected = slices.Clone(calls)
	return record, record.Validate()
}

// NewToolOutputRestoreRecord 创建工具结果的恢复记录。
func NewToolOutputRestoreRecord(turnID domain.TurnID, envelope NativeCommitEnvelope, outputs []tool.ModelOutput) (RestoreRecord, error) {
	record, err := newRestoreRecord(turnID, domain.NativeCommitToolOutputs, envelope)
	if err != nil {
		return RestoreRecord{}, err
	}
	record.toolOutputs = append([]tool.ModelOutput(nil), outputs...)
	return record, record.Validate()
}

// ToolOutputs 返回已校验事实生成的输出证据，不读取原生文本标签。
func (record RestoreRecord) ToolOutputs() []tool.ModelOutput {
	return append([]tool.ModelOutput(nil), record.toolOutputs...)
}

func newRestoreRecord(turnID domain.TurnID, role domain.NativeCommitRole, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	if !turnID.Valid() {
		return RestoreRecord{}, fmt.Errorf("restore turn ID is invalid")
	}
	cloned, err := envelope.Clone()
	if err != nil {
		return RestoreRecord{}, err
	}
	return RestoreRecord{turnID: turnID, role: role, envelope: cloned}, nil
}

// TurnID 返回记录所属的真实 turn。
func (record RestoreRecord) TurnID() domain.TurnID { return record.turnID }

// Role 返回回放 grammar 确定的提交角色。
func (record RestoreRecord) Role() domain.NativeCommitRole { return record.role }

// Envelope 返回经校验的独立原生增量。
func (record RestoreRecord) Envelope() (NativeCommitEnvelope, error) {
	if record.checkpoint != nil || record.source != nil || record.importedSHA256 != "" {
		return NativeCommitEnvelope{}, fmt.Errorf("restore record is not a native commit")
	}

	if err := record.Validate(); err != nil {
		return NativeCommitEnvelope{}, err
	}
	return record.envelope.Clone()
}

// Association 返回用户输入的独立关联，其他角色返回不存在。
func (record RestoreRecord) Association() (domain.InputAssociation, bool) {
	if record.role != domain.NativeCommitUserInputs {
		return domain.InputAssociation{}, false
	}
	return record.association, record.association.Validate() == nil
}

// Validate 拒绝零值或不匹配的恢复角色。
func (record RestoreRecord) Validate() error {
	if (record.role == domain.NativeCommitAgentReport) != (record.agent != nil) || record.agent != nil && (record.agent.Delivery.TurnID != record.turnID || record.agent.Validate() != nil) {
		return fmt.Errorf("invalid subagent restore evidence")
	}
	if (record.role == domain.NativeCommitAsyncHookContext) != (record.async != nil) || record.async != nil && (record.async.TurnID != record.turnID || record.async.Validate() != nil) {
		return fmt.Errorf("invalid async context restore evidence")
	}
	if (record.role == domain.NativeCommitSessionStartContext) != (record.sessionStart != nil) {
		return fmt.Errorf("unrelated session start restore evidence")
	}
	if record.expectedTask != nil && record.checkpoint == nil {
		return fmt.Errorf("unrelated checkpoint task evidence")
	}
	if (record.role == domain.NativeCommitHookFeedback) != (record.feedback != nil) {
		return fmt.Errorf("unrelated hook feedback restore evidence")
	}
	if record.feedback != nil {
		sample, _ := record.feedback.Identity.Target.AssistantSample()
		if record.feedback.Validate() != nil || sample.TurnID != record.turnID {
			return fmt.Errorf("invalid hook feedback restore evidence")
		}
	}
	if len(record.rejected) != 0 {
		if record.role != domain.NativeCommitSample && record.role != domain.NativeCommitToolOutputs || len(record.readyCalls)+len(record.readyResults)+len(record.toolOutputs) > 0 || tool.ValidateRejectedCalls(record.envelope.Family(), record.rejected) != nil {
			return fmt.Errorf("invalid rejected batch restore evidence")
		}
	} else if record.role == domain.NativeCommitToolOutputs {
		if len(record.toolOutputs) == 0 {
			return fmt.Errorf("tool output restore evidence is required")
		}
		seen := make(map[tool.ProviderCallID]bool)
		for _, output := range record.toolOutputs {
			if output.Validate() != nil || tool.ValidateFrozenResult(output.Result()) != nil || seen[output.Result().ProviderCallID()] {
				return fmt.Errorf("invalid tool output restore evidence")
			}
			seen[output.Result().ProviderCallID()] = true
		}
	} else if len(record.toolOutputs) != 0 {
		return fmt.Errorf("unrelated tool output restore evidence")
	}

	if len(record.readyCalls) > 0 || len(record.readyResults) > 0 {
		if record.source != nil || record.checkpoint != nil || record.role != domain.NativeCommitSample {
			return fmt.Errorf("ready facts require a sample restore record")
		}
		seen := make(map[tool.ProviderCallID]bool, len(record.readyCalls))
		for _, q := range record.readyCalls {
			if q.Validate() != nil || seen[q.ProviderCallID()] {
				return fmt.Errorf("invalid ready restore facts")
			}
			seen[q.ProviderCallID()] = true
		}
		seenResults := make(map[tool.ProviderCallID]bool, len(record.readyResults))
		for _, result := range record.readyResults {
			if tool.ValidateFrozenResult(result) != nil || (result.Capability() != tool.CapabilityAgent && result.Capability() != tool.CapabilityMCP && result.Capability() != tool.CapabilityQuestion && result.Capability() != tool.CapabilityTaskProgress) || seenResults[result.ProviderCallID()] {
				return fmt.Errorf("invalid ready restore result")
			}
			matched := false
			for _, inv := range record.readyCalls {
				if inv.ProviderCallID() != result.ProviderCallID() || inv.InvocationID() != result.InvocationID() || inv.Capability() != result.Capability() {
					continue
				}
				q, isQuestion := inv.Question()
				task, isTask := inv.Task()
				if (inv.Capability() == tool.CapabilityAgent || inv.Capability() == tool.CapabilityMCP) && tool.ValidateResultInput(inv, result) == nil || isQuestion && q.Input().Fingerprint() == result.QuestionMetadata().Fingerprint || isTask && task.Input().Equal(result.TaskInput()) {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("ready restore result has no matching ready fact")
			}
			seenResults[result.ProviderCallID()] = true
		}
	}
	if record.importedSHA256 != "" {
		if record.source != nil || record.checkpoint != nil || record.turnID != "" || record.role != "" || record.association.TurnID() != "" || !domain.ValidFingerprint(record.importedSHA256) {
			return fmt.Errorf("imported summary restore record is invalid")
		}
		_, err := record.envelope.Clone()
		return err
	}
	if record.source != nil {
		if record.checkpoint != nil || record.turnID != "" || record.role != "" || record.association.TurnID() != "" || record.envelope.Family() != "" {
			return fmt.Errorf("compaction source record contains unrelated fields")
		}
		return record.source.Validate()
	}

	if record.checkpoint != nil {
		if record.turnID != "" || record.role != "" || record.association.TurnID() != "" || record.envelope.Family() != "" {
			return fmt.Errorf("checkpoint restore record contains turn fields")
		}
		if record.expectedTask == nil || record.expectedTask.Validate() != nil {
			return fmt.Errorf("checkpoint task evidence is required")
		}
		_, err := record.checkpoint.Clone()
		return err
	}

	if record.sessionStart != nil {
		if record.sessionStart.Target.TurnID != record.turnID || record.association.TurnID() != "" {
			return fmt.Errorf("invalid session start restore scope")
		}
		if err := record.sessionStart.Target.Validate(); err != nil {
			return err
		}
		if len(record.sessionStart.Proofs) == 0 || len(record.sessionStart.Proofs) > domain.MaxHookMatches {
			return fmt.Errorf("invalid session start restore evidence count")
		}
		previous, total := -1, 0
		for _, proof := range record.sessionStart.Proofs {
			if err := proof.Validate(); err != nil || proof.Ordinal <= previous {
				return fmt.Errorf("invalid session start restore evidence order")
			}
			previous = proof.Ordinal
			total += proof.Bytes
		}
		if total > domain.MaxSessionStartContextBytes {
			return fmt.Errorf("session start restore evidence exceeds budget")
		}
		_, err := record.envelope.Clone()
		return err
	}

	if !record.turnID.Valid() {
		return fmt.Errorf("restore turn ID is invalid")
	}
	if _, err := record.envelope.Clone(); err != nil {
		return err
	}
	switch record.role {
	case domain.NativeCommitUserInputs:
		if record.association.Validate() != nil || record.association.TurnID() != record.turnID {
			return fmt.Errorf("restore input association is invalid")
		}
	case domain.NativeCommitSample, domain.NativeCommitToolOutputs, domain.NativeCommitHookFeedback, domain.NativeCommitAsyncHookContext, domain.NativeCommitAgentReport:
		if record.association.TurnID() != "" {
			return fmt.Errorf("restore record has unrelated input association")
		}
	default:
		return fmt.Errorf("restore commit role is invalid")
	}
	return nil
}

// NewSessionStartContextRestoreRecord 绑定已验证的关闭事实与原生上下文。
func NewSessionStartContextRestoreRecord(target domain.SessionStartTarget, proofs []domain.SessionStartProof, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	cloned, err := envelope.Clone()
	if err != nil {
		return RestoreRecord{}, err
	}
	record := RestoreRecord{
		role: domain.NativeCommitSessionStartContext, turnID: target.TurnID, envelope: cloned,
		sessionStart: &SessionStartMetadata{Target: target, Proofs: slices.Clone(proofs)},
	}
	if err := record.Validate(); err != nil {
		return RestoreRecord{}, err
	}
	return record, nil
}

// WithReadyFacts 绑定同一 sample 的完整原始 ready 与已提交提问/任务结果，不改变原生信封。
func (record RestoreRecord) WithReadyFacts(calls []tool.Invocation, results []tool.InvocationResult) (RestoreRecord, error) {
	if record.role != domain.NativeCommitSample || record.source != nil || record.checkpoint != nil {
		return RestoreRecord{}, fmt.Errorf("ready facts require a sample restore record")
	}
	record.readyCalls = cloneReadyInvocations(calls)
	record.readyResults = append([]tool.InvocationResult(nil), results...)
	return record, record.Validate()
}
func cloneReadyInvocations(calls []tool.Invocation) []tool.Invocation {
	out := make([]tool.Invocation, len(calls))
	for i, call := range calls {
		out[i] = call.Clone()
	}
	return out
}

// ReadyInvocations 返回完整原始调用副本，不能以有效参数替换该证据。
func (record RestoreRecord) ReadyInvocations() []tool.Invocation {
	return cloneReadyInvocations(record.readyCalls)
}

// NewCheckpointRestoreRecord 保留与普通增量交错的独立 checkpoint。
func NewCheckpointRestoreRecord(checkpoint CheckpointEnvelope, expected domain.TaskProgressState) (RestoreRecord, error) {
	clone, err := checkpoint.Clone()
	if err != nil {
		return RestoreRecord{}, err
	}
	if err := expected.Validate(); err != nil {
		return RestoreRecord{}, err
	}
	tasks := expected.Clone()
	return RestoreRecord{checkpoint: &clone, expectedTask: &tasks}, nil
}

// ExpectedTaskProgress 返回由来源 journal 前缀验证得到的独立任务证据。
func (record RestoreRecord) ExpectedTaskProgress() (domain.TaskProgressState, bool) {
	if record.checkpoint == nil || record.expectedTask == nil {
		return domain.TaskProgressState{}, false
	}
	return record.expectedTask.Clone(), true
}

// IsCheckpoint 判断恢复记录是否具有独立窗口边界。
func (record RestoreRecord) IsCheckpoint() bool { return record.checkpoint != nil }

// Checkpoint 返回经过校验且不共享 payload 的 checkpoint。
func (record RestoreRecord) Checkpoint() (CheckpointEnvelope, error) {
	if record.checkpoint == nil {
		return CheckpointEnvelope{}, fmt.Errorf("restore record is not a checkpoint")
	}
	if err := record.Validate(); err != nil {
		return CheckpointEnvelope{}, err
	}
	return record.checkpoint.Clone()
}

// NewCompactionSourceRestoreRecord 在开始事实的位置校验来源，包括最终失败或中断的操作。
func NewCompactionSourceRestoreRecord(source CompactionSource) (RestoreRecord, error) {
	if err := source.Validate(); err != nil {
		return RestoreRecord{}, err
	}
	return RestoreRecord{source: &source}, nil
}

// CompactionSource 返回仅用于校验的来源标记，不产生原生增量。
func (record RestoreRecord) CompactionSource() (CompactionSource, bool) {
	if record.source == nil {
		return CompactionSource{}, false
	}
	return *record.source, true
}

// NewStopFeedbackRestoreRecord 绑定已验证决定的最终字节，不从展示或配置补全反馈。
func NewStopFeedbackRestoreRecord(feedback domain.StopFeedback, envelope NativeCommitEnvelope) (RestoreRecord, error) {
	if feedback.Validate() != nil {
		return RestoreRecord{}, fmt.Errorf("invalid stop feedback restore evidence")
	}
	sample, _ := feedback.Identity.Target.AssistantSample()
	record, err := newRestoreRecord(sample.TurnID, domain.NativeCommitHookFeedback, envelope)
	if err != nil {
		return RestoreRecord{}, err
	}
	record.feedback = &feedback
	return record, record.Validate()
}

// StopFeedback 返回已验证持久化决定的独立证据。
func (record RestoreRecord) StopFeedback() (domain.StopFeedback, bool) {
	if record.feedback == nil {
		return domain.StopFeedback{}, false
	}
	return *record.feedback, true
}
