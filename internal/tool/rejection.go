package tool

import (
	"errors"

	"easycode/internal/domain"
)

// RejectionReason 仅标记完整调用的可纠正原因或同批未执行。
type RejectionReason string

const (
	reasonPath    RejectionReason = "file_path_prefix"
	reasonContext RejectionReason = "patch_context_header"
	reasonBase    RejectionReason = "patch_missing_base"
	reasonAll     RejectionReason = "edit_replace_all_create"
	reasonSame    RejectionReason = "file_no_change"
	reasonPeer    RejectionReason = "batch_not_executed"
)

func firstReason(a, b RejectionReason) RejectionReason {
	for _, r := range [...]RejectionReason{reasonPath, reasonContext, reasonBase, reasonAll, reasonSame} {
		if a == r || b == r {
			return r
		}
	}
	return ""
}

func (r RejectionReason) preview() string {
	prefix := string(r) + ": No tools ran in this batch. "
	switch r {
	case reasonPath:
		return prefix + "Use a workspace-relative path without a leading ./ prefix."
	case reasonContext:
		return prefix + "Use a bare @@ header and include exact existing lines as context."
	case reasonBase:
		return prefix + "Include existing lines for an update. Use Add File or Write for a new file."
	case reasonAll:
		return prefix + "Omit replace_all when creating a file with Edit."
	case reasonSame:
		return prefix + "Provide a real change or omit this edit."
	case reasonPeer:
		return prefix + "Another input was invalid. Resubmit only what is needed."
	}
	return ""
}

// RejectedCall 只用于配对与审阅，不携带可供执行的参数。
type RejectedCall struct {
	MCP        *MCPPeerEvidence `json:"mcp,omitempty"`
	Index      uint32           `json:"call_index"`
	ID         ProviderCallID   `json:"provider_call_id"`
	Name       string           `json:"facade"`
	Wire       ProviderWireKind `json:"wire_kind"`
	Capability CapabilityID     `json:"capability"`
	Reason     RejectionReason  `json:"reason"`
	Preview    string           `json:"preview"`
	Bytes      int              `json:"preview_bytes"`
}

// DecodeNativeCall 按原生入口核对已提交的参数，不授予当前回合任何执行权。
func DecodeNativeCall(family domain.ProviderFamily, name string, wire ProviderWireKind, id ProviderCallID, args []byte) (ReadyCall, error) {
	capability, ok := FacadeCapability(family, name)
	if !id.Valid() || !ok || !family.Valid() || facadeWireKind(family, capability) != wire {
		return ReadyCall{}, errors.New("invalid native facade")
	}
	return decodeFacadeInput(family, capability, wire, id, args)
}

// NewRejectedCall 从真实调用重新验证拒绝依据，不接受外部自报原因。
func NewRejectedCall(scope RejectionScope, family domain.ProviderFamily, index uint32, name string, wire ProviderWireKind, id ProviderCallID, args []byte) (RejectedCall, ReadyCall, error) {
	var ready ReadyCall
	var err error
	var proof *MCPPeerEvidence
	if _, builtin := FacadeCapability(family, name); builtin {
		ready, err = DecodeNativeCall(family, name, wire, id, args)
	} else if scope.Catalog.data != nil {
		ready, err = scope.Catalog.DecodeReadyCall(family, name, wire, id, args)
		if err == nil {
			in := ready.MCPInput()
			proof = &MCPPeerEvidence{Definition: in.Definition().evidence(), Arguments: NewContentDigest(in.Arguments())}
		}
	} else {
		proof, err = scope.peer(index, name, wire, args)
	}
	reason, capability := reasonPeer, ready.Capability()
	if problem, ok := err.(fileProblem); ok {
		reason, capability = problem.reason, problem.capability
	} else if err != nil {
		return RejectedCall{}, ReadyCall{}, err
	}
	if proof != nil {
		capability = CapabilityMCP
	}
	preview := reason.preview()
	return RejectedCall{proof, index, id, name, wire, capability, reason, preview, len(preview)}, ready, nil
}

// WithRejected 按顺序在独立账本上核算未执行反馈。提交失败时原账本不变。
func (b *ResultBudget) WithRejected(calls []RejectedCall) (*ResultBudget, error) {
	next := *b
	if err := next.BeginSample(len(calls)); err != nil {
		return nil, err
	}
	for _, c := range calls {
		limit, err := next.Allowance(c.Capability)
		if err != nil {
			return nil, err
		}
		if err = next.Commit(c.Capability, ResultBudgetMetadata{allowance: limit, actual: c.Bytes, reason: BudgetRejected}); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

// ValidateRejectedCalls 验证封闭的同批证据。原始参数另由 Provider 按原生顺序核对。
func ValidateRejectedCalls(family domain.ProviderFamily, calls []RejectedCall) error {
	invalid := errors.New("invalid rejected tool batch")
	if !family.Valid() || len(calls) == 0 || len(calls) > MaxBudgetCalls {
		return invalid
	}
	var ids TurnCallIDs
	hasProblem := false
	for i, c := range calls {
		entry, ok := FacadeCapability(family, c.Name)
		if c.MCP != nil {
			if ok || c.Reason != reasonPeer || c.MCP.validate(c.Name, nil) != nil {
				return invalid
			}
			entry, ok = CapabilityMCP, true
		}
		if !ok || c.Wire != facadeWireKind(family, entry) || c.Index != uint32(i) || !c.ID.Valid() || !ids.Register(c.ID) || c.Bytes != len(c.Preview) || c.Bytes < 1 || c.Bytes > SafetyResultBytes || c.Reason.preview() != c.Preview {
			return invalid
		}
		if entry != c.Capability && !(entry == CapabilityPatch && c.Capability == CapabilityWrite) {
			return invalid
		}
		switch c.Reason {
		case reasonPeer:
			continue
		case reasonPath:
			if entry != CapabilityPatch && entry != CapabilityWrite {
				return invalid
			}
		case reasonContext, reasonBase:
			if entry != CapabilityPatch || c.Wire != WireCustomFreeform || c.Capability != CapabilityPatch {
				return invalid
			}
		case reasonAll, reasonSame:
			if entry != CapabilityPatch || c.Reason == reasonAll && (family != domain.ProviderAnthropic || c.Capability != CapabilityWrite) {
				return invalid
			}
		default:
			return invalid
		}
		hasProblem = true
	}
	if !hasProblem {
		return invalid
	}
	return nil
}
