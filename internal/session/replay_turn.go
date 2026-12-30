package session

import (
	"easycode/internal/domain"
	"easycode/internal/tool"
)

type replayPhase uint8

const (
	awaitingInitialInput replayPhase = iota + 1
	awaitingSample
	awaitingToolOutputs
	pairedToolOutputs
	checkingStop
)

// replayPosition 只保留当前采样点的后继和证据。工具结果齐备后仍须等待原生配对。
type replayPosition struct {
	delivered bool
	rejected  bool
	hasAgent  bool
	closeOnly bool
	phase     replayPhase
	calls     []ReplayedToolCall
	outputs   ToolOutputState
	stop      *ReplayedStop
}

func (p replayPosition) canSample() bool {
	return p.phase == awaitingSample || p.phase == pairedToolOutputs ||
		p.phase == checkingStop && p.stop.DeliverySequence != 0
}

func (p replayPosition) owesStopFeedback() bool {
	return p.phase == checkingStop && p.stop.PendingFeedback()
}

type activeReplayTurn struct {
	agent         *agentLedger
	agentStarts   int
	cancelledWait bool
	command       *commandLedger
	turnID        domain.TurnID
	activationID  string
	startSequence uint64
	lastSequence  uint64
	runs          *hookRunLedger
	artifacts     *artifactReplay
	taskProgress  *replayedTaskProgress

	position            replayPosition
	nextSampleIndex     uint32
	inputAtSample       bool
	autoCompactedSample bool
	promptSubmit        *promptSubmitReplay

	sessionStartChecked bool
	asyncContinued      bool
	stopContinuations   uint8
	stopFeedbackBytes   int
	rejections          uint8
	providerCallIDs     tool.TurnCallIDs
	budget              *tool.ResultBudget
	budgetTicket        *tool.ResultBudgetTicket
}

func (active *activeReplayTurn) nextSample() domain.AssistantSampleReference {
	return domain.AssistantSampleReference{TurnID: active.turnID, SampleIndex: active.nextSampleIndex}
}

// 被中断的等待与恢复补偿都只能按序收尾。只有后者限定恢复失败码。
func (active *activeReplayTurn) closingTools() bool {
	return active.cancelledWait || active.position.closeOnly
}

// 工具后的输入准备需要两种额度。单纯采样和 Stop 的反馈不占用新的工具调用名额。
func (active *activeReplayTurn) allowsAfterTools() bool {
	return !active.position.delivered && !active.closingTools() && active.rejections < 2 && active.position.phase == pairedToolOutputs &&
		active.providerCallIDs.Count() < tool.MaxBudgetCalls && active.nextSample().Validate() == nil
}

func (active *activeReplayTurn) allowsSteering() bool {
	return active.allowsAfterTools() || active.position.owesStopFeedback()
}

func (active *activeReplayTurn) allowsAutoCompaction() bool {
	if active.inputAtSample || active.autoCompactedSample {
		return false
	}
	if active.position.phase == awaitingInitialInput {
		return !active.sessionStartChecked
	}
	return active.allowsSteering()
}

// advanceSample 仅在整批通过后替换位置。无调用续轮已占用下一次输入位置。
func (active *activeReplayTurn) advanceSample(next replayPosition, sequence uint64) {
	active.position = next
	active.lastSequence = sequence
	active.nextSampleIndex++
	active.inputAtSample = next.phase == awaitingSample
	active.autoCompactedSample = false
	active.promptSubmit = nil
}

func acceptSampleBatch(plan *replayAccumulator, active *activeReplayTurn, batch []Record, seenInvocations map[tool.InvocationID]struct{}) (bool, error) {
	if active.closingTools() || !active.position.canSample() || active.nextSample().Validate() != nil || active.rejections >= 2 || active.providerCallIDs.Count() >= tool.MaxBudgetCalls || len(batch) < 3 || batch[1].EventKind != EventSampleUsage {
		return false, replayCorrupt("sample batch placement is invalid")
	}
	commit, err := DecodeNativeCommitPayload(batch[0])
	if err != nil || (commit.Async != nil || commit.Agent != nil) {
		return false, replayCorrupt("provider native commit payload is invalid")
	}
	usagePayload, err := DecodeSampleUsagePayload(batch[1])
	if err != nil {
		return false, replayCorrupt("sample_usage payload is invalid")
	}
	usage, err := usagePayload.Domain()
	if err != nil {
		return false, replayCorrupt("sample_usage payload is invalid")
	}
	plan.recordSample(batch[0], commit, batch[1].Sequence, usage)
	if batch[2].EventKind == EventToolBatchRejected {
		return false, active.acceptRejected(plan, batch, commit)
	}
	if len(batch) == 3 {
		last := batch[2]
		switch last.EventKind {
		case EventProviderNativeCommit:
			return false, active.acceptContinuation(plan, last)
		case EventTurnStopHookPlanned, EventTurnCompleted:
			target, err := domain.NewStopHookTarget(active.nextSample())
			if err != nil {
				return false, replayCorrupt("assistant sample index is invalid")
			}
			plan.runs.targets[target] = active.turnID
			if last.EventKind == EventTurnCompleted {
				if _, err := DecodeTurnCompletedPayload(last); err != nil {
					return false, replayCorrupt("turn_completed payload is invalid")
				}
				return true, nil
			}
			stop, err := sampleStop(active, last)
			if err != nil {
				return false, err
			}
			active.advanceSample(replayPosition{phase: checkingStop, stop: stop}, last.Sequence)
			return false, nil
		}
	}
	return false, active.acceptToolSample(plan, batch, seenInvocations)
}

func (active *activeReplayTurn) acceptRejected(plan *replayAccumulator, batch []Record, sample NativeCommitPayload) error {
	if len(batch) != 4 || batch[3].EventKind != EventProviderNativeCommit {
		return replayCorrupt("invalid rejected sample batch")
	}
	p, err := DecodeToolBatchRejectedPayload(batch[2])
	if err != nil || p.SampleIndex != active.nextSampleIndex || p.Provider != sample.Provider {
		return replayCorrupt("invalid rejection evidence")
	}
	out, err := DecodeNativeCommitPayload(batch[3])
	if err != nil || (out.Async != nil || out.Agent != nil) || out.Provider != p.Provider || out.Wire != sample.Wire {
		return replayCorrupt("invalid rejected output")
	}
	for _, call := range p.Calls {
		if !active.providerCallIDs.Register(call.ID) {
			return replayCorrupt("provider call ID is duplicated")
		}
	}
	if active.budget == nil {
		active.budget = tool.NewResultBudget()
	}
	active.budget, err = active.budget.WithRejected(p.Calls)
	if err != nil {
		return replayCorrupt("invalid rejected result budget")
	}
	if plan.projectHistory {
		plan.NativeCommits[len(plan.NativeCommits)-1].Rejected = &p
	}
	plan.recordNative(NativeCommitRecord{Sequence: batch[3].Sequence, TurnID: active.turnID, Role: domain.NativeCommitToolOutputs, Commit: out, Rejected: &p})
	active.rejections++
	active.advanceSample(replayPosition{phase: pairedToolOutputs, outputs: ToolOutputsPaired, rejected: true}, batch[3].Sequence)
	return nil
}

func (active *activeReplayTurn) acceptContinuation(plan *replayAccumulator, record Record) error {
	after, err := DecodeNativeCommitPayload(record)
	if err != nil || after.Async == nil || after.Async.Placement != domain.AsyncContinuation || active.asyncContinued ||
		active.providerCallIDs.Count() >= tool.MaxBudgetCalls || after.Async.SampleIndex != active.nextSampleIndex+1 {
		return replayCorrupt("invalid async continuation sample")
	}
	if err := acceptAsyncCommit(plan, active, record, after); err != nil {
		return err
	}
	active.asyncContinued = true
	active.advanceSample(replayPosition{phase: awaitingSample}, record.Sequence)
	return nil
}

func (active *activeReplayTurn) acceptToolSample(plan *replayAccumulator, batch []Record, seenInvocations map[tool.InvocationID]struct{}) error {
	calls := make([]ReplayedToolCall, 0, len(batch)-2)
	for index, record := range batch[2:] {
		if record.EventKind != EventToolCallReady {
			return replayCorrupt("tool call sample batch is invalid")
		}
		payload, decodeErr := DecodeToolCallReadyPayload(record)
		if decodeErr != nil || payload.SampleIndex != active.nextSampleIndex || payload.CallIndex != uint32(index) {
			return replayCorrupt("tool_call_ready payload or index is invalid")
		}
		invocation, decodeErr := payload.Domain()
		if decodeErr != nil {
			return replayCorrupt("tool_call_ready payload is invalid")
		}
		if _, exists := seenInvocations[invocation.InvocationID()]; exists {
			return replayCorrupt("tool invocation ID is duplicated")
		}
		if !active.providerCallIDs.Register(invocation.ProviderCallID()) {
			return replayCorrupt("provider call ID is duplicated")
		}
		if invocation.Capability().SupportsToolHooks() {
			target, _ := domain.NewToolHookTarget(string(invocation.InvocationID()), domain.HookCapability(invocation.Capability()))
			plan.runs.targets[target] = active.turnID
			plan.runs.tools[string(invocation.InvocationID())] = &toolHookFacts{}
		}
		seenInvocations[invocation.InvocationID()] = struct{}{}
		origin, originErr := tool.NewToolCallOrigin(record.SessionID, record.ThreadID, record.TurnID, payload.SampleIndex, payload.CallIndex)
		if originErr != nil {
			return replayCorrupt("tool call origin is invalid")
		}
		calls = append(calls, ReplayedToolCall{
			Origin:        origin,
			ReadySequence: record.Sequence, SampleIndex: payload.SampleIndex, CallIndex: payload.CallIndex,
			Invocation: invocation, State: ReplayedToolCallReady,
		})
	}
	if active.budget == nil {
		active.budget = tool.NewResultBudget()
	}
	if err := active.budget.BeginSample(len(calls)); err != nil {
		return replayCorrupt("invalid tool result budget sample")
	}
	active.advanceSample(replayPosition{phase: awaitingToolOutputs, calls: calls, hasAgent: containsAgent(calls)}, batch[len(batch)-1].Sequence)
	plan.recordToolSample(batch[0].Sequence, calls)
	return nil
}

// classifyTurn 按 EOF 的当前位置产生唯一主结论。元数据回放也必须验证工具和 Stop 证据。
func (active *activeReplayTurn) classifyTurn() (TurnRecovery, error) {
	if active == nil {
		return nil, nil
	}
	pos := active.position
	switch pos.phase {
	case awaitingInitialInput, awaitingSample:
		return InterruptedTail{TurnID: active.turnID, Sequence: active.startSequence}, nil
	case awaitingToolOutputs, pairedToolOutputs:
		if pos.rejected {
			return InterruptedTail{TurnID: active.turnID, Sequence: active.startSequence}, nil
		}
		recovery, err := NewToolRecoveryPlan(active.turnID, active.nextSampleIndex, pos.calls, pos.outputs)
		if err != nil {
			return nil, replayCorrupt("tool recovery plan is invalid")
		}
		return recovery, nil
	case checkingStop:
		if pos.stop == nil {
			return nil, replayCorrupt("stop recovery evidence is missing")
		}
		recovery, err := NewStopRecoveryPlan(*pos.stop)
		if err != nil {
			return nil, replayCorrupt("stop recovery plan is invalid")
		}
		return recovery, nil
	default:
		return nil, replayCorrupt("turn recovery position is invalid")
	}
}
