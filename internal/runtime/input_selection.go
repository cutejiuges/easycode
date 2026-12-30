package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// toolGroup 只推进一次已提交的样本。顺序表持有调用，索引只用于按身份定位。
type toolGroup struct {
	turn         *turnRun
	catalog      tool.CatalogSnapshot
	session      *Runtime
	emit         Emitter
	skills       []domain.SkillAttachment
	resultBudget *tool.ResultBudget
	ordered      []*toolExecutionCall
	toolCalls    map[tool.InvocationID]*toolExecutionCall
	pending      []pendingReadObservation
	generations  map[string]uint64
	recovery     bool
	phase        groupPhase
}

// toolExecutionCall 的地址在建组后保持不变，检查、交互和提交共用同一份证据。
type toolExecutionCall struct {
	agent            *session.AgentOrigin
	readySequence    uint64
	approvalSequence uint64
	ticket           *tool.ResultBudgetTicket
	hookConfig       hookExecutionConfig
	hookRemaining    time.Duration
	post             *postHookCall
	permission       []domain.HookDeclaration
	postChecks       []domain.HookDeclaration
	preFeedback      []domain.HookFeedbackCandidate
	origin           tool.ToolCallOrigin
	original         tool.Invocation
	sourceDigest     string
	pre              *session.ReplayedHookGate
	detailSequence   uint64
	admission        tool.ExecutionAdmission
	resultOrigin     tool.InputResultOrigin
	result           tool.InvocationResult
	resultDigest     string
	resultSequence   uint64
	running          bool
}

func (tg *toolGroup) registerToolCall(origin tool.ToolCallOrigin, inv tool.Invocation, readySequence uint64) error {
	r := tg.session
	if origin.Validate() != nil || origin.SessionID != r.sessionID || origin.ThreadID != r.threadID || inv.Validate() != nil {
		return fault.New(fault.CodeStreamProtocol, "invalid tool call source")
	}
	if int(origin.CallIndex) != len(tg.ordered) {
		return fault.New(fault.CodeStreamProtocol, "tool call position mismatch")
	}
	if len(tg.ordered) > 0 {
		first := tg.ordered[0].origin
		if first.TurnID != origin.TurnID || first.SampleIndex != origin.SampleIndex {
			return fault.New(fault.CodeStreamProtocol, "tool group source mismatch")
		}
	}
	if tg.toolCalls == nil {
		tg.toolCalls = make(map[tool.InvocationID]*toolExecutionCall)
	}
	if _, exists := tg.toolCalls[inv.InvocationID()]; exists || len(tg.toolCalls) >= maxToolCallsPerTurn {
		return fault.New(fault.CodeStreamProtocol, "duplicate or excessive tool call source")
	}
	digest, err := toolCallSourceDigest(origin, inv)
	if err != nil {
		return err
	}
	state := &toolExecutionCall{readySequence: readySequence, hookRemaining: 30 * time.Second, origin: origin, original: inv.Clone(), sourceDigest: digest, resultOrigin: tool.InputResultExecution}
	tg.ordered = append(tg.ordered, state)
	tg.toolCalls[inv.InvocationID()] = state
	return nil
}
func (tg *toolGroup) executionCall(turn domain.TurnID, inv tool.Invocation) (*toolExecutionCall, error) {
	r := tg.session
	state := tg.toolCalls[inv.InvocationID()]
	if state == nil || state.origin.SessionID != r.sessionID || state.origin.ThreadID != r.threadID || state.origin.TurnID != turn || !state.original.Equal(inv) {
		return nil, fault.New(fault.CodeStreamProtocol, "tool invocation source mismatch")
	}
	return state, nil
}
func (state *toolExecutionCall) selection() (tool.InputSelection, error) {
	digest, err := toolCallSourceDigest(state.origin, state.original)
	if err != nil || digest != state.sourceDigest {
		return tool.InputSelection{}, fault.New(fault.CodeStreamProtocol, "tool call source fingerprint mismatch")
	}
	return session.SelectToolInput(state.origin, state.original, state.pre)
}

func toolCallSourceDigest(origin tool.ToolCallOrigin, invocation tool.Invocation) (string, error) {
	if origin.Validate() != nil {
		return "", fault.New(fault.CodeStreamProtocol, "invalid tool call origin")
	}
	ready, err := session.NewToolCallReadyDraft(origin.TurnID, invocation, origin.SampleIndex, origin.CallIndex)
	if err != nil {
		return "", err
	}
	encoded, err := codec.MarshalStable(struct {
		Origin tool.ToolCallOrigin `json:"origin"`
		Ready  json.RawMessage     `json:"ready"`
	}{origin, ready.PayloadBytes()})
	if err != nil {
		return "", err
	}
	return domain.HookDigest(encoded), nil
}
func (state *toolExecutionCall) evidence() (tool.InputResultEvidence, error) {
	selection, err := state.selection()
	if err != nil {
		return tool.InputResultEvidence{}, err
	}
	return tool.NewInputResultEvidence(selection, state.admission, state.resultOrigin)
}
func (tg *toolGroup) resultEvidence(result tool.InvocationResult) (tool.InputResultEvidence, error) {
	state := tg.toolCalls[result.InvocationID()]
	if state == nil {
		return tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "tool result has no ready source")
	}
	return state.evidence()
}

// admitToolExecution 在 started 持久化后才开放执行，明确区分接收前取消与写入故障。
func (tg *toolGroup) admitToolExecution(ctx context.Context, turnID domain.TurnID, inv tool.Invocation) (bool, error) {
	r := tg.session
	if err := r.requireExecution(); err != nil {
		return false, err
	}
	if ctx.Err() != nil || r.agent != nil && r.agent.slot.Blocked() {
		return false, nil
	}
	state := tg.toolCalls[inv.InvocationID()]
	if state == nil || state.origin.TurnID != turnID || state.admission.Sequence() != 0 || state.resultSequence != 0 || (inv.Capability().RequiresApproval() && state.approvalSequence == 0) {
		return false, fault.New(fault.CodeStreamProtocol, "tool admission has no unique approved source")
	}
	selection, err := state.selection()
	if err != nil {
		return false, err
	}
	effective, ok := selection.EffectiveInvocation()
	if !ok || !effective.Equal(inv) {
		return false, fault.New(fault.CodeStreamProtocol, "tool admission input mismatch")
	}
	if v, ok := inv.MCP(); ok {
		binding, found := tg.catalog.MCPFor(v.Input())
		if !found || binding.Dispatcher().Recheck(ctx) != nil || invalidMCP(binding.Dispatcher().Invalidated()) {
			return false, nil
		}
	}
	var started session.RecordDraft
	if state.agent != nil {
		started, err = session.NewAgentStartedDraft(turnID, inv.InvocationID(), state.agent.Link)
	} else {
		started, err = session.NewToolExecutionStartedDraft(turnID, inv.InvocationID())
	}
	if err != nil {
		return false, fault.Wrap(fault.CodeStreamProtocol, "tool execution start is invalid", err)
	}
	records, err := r.journal.AppendBatch(ctx, []session.RecordDraft{started})
	if err != nil {
		if r.journal.Poisoned() {
			r.blockExecution()
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, nil
		}
		return false, fault.Wrap(fault.CodeSessionWrite, "persist tool execution start failed", err)
	}
	if !receiptsAfter(records, 1, tg.lastSequence()) {
		r.blockExecution()
		return false, fault.New(fault.CodeSessionWrite, "tool execution start has no durable sequence")
	}
	admission, err := tool.NewExecutionAdmission(inv.InvocationID(), records[0].Sequence)
	if err != nil {
		r.blockExecution()
		return false, err
	}
	state.admission = admission
	if state.agent != nil {
		state.agent.Started = admission.Sequence()
		state.agent.StartedDigest = domain.ContentFingerprint(records[0].Payload)
	}
	if inv.Capability() == tool.CapabilityExec {
		tg.clearReadObservations()
	}
	if r.toolHistory != nil {
		if err := r.toolHistory.ToolStarted(inv.InvocationID(), admission); err != nil {
			r.blockExecution()
			// 接纳已经生效。错误只阻止后续发布，不能免除这次派发。
			return true, err
		}
	}
	// 委派须先登记单项控制权，启动通知由 admitAgent 发布。
	if state.agent == nil && tg.emit != nil {
		event, err := tg.toolStarted(turnID, inv)
		if err != nil {
			return true, err
		}
		tg.emit(event)
	}
	// 同步写入和通知期间可能发生独立故障。已接纳的位置仍须派发一次，交给调用方取消。
	return true, r.requireExecution()
}

// lastSequence 只从已确认的组内事实推导。下一张回执不能复用其他位置的序号。
func (tg *toolGroup) lastSequence() uint64 {
	var latest uint64
	for _, call := range tg.ordered {
		latest = max(latest, call.readySequence, call.detailSequence, call.approvalSequence, call.admission.Sequence(), call.resultSequence)
		if call.post != nil {
			latest = max(latest, call.post.detailSequence)
		}
	}
	return latest
}

// receiptsAfter 按 writer 的实际序号检查回执，其他事实可在本组的批次之间提交。
func receiptsAfter(records []session.Record, expected int, previous uint64) bool {
	if len(records) == 0 || len(records) != expected {
		return false
	}
	for _, record := range records {
		if record.Sequence <= previous {
			return false
		}
		previous = record.Sequence
	}
	return true
}

// installResult 仅消费当前批次的真实回执。任何安装故障都禁止重试或读取半成品。
func (tg *toolGroup) installResult(turn domain.TurnID, result tool.InvocationResult, sequence uint64) (err error) {
	r := tg.session
	defer func() {
		if err != nil {
			r.blockExecution()
		}
	}()
	call := tg.toolCalls[result.InvocationID()]
	if call == nil || call.origin.TurnID != turn || call.resultSequence != 0 || sequence <= tg.lastSequence() {
		return fault.New(fault.CodeSessionWrite, "tool result has no unique durable sequence")
	}
	if !tg.recovery && result.Capability() == tool.CapabilityAgent && result.Status() == tool.ResultBackgrounded {
		if err := r.agents.acknowledge(result.InvocationID(), sequence); err != nil {
			return err
		}
	}
	if r.artifactReferences != nil {
		if err := r.artifactReferences.AuthorizeCommitted(result); err != nil {
			return fault.New(fault.CodeSessionWrite, "artifact authorization failed")
		}
	}
	if !tg.recovery {
		if err := call.commitResultBudget(result, sequence); err != nil {
			return err
		}
	}
	evidence, err := call.evidence()
	if err != nil || evidence.ValidateResult(result) != nil {
		return fault.New(fault.CodeStreamProtocol, "invalid frozen tool execution evidence")
	}
	if err := tg.notifyToolResult(turn, result, sequence, evidence); err != nil {
		return err
	}
	if err := call.rememberToolResult(result, sequence); err != nil {
		return err
	}
	if !tg.recovery && result.Status() == tool.ResultBackgrounded && result.Capability() == tool.CapabilityExec {
		return r.commands.acknowledge(result.InvocationID(), sequence)
	}
	return nil
}

// rememberToolResult 只记忆已安装的结果。恢复时已投影的结果由 G05 计划直接装载。
func (state *toolExecutionCall) rememberToolResult(result tool.InvocationResult, sequence uint64) error {
	draft, err := session.NewToolCallResultDraft(state.origin.TurnID, result)
	if err != nil {
		return err
	}
	state.result = result
	state.resultDigest = domain.HookDigest(draft.PayloadBytes())
	state.resultSequence = sequence
	return nil
}
func (state *toolExecutionCall) cachedResult() (tool.InvocationResult, tool.InputResultEvidence, error) {
	evidence, err := state.evidence()
	if err != nil || !state.complete() || evidence.ValidateResult(state.result) != nil {
		return tool.InvocationResult{}, tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "invalid cached tool execution evidence")
	}
	draft, err := session.NewToolCallResultDraft(state.origin.TurnID, state.result)
	if err != nil || domain.HookDigest(draft.PayloadBytes()) != state.resultDigest {
		return tool.InvocationResult{}, tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "cached tool result mismatch")
	}
	return state.result, evidence, nil
}
