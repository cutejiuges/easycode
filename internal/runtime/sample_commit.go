package runtime

import (
	"context"
	"errors"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// sampleBatch 将同一次采样的原生记录、用量和缓存观测绑定在一起。
// 调用方只追加各自的回合终态、工具调用、异步上下文或 Stop 计划。
type sampleBatch struct {
	ordinary     bool
	correcting   bool
	op           *operation
	presentation *samplePresentationState
	sources      contextplan.CacheSources
	sample       *provider.PreparedSample
	usage        domain.SampleUsage
	observation  protocol.CacheObservationPayload
	drafts       []session.RecordDraft
}

func (batch *sampleBatch) prepare(turn domain.TurnID, extra int) error {
	sample, usage := batch.sample, batch.usage
	r := batch.op.session
	observation, err := r.sampleObservation(batch.sources, sample, usage)
	if err != nil {
		return err
	}
	envelope, err := sample.Envelope()
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "provider prepared sample is invalid", err)
	}
	native, err := session.NewProviderNativeCommitDraft(turn, session.NativeCommitPayload{
		Provider: envelope.Family(), Wire: envelope.Wire(), Payload: envelope.Payload(),
	})
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "provider native commit is invalid", err)
	}
	used, err := session.NewSampleUsageDraft(turn, usage)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "sample usage is invalid", err)
	}
	drafts := make([]session.RecordDraft, 0, 2+extra)
	batch.observation = observation
	batch.drafts = append(drafts, native, used)
	return nil
}

// commitSampleBatch 在同一个提交点安装原生历史并累计观测。写入或安装失败都不能继续采样。
func (batch *sampleBatch) commitSampleBatch(ctx context.Context, writeFailure string) ([]session.Record, error) {
	r := batch.op.session
	records, err := r.journal.AppendBatch(ctx, batch.drafts)
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) && !r.journal.Poisoned() {
			return nil, ctx.Err()
		}
		batch.sampleWriteFailed()
		r.blockExecution()
		return nil, fault.Wrap(fault.CodeSessionWrite, writeFailure, err)
	}
	if err := batch.install(records, len(batch.drafts), batch.sample.Finalize); err != nil {
		return nil, err
	}
	return records, nil
}

// install 只在写入确认后接管。联合候选与基础样本共享解决权，只调用本次选中的安装函数。
func (batch *sampleBatch) install(records []session.Record, expected int, finalize func() error) error {
	r := batch.op.session
	var seq uint64
	if len(records) > 0 {
		seq = records[0].Sequence
	}
	if err := batch.sampleDurable(seq); err != nil {
		r.blockExecution()
		return fault.Wrap(fault.CodeStreamProtocol, "durable sample identity is invalid", err)
	}
	if !receiptsAfter(records, expected, 0) {
		r.blockExecution()
		return fault.New(fault.CodeStreamProtocol, "invalid committed sample receipt")
	}
	if err := finalize(); err != nil {
		r.blockExecution()
		return fault.Wrap(fault.CodeStreamProtocol, "finalize prepared sample failed", err)
	}
	batch.recordCommittedSample()
	return nil
}

// recordCommittedSample 只在普通采样或异步续轮的联合候选完成安装后调用一次。
func (batch *sampleBatch) recordCommittedSample() {
	r := batch.op.session
	// 控制循环可能仍持有上一份窗口及统计，不能原地覆盖。
	next := *r.threadUsage
	next.Samples.Add(batch.usage)
	if r.agent != nil {
		r.agent.slot.Settle(batch.usage)
	}
	r.threadUsage = &next
	r.commitSampleObservation(batch.sources, batch.observation)
}

// candidateContext 保留普通会话的提交规则。私有采样在写入方接收前均可取消，
// 包括尚未成为持久工具调用的候选。已接收的配对和收尾另走不可取消路径。
func (batch *sampleBatch) candidateContext(ctx context.Context) context.Context {
	if batch.op.session.agent != nil {
		return ctx
	}
	return context.WithoutCancel(ctx)
}

func (batch *sampleBatch) commitFinalSample(
	ctx context.Context,
	turnID domain.TurnID,
	usages []domain.SampleUsage,
) error {
	runtime := batch.op.session
	turnUsage, err := domain.AggregateSampleUsage(usages)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "turn usage is invalid", err)
	}
	completedDraft, err := session.NewTurnCompletedDraft(turnID)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "turn completion is invalid", err)
	}
	completedEvent, err := protocol.NewTurnCompleted(turnUsage)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "turn completion is invalid", err)
	}
	batch.drafts = append(batch.drafts, completedDraft)
	records, err := batch.commitSampleBatch(batch.candidateContext(ctx), "persist completed turn failed")
	if err != nil {
		return err
	}
	if runtime.toolHistory != nil {
		if err := runtime.toolHistory.NativeCommitted(records[0].Sequence, nil); err != nil {
			runtime.blockExecution()
			return fault.Wrap(fault.CodeStreamProtocol, "transcript projection failed", err)
		}
	}
	batch.op.publishTurnUsage(turnUsage)
	batch.emitSampleCommit(turnID, records[0].Sequence)
	batch.op.emit(runtime.decorate(completedEvent, turnID))
	return nil
}

// commitRejectedSample 在同一批次内提交真实采样和对应反馈，不分配本地调用身份。
func (tr *turnRun) commitRejectedSample(ctx context.Context, batch *sampleBatch, calls []tool.RejectedCall, out provider.NativeCommitEnvelope) error {
	if batch.op.profile.WorkMode() == domain.WorkModePlan {
		return fault.New(fault.CodeStreamProtocol, "tool call is not allowed in plan mode")
	}
	for _, call := range calls {
		if !tr.identities.Register(call.ID) {
			return fault.New(fault.CodeStreamProtocol, "duplicate provider call ID in turn")
		}
	}
	budget, err := tr.resultBudget.WithRejected(calls)
	if err != nil {
		return fault.New(fault.CodeTurnFailed, "tool_loop_limit_exceeded")
	}
	if err = batch.prepare(tr.id, 2); err != nil {
		return err
	}
	evidence := session.ToolBatchRejectedPayload{Provider: out.Family(), SampleIndex: tr.index, Calls: calls}
	rejected, err := session.NewToolBatchRejectedDraft(tr.id, evidence)
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "invalid rejected batch", err)
	}
	output, err := session.NewProviderNativeCommitDraft(tr.id, session.NativeCommitPayload{Provider: out.Family(), Wire: out.Wire(), Payload: out.Payload()})
	if err != nil {
		return fault.Wrap(fault.CodeStreamProtocol, "invalid rejected outputs", err)
	}
	batch.drafts = append(batch.drafts, rejected, output)
	if err = ctx.Err(); err != nil {
		return err
	}
	records, err := batch.commitSampleBatch(ctx, "persist rejected tool sample failed")
	if err != nil {
		return err
	}
	tr.resultBudget = budget
	batch.op.publishCacheSnapshot()
	r := batch.op.session
	if r.toolHistory != nil {
		if err = r.toolHistory.RejectedBatchCommitted(records[0].Sequence, records[3].Sequence, evidence); err != nil {
			r.blockExecution()
			return fault.Wrap(fault.CodeStreamProtocol, "rejected transcript projection failed", err)
		}
	}
	batch.emitSampleCommit(tr.id, records[0].Sequence)
	return nil
}

// invocationLedger 由在线回合唯一提交者持有。恢复只补齐旧调用，不重复登记。
type invocationLedger struct {
	history   session.InvocationHistory
	committed map[tool.InvocationID]struct{}
}

func (l invocationLedger) occupied(id tool.InvocationID, pending []tool.Invocation) bool {
	if _, used := l.committed[id]; used || l.history.Contains(id) {
		return true
	}
	for _, candidate := range pending {
		if candidate.InvocationID() == id {
			return true
		}
	}
	return false
}

// commitCallSample 在分配身份前核对整组请求，只有确认安装的调用才进入执行表。
func (tr *turnRun) commitCallSample(ctx context.Context, batch *sampleBatch, ready []tool.ReadyCall) (*toolGroup, error) {
	turnID, sampleIndex := tr.id, tr.index
	runtime := batch.op.session
	if batch.op.profile.WorkMode() == domain.WorkModePlan {
		for _, call := range ready {
			if !tool.PlanModeAllows(call.Capability()) {
				return nil, fault.New(fault.CodeStreamProtocol, "tool call is not allowed in plan mode")
			}
		}
	}
	// 冲突会直接结束本轮。整组通过前不生成本地身份，也不构造任何提交草稿。
	for _, call := range ready {
		if call.Capability() == tool.CapabilityMCP {
			if _, ok := batch.op.sampleCatalog().MCPFor(call.MCPInput()); !ok {
				return nil, fault.New(fault.CodeStreamProtocol, "MCP call does not match the sampling catalog")
			}
		}
		if !tr.identities.Register(call.ProviderCallID()) {
			return nil, fault.New(fault.CodeStreamProtocol, "duplicate provider call ID in turn")
		}
	}
	err := batch.prepare(turnID, len(ready))
	if err != nil {
		return nil, err
	}
	invocations := make([]tool.Invocation, len(ready))
	for index, call := range ready {
		if runtime.tools.Policy.Decide(call) == tool.PolicyDeny {
			return nil, fault.New(fault.CodeTurnFailed, "tool call is denied")
		}
		invocationID, generateErr := runtime.newInvocationID()
		if generateErr != nil || !invocationID.Valid() {
			return nil, fault.New(fault.CodeTurnFailed, "tool invocation identity generation failed")
		}
		if runtime.invocations.occupied(invocationID, invocations[:index]) {
			return nil, fault.New(fault.CodeTurnFailed, "tool invocation identity is duplicated")
		}
		invocation, invocationErr := tool.NewInvocation(invocationID, call)
		if invocationErr != nil {
			return nil, fault.New(fault.CodeStreamProtocol, "provider ready call is invalid")
		}
		readyDraft, draftErr := session.NewToolCallReadyDraft(turnID, invocation, sampleIndex, uint32(index))
		if draftErr != nil {
			return nil, fault.Wrap(fault.CodeStreamProtocol, "tool ready fact is invalid", draftErr)
		}
		invocations[index] = invocation
		batch.drafts = append(batch.drafts, readyDraft)
	}
	records, err := batch.commitSampleBatch(batch.candidateContext(ctx), "persist tool call sample failed")
	if err != nil {
		return nil, err
	}
	// 整批已提交并安装。后面的观察失败也不能释放已经占用的身份。
	for _, invocation := range invocations {
		runtime.invocations.committed[invocation.InvocationID()] = struct{}{}
	}
	batch.op.publishCacheSnapshot()
	group := &toolGroup{turn: tr, catalog: batch.op.sampleCatalog(), session: runtime, emit: tr.op.emit, resultBudget: tr.resultBudget, skills: tr.skills, ordered: make([]*toolExecutionCall, 0, len(invocations))}
	for index, invocation := range invocations {
		origin, err := tool.NewToolCallOrigin(runtime.sessionID, runtime.threadID, turnID, sampleIndex, uint32(index))
		if err != nil {
			runtime.blockExecution()
			return nil, err
		}
		if err := group.registerToolCall(origin, invocation, records[index+2].Sequence); err != nil {
			runtime.blockExecution()
			return nil, err
		}
	}
	if runtime.toolHistory != nil {
		entries := make([]session.ToolHistoryEntry, len(invocations))
		for index, invocation := range invocations {
			entries[index] = session.ToolHistoryEntry{Origin: group.ordered[index].origin, Sequence: records[index+2].Sequence, NativeSequence: records[0].Sequence, TurnID: turnID, SampleIndex: sampleIndex, CallIndex: uint32(index), Invocation: invocation}
		}
		if err := runtime.toolHistory.NativeCommitted(records[0].Sequence, entries); err != nil {
			runtime.blockExecution()
			return nil, err
		}
	}
	batch.emitSampleCommit(turnID, records[0].Sequence)
	return group, nil
}
