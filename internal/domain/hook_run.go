package domain

import (
	"strconv"

	"easycode/internal/codec"
)

// HookRunIdentity 精确关联一次检查；ordinal 来源于已冻结计划。
type HookRunIdentity struct {
	Async      bool       `json:"async,omitempty"`
	Event      HookEvent  `json:"event"`
	Target     HookTarget `json:"target"`
	PlanDigest string     `json:"plan_digest"`
	Ordinal    int        `json:"ordinal"`
	RunID      string     `json:"run_id"`
}

func NewHookRunIdentity(p HookPlan, ordinal int) (HookRunIdentity, error) {
	if p.Validate() != nil || ordinal < 0 || ordinal >= len(p.Hooks) {
		return HookRunIdentity{}, HookConfigInvalid
	}
	target, err := NewToolHookTarget(p.InvocationID, p.Capability)
	if err != nil {
		return HookRunIdentity{}, err
	}
	return newHookRunIdentity(target, p.Event, p.Digest, ordinal)
}

// NewPreCompactHookRunIdentity 关联当前压缩计划中的真实执行序号。
func NewPreCompactHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookPreCompact, planDigest, ordinal)
}

// NewPostCompactHookRunIdentity 关联已安装 checkpoint 的检查计划和执行序号。
func NewPostCompactHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookPostCompact, planDigest, ordinal)
}

// NewSessionStartHookRunIdentity 关联当前会话上下文计划和执行序号。
func NewSessionStartHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookSessionStart, planDigest, ordinal)
}

// NewUserPromptSubmitHookRunIdentity 关联已领取输入、冻结计划及声明顺序。
func NewUserPromptSubmitHookRunIdentity(target HookTarget, planDigest string, ordinal int) (HookRunIdentity, error) {
	return newHookRunIdentity(target, HookUserPromptSubmit, planDigest, ordinal)
}

func newHookRunIdentity(target HookTarget, event HookEvent, digest string, ordinal int) (HookRunIdentity, error) {
	v := HookRunIdentity{Event: event, Target: target, PlanDigest: digest, Ordinal: ordinal}
	v.RunID = target.Key() + ":" + string(event) + ":" + digest + ":" + strconv.Itoa(ordinal)
	return v, v.Validate()
}
func (r HookRunIdentity) Validate() error {
	if !r.Target.ValidFor(r.Event) || !ValidHookDigest(r.PlanDigest) || r.Ordinal < 0 || r.Ordinal >= MaxHookMatches || r.RunID != r.Target.Key()+":"+string(r.Event)+":"+r.PlanDigest+":"+strconv.Itoa(r.Ordinal) {
		return HookConfigInvalid
	}
	return nil
}

// InvocationID 仅供已验证工具事件读取其真实调用，Stop 不制造工具身份。
func (r HookRunIdentity) InvocationID() string { id, _, _ := r.Target.ToolCall(); return id }

// HookOutcome 区分检查结果与目标工具执行结果。
type HookOutcome string

const (
	HookContinue  HookOutcome = "continue"
	HookBlock     HookOutcome = "denied"
	HookError     HookOutcome = "error"
	HookCancel    HookOutcome = "cancelled"
	HookUncertain HookOutcome = "outcome_uncertain"
)

func (s HookOutcome) ValidCode(c HookCode) bool {
	switch s {
	case HookContinue:
		return c == HookOK
	case HookBlock:
		return c == HookDenied || c == HookTrustDenied || c == HookTrustRequired
	case HookCancel:
		return c == HookCancelled || c == HookInterrupted
	case HookUncertain:
		return c == HookOutcomeUncertain
	case HookError:
		switch c {
		case HookConfigInvalid, HookInputLimit, HookMatchLimit, HookExitFailed, HookStartFailed, HookOutputInvalid, HookOutputLimit, HookIOFailed, HookTimedOut, HookUnsupported, HookSandboxUnavailable, HookFeedbackNotAllowed, HookFeedbackBudgetExceeded:
			return true
		}
	}
	return false
}

// HookRunResult 只包含允许持久化的执行统计，永不持有输出正文。
type HookRunResult struct {
	Permission       HookPermissionDecision `json:"permission,omitempty"`
	Identity         HookRunIdentity        `json:"identity"`
	Status           HookOutcome            `json:"status"`
	Code             HookCode               `json:"code"`
	ExitKnown        bool                   `json:"exit_known"`
	ExitCode         int                    `json:"exit_code"`
	TimedOut         bool                   `json:"timed_out"`
	Cancelled        bool                   `json:"cancelled"`
	StdoutBytes      int64                  `json:"stdout_bytes"`
	StderrBytes      int64                  `json:"stderr_bytes"`
	CleanupConfirmed bool                   `json:"cleanup_confirmed"`
	Origin           string                 `json:"origin"`
}

func NewHookRunResult(r HookRunResult) (HookRunResult, error) { return r, r.Validate() }
func (r HookRunResult) Validate() error {
	if r.Identity.Validate() != nil || !r.Status.ValidCode(r.Code) || !r.Permission.validFor(r.Identity.Event, r.Status) ||
		r.StdoutBytes < 0 || r.StderrBytes < 0 || r.StdoutBytes > HookOutputOverflowBytes || r.StderrBytes > HookOutputOverflowBytes ||
		!r.ExitKnown && r.ExitCode != 0 || r.ExitCode < -1 || r.ExitCode > 255 {
		return HookConfigInvalid
	}
	event := r.Identity.Event
	if (r.Identity.Async || event.Observer()) && (r.Status == HookBlock || r.Permission != "" || event == HookSessionEnd && r.Identity.Async) {
		return HookConfigInvalid
	}
	switch r.Origin {
	case "recovery":
		// 同步压缩用自己的关闭记录，纯观察从不恢复。
		if event.Observer() || !r.Identity.Async && (event == HookPreCompact || event == HookPostCompact) ||
			r.Status != HookUncertain || r.ExitKnown || r.TimedOut || r.Cancelled || r.StdoutBytes != 0 || r.StderrBytes != 0 || r.CleanupConfirmed {
			return HookConfigInvalid
		}
	case "execution":
		if !r.validExecutionEvidence() {
			return HookConfigInvalid
		}
	default:
		return HookConfigInvalid
	}
	return nil
}

// validExecutionEvidence 与进程所有者使用同一优先级。高优先级原因可以同时伴随超限和退出码。
func (r HookRunResult) validExecutionEvidence() bool {
	switch {
	case !r.CleanupConfirmed:
		return r.Code == HookOutcomeUncertain
	case r.Cancelled:
		return r.Code == HookCancelled
	case r.TimedOut:
		return r.Code == HookTimedOut
	case r.StdoutBytes == HookOutputOverflowBytes || r.StderrBytes == HookOutputOverflowBytes:
		return r.Code == HookOutputLimit
	}

	event := r.Identity.Event
	denyOnTwo := !r.Identity.Async && (event == HookPreToolUse || event == HookPermissionRequest || event == HookStop || event == HookUserPromptSubmit)
	switch r.Code {
	case HookOK:
		return r.ExitKnown && r.ExitCode == 0
	case HookDenied:
		return r.ExitKnown && (denyOnTwo && (r.ExitCode == 0 || r.ExitCode == 2) || event == HookPreCompact && r.ExitCode == 0)
	case HookExitFailed:
		return r.ExitKnown && r.ExitCode != 0 && !(r.ExitCode == 2 && denyOnTwo)
	case HookOutputInvalid, HookFeedbackNotAllowed:
		return r.ExitKnown && r.ExitCode == 0 && (r.Identity.Async || event != HookPostCompact)
	case HookFeedbackBudgetExceeded:
		return !r.Identity.Async && event.Post() && r.ExitKnown && r.ExitCode == 0
	case HookStartFailed, HookUnsupported, HookInputLimit:
		return (r.Code != HookInputLimit || r.Identity.Async || event != HookUserPromptSubmit) && !r.ExitKnown && r.StdoutBytes == 0 && r.StderrBytes == 0
	case HookSandboxUnavailable, HookIOFailed:
		return true
	default:
		return false
	}
}

func DecodeHookRunResult(b []byte) (HookRunResult, error) {
	var r HookRunResult
	if len(b) > MaxHookConfigBytes || codec.UnmarshalRecord(b, &r) != nil {
		return r, HookConfigInvalid
	}
	return r, r.Validate()
}

// NewIndependentHookIdentity 只为单独接纳的后台命令或实例观察生成身份。
func NewIndependentHookIdentity(target HookTarget, ref HookReference, activation string, ordinal int) (HookRunIdentity, error) {
	if ref.Validate() != nil || !ref.Async && !ref.Event.Observer() || activation == "" {
		return HookRunIdentity{}, HookConfigInvalid
	}
	id, err := newHookRunIdentity(target, ref.Event, HookDigest([]byte(activation+":"+ref.Key())), ordinal)
	id.Async = ref.Async
	return id, err
}
