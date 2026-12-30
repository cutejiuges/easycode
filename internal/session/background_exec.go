package session

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// BackgroundCommand 绑定已确认的交接回执，不保存任何系统进程身份。
type BackgroundCommand struct {
	TurnID     domain.TurnID
	Receipt    uint64
	Invocation tool.ExecInvocation
	Allowance  int
}

// BackgroundExecFinished 独立记录实际终态，永不占用模型工具位置。
type BackgroundExecFinished struct {
	InvocationID tool.InvocationID         `json:"invocation_id"`
	Receipt      uint64                    `json:"receipt_sequence"`
	Source       tool.InputResultOrigin    `json:"source"`
	Status       tool.ResultStatus         `json:"status"`
	Code         string                    `json:"code"`
	Preview      string                    `json:"preview"`
	Metadata     ExecResultMetadataPayload `json:"exec_metadata"`
}

const interruptedCommand = "The session ended before the background command's outcome was recorded. Its exit status is unknown."

// Interrupted 仅为没有可确认终态的交接补写未知结果。
func (b BackgroundCommand) Interrupted() tool.InvocationResult {
	return tool.NewExecErrorResult(b.Invocation, tool.ResultOutcomeUncertain, "background_interrupted", interruptedCommand)
}

// NewBackgroundExecFinishedDraft 核对已交接调用和实际执行的关联。
func NewBackgroundExecFinishedDraft(b BackgroundCommand, source tool.InputResultOrigin, result tool.InvocationResult) (RecordDraft, error) {
	if !b.TurnID.Valid() || b.Invocation.Validate() != nil || b.Allowance < tool.SafetyResultBytes || b.Allowance > tool.ExecModelPreviewBytes || result.Validate() != nil || result.Capability() != tool.CapabilityExec || result.ProviderCallID() != b.Invocation.ProviderCallID() {
		return RecordDraft{}, errors.New("invalid background command result")
	}
	p := BackgroundExecFinished{InvocationID: result.InvocationID(), Receipt: b.Receipt, Source: source, Status: result.Status(), Code: result.Code(), Preview: result.Preview().Text(), Metadata: execMetadataPayload(result.ExecMetadata())}
	if _, err := p.bind(b); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventBackgroundExecFinished, "", b.TurnID, p)
}

func (p BackgroundExecFinished) validOutcome() bool {
	switch p.Source {
	case tool.InputResultRecovery:
		m := p.Metadata
		return p.Status == tool.ResultOutcomeUncertain && p.Code == "background_interrupted" && p.Preview == interruptedCommand && !m.ExitKnown && !m.TimedOut && !m.Cancelled && !m.Truncated && m.DurationMillis == 0 && m.StdoutObserved == 0 && m.StderrObserved == 0 && m.StdoutSaving.Status() == tool.ArtifactNotNeeded && m.StderrSaving.Status() == tool.ArtifactNotNeeded
	case tool.InputResultExecution:
		switch p.Status {
		case tool.ResultSuccess:
			return p.Code == "ok"
		case tool.ResultCancelled:
			return p.Code == "cancelled"
		case tool.ResultError:
			return p.Code == "timed_out"
		case tool.ResultOutcomeUncertain:
			return p.Code == "invalid_process_result" || p.Code == "process_cleanup_uncertain" || p.Code == "output_cleanup_incomplete"
		}
	}
	return false
}

// DecodeBackgroundExecFinished 在关联历史前拒绝完整坏行及错误归属。
func DecodeBackgroundExecFinished(r Record) (BackgroundExecFinished, error) {
	p, err := decodeKnownPayload[BackgroundExecFinished](r, EventBackgroundExecFinished)
	if err != nil || !r.TurnID.Valid() || !p.InvocationID.Valid() || p.Receipt == 0 || r.Sequence != 0 && p.Receipt >= r.Sequence || !p.validOutcome() {
		return BackgroundExecFinished{}, errors.New("invalid background command outcome")
	}
	m, err := p.Metadata.domain()
	if err != nil || m.ValidateOutcome(p.InvocationID, p.Status, p.Code) != nil {
		return BackgroundExecFinished{}, errors.New("invalid background command metadata")
	}
	if _, err = tool.NewModelPreview(p.Preview); err != nil {
		return BackgroundExecFinished{}, err
	}
	for _, s := range []tool.ArtifactSaving{m.StdoutSaving(), m.StderrSaving()} {
		if d, ok := s.Descriptor(); ok && r.ThreadID != "" && d.ThreadID() != r.ThreadID {
			return BackgroundExecFinished{}, errors.New("background artifact thread mismatch")
		}
	}
	return p, nil
}

func (p BackgroundExecFinished) bind(b BackgroundCommand) (tool.InvocationResult, error) {
	if !p.validOutcome() || b.Receipt == 0 || p.Receipt != b.Receipt || p.InvocationID != b.Invocation.InvocationID() || p.Metadata.Workdir != b.Invocation.Input().Workdir() || len(p.Preview) > b.Allowance {
		return tool.InvocationResult{}, errors.New("background receipt mismatch")
	}
	m, err := p.Metadata.domain()
	if err != nil {
		return tool.InvocationResult{}, err
	}
	preview, err := tool.NewModelPreview(p.Preview)
	if err != nil {
		return tool.InvocationResult{}, err
	}
	return tool.NewExecInvocationResult(b.Invocation, p.Status, p.Code, preview, m)
}

// CommandOutcome 是已验证的本地结论，独立于原来的模型回执。
type CommandOutcome struct {
	Sequence uint64
	Source   tool.InputResultOrigin
	Result   tool.InvocationResult
}

type commandLedger struct {
	command BackgroundCommand
	call    *ReplayedToolCall
	paired  bool
}

func (a *activeReplayTurn) workspaceBlocks(call *ReplayedToolCall) bool {
	return (a.agent.pending() || a.command != nil && a.command.call != nil) && call.Invocation.Capability().WaitsForWorkspace()
}

// 可插入点不得拆开当轮的审批、检查或提交前缀。
func (a *activeReplayTurn) allowsBackgroundFinish(batch []Record) bool {
	if a == nil {
		return true
	}
	if a.promptSubmit.open() || !a.promptSubmit.allowsFollowing(a, batch) {
		return false
	}
	if a.position.phase != awaitingToolOutputs {
		return a.position.canSample()
	}
	// 最后一项结果和原生配对之间没有调度点。权限检查开始后也不能插入结算。
	if a.firstPendingTool() == nil {
		return false
	}
	for i := range a.position.calls {
		call := &a.position.calls[i]
		if callComplete(*call) {
			continue
		}
		if call.State != ReplayedToolCallReady || call.ApprovalSequence != 0 || call.Hooks != nil || call.PostHooks != nil || a.reviewing(string(call.Invocation.InvocationID())) {
			return false
		}
	}
	return true
}

func (c *replayCursor) acceptBackgroundFinished(batch []Record) error {
	b := &c.plan.command
	r := batch[0]
	if len(batch) != 1 || b.call == nil || !b.paired || r.TurnID != b.command.TurnID || c.compaction.active != nil || c.compaction.postCompact != nil || c.sessionStart.open != nil || !c.active.allowsBackgroundFinish(batch) {
		return replayCorrupt("background command settlement out of order")
	}
	p, err := DecodeBackgroundExecFinished(r)
	if err != nil || p.Source == tool.InputResultRecovery && (c.active != nil || len(c.plan.runs.pending) != 0) {
		return replayCorrupt("invalid background settlement")
	}
	result, err := p.bind(b.command)
	if err != nil {
		return replayCorrupt("invalid background receipt binding")
	}
	c.artifacts.accept(result)
	b.call.finished = &CommandOutcome{Sequence: r.Sequence, Source: p.Source, Result: result}
	c.compaction.sessionStartTarget = domain.SessionStartTarget{}
	*b = commandLedger{}
	if c.active != nil {
		c.active.lastSequence = r.Sequence
	}
	return nil
}
