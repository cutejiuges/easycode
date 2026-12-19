package domain

import "easycode/internal/codec"

// HookPlan 冻结单个真实调用已选中的全部检查，不持有命令正文。
type HookPlan struct {
	InvocationID string          `json:"invocation_id"`
	Event        HookEvent       `json:"event"`
	Capability   HookCapability  `json:"capability"`
	Hooks        []HookReference `json:"hooks"`
	Digest       string          `json:"plan_digest"`
}

func NewHookPlan(invocation string, capability HookCapability, refs []HookReference) (HookPlan, error) {
	if _, err := parseUUIDv7(invocation); err != nil || !capability.Valid() || len(refs) == 0 || len(refs) > MaxHookMatches {
		return HookPlan{}, HookConfigInvalid
	}
	if refs[0].Event.targetKind() != HookTargetToolCall {
		return HookPlan{}, HookConfigInvalid
	}
	if err := ValidateHookReferences(refs[0].Event, refs); err != nil {
		return HookPlan{}, err
	}
	p := HookPlan{invocation, refs[0].Event, capability, append([]HookReference(nil), refs...), ""}
	b, err := codec.MarshalStable(p)
	if err != nil {
		return HookPlan{}, HookConfigInvalid
	}
	p.Digest = HookDigest(b)
	return p, nil
}

// ValidateHookReferences 核对单个同步计划内的来源次序、修订和声明唯一性。
func ValidateHookReferences(event HookEvent, refs []HookReference) error {
	return validateOrderedChecks(event, refs, false)
}

// ValidateBackgroundReferences 检查已经接纳的异步子序列，允许未获信任的声明缺席。
func ValidateBackgroundReferences(event HookEvent, refs []HookReference) error {
	return validateOrderedChecks(event, refs, true)
}
func validateOrderedChecks(event HookEvent, refs []HookReference, async bool) error {
	if len(refs) > MaxHookMatches {
		return HookConfigInvalid
	}
	var order hookOrder
	for _, r := range refs {
		if r.Validate() != nil || r.Event != event || r.Async != async || !order.accept(r) {
			return HookConfigInvalid
		}
	}
	return nil
}

func (p HookPlan) Clone() HookPlan { p.Hooks = append([]HookReference(nil), p.Hooks...); return p }
func (p HookPlan) Validate() error {
	v, err := NewHookPlan(p.InvocationID, p.Capability, p.Hooks)
	if err != nil || p.Event != v.Event || p.Digest != v.Digest {
		return HookConfigInvalid
	}
	return nil
}
func DecodeHookPlan(b []byte) (HookPlan, error) {
	var p HookPlan
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &p) != nil {
		return HookPlan{}, HookConfigInvalid
	}
	return p, p.Validate()
}

// Target 返回工具计划的真实目标；无效计划返回不可执行的零值。
func (p HookPlan) Target() HookTarget {
	v, _ := NewToolHookTarget(p.InvocationID, p.Capability)
	return v
}

// HookGateDecision 保存聚合结果；未执行项不冒充完成。
type HookGateDecision struct {
	InvocationID    string      `json:"invocation_id"`
	PlanDigest      string      `json:"plan_digest"`
	Status          HookOutcome `json:"status"`
	Code            HookCode    `json:"code"`
	Completed       int         `json:"completed"`
	BlockingOrdinal *int        `json:"blocking_ordinal,omitempty"`
}

func NewHookGateDecision(p HookPlan, status HookOutcome, code HookCode, completed, blocking int) (HookGateDecision, error) {
	if p.Validate() != nil || p.Event != HookPreToolUse || completed < 0 || completed > len(p.Hooks) || status == HookContinue && completed != len(p.Hooks) || status != HookContinue && (blocking < 0 || blocking >= len(p.Hooks) || blocking != completed && blocking+1 != completed) {
		return HookGateDecision{}, HookConfigInvalid
	}
	d := HookGateDecision{InvocationID: p.InvocationID, PlanDigest: p.Digest, Status: status, Code: code, Completed: completed}
	if status != HookContinue {
		ordinal := blocking
		d.BlockingOrdinal = &ordinal
	}
	return d, d.Validate()
}
func (d HookGateDecision) Validate() error {
	_, err := parseUUIDv7(d.InvocationID)
	if err != nil || !ValidHookDigest(d.PlanDigest) || !d.Status.ValidCode(d.Code) || d.Completed < 0 || d.Completed > MaxHookMatches {
		return HookConfigInvalid
	}
	if d.Status == HookContinue {
		if d.BlockingOrdinal != nil || d.Completed == 0 {
			return HookConfigInvalid
		}
	} else if d.BlockingOrdinal == nil || *d.BlockingOrdinal < 0 || *d.BlockingOrdinal >= MaxHookMatches {
		return HookConfigInvalid
	}
	return nil
}
func (d HookGateDecision) Clone() HookGateDecision {
	if d.BlockingOrdinal != nil {
		n := *d.BlockingOrdinal
		d.BlockingOrdinal = &n
	}
	return d
}
func DecodeHookGateDecision(b []byte) (HookGateDecision, error) {
	var d HookGateDecision
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &d) != nil {
		return d, HookConfigInvalid
	}
	return d, d.Validate()
}
