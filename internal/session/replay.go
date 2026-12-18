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

// TurnRecovery 表示通过校验的主回合收尾义务，独立的检查和异步运行另行结算。
type TurnRecovery interface {
	turnRecovery()
}

func (InterruptedTail) turnRecovery()  {}
func (ToolRecoveryPlan) turnRecovery() {}
func (StopRecoveryPlan) turnRecovery() {}

// ReplayPlan 是创建 Provider Conversation 前的不可变语义恢复计划。
type ReplayPlan struct {
	pendingHookRuns         []*hookRun
	InterruptedPromptSubmit *PromptSubmitRecoveryPlan
	InterruptedSessionStart *SessionStartRecoveryPlan
	Stops                   []ReplayedStop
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
	recovery                TurnRecovery
	NextSequence            uint64
	Repair                  RepairReport
	taskProgress            replayedTaskProgress
	hasCommittedInput       bool
	historical              *historicalCutCollector
}

// TurnRecovery 在完整回放成功后返回普通中断、工具组或 Stop 的值。空值表示没有活动回合。
func (plan ReplayPlan) TurnRecovery() TurnRecovery { return plan.recovery }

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
	toolSamples        []replayedToolSample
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

func (plan *replayAccumulator) recordSample(sample Record, commit NativeCommitPayload, usageSequence uint64, usage domain.SampleUsage) {
	plan.recordNative(NativeCommitRecord{
		Sequence: sample.Sequence, TurnID: sample.TurnID, Role: domain.NativeCommitSample, Commit: commit,
	})
	if plan.projectHistory {
		plan.SampleUsages = append(plan.SampleUsages, SampleUsageRecord{
			Sequence: usageSequence, TurnID: sample.TurnID, Usage: usage,
		})
	}
}

// 调用槽由本次采样独占，后续结果直接写入原槽。只在全部校验结束后投影。
func (plan *replayAccumulator) recordToolSample(sequence uint64, calls []ReplayedToolCall) {
	if plan.projectHistory {
		plan.toolSamples = append(plan.toolSamples, replayedToolSample{nativeSequence: sequence, calls: calls})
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

// Plan 校验并回放 Session，在批次之间检查取消。
func (*ReplayPlanner) Plan(ctx context.Context, loaded LoadResult) (ReplayPlan, error) {
	return replay(ctx, loaded, true)
}

// PlanMetadata 使用相同验证语法，省略历史展示与任务快照的物化。
func (*ReplayPlanner) PlanMetadata(ctx context.Context, loaded LoadResult) (ReplayMetadata, error) {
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
	if err := contextError(ctx); err != nil {
		return ReplayPlan{}, err
	}
	cursor, err := startReplay(batches[0], loaded, projectHistory)
	if err != nil {
		return ReplayPlan{}, err
	}
	for _, batch := range batches[1:] {
		if err := contextError(ctx); err != nil {
			return ReplayPlan{}, err
		}
		if err := cursor.acceptBatch(batch); err != nil {
			return ReplayPlan{}, err
		}
	}
	if err := contextError(ctx); err != nil {
		return ReplayPlan{}, err
	}
	return cursor.finish(ctx, loaded)
}

// replayCursor 仅在一次回放内存活。活动回合借用账本和任务状态，开始后不能复制游标。
type replayCursor struct {
	plan            replayAccumulator
	active          *activeReplayTurn
	artifacts       artifactReplay
	compaction      compactionReplay
	sessionStart    sessionStartLedger
	seenInvocations map[tool.InvocationID]struct{}
	seenInputs      map[domain.InputID]struct{}
}

func startReplay(first []Record, loaded LoadResult, projectHistory bool) (*replayCursor, error) {
	if err := validateInitialBatch(first); err != nil {
		return nil, err
	}
	sessionMetadata, err := DecodeSessionMetaPayload(first[0])
	if err != nil {
		return nil, replayCorrupt("session metadata payload is invalid: " + err.Error())
	}
	threadMetadata, err := DecodeThreadMetaPayload(first[1])
	if err != nil {
		return nil, replayCorrupt("thread metadata payload is invalid")
	}
	identity := Identity{SessionID: first[0].SessionID, ThreadID: first[0].ThreadID}
	if err := validateMetadata(identity, sessionMetadata, threadMetadata, first); err != nil {
		return nil, err
	}

	cursor := &replayCursor{
		artifacts:       newArtifactReplay(identity.ThreadID),
		compaction:      compactionReplay{seen: make(map[domain.CompactionID]struct{})},
		seenInvocations: make(map[tool.InvocationID]struct{}),
		seenInputs:      make(map[domain.InputID]struct{}),
	}
	plan := &cursor.plan
	plan.projectHistory = projectHistory
	plan.runs = newHookRunLedger()
	plan.Identity, plan.SessionMetadata, plan.ThreadMetadata = identity, sessionMetadata, threadMetadata
	plan.NextSequence, plan.Repair = loaded.NextSequence, loaded.Repair
	if projectHistory {
		plan.NativeCommits = make([]NativeCommitRecord, 0)
		plan.SampleUsages = make([]SampleUsageRecord, 0)
		plan.Turns = make([]ReplayedTurn, 0)
		plan.taskProgress.state = domain.NewNoTaskProgress()
		if loaded.historical != nil {
			plan.historical = &historicalCutCollector{snapshot: loaded.historical}
		}
	}
	return cursor, nil
}

func (c *replayCursor) finish(ctx context.Context, loaded LoadResult) (ReplayPlan, error) {
	plan, active := &c.plan, c.active
	if plan.Identity != loaded.Identity {
		return ReplayPlan{}, replayCorrupt("final thread segment identity does not match journal")
	}
	if loaded.repair != nil {
		if err := c.validateTornInputs(loaded.repair.inputs); err != nil {
			return ReplayPlan{}, err
		}
	}
	if active != nil && loaded.Records[len(loaded.Records)-1].Sequence != active.lastSequence {
		return ReplayPlan{}, replayCorrupt("active turn is not the journal tail")
	}
	recovery, err := active.classifyTurn()
	if err != nil {
		return ReplayPlan{}, err
	}
	if c.artifacts.err != nil {
		return ReplayPlan{}, c.artifacts.err
	}
	if plan.projectHistory {
		plan.recovery = recovery
		if active != nil && active.position.phase == checkingStop {
			plan.recordStop(active.position.stop)
		}
		c.collectIndependentRecovery()
		plan.Tools, err = projectToolHistory(ctx, plan.toolSamples)
		if err != nil {
			return ReplayPlan{}, err
		}
	}
	if err := contextError(ctx); err != nil {
		return ReplayPlan{}, err
	}
	return plan.ReplayPlan, nil
}

func (c *replayCursor) collectIndependentRecovery() {
	plan := &c.plan
	plan.pendingHookRuns = plan.runs.pending
	plan.InterruptedCompaction = c.compaction.active
	if c.compaction.postCompact != nil {
		plan.InterruptedPostCompact = &PostCompactRecoveryPlan{state: *c.compaction.postCompact}
	}
	if c.sessionStart.open != nil {
		plan.InterruptedSessionStart = &SessionStartRecoveryPlan{prefix: *c.sessionStart.open}
	}
	if c.active != nil && c.active.promptSubmit.open() {
		plan.InterruptedPromptSubmit = &PromptSubmitRecoveryPlan{prefix: *c.active.promptSubmit}
	}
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
