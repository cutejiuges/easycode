package tool

import (
	"errors"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

const MCPTimeoutMillis = 30000

// MCPApprovalTarget 与本次交付额度一起冻结，回放只使用 ready 中的证据重建。
type MCPApprovalTarget struct {
	Identity  MCPIdentity   `json:"identity"`
	ModelName string        `json:"model_name"`
	Binding   ContentDigest `json:"binding"`
	Allowance int           `json:"allowance"`
}

func (v MCPApprovalTarget) Valid() bool {
	return v.Identity.Valid() && v.ModelName == v.Identity.ModelName() && v.Binding.Valid() && v.Allowance >= SafetyResultBytes && v.Allowance <= 64<<10
}

func (v MCPInvocation) Approval(allowance int) (MCPApprovalTarget, CandidateFingerprint, error) {
	id := v.input.Definition().Identity()
	target := MCPApprovalTarget{id, id.ModelName(), v.input.Binding(), allowance}
	if v.Validate() != nil || !target.Valid() {
		return MCPApprovalTarget{}, "", errors.New("invalid MCP approval target")
	}
	data, err := codec.MarshalStable(struct {
		Target     MCPApprovalTarget `json:"target"`
		Definition ContentDigest     `json:"definition"`
		Arguments  string            `json:"arguments"`
		Timeout    int               `json:"timeout_ms"`
		Invocation InvocationID      `json:"invocation"`
		Call       ProviderCallID    `json:"call"`
	}{target, v.input.Definition().Digest(), string(v.input.Arguments()), MCPTimeoutMillis, v.id, v.call})
	if err != nil {
		return MCPApprovalTarget{}, "", err
	}
	return target, NewCandidateFingerprint(data), nil
}

func NewMCPApprovalRequest(id ApprovalRequestID, session domain.SessionID, thread domain.ThreadID, turn domain.TurnID, v MCPInvocation, allowance int) (ApprovalRequest, error) {
	_, fingerprint, err := v.Approval(allowance)
	if err != nil {
		return ApprovalRequest{}, err
	}
	r := ApprovalRequest{requestID: id, sessionID: session, threadID: thread, turnID: turn, invocationID: v.id, providerCallID: v.call,
		capability: CapabilityMCP, fingerprint: fingerprint, mcp: v.input, allowance: allowance,
		reason:    "Sends these arguments once to the connected local service. Its response may be sent to the model and saved in this thread.",
		decisions: []ApprovalDecision{ApprovalAllowOnce, ApprovalDeny, ApprovalAbort}}
	return r, r.Validate()
}

func (r ApprovalRequest) MCP() (MCPInput, int) { return r.mcp, r.allowance }

func (r ApprovalRequest) validateMCP() error {
	v := MCPInvocation{id: r.invocationID, call: r.providerCallID, input: r.mcp}
	_, fp, err := v.Approval(r.allowance)
	if err != nil || fp != r.fingerprint || r.relativePath != "" || r.diff != "" || !r.execInput.zero() || r.createSource != "" || !validSafeText(r.reason, maxApprovalReasonBytes) || !slices.Equal(r.decisions, []ApprovalDecision{ApprovalAllowOnce, ApprovalDeny, ApprovalAbort}) {
		return errors.New("invalid MCP approval presentation")
	}
	return nil
}
