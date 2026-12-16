package hook

import (
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// ParseCommand 按冻结执行模式选择策略，脚本无法自行切换模式。
func ParseCommand(id domain.HookRunIdentity, policy domain.HookFeedbackPolicy, exit int, stdout []byte, context domain.HookRewriteContext) domain.HookParsedOutput {
	if !id.Async {
		return ParseExecution(id.Event, policy, exit, stdout, context)
	}
	if !policy.ValidMode(id.Event, true) {
		return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookConfigInvalid}
	}
	// 异步审批只接受空结果。复用严格的上下文解析，none 下控制字段和正文都只产生安全诊断。
	if policy == domain.HookFeedbackModel || id.Event == domain.HookPermissionRequest {
		return parseContextOutput(id.Event, policy, exit, stdout)
	}
	return parseObservation(exit, stdout)
}

func parseObservation(exit int, stdout []byte) domain.HookParsedOutput {
	if r, done := classifyHookExit(exit, stdout, false); done {
		return r
	}
	return domain.HookParsedOutput{Status: domain.HookContinue, Code: domain.HookOK}
}

// ParseExecution 按事件解析封闭输出；只有显式 model 策略可以返回正文候选。
func ParseExecution(event domain.HookEvent, policy domain.HookFeedbackPolicy, exit int, stdout []byte, context domain.HookRewriteContext) domain.HookParsedOutput {
	result := domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookOutputInvalid}
	if !policy.ValidFor(event) {
		result.Code = domain.HookConfigInvalid
		return result
	}
	if event != domain.HookPreToolUse && !context.Empty() {
		return result
	}
	if event == domain.HookStop {
		return parseStopOutput(policy, exit, stdout)
	}
	if event == domain.HookPreCompact {
		return parsePreCompactOutput(policy, exit, stdout)
	}
	if event == domain.HookPreToolUse || event == domain.HookPermissionRequest {
		return parseToolDecision(event, policy, exit, stdout, context)
	}
	if event == domain.HookUserPromptSubmit {
		return parseUserPromptSubmitOutput(policy, exit, stdout)
	}
	if event == domain.HookPostCompact || event.Observer() {
		return parseObservation(exit, stdout)
	}
	if event.Post() || event == domain.HookSessionStart {
		return parseContextOutput(event, policy, exit, stdout)
	}
	return result
}

func parseContextOutput(event domain.HookEvent, policy domain.HookFeedbackPolicy, exit int, stdout []byte) domain.HookParsedOutput {
	result, terminal := classifyHookExit(exit, stdout, false)
	if terminal {
		return result
	}
	if !utf8.Valid(stdout) {
		return result
	}
	stdout, members, err := hookOutputObject(stdout)
	if err != nil {
		return result
	}
	if len(members) == 0 {
		return domain.HookParsedOutput{Status: domain.HookContinue, Code: domain.HookOK}
	}
	var out struct {
		Specific struct {
			Event   domain.HookEvent `json:"hookEventName"`
			Content string           `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if codec.UnmarshalRecord(stdout, &out) != nil || out.Specific.Event != event || strings.TrimSpace(out.Specific.Content) == "" {
		return result
	}
	feedback, err := domain.NewHookFeedbackCandidate(out.Specific.Content)
	if err != nil {
		return result
	}
	if policy != domain.HookFeedbackModel {
		result.Code = domain.HookFeedbackNotAllowed
		return result
	}
	result.Status, result.Code, result.Feedback = domain.HookContinue, domain.HookOK, feedback
	return result
}
