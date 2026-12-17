package session

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// NativeCommitRecord 将通过 lifecycle 校验的 opaque commit 与顺序绑定。
type NativeCommitRecord struct {
	SessionStart *SessionStartRestoreEvidence
	Feedback     *domain.StopFeedback
	ToolOutputs  []tool.ModelOutput
	Role         domain.NativeCommitRole
	Inputs       domain.InputAssociation
	Sequence     uint64
	TurnID       domain.TurnID
	Commit       NativeCommitPayload
}

// SampleUsageRecord 将通过 lifecycle 校验的 normalized usage 与顺序绑定。
type SampleUsageRecord struct {
	Sequence uint64
	TurnID   domain.TurnID
	Usage    domain.SampleUsage
}

// ReplayedTurnState 是语义回放后的 current text turn 终态。
type ReplayedTurnState string

const (
	ReplayedTurnCompleted ReplayedTurnState = "completed"
	ReplayedTurnFailed    ReplayedTurnState = "failed"
)

// ReplayedTurn 保存已收口 turn 的最小 lifecycle 投影。
type ReplayedTurn struct {
	TurnID domain.TurnID
	State  ReplayedTurnState
}

// InterruptedTail 表示唯一允许由应用显式补偿的 committed 活动 turn。
type InterruptedTail struct {
	TurnID   domain.TurnID
	Sequence uint64
}

// ReplayedToolCallState 描述活动turn中一次调用已经durable到达的阶段。
type ReplayedToolCallState string

const (
	ReplayedToolCallReady   ReplayedToolCallState = "ready"
	ReplayedToolCallStarted ReplayedToolCallState = "started"
	ReplayedToolCallResult  ReplayedToolCallState = "result"
)

// ReplayedToolCall 保存恢复所需的typed调用、结果和事实顺序。
type ReplayedToolCall struct {
	Origin               tool.ToolCallOrigin
	PostHooks            *ReplayedPostHooks
	Hooks                *ReplayedHookGate
	ReadySequence        uint64
	StartedSequence      uint64
	ResultSequence       uint64
	SampleIndex          uint32
	CallIndex            uint32
	Invocation           tool.Invocation
	State                ReplayedToolCallState
	Result               tool.InvocationResult
	ApprovalSequence     uint64
	ApprovalOutcome      tool.ApprovalOutcome
	CandidateFingerprint tool.CandidateFingerprint
	preDetailSequence    uint64
	postDetailSequence   uint64
	preStartBudgetDenied bool
}

// ToolOutputState 只描述当前工具组的配对事实，不写入日志。
type ToolOutputState uint8

const (
	ToolOutputsPending ToolOutputState = iota
	ToolOutputsPaired
	ToolOutputsPairedUncertain
)

// Committed 表示该组原生输出已提交，恢复只能补回合终态。
func (state ToolOutputState) Committed() bool {
	return state == ToolOutputsPaired || state == ToolOutputsPairedUncertain
}

// OutcomeUncertain 只采纳当前调用已经确认的结果与同步检查证据。
func (call *ReplayedToolCall) OutcomeUncertain() bool {
	return call.Result.Status() == tool.ResultOutcomeUncertain ||
		call.Hooks != nil && call.Hooks.Decision != nil && call.Hooks.Decision.Status == domain.HookUncertain ||
		call.PostHooks != nil && call.PostHooks.Terminal != nil && call.PostHooks.Terminal.Disposition == domain.PostHookUncertain
}

// ToolRecoveryPlan 描述活动Tool Loop尾部唯一允许的恢复动作输入。
type ToolRecoveryPlan struct {
	turnID          domain.TurnID
	nextSampleIndex uint32
	calls           []ReplayedToolCall
	outputs         ToolOutputState
}

// NewToolRecoveryPlan 创建经过完整校验的活动工具turn恢复计划。
func NewToolRecoveryPlan(
	turnID domain.TurnID,
	nextSampleIndex uint32,
	calls []ReplayedToolCall,
	outputs ToolOutputState,
) (ToolRecoveryPlan, error) {
	plan := ToolRecoveryPlan{
		turnID: turnID, nextSampleIndex: nextSampleIndex,
		calls: cloneReplayedToolCalls(calls), outputs: outputs,
	}
	if err := plan.Validate(); err != nil {
		return ToolRecoveryPlan{}, err
	}
	return plan, nil
}

// TurnID 返回待补偿活动turn的稳定身份。
func (plan ToolRecoveryPlan) TurnID() domain.TurnID { return plan.turnID }

// NextSampleIndex 返回旧turn若未中断时的下一sample序号。
func (plan ToolRecoveryPlan) NextSampleIndex() uint32 { return plan.nextSampleIndex }

// Calls 返回按模型调用顺序排列的独立副本。
func (plan ToolRecoveryPlan) Calls() []ReplayedToolCall {
	return cloneReplayedToolCalls(plan.calls)
}

// Outputs 返回回放时确定的整组配对状态。
func (plan ToolRecoveryPlan) Outputs() ToolOutputState { return plan.outputs }

// Clone 返回不共享可变slice的恢复计划。
func (plan ToolRecoveryPlan) Clone() ToolRecoveryPlan {
	return ToolRecoveryPlan{
		turnID: plan.turnID, nextSampleIndex: plan.nextSampleIndex,
		calls: cloneReplayedToolCalls(plan.calls), outputs: plan.outputs,
	}
}

// Validate 校验恢复计划只能表达ReplayPlanner已经接受的活动尾部。
func (plan ToolRecoveryPlan) Validate() error {
	if !plan.turnID.Valid() || plan.nextSampleIndex == 0 {
		return fmt.Errorf("tool recovery identity is invalid")
	}
	if plan.outputs.Committed() {
		if len(plan.calls) != 0 {
			return fmt.Errorf("committed tool outputs cannot retain pending calls")
		}
		return nil
	}
	if plan.outputs != ToolOutputsPending {
		return fmt.Errorf("invalid tool recovery output state")
	}
	if len(plan.calls) == 0 {
		return fmt.Errorf("tool recovery calls are missing")
	}
	var lastReadySequence uint64
	for index, call := range plan.calls {
		if call.ReadySequence == 0 || call.SampleIndex+1 != plan.nextSampleIndex ||
			call.CallIndex != uint32(index) || call.Invocation.Validate() != nil {
			return fmt.Errorf("tool recovery call is invalid")
		}
		if call.Origin.Validate() != nil || call.Origin.TurnID != plan.turnID || call.Origin.SampleIndex != call.SampleIndex || call.Origin.CallIndex != call.CallIndex {
			return fmt.Errorf("tool recovery call origin is invalid")
		}
		if call.ReadySequence <= lastReadySequence {
			return fmt.Errorf("tool recovery ready sequence is invalid")
		}
		if call.PostHooks != nil {
			if err := call.PostHooks.Validate(call); err != nil {
				return err
			}
			for previous := 0; previous < index; previous++ {
				sequence := callCompletionSequence(plan.calls[previous])
				if sequence == 0 || sequence >= call.PostHooks.PlanSequence {
					return fmt.Errorf("post hook recovery plan crossed unfinished call")
				}
			}
		}
		if call.Hooks != nil {
			if err := call.Hooks.Validate(call.Invocation); err != nil {
				return err
			}
			g := call.Hooks
			if !call.Invocation.Capability().Exclusive() || g.PlanSequence <= plan.calls[len(plan.calls)-1].ReadySequence {
				return fmt.Errorf("hook plan preceded call group admission")
			}
			if g.Decision == nil && (call.ApprovalSequence != 0 || call.StartedSequence != 0 || call.ResultSequence != 0) {
				return fmt.Errorf("tool facts preceded hook decision")
			}
			if g.Decision != nil {
				if call.ApprovalSequence != 0 && (g.Decision.Status != domain.HookContinue || call.ApprovalSequence <= g.DecisionSequence) || call.ResultSequence != 0 && call.ResultSequence <= g.DecisionSequence {
					return fmt.Errorf("tool facts crossed hook decision")
				}
				if g.Decision.Status != domain.HookContinue && (call.State != ReplayedToolCallResult || !validHookDeniedResult(call, call.Result)) {
					return fmt.Errorf("hook denial has no matching tool result")
				}
			}
			for previous := 0; previous < index; previous++ {
				if prior := callCompletionSequence(plan.calls[previous]); prior == 0 || prior >= g.PlanSequence {
					return fmt.Errorf("hook gate crossed an unfinished call")
				}
			}
		}
		lastReadySequence = call.ReadySequence
		if !call.Invocation.Capability().RequiresApproval() {
			if call.ApprovalSequence != 0 || call.ApprovalOutcome != "" || call.CandidateFingerprint != "" {
				return fmt.Errorf("read-only tool recovery call has approval facts")
			}
			continue
		}
		if call.ApprovalSequence == 0 {
			if call.ApprovalOutcome != "" || call.CandidateFingerprint != "" || call.StartedSequence != 0 || call.State == ReplayedToolCallStarted {
				return fmt.Errorf("exclusive tool recovery approval facts are invalid")
			}
			continue
		}
		if call.ApprovalSequence <= call.ReadySequence ||
			(call.StartedSequence != 0 && call.ApprovalSequence >= call.StartedSequence) ||
			(call.ResultSequence != 0 && call.ApprovalSequence >= call.ResultSequence) {
			return fmt.Errorf("exclusive tool recovery approval sequence is invalid")
		}
		if !call.CandidateFingerprint.Valid() ||
			(call.ApprovalOutcome != tool.ApprovalOutcomeAllowOnce &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAllowSession &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAllowFromSession &&
				call.ApprovalOutcome != tool.ApprovalOutcomeDeny &&
				call.ApprovalOutcome != tool.ApprovalOutcomeAbort) {
			return fmt.Errorf("exclusive tool recovery approval facts are invalid")
		}
		allowed := call.ApprovalOutcome == tool.ApprovalOutcomeAllowOnce || call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession
		if call.Invocation.Capability() == tool.CapabilityExec && (call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession) {
			return fmt.Errorf("exec recovery cannot use a session grant")
		}
		if allowed && call.State == ReplayedToolCallResult && call.StartedSequence == 0 {
			if !validAllowedBeforeStartResult(call.Result) {
				return fmt.Errorf("allowed tool result has no execution start")
			}
		}
		if (call.ApprovalOutcome == tool.ApprovalOutcomeDeny || call.ApprovalOutcome == tool.ApprovalOutcomeAbort) && call.State != ReplayedToolCallResult {
			return fmt.Errorf("closed exclusive approval is missing its result")
		}
	}
	lastStartedSequence := lastReadySequence
	for _, call := range plan.calls {
		if call.StartedSequence == 0 {
			continue
		}
		if call.StartedSequence <= lastStartedSequence {
			return fmt.Errorf("tool recovery started sequence is invalid")
		}
		lastStartedSequence = call.StartedSequence
	}
	lastResultSequence := lastReadySequence
	resultGapSeen := false
	for index, call := range plan.calls {
		if call.StartedSequence != 0 && !call.Invocation.Capability().Exclusive() {
			if err := validateReadStartOrder(plan.calls, index, call.StartedSequence); err != nil {
				return err
			}
		}
		// 独占调用之间的 result/started 可交错；只读组内部仍须先完成全部准入。
		for previous := 0; previous < index; previous++ {
			prior := plan.calls[previous]
			completedSequence := callCompletionSequence(prior)
			if call.ResultSequence != 0 && prior.PostHooks != nil && (completedSequence == 0 || completedSequence >= call.ResultSequence) {
				return fmt.Errorf("tool result crossed unfinished post hook barrier")
			}
			if call.ApprovalSequence != 0 && (completedSequence == 0 || completedSequence >= call.ApprovalSequence) {
				return fmt.Errorf("tool recovery approval crossed an unfinished call")
			}
			if call.StartedSequence != 0 && call.Invocation.Capability().Exclusive() && (completedSequence == 0 || completedSequence >= call.StartedSequence) {
				return fmt.Errorf("tool recovery start crossed an unfinished exclusive barrier")
			}
		}
		switch call.State {
		case ReplayedToolCallReady:
			if call.StartedSequence != 0 || call.ResultSequence != 0 {
				return fmt.Errorf("ready tool recovery call has later facts")
			}
			resultGapSeen = true
		case ReplayedToolCallStarted:
			if call.StartedSequence == 0 || call.ResultSequence != 0 {
				return fmt.Errorf("started tool recovery call sequence is invalid")
			}
			resultGapSeen = true
		case ReplayedToolCallResult:
			if _, err := call.InputResultEvidence(); err != nil {
				return fmt.Errorf("invalid tool recovery input evidence")
			}
			if resultGapSeen || call.ResultSequence <= lastResultSequence || call.Result.Validate() != nil ||
				call.Result.InvocationID() != call.Invocation.InvocationID() ||
				call.Result.ProviderCallID() != call.Invocation.ProviderCallID() ||
				call.Result.Capability() != call.Invocation.Capability() || call.Result.WireKind() != call.Invocation.WireKind() {
				return fmt.Errorf("result tool recovery call is invalid")
			}
			if call.StartedSequence == 0 {
				closedExclusive := call.Invocation.Capability().RequiresApproval() &&
					((call.ApprovalOutcome == tool.ApprovalOutcomeDeny && call.Result.Status() == tool.ResultDenied) ||
						(call.ApprovalOutcome == tool.ApprovalOutcomeAbort && call.Result.Status() == tool.ResultCancelled))
				preparedFailure := call.Invocation.Capability().Exclusive() && call.ApprovalSequence == 0 && validExclusiveUnapprovedResult(call, call.Result)
				budgetDenied := !call.Invocation.Capability().Exclusive() && call.preStartBudgetDenied && isBoundedBudgetRejection(call.Result)
				if call.Result.Status() != tool.ResultCancelled && !closedExclusive && !preparedFailure && !budgetDenied {
					return fmt.Errorf("tool result before execution start is invalid")
				}
			} else if call.ResultSequence <= call.StartedSequence {
				return fmt.Errorf("result tool recovery call sequence is invalid")
			}
			lastResultSequence = call.ResultSequence
		default:
			return fmt.Errorf("tool recovery call state is invalid")
		}
	}
	return nil
}

// ReplayPlan 是创建 Provider Conversation 前的不可变语义恢复计划。
type ReplayPlan struct {
	pendingHookRuns         []*hookRun
	InterruptedPromptSubmit *PromptSubmitRecoveryPlan
	InterruptedSessionStart *SessionStartRecoveryPlan
	Stops                   []ReplayedStop
	StopRecovery            *StopRecoveryPlan
	Compactions             []ReplayedCompaction
	InterruptedCompaction   *ReplayedCompaction
	InterruptedPostCompact  *PostCompactRecoveryPlan
	Tools                   []ToolHistoryEntry
	Identity                Identity
	SessionMetadata         SessionMetaPayload
	ThreadMetadata          ThreadMetaPayload
	Branch                  *BranchMetadata
	Title                   domain.SessionTitle
	NativeCommits           []NativeCommitRecord
	SampleUsages            []SampleUsageRecord
	Turns                   []ReplayedTurn
	InterruptedTail         *InterruptedTail
	ToolRecovery            *ToolRecoveryPlan
	NextSequence            uint64
	Repair                  RepairReport
	taskProgress            replayedTaskProgress
	hasCommittedInput       bool
	historical              *historicalCutCollector
}

// ReplayMetadata 是 Catalog 从完整语法校验中取得的只读元数据。
type ReplayMetadata struct {
	Identity          Identity
	SessionMetadata   SessionMetaPayload
	ThreadMetadata    ThreadMetaPayload
	Branch            *BranchMetadata
	Title             domain.SessionTitle
	hasCommittedInput bool
}

type replayAccumulator struct {
	ReplayPlan
	runs               hookRunLedger
	projectHistory     bool
	nativeRevision     uint64
	promptSubmitInputs map[domain.InputID]struct{}
}

func (plan *replayAccumulator) recordNative(record NativeCommitRecord) {
	plan.nativeRevision++
	plan.hasCommittedInput = plan.hasCommittedInput || record.Role == domain.NativeCommitUserInputs
	if plan.projectHistory {
		record.Commit.Payload = append([]byte(nil), record.Commit.Payload...)
		plan.NativeCommits = append(plan.NativeCommits, record)
	}
}

func (plan *replayAccumulator) recordStop(stop *ReplayedStop) {
	if plan.projectHistory {
		plan.Stops = append(plan.Stops, stop.Clone())
	}
}

func (plan *replayAccumulator) recordClosedTurn(turnID domain.TurnID, state ReplayedTurnState) {
	if plan.projectHistory {
		plan.Turns = append(plan.Turns, ReplayedTurn{TurnID: turnID, State: state})
	}
	if plan.historical != nil {
		plan.historical.finish()
	}
}

// ReplayPlanner 在 Loader 之后校验强类型 Session lifecycle。
type ReplayPlanner struct{}

// NewReplayPlanner 创建无副作用的语义回放器。
func NewReplayPlanner() *ReplayPlanner {
	return &ReplayPlanner{}
}

// Plan 校验 metadata cardinality、required placement 和当前文本 turn 状态机。
func (planner *ReplayPlanner) Plan(loaded LoadResult) (ReplayPlan, error) {
	return planner.PlanContext(context.Background(), loaded)
}

// PlanContext 校验并回放 Session，在批次之间检查取消。
func (*ReplayPlanner) PlanContext(ctx context.Context, loaded LoadResult) (ReplayPlan, error) {
	return replay(ctx, loaded, true)
}

// PlanMetadata 使用相同验证语法，省略历史展示与任务快照的物化。
func (*ReplayPlanner) PlanMetadata(loaded LoadResult) (ReplayMetadata, error) {
	return planMetadata(context.Background(), loaded)
}

func planMetadata(ctx context.Context, loaded LoadResult) (ReplayMetadata, error) {
	plan, err := replay(ctx, loaded, false)
	if err != nil {
		return ReplayMetadata{}, err
	}
	return ReplayMetadata{
		Identity: plan.Identity, SessionMetadata: plan.SessionMetadata, ThreadMetadata: plan.ThreadMetadata,
		Branch: plan.Branch, Title: plan.Title, hasCommittedInput: plan.hasCommittedInput,
	}, nil
}

func replay(ctx context.Context, loaded LoadResult, projectHistory bool) (ReplayPlan, error) {
	if err := contextError(ctx); err != nil {
		return ReplayPlan{}, err
	}
	if len(loaded.Records) < 2 {
		return ReplayPlan{}, replayCorrupt("initial metadata batch is missing")
	}
	batches, err := replayBatches(ctx, loaded.Records)
	if err != nil {
		return ReplayPlan{}, err
	}
	if err := validateInitialBatch(batches[0]); err != nil {
		return ReplayPlan{}, err
	}
	sessionMetadata, err := DecodeSessionMetaPayload(batches[0][0])
	if err != nil {
		return ReplayPlan{}, replayCorrupt("session metadata payload is invalid: " + err.Error())
	}
	threadMetadata, err := DecodeThreadMetaPayload(batches[0][1])
	if err != nil {
		return ReplayPlan{}, replayCorrupt("thread metadata payload is invalid")
	}
	identity := Identity{SessionID: batches[0][0].SessionID, ThreadID: batches[0][0].ThreadID}
	if err := validateMetadata(identity, sessionMetadata, threadMetadata, batches[0]); err != nil {
		return ReplayPlan{}, err
	}

	plan := replayAccumulator{projectHistory: projectHistory, runs: newHookRunLedger(), ReplayPlan: ReplayPlan{
		Identity: identity, SessionMetadata: sessionMetadata, ThreadMetadata: threadMetadata,
		NativeCommits: make([]NativeCommitRecord, 0), SampleUsages: make([]SampleUsageRecord, 0),
		Turns: make([]ReplayedTurn, 0), NextSequence: loaded.NextSequence, Repair: loaded.Repair,
	}}
	artifacts := newArtifactReplay(identity.ThreadID)
	var toolSamples []replayedToolSample
	var taskProgress *replayedTaskProgress
	if projectHistory {
		plan.taskProgress.state = domain.NewNoTaskProgress()
		taskProgress = &plan.taskProgress
		if loaded.historical != nil {
			plan.historical = &historicalCutCollector{snapshot: loaded.historical}
		}
	}
	var active *activeReplayTurn
	compaction := compactionReplay{seen: make(map[domain.CompactionID]struct{})}
	var sessionStart sessionStartLedger
	seenInvocations := make(map[tool.InvocationID]struct{})
	seenInputs := make(map[domain.InputID]struct{})
	for _, batch := range batches[1:] {
		if err := contextError(ctx); err != nil {
			return ReplayPlan{}, err
		}
		for _, record := range batch {
			if record.EventKind == EventThreadForked {
				if len(batch) != 1 || record.SessionID != identity.SessionID {
					return ReplayPlan{}, replayCorrupt("thread fork batch identity is invalid")
				}
				continue
			}
			if record.SessionID != plan.Identity.SessionID || record.ThreadID != plan.Identity.ThreadID {
				return ReplayPlan{}, replayCorrupt("record is outside its thread segment")
			}
			if record.ParentThreadID != "" {
				return ReplayPlan{}, replayCorrupt("root thread record contains a parent thread")
			}
			if record.EventKind == EventSessionMeta || record.EventKind == EventThreadMeta {
				return ReplayPlan{}, replayCorrupt("session metadata is duplicated")
			}
		}

		if batch[0].EventKind == EventHookRunStarted || batch[0].EventKind == EventHookRunFinished {
			if len(batch) != 1 || sessionStart.open != nil || compaction.postCompact != nil || active != nil && active.promptSubmit.open() {
				return ReplayPlan{}, replayCorrupt("hook run in protected prefix")
			}
			if err := plan.runs.accept(batch[0], active, &compaction); err != nil {
				return ReplayPlan{}, err
			}
			if active != nil {
				active.lastSequence = batch[0].Sequence
			}
			compaction.sessionStartTarget = domain.SessionStartTarget{}
			continue
		}
		if batch[0].EventKind == EventThreadForked {
			if err := plan.runs.fork(); err != nil {
				return ReplayPlan{}, err
			}
		}
		if active != nil && active.promptSubmit.open() {
			if err := active.promptSubmit.accept(batch); err != nil {
				return ReplayPlan{}, err
			}
			active.lastSequence = batch[0].Sequence
			continue
		}
		if active != nil && !active.promptSubmit.allowsFollowing(active, batch) {
			return ReplayPlan{}, replayCorrupt("turn progressed after an aborted prompt submit check")
		}
		switch batch[0].EventKind {
		case EventCompactionStarted, EventPreCompactHookStarted, EventPreCompactHookFinished, EventPreCompactHookDecided, EventCompactionCompleted, EventCompactionFailed,
			EventPostCompactHookStarted, EventPostCompactHookFinished, EventPostCompactHookClosed:
			if sessionStart.open != nil {
				return ReplayPlan{}, replayCorrupt("compaction overlaps an open session start plan")
			}
			if err := compaction.accept(&plan, batch, active); err != nil {
				return ReplayPlan{}, err
			}
			if compaction.postCompact == nil && compaction.sessionStartTarget.Source == domain.SessionStartCompact {
				t := compaction.sessionStartTarget
				op, _ := domain.NewCompactionHookTarget(t.CompactionID, t.Scope)
				start, _ := domain.NewSessionStartHookTarget(t)
				plan.runs.targets[op] = t.Scope.TurnID
				plan.runs.targets[start] = t.Scope.TurnID
			}
			if active != nil {
				active.lastSequence = batch[0].Sequence
			}
			continue
		}
		if compaction.active != nil {
			return ReplayPlan{}, replayCorrupt("turn record overlaps compaction")
		}
		if compaction.postCompact != nil {
			return ReplayPlan{}, replayCorrupt("turn record overlaps post-compact observation")
		}
		if batch[0].EventKind == EventProviderNativeCommit && (len(batch) == 1 || batch[1].EventKind != EventSampleUsage) {
			commit, err := DecodeNativeCommitPayload(batch[0])
			if err != nil {
				return ReplayPlan{}, err
			}
			if commit.Async != nil {
				if err := validateAsyncPrefix(active, batch[0], *commit.Async, sessionStart.open != nil); err != nil {
					return ReplayPlan{}, err
				}
				if err := acceptAsyncCommit(&plan, active, batch[0], commit); err != nil {
					return ReplayPlan{}, err
				}
				batch = batch[1:]
				if len(batch) == 0 {
					active.inputAtSample = true
					compaction.sessionStartTarget = domain.SessionStartTarget{}
					continue
				}
				if sessionStart.open != nil && batch[0].EventKind != EventSessionStartHookClosed || sessionStart.open == nil && batch[0].EventKind != EventTurnInputsCommitted {
					return ReplayPlan{}, replayCorrupt("async delivery is not followed by its input")
				}
			}
		}
		if sessionStart.open != nil {
			closed, err := sessionStart.open.accept(&plan, active, batch, seenInputs)
			if err != nil {
				return ReplayPlan{}, err
			}
			if active != nil {
				active.lastSequence = batch[len(batch)-1].Sequence
				sessionStart.seenInputs = sessionStart.seenInputs || active.initialInputs
			}
			if closed {
				sessionStart.open = nil
			}
			continue
		}
		if batch[0].EventKind == EventSessionStartHookPlanned {
			if err := sessionStart.begin(batch[0], active, compaction.sessionStartTarget); err != nil {
				return ReplayPlan{}, err
			}
			compaction.sessionStartTarget = domain.SessionStartTarget{}
			if active != nil {
				active.lastSequence = batch[0].Sequence
			}
			continue
		}
		compaction.sessionStartTarget = domain.SessionStartTarget{}
		if batch[0].EventKind == EventPromptSubmitHookPlanned {
			if err := plan.beginPromptSubmit(active, batch[0], seenInputs); err != nil {
				return ReplayPlan{}, err
			}
			continue
		}
		if active != nil && active.stop != nil {
			handled, terminal, err := acceptStopBatch(&plan, active, batch, seenInputs)
			if err != nil {
				return ReplayPlan{}, err
			}
			if terminal != "" {
				plan.recordClosedTurn(active.turnID, terminal)
				active = nil
			}
			if handled {
				continue
			}
		}
		switch batch[0].EventKind {
		case EventThreadForked:
			record := batch[0]
			payload, err := DecodeThreadForkedPayload(record)
			if err != nil || active != nil || !plan.hasCommittedInput || record.ParentThreadID != plan.Identity.ThreadID {
				return ReplayPlan{}, replayCorrupt("thread fork is outside a closed conversation boundary")
			}
			plan.Identity.ThreadID = record.ThreadID
			plan.ThreadMetadata = ThreadMetaPayload{ParentThreadID: record.ParentThreadID}
			plan.Branch = &BranchMetadata{ParentThreadID: record.ParentThreadID, CreatedAt: record.Timestamp, SourceSequence: payload.SourceSequence}
			plan.Title = payload.Title
			if artifacts.err == nil {
				artifacts = newArtifactReplay(record.ThreadID)
			}
		case EventSessionTitleUpdated:
			if active != nil {
				return ReplayPlan{}, replayCorrupt("session title update overlaps an active turn")
			}
			title, decodeErr := DecodeSessionTitleUpdated(batch[0])
			if decodeErr != nil {
				return ReplayPlan{}, replayCorrupt("session title update payload is invalid")
			}
			plan.Title = title
		case EventTurnStarted:
			if active != nil || len(batch) != 1 || batch[0].TurnID == "" {
				return ReplayPlan{}, replayCorrupt("turn_started placement is invalid")
			}
			started, decodeErr := DecodeTurnStartedPayload(batch[0])
			if decodeErr != nil || plan.runs.activations[batch[0].TurnID] != "" {
				return ReplayPlan{}, replayCorrupt("turn_started payload is invalid")
			}
			if err := plan.runs.activate(started.ActivationID); err != nil {
				return ReplayPlan{}, err
			}
			if plan.historical != nil {
				plan.historical.begin(batch[0], plan.hasCommittedInput, len(plan.runs.pending) != 0)
			}
			plan.runs.activations[batch[0].TurnID] = started.ActivationID
			active = &activeReplayTurn{runs: &plan.runs, activationID: started.ActivationID,
				turnID: batch[0].TurnID, startSequence: batch[0].Sequence, lastSequence: batch[0].Sequence,
				artifacts: &artifacts, taskProgress: taskProgress,
			}
		case EventTurnInputsCommitted:
			if err := acceptInputBatch(&plan, active, batch, seenInputs); err != nil {
				return ReplayPlan{}, err
			}
			sessionStart.seenInputs = true
		case EventProviderNativeCommit:
			if active == nil || !batchHasTurn(batch, active.turnID) {
				return ReplayPlan{}, replayCorrupt("provider native commit placement is invalid")
			}
			if len(batch) == 1 {
				if err := acceptToolOutputs(&plan, active, batch[0]); err != nil {
					return ReplayPlan{}, err
				}
				break
			}
			completed, err := acceptSampleBatch(&plan, active, batch, seenInvocations)
			if err != nil {
				return ReplayPlan{}, err
			}
			if completed {
				plan.recordClosedTurn(active.turnID, ReplayedTurnCompleted)
				active = nil
			} else if projectHistory && active.pendingCalls != nil {
				toolSamples = append(toolSamples, replayedToolSample{nativeSequence: batch[0].Sequence, calls: active.pendingCalls})
			}
		case EventToolPostHookPlanned, EventToolPostHookCompleted, EventToolHookGatePlanned, EventHookExecutionStarted, EventHookExecutionFinished, EventToolHookGateDecided:
			if active == nil {
				return ReplayPlan{}, replayCorrupt("hook facts outside active turn")
			}
			if err := active.acceptHookBatch(batch); err != nil {
				return ReplayPlan{}, err
			}
		case EventToolExecutionStarted:
			if active == nil || len(batch) != 1 || batch[0].TurnID != active.turnID {
				return ReplayPlan{}, replayCorrupt("tool_execution_started placement is invalid")
			}
			if err := active.acceptStarted(batch[0]); err != nil {
				return ReplayPlan{}, err
			}
		case EventToolApprovalDecided:
			if active == nil || !batchHasTurn(batch, active.turnID) || (len(batch) != 1 && len(batch) != 2) {
				return ReplayPlan{}, replayCorrupt("tool approval placement is invalid")
			}
			if err := active.acceptApproval(batch); err != nil {
				return ReplayPlan{}, err
			}
		case EventToolCallResult:
			if active == nil || (len(batch) != 1 && (len(batch) != 2 || batch[1].EventKind != EventToolPostHookCompleted)) || !batchHasTurn(batch, active.turnID) {
				return ReplayPlan{}, replayCorrupt("tool_call_result placement is invalid")
			}
			if err := active.acceptResult(batch[0]); err != nil {
				return ReplayPlan{}, err
			}
			if len(batch) == 2 {
				if err := active.acceptPostHookBatch(batch[1:]); err != nil {
					return ReplayPlan{}, err
				}
			}
		case EventTurnFailed:
			if active == nil || len(batch) != 1 || batch[0].TurnID != active.turnID || active.pendingCalls != nil {
				return ReplayPlan{}, replayCorrupt("turn_failed placement is invalid")
			}
			_, decodeErr := DecodeTurnFailedPayload(batch[0])
			if decodeErr != nil {
				return ReplayPlan{}, replayCorrupt("turn_failed payload is invalid")
			}
			plan.recordClosedTurn(active.turnID, ReplayedTurnFailed)
			active = nil
		default:
			return ReplayPlan{}, replayCorrupt("session record placement is invalid")
		}
	}
	if plan.Identity != loaded.Identity {
		return ReplayPlan{}, replayCorrupt("final thread segment identity does not match journal")
	}
	if loaded.repair != nil {
		if err := plan.validateTornPromptInputAssociations(active, loaded.repair.inputs, seenInputs, sessionStart.open, compaction.active != nil || compaction.postCompact != nil); err != nil {
			return ReplayPlan{}, err
		}
	}
	if active != nil {
		if loaded.Records[len(loaded.Records)-1].Sequence != active.lastSequence {
			return ReplayPlan{}, replayCorrupt("active turn is not the journal tail")
		}
		if active.promptSubmit.open() && projectHistory {
			plan.InterruptedPromptSubmit = &PromptSubmitRecoveryPlan{prefix: *active.promptSubmit}
		}
		if active.stop != nil {
			recovery, err := NewStopRecoveryPlan(*active.stop)
			if err != nil {
				return ReplayPlan{}, replayCorrupt("stop recovery plan is invalid")
			}
			plan.StopRecovery = &recovery
			plan.recordStop(active.stop)
		} else if active.pendingCalls != nil || active.outputs.Committed() {
			// 只恢复当前工具组。异步续轮已经提交新样本时，之前的输出仅属于历史。
			recovery, recoveryErr := active.recoveryPlan()
			if recoveryErr != nil {
				return ReplayPlan{}, replayCorrupt("tool recovery plan is invalid")
			}
			plan.ToolRecovery = &recovery
		} else {
			plan.InterruptedTail = &InterruptedTail{TurnID: active.turnID, Sequence: active.startSequence}
		}
	}
	plan.InterruptedCompaction = compaction.active
	if compaction.postCompact != nil && projectHistory {
		plan.InterruptedPostCompact = &PostCompactRecoveryPlan{state: *compaction.postCompact}
	}
	if sessionStart.open != nil && projectHistory {
		plan.InterruptedSessionStart = &SessionStartRecoveryPlan{prefix: *sessionStart.open}
	}
	if artifacts.err != nil {
		return ReplayPlan{}, artifacts.err
	}
	if projectHistory {
		plan.pendingHookRuns = plan.runs.pending
		plan.Tools, err = projectToolHistory(toolSamples)
		if err != nil {
			return ReplayPlan{}, err
		}
	}
	return plan.ReplayPlan, nil
}

type activeReplayTurn struct {
	runs                *hookRunLedger
	activationID        string
	artifacts           *artifactReplay
	taskProgress        *replayedTaskProgress
	stop                *ReplayedStop
	promptSubmit        *promptSubmitReplay
	stopContinuations   uint8
	stopFeedbackBytes   int
	nextSampleReady     bool
	budget              *tool.ResultBudget
	budgetTicket        *tool.ResultBudgetTicket
	autoCompactedSample bool
	sessionStartChecked bool
	initialInputs       bool
	asyncContinued      bool
	inputAtSample       bool
	turnID              domain.TurnID
	startSequence       uint64
	lastSequence        uint64
	nextSampleIndex     uint32
	pendingCalls        []ReplayedToolCall
	providerCallIDs     tool.TurnCallIDs
	hadToolSample       bool
	outputs             ToolOutputState
}

func acceptSampleBatch(plan *replayAccumulator, active *activeReplayTurn, batch []Record, seenInvocations map[tool.InvocationID]struct{}) (bool, error) {
	if !active.initialInputs || !active.nextSampleReady || active.pendingCalls != nil || len(batch) < 3 ||
		batch[1].EventKind != EventSampleUsage {
		return false, replayCorrupt("sample batch placement is invalid")
	}
	commit, err := DecodeNativeCommitPayload(batch[0])
	if err != nil || commit.Async != nil {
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
	plan.recordNative(NativeCommitRecord{
		Sequence: batch[0].Sequence, TurnID: active.turnID, Role: domain.NativeCommitSample, Commit: commit,
	})
	if plan.projectHistory {
		plan.SampleUsages = append(plan.SampleUsages, SampleUsageRecord{
			Sequence: batch[1].Sequence, TurnID: active.turnID, Usage: usage,
		})
	}
	active.promptSubmit = nil
	if len(batch) == 3 && batch[2].EventKind == EventProviderNativeCommit {
		after, err := DecodeNativeCommitPayload(batch[2])
		if err != nil || after.Async == nil || after.Async.Placement != domain.AsyncContinuation || active.asyncContinued || active.providerCallIDs.Count() >= tool.MaxBudgetCalls || after.Async.SampleIndex != active.nextSampleIndex+1 {
			return false, replayCorrupt("invalid async continuation sample")
		}
		if err := acceptAsyncCommit(plan, active, batch[2], after); err != nil {
			return false, err
		}
		active.asyncContinued = true
		active.nextSampleIndex++
		active.outputs = ToolOutputsPending
		active.inputAtSample = true
		active.autoCompactedSample = false
		return false, nil
	}
	if len(batch) == 3 && (batch[2].EventKind == EventTurnStopHookPlanned || batch[2].EventKind == EventTurnCompleted) {
		target, _ := domain.NewStopHookTarget(domain.AssistantSampleReference{TurnID: active.turnID, SampleIndex: active.nextSampleIndex})
		plan.runs.targets[target] = active.turnID
	}
	if len(batch) == 3 && batch[2].EventKind == EventTurnStopHookPlanned {
		if err := beginStopCheck(active, batch[2]); err != nil {
			return false, err
		}
		active.nextSampleIndex++
		active.nextSampleReady = false
		active.inputAtSample = false
		active.autoCompactedSample = false
		active.lastSequence = batch[2].Sequence
		return false, nil
	}
	if len(batch) == 3 && batch[2].EventKind == EventTurnCompleted {
		if _, err := DecodeTurnCompletedPayload(batch[2]); err != nil {
			return false, replayCorrupt("turn_completed payload is invalid")
		}
		return true, nil
	}
	calls := make([]ReplayedToolCall, 0, len(batch)-2)
	for index, record := range batch[2:] {
		if record.EventKind != EventToolCallReady {
			return false, replayCorrupt("tool call sample batch is invalid")
		}
		payload, decodeErr := DecodeToolCallReadyPayload(record)
		if decodeErr != nil || payload.SampleIndex != active.nextSampleIndex || payload.CallIndex != uint32(index) {
			return false, replayCorrupt("tool_call_ready payload or index is invalid")
		}
		invocation, decodeErr := payload.Domain()
		if decodeErr != nil {
			return false, replayCorrupt("tool_call_ready payload is invalid")
		}
		if _, exists := seenInvocations[invocation.InvocationID()]; exists {
			return false, replayCorrupt("tool invocation ID is duplicated")
		}
		if !active.providerCallIDs.Register(invocation.ProviderCallID()) {
			return false, replayCorrupt("provider call ID is duplicated")
		}
		if invocation.Capability().RequiresApproval() {
			target, _ := domain.NewToolHookTarget(string(invocation.InvocationID()), domain.HookCapability(invocation.Capability()))
			plan.runs.targets[target] = active.turnID
			plan.runs.tools[string(invocation.InvocationID())] = &toolHookFacts{}
		}
		seenInvocations[invocation.InvocationID()] = struct{}{}
		origin, originErr := tool.NewToolCallOrigin(record.SessionID, record.ThreadID, record.TurnID, payload.SampleIndex, payload.CallIndex)
		if originErr != nil {
			return false, replayCorrupt("tool call origin is invalid")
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
		return false, replayCorrupt("invalid tool result budget sample")
	}
	active.nextSampleReady = false
	active.pendingCalls = calls
	active.hadToolSample = true
	active.outputs = ToolOutputsPending
	active.nextSampleIndex++
	active.inputAtSample = false
	active.autoCompactedSample = false
	active.lastSequence = batch[len(batch)-1].Sequence
	return false, nil
}

func acceptToolOutputs(plan *replayAccumulator, active *activeReplayTurn, record Record) error {
	if active.pendingCalls == nil || active.outputs.Committed() {
		return replayCorrupt("tool output commit placement is invalid")
	}
	for _, call := range active.pendingCalls {
		if !callComplete(call) {
			return replayCorrupt("tool output commit appears before all results")
		}
	}
	state := ToolOutputsPaired
	var outputs []tool.ModelOutput
	if plan.projectHistory {
		outputs = make([]tool.ModelOutput, len(active.pendingCalls))
	}
	for i, call := range active.pendingCalls {
		evidence, evidenceErr := call.InputResultEvidence()
		if evidenceErr != nil {
			return replayCorrupt("invalid input result evidence")
		}
		var feedback []domain.FrozenHookFeedback
		if call.PostHooks != nil {
			feedback = call.PostHooks.Feedback()
		}
		var output tool.ModelOutput
		var err error
		if call.PostHooks != nil {
			var selection tool.PostHookSelection
			selection, err = call.PostHooks.Selection(call)
			if err == nil {
				output, err = tool.NewPostModelOutput(call.Result, evidence, selection, feedback)
			}
		} else {
			output, err = tool.NewModelOutput(call.Result, evidence)
		}
		if err != nil {
			return replayCorrupt("invalid model output evidence")
		}
		if call.OutcomeUncertain() {
			state = ToolOutputsPairedUncertain
		}
		if plan.projectHistory {
			outputs[i] = output
		}
	}
	commit, err := DecodeNativeCommitPayload(record)
	if err != nil {
		return replayCorrupt("provider native commit payload is invalid")
	}
	plan.recordNative(NativeCommitRecord{
		ToolOutputs: outputs, Sequence: record.Sequence, TurnID: active.turnID, Role: domain.NativeCommitToolOutputs, Commit: commit,
	})
	active.pendingCalls = nil
	active.outputs = state
	active.nextSampleReady = true
	active.lastSequence = record.Sequence
	return nil
}

func (active *activeReplayTurn) acceptStarted(record Record) error {
	if active.pendingCalls == nil || active.outputs.Committed() {
		return replayCorrupt("tool_execution_started has no pending call")
	}
	payload, err := DecodeToolExecutionStartedPayload(record)
	if err != nil {
		return replayCorrupt("tool_execution_started payload is invalid")
	}
	for index := range active.pendingCalls {
		call := &active.pendingCalls[index]
		if call.Invocation.InvocationID() != payload.InvocationID {
			continue
		}
		if call.State != ReplayedToolCallReady || call.Hooks != nil && (call.Hooks.Decision == nil || call.Hooks.Decision.Status != domain.HookContinue) {
			return replayCorrupt("tool execution order is invalid")
		}
		if call.Invocation.Capability().Exclusive() {
			if call.Invocation.Capability().RequiresApproval() && (call.ApprovalSequence == 0 || (call.ApprovalOutcome != tool.ApprovalOutcomeAllowOnce && call.ApprovalOutcome != tool.ApprovalOutcomeAllowSession && call.ApprovalOutcome != tool.ApprovalOutcomeAllowFromSession)) {
				return replayCorrupt("exclusive execution started without approval")
			}
			for previous := 0; previous < index; previous++ {
				if !callComplete(active.pendingCalls[previous]) {
					return replayCorrupt("exclusive execution crossed an unfinished call")
				}
			}
		} else if err := validateReadStartOrder(active.pendingCalls, index, record.Sequence); err != nil {
			return replayCorrupt(err.Error())
		}
		call.State = ReplayedToolCallStarted
		call.StartedSequence = record.Sequence
		active.lastSequence = record.Sequence
		return nil
	}
	return replayCorrupt("tool_execution_started is duplicated")
}

// validateReadStartOrder 约束同一只读段先完成全部准入，已收口的独占调用划分相邻段。
func validateReadStartOrder(calls []ReplayedToolCall, index int, sequence uint64) error {
	for previous := index - 1; previous >= 0; previous-- {
		prior := calls[previous]
		if prior.Invocation.Capability().Exclusive() {
			if completed := callCompletionSequence(prior); completed == 0 || completed >= sequence {
				return fmt.Errorf("read execution crossed an unfinished exclusive call")
			}
			break
		}
		if prior.StartedSequence == 0 || prior.StartedSequence >= sequence {
			return fmt.Errorf("read execution order is invalid")
		}
		if prior.ResultSequence != 0 && prior.ResultSequence <= sequence {
			return fmt.Errorf("read result preceded group admission")
		}
	}
	return nil
}

func (active *activeReplayTurn) acceptApproval(batch []Record) error {
	payload, err := DecodeToolApprovalDecidedPayload(batch[0])
	if err != nil {
		return replayCorrupt("tool approval payload is invalid")
	}
	for index := range active.pendingCalls {
		call := &active.pendingCalls[index]
		if call.Invocation.InvocationID() != payload.InvocationID {
			continue
		}
		if !call.Invocation.Capability().RequiresApproval() || call.State != ReplayedToolCallReady || call.ApprovalSequence != 0 || call.Hooks != nil && (call.Hooks.Decision == nil || call.Hooks.Decision.Status != domain.HookContinue) {
			return replayCorrupt("tool approval does not match a pending exclusive call")
		}
		effective, effectiveErr := call.ResultInvocation()
		if effectiveErr != nil {
			return replayCorrupt("approval has no selected input")
		}
		metadata, metadataErr := NewApprovalMetadata(effective)
		if metadataErr != nil || metadata != payload.Metadata {
			return replayCorrupt("tool approval metadata does not match invocation")
		}
		if call.Invocation.Capability() == tool.CapabilityExec && (payload.Source == ApprovalSourcePolicy || payload.Source == ApprovalSourceSessionGrant) {
			return replayCorrupt("Exec approval source is invalid")
		}
		if call.Invocation.Capability() == tool.CapabilityExec && (payload.Outcome == tool.ApprovalOutcomeAllowSession || payload.Outcome == tool.ApprovalOutcomeAllowFromSession) {
			return replayCorrupt("Exec cannot use session approval")
		}
		for previous := 0; previous < index; previous++ {
			if !callComplete(active.pendingCalls[previous]) {
				return replayCorrupt("tool approval crossed an unfinished call")
			}
		}
		if err := active.runs.tools[string(payload.InvocationID)].acceptDecision(*call, payload); err != nil {
			return err
		}
		if payload.Hook != nil && payload.Outcome == tool.ApprovalOutcomeDeny {
			if len(batch) != 2 {
				return replayCorrupt("permission denial lacks result")
			}
			result, err := DecodeToolCallResultPayload(batch[1])
			if err != nil || result.Code != string(payload.Hook.Code) {
				return replayCorrupt("permission denial result mismatch")
			}
		}
		call.ApprovalSequence = batch[0].Sequence
		call.ApprovalOutcome = payload.Outcome
		call.CandidateFingerprint = payload.Fingerprint
		active.lastSequence = batch[len(batch)-1].Sequence
		allowed := payload.Outcome == tool.ApprovalOutcomeAllowOnce || payload.Outcome == tool.ApprovalOutcomeAllowSession || payload.Outcome == tool.ApprovalOutcomeAllowFromSession
		if allowed {
			if len(batch) != 1 {
				return replayCorrupt("allow approval batch is invalid")
			}
			return nil
		}
		if len(batch) != 2 || batch[1].EventKind != EventToolCallResult {
			return replayCorrupt("denied approval must share its result batch")
		}
		return active.acceptResult(batch[1])
	}
	return replayCorrupt("tool approval invocation is unknown")
}

func (active *activeReplayTurn) acceptResult(record Record) error {
	if active.pendingCalls == nil || active.outputs.Committed() {
		return replayCorrupt("tool_call_result has no pending call")
	}
	payload, err := DecodeToolCallResultPayload(record)
	if err != nil {
		return replayCorrupt("tool_call_result payload is invalid")
	}
	for index := range active.pendingCalls {
		call := &active.pendingCalls[index]
		if call.State == ReplayedToolCallResult {
			if !callComplete(*call) {
				return replayCorrupt("tool result crossed unfinished post hooks")
			}
			continue
		}
		if call.Invocation.InvocationID() != payload.InvocationID {
			return replayCorrupt("tool result order is invalid")
		}
		effective, effectiveErr := call.ResultInvocation()
		if effectiveErr != nil {
			return replayCorrupt("result has no input selection")
		}
		result, decodeErr := payload.Domain(effective)
		if decodeErr != nil {
			return replayCorrupt("tool_call_result does not match ready call")
		}
		proofCall := *call
		proofCall.Result = result
		evidence, proofErr := proofCall.InputResultEvidence()
		if proofErr != nil {
			return replayCorrupt("tool result input evidence is invalid")
		}
		if call.Hooks != nil && call.Hooks.Decision == nil {
			return replayCorrupt("tool result preceded hook decision")
		}
		if call.Hooks != nil && call.Hooks.Decision.Status != domain.HookContinue && !validHookDeniedResult(*call, result) {
			return replayCorrupt("tool result differs from hook decision")
		}
		if call.State == ReplayedToolCallReady {
			if call.Invocation.Capability().Exclusive() {
				if call.ApprovalSequence == 0 && !validExclusiveUnapprovedResult(*call, result) {
					return replayCorrupt("exclusive result before approval is invalid")
				}
				if call.ApprovalSequence != 0 && (call.ApprovalOutcome == tool.ApprovalOutcomeAllowOnce || call.ApprovalOutcome == tool.ApprovalOutcomeAllowSession || call.ApprovalOutcome == tool.ApprovalOutcomeAllowFromSession) {
					if !validAllowedBeforeStartResult(result) {
						return replayCorrupt("allowed tool result appears before execution start")
					}
				}
				if call.ApprovalSequence != 0 && call.ApprovalOutcome == tool.ApprovalOutcomeDeny && result.Status() != tool.ResultDenied {
					return replayCorrupt("denied exclusive result is invalid")
				}
				if call.ApprovalSequence != 0 && call.ApprovalOutcome == tool.ApprovalOutcomeAbort && result.Status() != tool.ResultCancelled {
					return replayCorrupt("aborted exclusive result is invalid")
				}
			} else if result.Status() != tool.ResultCancelled {
				if !active.budget.BodyExhausted() || !isBoundedBudgetRejection(result) {
					return replayCorrupt("tool result before execution start is invalid")
				}
				// 恢复计划只持有最后一组调用，保留此前预算已耗尽的回放证据。
				call.preStartBudgetDenied = true
			}
		}
		if call.State != ReplayedToolCallReady && call.State != ReplayedToolCallStarted {
			return replayCorrupt("tool result order is invalid")
		}
		if active.budget == nil {
			return replayCorrupt("tool result has no budget owner")
		}
		hasPre := call.Hooks != nil && domain.ModelFeedbackCount(call.Hooks.Plan.Hooks) > 0 && result.Budget().Reason() != tool.BudgetRecovery
		if call.PostHooks != nil || hasPre {
			var post *domain.PostHookPlan
			ticket := active.budgetTicket
			if call.PostHooks != nil {
				post = &call.PostHooks.Plan
			} else {
				ticket, err = active.budget.Reserve(result.Capability(), true)
				if err != nil {
					return replayCorrupt("pre feedback reservation failed")
				}
			}
			if ticket == nil || evidence.ValidatePreBudget(result, ticket.Reservation(), post) != nil || ticket.CommitBase(result.Budget()) != nil || result.PreFeedbackBytes() > 0 && ticket.CommitFeedback(record.Sequence, result.PreFeedbackBytes()) != nil {
				return replayCorrupt("tool hook result budget mismatch")
			}
			if post == nil && ticket.Close() != nil {
				return replayCorrupt("pre feedback closure failed")
			}
		} else {
			allowance, err := active.budget.Allowance(result.Capability())
			if err != nil {
				return replayCorrupt("invalid result budget admission")
			}
			accounting, err := tool.NewResultBudgetMetadata(allowance, result.Budget().ActualBytes(), result.Budget().Reason())
			if err != nil || active.budget.Commit(result.Capability(), accounting) != nil {
				return replayCorrupt("tool results exceed shared budget")
			}
		}
		call.State = ReplayedToolCallResult
		call.ResultSequence = record.Sequence
		call.Result = result
		if result.Capability().RequiresApproval() {
			f := active.runs.tools[string(result.InvocationID())]
			if f.request != "" && !f.decided {
				if result.Status() != tool.ResultCancelled || result.Code() != "session_interrupted_before_approval" || len(f.checks) > 0 && f.checks[len(f.checks)-1].Result == nil {
					return replayCorrupt("permission check skipped approval")
				}
			}
			route, err := tool.SelectPostHookRoute(result, evidence.Admission())
			if err != nil {
				return replayCorrupt("invalid background post route")
			}
			f.route = route
		}
		active.artifacts.accept(result)
		if active.taskProgress != nil {
			active.taskProgress.accept(*call)
		}
		active.lastSequence = record.Sequence
		return nil
	}
	return replayCorrupt("tool_call_result is duplicated")
}

func (active *activeReplayTurn) recoveryPlan() (ToolRecoveryPlan, error) {
	return NewToolRecoveryPlan(
		active.turnID, active.nextSampleIndex, active.pendingCalls, active.outputs,
	)
}

func validAllowedBeforeStartResult(result tool.InvocationResult) bool {
	if result.Status() != tool.ResultCancelled {
		return false
	}
	return result.Code() == "session_interrupted_before_execution" || result.Code() == "cancelled_before_execution"
}

func validExclusiveUnapprovedResult(call ReplayedToolCall, result tool.InvocationResult) bool {
	if result.Status() == tool.ResultError || result.Status() == tool.ResultCancelled || result.Status() == tool.ResultDenied && result.Code() == string(domain.HookTrustRequired) && call.Invocation.Capability().RequiresApproval() || validPostTrustResult(call, result) || validHookDeniedResult(call, result) {
		return true
	}
	switch call.Invocation.Capability() {
	case tool.CapabilityQuestion:
		return result.Status() == tool.ResultDenied
	case tool.CapabilityTaskProgress:
		return result.Status() == tool.ResultDenied && result.Code() == "permission_denied"
	case tool.CapabilityWrite:
		return result.Status() == tool.ResultConflict
	default:
		return false
	}
}

func isBoundedBudgetRejection(result tool.InvocationResult) bool {
	return result.Status() == tool.ResultError && result.Code() == "result_budget_exceeded" && result.Budget().ActualBytes() <= tool.SafetyResultBytes
}

func cloneReplayedToolCalls(calls []ReplayedToolCall) []ReplayedToolCall {
	if calls == nil {
		return nil
	}
	cloned := make([]ReplayedToolCall, len(calls))
	copy(cloned, calls)
	for i := range cloned {
		if cloned[i].PostHooks != nil {
			g := cloned[i].PostHooks.Clone()
			cloned[i].PostHooks = &g
		}
		if cloned[i].Hooks != nil {
			g := cloned[i].Hooks.Clone()
			cloned[i].Hooks = &g
		}
	}
	return cloned
}

func batchHasTurn(batch []Record, turnID domain.TurnID) bool {
	for _, record := range batch {
		if record.TurnID != turnID {
			return false
		}
	}
	return true
}

func validateInitialBatch(batch []Record) error {
	if len(batch) != 2 || batch[0].EventKind != EventSessionMeta || batch[1].EventKind != EventThreadMeta ||
		batch[0].BatchID != batch[1].BatchID || batch[0].Sequence != 1 ||
		batch[0].TurnID != "" || batch[1].TurnID != "" ||
		batch[0].ParentThreadID != "" || batch[1].ParentThreadID != "" {
		return replayCorrupt("initial metadata batch is invalid")
	}
	return nil
}

func validateMetadata(
	identity Identity,
	sessionMetadata SessionMetaPayload,
	threadMetadata ThreadMetaPayload,
	batch []Record,
) error {
	if identity.SessionID == "" || identity.ThreadID == "" ||
		batch[1].SessionID != identity.SessionID || batch[1].ThreadID != identity.ThreadID ||
		sessionMetadata.RootThreadID != identity.ThreadID || !sessionMetadata.Provider.Valid() ||
		strings.TrimSpace(sessionMetadata.ProviderWire) == "" || strings.TrimSpace(sessionMetadata.Model) == "" ||
		sessionMetadata.CreatedAt.IsZero() ||
		sessionMetadata.CreatedAt.Location() != time.UTC {
		return replayCorrupt("session metadata is invalid")
	}
	if !filepath.IsAbs(sessionMetadata.CreationCWD) || filepath.Clean(sessionMetadata.CreationCWD) != sessionMetadata.CreationCWD {
		return replayCorrupt("session creation cwd is invalid")
	}
	if !threadMetadata.Root || threadMetadata.ParentThreadID != "" {
		return replayCorrupt("root thread metadata is invalid")
	}
	return nil
}

func replayBatches(ctx context.Context, records []Record) ([][]Record, error) {
	batches := make([][]Record, 0)
	for index := 0; index < len(records); {
		if err := contextError(ctx); err != nil {
			return nil, err
		}
		size := int(records[index].BatchSize)
		if size <= 0 || index+size > len(records) {
			return nil, replayCorrupt("session batch is incomplete")
		}
		batch := records[index : index+size]
		for offset, record := range batch {
			if record.BatchID != batch[0].BatchID || record.BatchSize != batch[0].BatchSize ||
				record.BatchIndex != uint32(offset) {
				return nil, replayCorrupt("session batch boundary is invalid")
			}
		}
		batches = append(batches, batch)
		index += size
	}
	return batches, nil
}

func replayCorrupt(message string) error {
	return fmt.Errorf("session replay is corrupted: %s", message)
}
