package protocol

import (
	"fmt"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// 信任请求必须容纳合法原始命令的最坏 JSON 转义及封闭身份、引用元数据。
const maxHookTrustRequestBytes = 6*domain.MaxHookCommandBytes + (4 << 10)

type HookTrustDecision string

const (
	HookTrustSession HookTrustDecision = "trust_session"
	HookTrustDeny    HookTrustDecision = "deny"
)

func (d HookTrustDecision) Valid() bool { return d == HookTrustSession || d == HookTrustDeny }

// HookTrustRequestedPayload 是完整但仅限本地瞬态展示的审查声明。
type HookTrustRequestedPayload struct {
	RequestID   string                 `json:"request_id"`
	Target      domain.HookTarget      `json:"target"`
	PlanDigest  string                 `json:"plan_digest"`
	Declaration domain.HookDeclaration `json:"declaration"`
}

func (p HookTrustRequestedPayload) Validate() error {
	if p.Declaration.Reference.Async || p.Declaration.Reference.Event.Observer() || !validUUIDv7Text(p.RequestID) || !domain.ValidHookDigest(p.PlanDigest) || p.Declaration.Validate() != nil || !p.Target.ValidFor(p.Declaration.Reference.Event) {
		return fmt.Errorf("invalid hook trust request")
	}
	if _, cap, ok := p.Target.ToolCall(); ok && !p.Declaration.Scope.Matches(cap) {
		return fmt.Errorf("hook trust capability mismatch")
	}
	if target, ok := p.Target.SessionStart(); ok {
		if !p.Declaration.Scope.MatchesSessionStart(target.Source) {
			return fmt.Errorf("hook trust session start source mismatch")
		}
		return nil
	}
	if _, scope, ok := p.Target.Compaction(); ok && !p.Declaration.Scope.MatchesCompaction(scope.Trigger) {
		return fmt.Errorf("hook trust compaction trigger mismatch")
	}
	return nil
}

// HookTrustResponse 绑定当前真实调用和快照，不能授权其他来源或会话。
type HookTrustResponse struct {
	SessionID  domain.SessionID     `json:"session_id"`
	ThreadID   domain.ThreadID      `json:"thread_id"`
	TurnID     domain.TurnID        `json:"turn_id"`
	RequestID  string               `json:"request_id"`
	Target     domain.HookTarget    `json:"target"`
	PlanDigest string               `json:"plan_digest"`
	Reference  domain.HookReference `json:"reference"`
	Decision   HookTrustDecision    `json:"decision"`
}

func NewHookTrustResponse(session domain.SessionID, thread domain.ThreadID, turn domain.TurnID, p HookTrustRequestedPayload, decision HookTrustDecision) (HookTrustResponse, error) {
	if p.Validate() != nil {
		return HookTrustResponse{}, fmt.Errorf("invalid hook trust request")
	}
	r := HookTrustResponse{session, thread, turn, p.RequestID, p.Target, p.PlanDigest, p.Declaration.Reference, decision}
	return r, r.Validate()
}
func (r HookTrustResponse) Validate() error {
	if !r.SessionID.Valid() || !r.ThreadID.Valid() || !validUUIDv7Text(r.RequestID) || !r.Target.ValidFor(r.Reference.Event) || !domain.ValidHookDigest(r.PlanDigest) || r.Reference.Validate() != nil || !r.Decision.Valid() {
		return fmt.Errorf("invalid hook trust response")
	}
	if target, ok := r.Target.SessionStart(); ok {
		if r.TurnID != sessionStartTurn(target) {
			return fmt.Errorf("hook trust session start scope mismatch")
		}
		return nil
	}
	if _, scope, ok := r.Target.Compaction(); ok {
		if r.TurnID != scope.TurnID {
			return fmt.Errorf("hook trust compaction scope mismatch")
		}
		return nil
	}
	if !r.TurnID.Valid() {
		return fmt.Errorf("invalid hook trust turn")
	}
	if sample, ok := r.Target.AssistantSample(); ok && sample.TurnID != r.TurnID {
		return fmt.Errorf("hook trust turn mismatch")
	}
	if target, ok := r.Target.UserPromptSubmit(); ok && target.TurnID != r.TurnID {
		return fmt.Errorf("hook trust prompt turn mismatch")
	}
	return nil
}

// HookAction 只允许空闲实例对单条声明操作，重载的目标为整个快照。
type HookAction string

const (
	HookReviewTrust HookAction = "trust"
	HookReviewDeny  HookAction = "deny"
	HookReset       HookAction = "reset"
	HookDisable     HookAction = "disable"
	HookEnable      HookAction = "enable"
	HookDelegate    HookAction = "delegate"
	HookRevoke      HookAction = "revoke"
	HookReload      HookAction = "reload"
)

// HookGeneration 区分同一线程多次激活和同一实例内不同的管理视图。
type HookGeneration struct {
	Activation string `json:"activation"`
	Generation uint64 `json:"generation"`
}

// HookView 是交互宿主读取的瞬态快照，不参与 Session。
type HookView struct {
	Version HookGeneration
	Entries []domain.HookListEntry
	Busy    bool
}

// HookControl 在接纳与提交时均须与当前快照核对。
type HookControl struct {
	Expected  HookGeneration       `json:"expected"`
	Action    HookAction           `json:"action"`
	Reference domain.HookReference `json:"reference,omitempty"`
}

func (t HookControl) Validate() error {
	if !domain.ValidHookDigest(t.Expected.Activation) || t.Expected.Generation == 0 {
		return fmt.Errorf("invalid hook generation")
	}
	switch t.Action {
	case HookReviewTrust, HookReviewDeny, HookReset, HookDisable, HookEnable, HookDelegate, HookRevoke:
		return t.Reference.Validate()
	case HookReload:
		if t.Reference == (domain.HookReference{}) {
			return nil
		}
	}
	return fmt.Errorf("invalid hook operation")
}

// HookReceipt 的来源仅为安全 ID，拒绝和取消不会带出命令或底层路径。
type HookReceipt struct {
	RequestID RequestID
	Expected  HookGeneration
	Sources   []string
}

func NewResolveHookTrustCommand(id RequestID, r HookTrustResponse) (Command, error) {
	c := Command{kind: CommandResolveHookTrust, requestID: id, hookTrust: r}
	return c, c.Validate()
}
func NewManageHooksCommand(id RequestID, t HookControl) (Command, error) {
	c := Command{kind: CommandManageHooks, requestID: id, hookControl: t}
	return c, c.Validate()
}
func DecodeResolveHookTrustCommand(id RequestID, b []byte) (Command, error) {
	var r HookTrustResponse
	if len(b) > 16<<10 || codec.UnmarshalRecord(b, &r) != nil {
		return Command{}, fmt.Errorf("invalid hook trust command")
	}
	return NewResolveHookTrustCommand(id, r)
}
func DecodeManageHooksCommand(id RequestID, b []byte) (Command, error) {
	var t HookControl
	if len(b) > 16<<10 || codec.UnmarshalRecord(b, &t) != nil {
		return Command{}, fmt.Errorf("invalid hook management command")
	}
	return NewManageHooksCommand(id, t)
}
func (c Command) HookTrustResponse() HookTrustResponse { return c.hookTrust }
func (c Command) HookControl() HookControl             { return c.hookControl }

func NewHookTrustRequested(p HookTrustRequestedPayload) (Event, error) {
	if p.Validate() != nil {
		return Event{}, fmt.Errorf("invalid hook trust request")
	}
	event, err := newEventWithPayload(EventHookTrustRequested, p)
	return decorateCompactionHookEvent(event, p.Target), err
}
func DecodeHookTrustRequested(e Event) (HookTrustRequestedPayload, error) {
	var p HookTrustRequestedPayload
	if e.Kind != EventHookTrustRequested || len(e.Payload) > maxHookTrustRequestBytes || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, fmt.Errorf("invalid hook trust request")
	}
	if err := validateHookEventScope(e, p.Target); err != nil {
		return p, err
	}
	return p, p.Validate()
}
func NewHookTrustResolved(p HookTrustResponse) (Event, error) {
	if p.Validate() != nil {
		return Event{}, fmt.Errorf("invalid hook trust resolution")
	}
	event, err := newEventWithPayload(EventHookTrustResolved, p)
	if event = decorateCompactionHookEvent(event, p.Target); event.CompactionID != "" {
		event.SessionID, event.ThreadID = p.SessionID, p.ThreadID
	}
	return event, err
}
func DecodeHookTrustResolved(e Event) (HookTrustResponse, error) {
	var p HookTrustResponse
	if e.Kind != EventHookTrustResolved || len(e.Payload) > 16<<10 || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, fmt.Errorf("invalid hook trust resolution")
	}
	if err := validateHookEventScope(e, p.Target); err != nil {
		return p, err
	}
	if (e.CompactionID != "" || p.Reference.Event == domain.HookUserPromptSubmit) &&
		(e.SessionID != p.SessionID || e.ThreadID != p.ThreadID || e.TurnID != p.TurnID) {
		return p, fmt.Errorf("hook resolution scope mismatch")
	}
	return p, p.Validate()
}

func decorateCompactionHookEvent(event Event, target domain.HookTarget) Event {
	if id, scope, ok := target.Compaction(); ok && event.Kind != "" {
		event.CompactionID, event.TurnID = id, scope.TurnID
	}
	return event
}

func validateHookEventScope(e Event, target domain.HookTarget) error {
	if start, ok := target.SessionStart(); ok && (e.CompactionID != start.CompactionID || e.TurnID != sessionStartTurn(start)) {
		return fmt.Errorf("hook target session start scope mismatch")
	}
	if id, scope, ok := target.Compaction(); ok {
		if e.CompactionID != id || e.TurnID != scope.TurnID {
			return fmt.Errorf("hook target compaction scope mismatch")
		}
		return nil
	}
	if e.CompactionID != "" {
		return fmt.Errorf("noncompaction hook contains a compaction identity")
	}
	if sample, ok := target.AssistantSample(); ok && e.TurnID != "" && sample.TurnID != e.TurnID {
		return fmt.Errorf("hook target turn scope mismatch")
	}
	if prompt, ok := target.UserPromptSubmit(); ok && prompt.TurnID != e.TurnID {
		return fmt.Errorf("hook target prompt scope mismatch")
	}
	return nil
}

// HookActivityState 将瞬态检查投影与持久化执行 outcome 分开。
type HookActivityState string

const (
	HookActivityChecking  HookActivityState = "checking"
	HookActivityCompleted HookActivityState = "completed"
	HookActivitySkipped   HookActivityState = "skipped"
)

// HookActivityPayload 是由 durable 检查边界产生的安全投影，不能冒充工具 started。
type HookActivityPayload struct {
	PreInput    PreInputProjection   `json:"-"`
	Target      domain.HookTarget    `json:"target"`
	PlanDigest  string               `json:"plan_digest"`
	Reference   domain.HookReference `json:"reference"`
	State       HookActivityState    `json:"state"`
	Code        domain.HookCode      `json:"code"`
	StdoutBytes int64                `json:"stdout_bytes"`
	StderrBytes int64                `json:"stderr_bytes"`
}

func (p HookActivityPayload) Validate() error {
	if p.PreInput.Validate() != nil || p.Reference.Event != domain.HookPreToolUse && p.PreInput != (PreInputProjection{}) {
		return fmt.Errorf("invalid hook pre input projection")
	}
	switch p.PreInput.Kind() {
	case PreInputCandidate:
		if p.State != HookActivityChecking && p.State != HookActivityState(domain.HookContinue) {
			return fmt.Errorf("candidate input has a final hook state")
		}
	case PreInputSelected:
		if p.State != HookActivityState(domain.HookContinue) || p.Code != domain.HookOK {
			return fmt.Errorf("selected input has no continuing gate")
		}
	case PreInputRejected:
		if p.State == HookActivityChecking || p.State == HookActivityState(domain.HookContinue) {
			return fmt.Errorf("rejected input has no rejected gate")
		}
	}
	if !p.Target.ValidFor(p.Reference.Event) || !domain.ValidHookDigest(p.PlanDigest) || p.Reference.Validate() != nil || p.StdoutBytes < 0 || p.StderrBytes < 0 {
		return fmt.Errorf("invalid hook activity")
	}
	if p.State == "checking" {
		if p.Code != domain.HookOK || p.StdoutBytes != 0 || p.StderrBytes != 0 {
			return fmt.Errorf("invalid hook start activity")
		}
		return nil
	}
	if p.Reference.Event == domain.HookPostCompact || p.Reference.Event == domain.HookSessionStart {
		return fmt.Errorf("post compact activity requires checking state")
	}
	if p.Reference.Event == domain.HookUserPromptSubmit && p.Code != domain.HookOK && p.Code != domain.HookCancelled && !domain.ValidUserPromptSubmitRejection(p.Code) {
		return fmt.Errorf("invalid prompt hook activity outcome")
	}
	if p.Reference.Event.Post() {
		switch p.State {
		case HookActivityCompleted:
			if p.Code == domain.HookOK || domain.HookError.ValidCode(p.Code) {
				return nil
			}
			return fmt.Errorf("invalid post hook completion activity")
		case HookActivitySkipped:
			switch p.Code {
			case domain.HookToolNotSuccessful, domain.HookTrustDenied, domain.HookTrustRequired, domain.HookInputLimit, domain.HookExecutionBudgetExhausted, domain.HookEventUnmatched:
				return nil
			}
			return fmt.Errorf("invalid post hook skipped activity")
		}
		if p.State == HookActivityState(domain.HookCancel) && p.Code == domain.HookPostInterrupted {
			return nil
		}
	}
	if !domain.HookOutcome(p.State).ValidCode(p.Code) {
		return fmt.Errorf("invalid hook activity outcome")
	}
	return nil
}
func NewHookActivity(p HookActivityPayload) (Event, error) {
	if p.Validate() != nil {
		return Event{}, fmt.Errorf("invalid hook activity")
	}
	e, err := newEventWithPayload(EventHookActivity, p)
	if err != nil || len(e.Payload) > 16<<10 {
		return Event{}, fmt.Errorf("hook activity exceeds limit")
	}
	return decorateCompactionHookEvent(e, p.Target), nil
}
func DecodeHookActivity(e Event) (HookActivityPayload, error) {
	var p HookActivityPayload
	if e.Kind != EventHookActivity || len(e.Payload) > 16<<10 || codec.UnmarshalRecord(e.Payload, &p) != nil {
		return p, fmt.Errorf("invalid hook activity")
	}
	if err := validateHookEventScope(e, p.Target); err != nil {
		return p, err
	}
	return p, p.Validate()
}

// InvocationID 只投影工具目标；Stop 消费者必须读取真实 sample target。
func (p HookActivityPayload) InvocationID() string { id, _, _ := p.Target.ToolCall(); return id }

func (p HookTrustRequestedPayload) InvocationID() string { id, _, _ := p.Target.ToolCall(); return id }
func (p HookTrustResponse) InvocationID() string         { id, _, _ := p.Target.ToolCall(); return id }
