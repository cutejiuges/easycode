package provider

import (
	"fmt"
	"slices"

	"easycode/internal/domain"
	"easycode/internal/tool"
)

// NativeRejection 将未执行事实和唯一配对输出绑定到本次采样。合法同伴仅供静态准入。
type NativeRejection[E any] struct {
	calls  []tool.RejectedCall
	peers  []tool.ReadyCall
	output E
}

// PrepareRejection 按模型调用顺序重新核对整个样本，遇到硬错误立即放弃。
func PrepareRejection[E, C any](scope tool.RejectionScope, family domain.ProviderFamily, calls []C, describe func(C) NativeToolCall, outputs func([]tool.RejectedCall) (E, error)) (*NativeRejection[E], error) {
	if len(calls) == 0 || len(calls) > tool.MaxBudgetCalls {
		return nil, fmt.Errorf("invalid rejected call count")
	}
	r := &NativeRejection[E]{calls: make([]tool.RejectedCall, 0, len(calls))}
	for i, raw := range calls {
		c := describe(raw)
		rejected, peer, err := tool.NewRejectedCall(scope, family, uint32(i), c.Name, c.Wire, c.ID, c.Arguments)
		if err != nil {
			return nil, err
		}
		r.calls = append(r.calls, rejected)
		if peer.ProviderCallID() != "" {
			r.peers = append(r.peers, peer)
		}
	}
	if err := tool.ValidateRejectedCalls(family, r.calls); err != nil {
		return nil, err
	}
	var err error
	r.output, err = outputs(r.calls)
	if err != nil {
		return nil, err
	}
	return r, nil
}

type preparedRejection struct {
	calls  []tool.RejectedCall
	peers  []tool.ReadyCall
	output NativeCommitEnvelope
}

// Rejection 只向回合所有者提供冻结的未执行证据，不返回同伴的可执行调用。
func (sample *PreparedSample) Rejection(policy tool.Policy) ([]tool.RejectedCall, NativeCommitEnvelope, error) {
	if sample == nil || !sample.resolution.pending() {
		return nil, NativeCommitEnvelope{}, fmt.Errorf("sample is not pending")
	}
	for _, peer := range sample.rejection.peers {
		if policy == nil || policy.Decide(peer) == tool.PolicyDeny {
			return nil, NativeCommitEnvelope{}, fmt.Errorf("tool call is denied")
		}
	}
	return slices.Clone(sample.rejection.calls), sample.rejection.output, nil
}
