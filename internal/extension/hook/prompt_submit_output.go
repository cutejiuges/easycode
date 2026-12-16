package hook

import (
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// parseUserPromptSubmitOutput 区分本地拦截与严格授权的上下文输出。
func parseUserPromptSubmitOutput(policy domain.HookFeedbackPolicy, exit int, stdout []byte) domain.HookParsedOutput {
	result, terminal := classifyHookExit(exit, stdout, true)
	if terminal || !utf8.Valid(stdout) {
		return result
	}
	stdout, members, err := hookOutputObject(stdout)
	if err != nil {
		return result
	}
	if len(members) == 0 {
		return domain.HookParsedOutput{Status: domain.HookContinue, Code: domain.HookOK}
	}
	if _, ok := members["hookSpecificOutput"]; ok {
		return parseContextOutput(domain.HookUserPromptSubmit, policy, exit, stdout)
	}
	var output struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason,omitempty"`
	}
	if codec.DecodeObject(stdout, &output, "decision") != nil || output.Decision != "block" {
		return result
	}
	return domain.HookParsedOutput{Status: domain.HookBlock, Code: domain.HookDenied}
}
