package domain

// HookEvent 区分对话提交、工具、回合完成、压缩和会话上下文的检查事件。
type HookEvent string

const (
	HookStop               HookEvent = "Stop"
	HookPreToolUse         HookEvent = "PreToolUse"
	HookPostToolUse        HookEvent = "PostToolUse"
	HookPostToolUseFailure HookEvent = "PostToolUseFailure"
	HookPreCompact         HookEvent = "PreCompact"
	HookPostCompact        HookEvent = "PostCompact"
	HookSessionStart       HookEvent = "SessionStart"
	HookUserPromptSubmit   HookEvent = "UserPromptSubmit"
	HookPermissionRequest  HookEvent = "PermissionRequest"
	HookNotification       HookEvent = "Notification"
	HookSessionEnd         HookEvent = "SessionEnd"
	HookStopFailure        HookEvent = "StopFailure"
	HookInterrupt          HookEvent = "Interrupt"
	HookPreModelRequest    HookEvent = "PreModelRequest"
	HookPostModelRequest   HookEvent = "PostModelRequest"
)

func (e HookEvent) Valid() bool { return e.targetKind() != "" }

func (e HookEvent) targetKind() HookTargetKind {
	switch e {
	case HookPreToolUse, HookPostToolUse, HookPostToolUseFailure, HookPermissionRequest:
		return HookTargetToolCall
	case HookNotification, HookSessionEnd, HookStopFailure, HookInterrupt, HookPreModelRequest, HookPostModelRequest:
		return HookTargetObservation
	case HookStop:
		return HookTargetTurnStop
	case HookPreCompact, HookPostCompact:
		return HookTargetCompaction
	case HookSessionStart:
		return HookTargetSessionStart
	case HookUserPromptSubmit:
		return HookTargetUserPromptSubmit
	default:
		return ""
	}
}

// Post 表示具有独立反馈而不能阻断原结果的工具后置事件。
func (e HookEvent) Post() bool { return e == HookPostToolUse || e == HookPostToolUseFailure }

// HookFeedbackPolicy 是独立于命令信任的显式模型披露选择。
type HookFeedbackPolicy string

const (
	HookFeedbackNone  HookFeedbackPolicy = "none"
	HookFeedbackModel HookFeedbackPolicy = "model"
)

func (p HookFeedbackPolicy) Valid() bool { return p == HookFeedbackNone || p == HookFeedbackModel }

func (p HookFeedbackPolicy) ValidFor(e HookEvent) bool {
	return p.ValidMode(e, false)
}

// HookEvents 返回规范配置、审查与运行共用的固定顺序。
func HookEvents() []HookEvent {
	return []HookEvent{HookPreToolUse, HookPostToolUse, HookPostToolUseFailure, HookStop, HookPreCompact, HookPostCompact, HookSessionStart, HookUserPromptSubmit, HookPermissionRequest, HookSessionEnd, HookNotification, HookStopFailure, HookInterrupt, HookPreModelRequest, HookPostModelRequest}
}
func (e HookEvent) Observer() bool { return e.targetKind() == HookTargetObservation }
func (e HookEvent) Tool() bool     { return e.targetKind() == HookTargetToolCall }

// ValidMode 仅允许具有对应交付路径的声明披露正文。
func (p HookFeedbackPolicy) ValidMode(e HookEvent, async bool) bool {
	if !e.Valid() || !p.Valid() || async && e == HookSessionEnd {
		return false
	}
	if p == HookFeedbackNone {
		return true
	}
	switch e {
	case HookPreToolUse, HookPostToolUse, HookPostToolUseFailure, HookUserPromptSubmit, HookSessionStart:
		return true
	case HookPreCompact, HookStop:
		return !async
	default:
		return false
	}
}

// ParseHookScope 根据真实事件选择封闭的匹配语法。
func ParseHookScope(e HookEvent, matcher string) (HookScope, error) {
	switch e.targetKind() {
	case HookTargetToolCall:
		m, err := ParseHookMatcher(matcher)
		if err != nil {
			return HookScope{}, err
		}
		return NewToolHookScope(m)
	case HookTargetCompaction:
		return ParseCompactionHookScope(matcher)
	case HookTargetSessionStart:
		return ParseSessionStartHookScope(matcher)
	case HookTargetTurnStop, HookTargetUserPromptSubmit:
		if matcher == "" {
			return HookScope{kind: e.targetKind()}, nil
		}
	case HookTargetObservation:
		v := HookScope{kind: HookTargetObservation, observer: e, filter: matcher}
		return v, v.Validate()
	}
	return HookScope{}, HookConfigInvalid
}

func (e HookEvent) validFilter(v string) bool {
	switch e {
	case HookNotification:
		return v == "permission_prompt" || v == "question_prompt" || v == "idle_prompt"
	case HookSessionEnd:
		return v == "exit" || v == "shutdown" || v == "resume" || v == "branch" || v == "clear"
	case HookStopFailure:
		return v == "provider_error" || v == "stream_error"
	case HookInterrupt:
		return v == "interrupt" || v == "stop_turn"
	case HookPreModelRequest, HookPostModelRequest:
		return v == "sampling" || v == "compaction"
	}
	return false
}

// PostHookRoute 仅表达由原工具事实决定的后置选择，不表示工具是否产生副作用。
type PostHookRoute string

const (
	PostHookRouteSuccess PostHookRoute = "success"
	PostHookRouteFailure PostHookRoute = "failure"
	PostHookRouteNone    PostHookRoute = "none"
)

func (r PostHookRoute) Valid() bool {
	return r == PostHookRouteSuccess || r == PostHookRouteFailure || r == PostHookRouteNone
}

// Event 仅对选中事件返回 true；none 不伪造事件。
func (r PostHookRoute) Event() (HookEvent, bool) {
	switch r {
	case PostHookRouteSuccess:
		return HookPostToolUse, true
	case PostHookRouteFailure:
		return HookPostToolUseFailure, true
	default:
		return "", false
	}
}
