package domain

import (
	"strings"
	"unicode/utf8"
)

const MaxHookFeedbackBytes = 4 << 10

// HookFeedbackCandidate 只保存通过严格输出策略且获显式披露授权的正文。
// 它与可持久化的执行统计分离，调用预算接纳前不能进入事实源。
type HookFeedbackCandidate struct{ content string }

func NewHookFeedbackCandidate(content string) (HookFeedbackCandidate, error) {
	v := HookFeedbackCandidate{content: content}
	if strings.TrimSpace(content) == "" || len(content) > MaxHookFeedbackBytes || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return HookFeedbackCandidate{}, HookOutputInvalid
	}
	return v, nil
}
func (v HookFeedbackCandidate) Content() string { return v.content }
func (v HookFeedbackCandidate) Empty() bool     { return v.content == "" }
func (v HookFeedbackCandidate) Validate() error {
	if v.Empty() {
		return nil
	}
	_, err := NewHookFeedbackCandidate(v.content)
	return err
}

// HookPermissionDecision 只表达同步检查通过时的建议。拒绝由阻断结果表示。
type HookPermissionDecision string

const (
	HookPermissionAsk   HookPermissionDecision = "ask"
	HookPermissionAllow HookPermissionDecision = "allow"
)

func (d HookPermissionDecision) validFor(event HookEvent, status HookOutcome) bool {
	return d == "" || status == HookContinue && (event == HookPreToolUse && (d == HookPermissionAsk || d == HookPermissionAllow) ||
		event == HookPermissionRequest && d == HookPermissionAllow)
}

// HookParsedOutput 是输出策略的纯内存结果，原始双流永不进入该值。
type HookParsedOutput struct {
	Permission  HookPermissionDecision
	Status      HookOutcome
	Code        HookCode
	Feedback    HookFeedbackCandidate
	Replacement HookInputReplacement
}

func NewHookParsedOutput(event HookEvent, policy HookFeedbackPolicy, status HookOutcome, code HookCode, feedback HookFeedbackCandidate, replacement HookInputReplacement, permission HookPermissionDecision) (HookParsedOutput, error) {
	v := HookParsedOutput{permission, status, code, feedback, replacement}
	allowsFeedback := (event == HookPreToolUse || event == HookUserPromptSubmit || event.Post() || event == HookPreCompact || event == HookSessionStart) && status == HookContinue || event == HookStop && status == HookBlock && code == HookDenied
	if !permission.validFor(event, status) || !policy.ValidFor(event) || !status.ValidCode(code) || feedback.Validate() != nil ||
		(event.Observer() || event.Post() || event == HookPostCompact || event == HookSessionStart) && status == HookBlock || !feedback.Empty() && (policy != HookFeedbackModel || !allowsFeedback) {
		return HookParsedOutput{}, HookConfigInvalid
	}
	if replacement.Validate() != nil || !replacement.Empty() && (event != HookPreToolUse || status != HookContinue || code != HookOK) {
		return HookParsedOutput{}, HookConfigInvalid
	}
	return v, nil
}

// HookExecution 将无正文统计与待接纳反馈保持为两个明确字段。
type HookExecution struct {
	Result      HookRunResult
	Feedback    HookFeedbackCandidate
	Replacement HookInputReplacement
}

func NewHookExecution(result HookRunResult, policy HookFeedbackPolicy, feedback HookFeedbackCandidate, replacement HookInputReplacement) (HookExecution, error) {
	v := HookExecution{result, feedback, replacement}
	if !policy.ValidMode(result.Identity.Event, result.Identity.Async) || result.Identity.Async && !replacement.Empty() || result.Validate() != nil || !feedback.Empty() && result.Identity.Event == HookStop && (!result.ExitKnown || result.ExitCode != 0 || !result.CleanupConfirmed || result.Cancelled || result.TimedOut || result.Origin != "execution") {
		return HookExecution{}, HookConfigInvalid
	}
	if !replacement.Empty() && (result.Origin != "execution" || !result.ExitKnown || result.ExitCode != 0 || !result.CleanupConfirmed || result.Cancelled || result.TimedOut) {
		return HookExecution{}, HookConfigInvalid
	}
	_, err := NewHookParsedOutput(result.Identity.Event, policy, result.Status, result.Code, feedback, replacement, result.Permission)
	return v, err
}
