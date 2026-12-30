package session

import (
	"errors"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// BackgroundAgent 是从原调用保留的独立核验证据，不引用旧回合。
type BackgroundAgent struct {
	Parent           tool.ToolCallOrigin
	Invocation       tool.Invocation
	Link             domain.AgentLink
	Started, Receipt uint64
}

type BackgroundAgentFinished struct {
	Receipt    uint64                    `json:"receipt_sequence"`
	Invocation tool.InvocationID         `json:"invocation_id"`
	Child      domain.ThreadID           `json:"child_thread_id"`
	Source     tool.InputResultOrigin    `json:"source"`
	Status     tool.ResultStatus         `json:"status"`
	Code       string                    `json:"code"`
	Preview    string                    `json:"preview"`
	Budget     tool.ResultBudgetMetadata `json:"budget"`
	Metadata   tool.AgentResult          `json:"agent_metadata"`
}

// AgentSettlement 在原调用锚点保存独立结论和可选的真实原生提交位置。
type AgentSettlement struct {
	Sequence  uint64
	Outcome   BackgroundAgentFinished
	Delivered uint64
}

type agentLedger struct {
	source BackgroundAgent
	call   *ReplayedToolCall
	paired bool
}

func (l *agentLedger) pending() bool { return l != nil && l.call != nil && l.call.settlement == nil }

const agentInterrupted = "The background agent ended without a verified result."

func (p BackgroundAgentFinished) valid() bool {
	preview, err := tool.NewModelPreview(p.Preview)
	if err != nil || p.Receipt == 0 || !p.Invocation.Valid() || !p.Child.Valid() || !p.Metadata.Role.Valid() || !domain.ValidFingerprint(p.Metadata.InputDigest) || p.Budget.Validate() != nil || p.Budget.ActualBytes() != len(p.Preview) || p.Budget.Allowance() > domain.MaxAgentPreviewBytes {
		return false
	}
	if p.Source == tool.InputResultRecovery {
		return p.Status == tool.ResultOutcomeUncertain && p.Code == "background_subagent_interrupted" && p.Preview == agentInterrupted && p.Budget.Reason() == tool.BudgetRecovery && p.Budget.Allowance() == tool.SafetyResultBytes && p.Metadata.Receipt == nil
	}
	return p.Source == tool.InputResultExecution && p.Metadata.Receipt != nil && p.Metadata.Receipt.Child == p.Child && p.Metadata.Validate(p.Status, p.Code, preview, p.Budget) == nil
}

func (p BackgroundAgentFinished) matches(b BackgroundAgent) bool {
	a, ok := b.Invocation.Agent()
	return ok && b.Parent.Validate() == nil && b.Link.Validate() == nil && b.Link.Child != b.Parent.ThreadID && b.Started > 0 && b.Started < b.Receipt && p.Receipt == b.Receipt && p.Invocation == b.Invocation.InvocationID() && p.Child == b.Link.Child && p.Metadata.Role == b.Link.Role && p.Metadata.Role == a.Role && p.Metadata.InputDigest == b.Link.Input && b.Link.Input == a.Digest() && (p.Source == tool.InputResultRecovery || p.Budget.Allowance() == b.Link.Allowance)
}

func NewBackgroundAgentFinishedDraft(b BackgroundAgent, source tool.InputResultOrigin, r tool.InvocationResult) (RecordDraft, BackgroundAgentFinished, error) {
	p := BackgroundAgentFinished{Receipt: b.Receipt, Invocation: b.Invocation.InvocationID(), Child: b.Link.Child, Source: source}
	switch source {
	case tool.InputResultExecution:
		if tool.ValidateResultInput(b.Invocation, r) != nil {
			return RecordDraft{}, p, errors.New("invalid subagent outcome")
		}
		p.Metadata, p.Budget, p.Status, p.Code, p.Preview = r.AgentResult(), r.Budget(), r.Status(), r.Code(), r.Preview().Text()
	case tool.InputResultRecovery:
		if r.InvocationID() != "" {
			return RecordDraft{}, p, errors.New("unexpected recovery receipt")
		}
		p.Status, p.Code, p.Preview = tool.ResultOutcomeUncertain, "background_subagent_interrupted", agentInterrupted
		p.Metadata = tool.AgentResult{Role: b.Link.Role, InputDigest: b.Link.Input}
		p.Budget, _ = tool.NewResultBudgetMetadata(tool.SafetyResultBytes, len(p.Preview), tool.BudgetRecovery)
	}
	if !p.valid() || !p.matches(b) {
		return RecordDraft{}, p, errors.New("invalid background subagent settlement")
	}
	d, err := encodeDraft(EventBackgroundAgentFinished, "", b.Parent.TurnID, p)
	return d, p, err
}

func DecodeBackgroundAgentFinished(r Record) (BackgroundAgentFinished, error) {
	p, err := decodeKnownPayload[BackgroundAgentFinished](r, EventBackgroundAgentFinished)
	if err != nil || !r.TurnID.Valid() || !p.valid() || r.Sequence != 0 && (p.Receipt >= r.Sequence || p.Child == r.ThreadID || r.BatchSize != 1) {
		return BackgroundAgentFinished{}, errors.New("invalid background subagent record")
	}
	return p, nil
}

// PendingAgentReport 不携带原任务正文。
type PendingAgentReport struct {
	Source  domain.AgentDelivery
	Report  domain.AgentReport
	Started uint64
	Origin  tool.ToolCallOrigin
}

func (b BackgroundAgent) Report(s AgentSettlement) PendingAgentReport {
	p := s.Outcome
	input, _ := b.Invocation.Agent()
	return PendingAgentReport{
		Started: b.Started, Origin: b.Parent,
		Source: domain.AgentDelivery{Thread: b.Parent.ThreadID, Receipt: b.Receipt, Finished: s.Sequence, Invocation: string(p.Invocation), Child: p.Child},
		Report: domain.AgentReport{Reference: domain.AgentReference(b.Started), Description: input.Description, Role: p.Metadata.Role, Code: p.Code, Result: p.Preview, Status: string(p.Status), Truncated: p.Budget.Reason() == tool.BudgetShortened}}
}

func (p PendingAgentReport) Context(ref domain.AssistantSampleReference) (domain.AgentContext, error) {
	d := p.Source
	d.TurnID, d.SampleIndex = ref.TurnID, ref.SampleIndex
	return domain.NewAgentContext(d, p.Report)
}

func (a *activeReplayTurn) ordinarySample() bool {
	return a != nil && !a.position.rejected && !a.position.delivered &&
		(a.position.phase == awaitingSample && a.nextSampleIndex == 0 || a.allowsAfterTools())
}

func (c *replayCursor) acceptAgentSettlement(batch []Record) error {
	b, r, a := &c.plan.agent, batch[0], c.active
	if len(batch) != 1 || !b.pending() || !b.paired || r.TurnID != b.source.Parent.TurnID || c.compaction.active != nil || c.compaction.postCompact != nil || c.sessionStart.open != nil || !a.allowsBackgroundFinish(batch) || a != nil && (a.closingTools() || a.position.phase != awaitingToolOutputs && !a.ordinarySample()) {
		return replayCorrupt("subagent settlement out of order")
	}
	p, err := DecodeBackgroundAgentFinished(r)
	if err != nil || !p.matches(b.source) || p.Source == tool.InputResultRecovery && (a != nil || len(c.plan.runs.pending) > 0) {
		return replayCorrupt("invalid subagent settlement source")
	}
	b.call.settlement = &AgentSettlement{Sequence: r.Sequence, Outcome: p}
	c.compaction.sessionStartTarget = domain.SessionStartTarget{}
	if a != nil {
		a.lastSequence = r.Sequence
	}
	return nil
}

func (c *replayCursor) acceptAgentReport(r Record) error {
	b, a := &c.plan.agent, c.active
	if b.call == nil || b.call.settlement == nil || !a.ordinarySample() {
		return replayCorrupt("unexpected subagent report")
	}
	commit, err := DecodeNativeCommitPayload(r)
	if err != nil || commit.Agent == nil || commit.Provider != c.plan.SessionMetadata.Provider || commit.Wire != c.plan.SessionMetadata.ProviderWire {
		return replayCorrupt("invalid subagent report")
	}
	value, err := b.source.Report(*b.call.settlement).Context(a.nextSample())
	if err != nil || value.Delivery != *commit.Agent {
		return replayCorrupt("subagent report source mismatch")
	}
	c.plan.recordNative(NativeCommitRecord{Sequence: r.Sequence, TurnID: a.turnID, Role: domain.NativeCommitAgentReport, Commit: commit, Agent: &value})
	b.call.settlement.Delivered = r.Sequence
	*b = agentLedger{}
	a.position.delivered = true
	a.lastSequence = r.Sequence
	return nil
}
