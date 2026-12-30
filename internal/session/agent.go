package session

import (
	"errors"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

// AgentConfig 只描述子任务有效的服务和稳定来源。项目文件、连接参数与凭据不进入关联记录。
type AgentConfig struct {
	Service         domain.ServiceID        `json:"service"`
	Family          domain.ProviderFamily   `json:"family"`
	Wire            string                  `json:"wire"`
	Model           string                  `json:"model"`
	Output          uint64                  `json:"max_output"`
	Thinking        domain.ThinkingMode     `json:"thinking"`
	Budget          uint64                  `json:"thinking_budget"`
	Display         domain.ThinkingDisplay  `json:"display"`
	AnthropicEffort domain.AnthropicEffort  `json:"anthropic_effort"`
	OpenAIEffort    domain.OpenAIEffort     `json:"openai_effort"`
	Summary         domain.ReasoningSummary `json:"summary"`
	Instructions    string                  `json:"instructions_digest"`
	Tools           string                  `json:"tools_digest"`
	Project         string                  `json:"project_revision"`
}

func (c AgentConfig) Validate() error {
	bad := errors.New("invalid subagent configuration")
	if !c.Service.Valid() || !c.Family.Valid() || c.Wire != c.Family.Wire() || strings.TrimSpace(c.Model) == "" || c.Output == 0 ||
		c.Output > domain.MaxAgentOutputTokens || !domain.ValidFingerprint(c.Instructions) || !domain.ValidFingerprint(c.Tools) ||
		!domain.ValidFingerprint(c.Project) {
		return bad
	}
	if c.Family == domain.ProviderOpenAI {
		if c.Thinking != "" || c.Budget != 0 || c.Display != "" || c.AnthropicEffort != "" {
			return bad
		}
		_, err := domain.NewOpenAIInference(c.OpenAIEffort, c.Summary, c.Output)
		return err
	}
	if c.OpenAIEffort != "" || c.Summary != "" {
		return bad
	}
	t, err := domain.NewThinkingSettings(c.Thinking, c.Budget, c.Display)
	if err != nil {
		return err
	}
	_, err = domain.NewAnthropicInference(t, c.AnthropicEffort, c.Output)
	return err
}

func (c AgentConfig) Digest() string {
	v, err := codec.MarshalCanonical(c, MaxRecordBytes)
	if err != nil {
		return ""
	}
	return domain.ContentFingerprint(v.Bytes())
}

// AgentOrigin 绑定父调用的真实位置和持久准入，不复制用户正文。
type AgentOrigin struct {
	Root          domain.ThreadID     `json:"root_thread_id"`
	Parent        tool.ToolCallOrigin `json:"parent"`
	Invocation    tool.InvocationID   `json:"invocation_id"`
	Call          tool.ProviderCallID `json:"provider_call_id"`
	Started       uint64              `json:"started_seq"`
	StartedDigest string              `json:"started_digest"`
	Link          domain.AgentLink    `json:"link"`
	Config        AgentConfig         `json:"config"`
}

func NewAgentStartedDraft(turn domain.TurnID, id tool.InvocationID, link domain.AgentLink) (RecordDraft, error) {
	if err := validateTurnID(turn); err != nil {
		return RecordDraft{}, err
	}
	p := ToolExecutionStartedPayload{InvocationID: id, Agent: &link}
	if err := validateToolExecutionStartedPayload(p); err != nil {
		return RecordDraft{}, err
	}
	return encodeDraft(EventToolExecutionStarted, "", turn, p)
}

func (o AgentOrigin) Validate() error {
	draft, err := NewAgentStartedDraft(o.Parent.TurnID, o.Invocation, o.Link)
	if err != nil || o.Parent.Validate() != nil || !o.Root.Valid() || o.Link.Child == o.Parent.ThreadID || o.Link.Child == o.Root ||
		!o.Call.Valid() || o.Started == 0 || o.StartedDigest != domain.ContentFingerprint(draft.PayloadBytes()) || o.Config.Validate() != nil ||
		o.Config.Digest() != o.Link.Config {
		return errors.New("invalid subagent origin")
	}
	return nil
}

func decodeAgentOrigin(r Record) (AgentOrigin, error) {
	o, err := decodeKnownPayload[AgentOrigin](r, EventAgentCreated)
	if err != nil {
		return o, err
	}
	if r.Sequence != 0 && (o.Parent.SessionID != r.SessionID || o.Parent.ThreadID != r.ParentThreadID || o.Link.Child != r.ThreadID) {
		return o, replayCorrupt("invalid subagent parent")
	}
	return o, o.Validate()
}

func (c ReplayedToolCall) matchesAgent() bool {
	a, ok := c.Invocation.Agent()
	return ok && c.Agent.Validate() == nil && c.Agent.Child != c.Origin.ThreadID && c.Agent.Role == a.Role && c.Agent.Input == a.Digest()
}

// validAgentSettlement 仅依据当前调用的准入与结算事实检查绑定，组内剩余额度由回放账本核对。
func (c ReplayedToolCall) validAgentSettlement(r tool.InvocationResult) bool {
	proof := r.AgentResult().Receipt
	started := c.StartedSequence != 0
	if r.Budget().Reason() == tool.BudgetRecovery {
		return proof == nil && r.Budget().Allowance() == tool.SafetyResultBytes && ((started && r.Code() == "outcome_uncertain") || (!started && r.Code() == "session_interrupted_before_execution"))
	}
	if started && r.Budget().Allowance() != c.Agent.Allowance {
		return false
	}
	if proof != nil {
		return started && proof.Child == c.Agent.Child
	}
	switch r.Code() {
	case "subagent_backgrounded":
		return started && r.Preview().Text() == domain.AgentHandoffText(c.StartedSequence)
	case "subagent_cancelled", "subagent_start_failed":
		return started
	case "result_budget_exceeded":
		return !started && c.preStartBudgetExhausted && isBoundedBudgetRejection(r)
	case "cancelled", "user_aborted", "permission_denied", "subagent_limit_exceeded", "subagent_inference_unsupported":
		return !started
	}
	return false
}
