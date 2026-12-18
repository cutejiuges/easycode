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

// toolTurnState 集中由 turn owner 维护的调用证据、显式技能和输出预算，恢复只借用会话依赖与证据表。
type toolTurnState struct {
	session                *Runtime
	emit                   Emitter
	skills                 []domain.SkillAttachment
	toolCalls              map[tool.InvocationID]*toolExecutionCall
	resultBudget           *tool.ResultBudget
	resultTicket           *tool.ResultBudgetTicket
	resultTicketInvocation tool.InvocationID
	resultTicketCapability tool.CapabilityID
	resultTicketPost       bool
}

func (s *toolTurnState) resetResultTicket() {
	s.resultTicket = nil
	s.resultTicketInvocation = ""
	s.resultTicketCapability = ""
	s.resultTicketPost = false
}

// toolExecutionCall 由唯一 turn owner 持有，最多保留本 turn 已准入的真实调用。
type toolExecutionCall struct {
	// 同一真实调用的 Pre、审批与两种互斥 Post 共用一个时间额度和一次执行准入。
	hookConfig     hookExecutionConfig
	hookRemaining  time.Duration
	post           *postHookCall
	permission     []domain.HookDeclaration
	postChecks     []domain.HookDeclaration
	preFeedback    []domain.HookFeedbackCandidate
	origin         tool.ToolCallOrigin
	original       tool.Invocation
	sourceDigest   string
	pre            *session.ReplayedHookGate
	detailSequence uint64
	admission      tool.ExecutionAdmission
	resultOrigin   tool.InputResultOrigin
	result         tool.InvocationResult
	resultDigest   string
	resultSequence uint64
	hasResult      bool
	running        bool
}

func (tg *toolTurnState) registerToolCall(origin tool.ToolCallOrigin, inv tool.Invocation) error {
	r := tg.session
	if origin.Validate() != nil || origin.SessionID != r.sessionID || origin.ThreadID != r.threadID || inv.Validate() != nil {
		return fault.New(fault.CodeStreamProtocol, "invalid tool call source")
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
	tg.toolCalls[inv.InvocationID()] = &toolExecutionCall{hookRemaining: 30 * time.Second, origin: origin, original: inv.Clone(), sourceDigest: digest, resultOrigin: tool.InputResultExecution}
	return nil
}
func (tg *toolTurnState) executionCall(turn domain.TurnID, inv tool.Invocation) (*toolExecutionCall, error) {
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
func (tg *toolTurnState) resultEvidence(result tool.InvocationResult) (tool.InputResultEvidence, error) {
	state := tg.toolCalls[result.InvocationID()]
	if state == nil {
		return tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "tool result has no ready source")
	}
	return state.evidence()
}

// admitToolExecution 在 started 持久化后才开放执行，明确区分接收前取消与写入故障。
func (tg *toolTurnState) admitToolExecution(ctx context.Context, turnID domain.TurnID, inv tool.Invocation) (bool, error) {
	r := tg.session
	if ctx.Err() != nil {
		return false, nil
	}
	started, err := session.NewToolExecutionStartedDraft(turnID, inv.InvocationID())
	if err != nil {
		return false, fault.Wrap(fault.CodeStreamProtocol, "tool execution start is invalid", err)
	}
	records, err := r.journal.AppendBatch(ctx, []session.RecordDraft{started})
	if err != nil {
		if r.journal.Poisoned() {
			r.poisoned.Store(true)
		} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, nil
		}
		return false, fault.Wrap(fault.CodeSessionWrite, "persist tool execution start failed", err)
	}
	if len(records) != 1 {
		r.poisoned.Store(true)
		return false, fault.New(fault.CodeSessionWrite, "tool execution start has no durable sequence")
	}
	if _, err := tg.registerExecutionAdmission(inv, records[0].Sequence); err != nil {
		r.poisoned.Store(true)
		return false, err
	}
	tg.emitToolStarted(turnID, inv)
	return true, nil
}

func (tg *toolTurnState) registerExecutionAdmission(inv tool.Invocation, sequence uint64) (tool.ExecutionAdmission, error) {
	r := tg.session
	state := tg.toolCalls[inv.InvocationID()]
	if state == nil || state.admission.Sequence() != 0 || sequence == 0 || sequence <= state.detailSequence {
		return tool.ExecutionAdmission{}, fault.New(fault.CodeStreamProtocol, "tool admission has no unique ready source")
	}
	selection, err := state.selection()
	if err != nil {
		return tool.ExecutionAdmission{}, err
	}
	effective, ok := selection.EffectiveInvocation()
	if !ok || !effective.Equal(inv) {
		return tool.ExecutionAdmission{}, fault.New(fault.CodeStreamProtocol, "tool admission input mismatch")
	}
	admission, err := tool.NewExecutionAdmission(inv.InvocationID(), sequence)
	if err != nil {
		return tool.ExecutionAdmission{}, err
	}
	state.admission = admission
	if r.toolHistory != nil {
		if err := r.toolHistory.ToolStarted(inv.InvocationID(), admission); err != nil {
			r.poisoned.Store(true)
			return tool.ExecutionAdmission{}, err
		}
	}
	return admission, nil
}

// rememberToolResult 只在 Sync 后安装冻结结果及摘要，重入不再执行或重新关闭预算。
func (tg *toolTurnState) rememberToolResult(turn domain.TurnID, result tool.InvocationResult) (tool.InputResultEvidence, error) {
	state := tg.toolCalls[result.InvocationID()]
	if state == nil || state.origin.TurnID != turn || state.hasResult {
		return tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "tool result source mismatch")
	}
	evidence, err := state.evidence()
	if err != nil || evidence.ValidateResult(result) != nil {
		return tool.InputResultEvidence{}, fault.New(fault.CodeStreamProtocol, "invalid frozen tool execution evidence")
	}
	draft, err := session.NewToolCallResultDraft(turn, result)
	if err != nil {
		return tool.InputResultEvidence{}, err
	}
	state.result = result
	state.resultDigest = domain.HookDigest(draft.PayloadBytes())
	state.hasResult = true
	return evidence, nil
}
func (state *toolExecutionCall) cachedResult() (tool.InvocationResult, error) {
	evidence, err := state.evidence()
	if err != nil || !state.hasResult || evidence.ValidateResult(state.result) != nil {
		return tool.InvocationResult{}, fault.New(fault.CodeStreamProtocol, "invalid cached tool execution evidence")
	}
	draft, err := session.NewToolCallResultDraft(state.origin.TurnID, state.result)
	if err != nil || domain.HookDigest(draft.PayloadBytes()) != state.resultDigest {
		return tool.InvocationResult{}, fault.New(fault.CodeStreamProtocol, "cached tool result mismatch")
	}
	return state.result, nil
}
