package hook

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/domain"
)

// parseToolDecision 验证整个输出后才交付任一候选。拒绝理由仅用于校验，不传出。
func parseToolDecision(event domain.HookEvent, policy domain.HookFeedbackPolicy, exit int, stdout []byte, context domain.HookRewriteContext) domain.HookParsedOutput {
	invalid, terminal := classifyHookExit(exit, stdout, true)
	if terminal || !utf8.Valid(stdout) {
		return invalid
	}
	data, m, err := hookOutputObject(stdout)
	if err != nil {
		return invalid
	}
	result := domain.HookParsedOutput{Status: domain.HookContinue, Code: domain.HookOK}
	if len(m) == 0 {
		return result
	}
	denied := domain.HookParsedOutput{Status: domain.HookBlock, Code: domain.HookDenied}
	if event == domain.HookPermissionRequest {
		var out struct {
			Specific struct {
				Event    domain.HookEvent `json:"hookEventName"`
				Decision struct {
					Behavior string `json:"behavior"`
				} `json:"decision"`
			} `json:"hookSpecificOutput"`
		}
		if codec.UnmarshalRecord(data, &out) != nil || out.Specific.Event != event {
			return invalid
		}
		switch out.Specific.Decision.Behavior {
		case "deny":
			return denied
		case "allow":
			result.Permission = domain.HookPermissionAllow
			return result
		default:
			return invalid
		}
	}
	var out struct {
		Specific struct {
			Event    domain.HookEvent               `json:"hookEventName"`
			Decision *domain.HookPermissionDecision `json:"permissionDecision,omitempty"`
			Reason   *string                        `json:"permissionDecisionReason,omitempty"`
			Updated  json.RawMessage                `json:"updatedInput,omitempty"`
			Context  *string                        `json:"additionalContext,omitempty"`
		} `json:"hookSpecificOutput"`
	}
	if codec.UnmarshalRecord(data, &out) != nil || out.Specific.Event != event {
		return invalid
	}
	v := out.Specific
	if v.Decision != nil {
		switch *v.Decision {
		case "deny":
			if v.Reason == nil || strings.TrimSpace(*v.Reason) == "" || len(*v.Reason) > domain.MaxHookFeedbackBytes || v.Updated != nil || v.Context != nil {
				return invalid
			}
			return denied
		case domain.HookPermissionAllow, domain.HookPermissionAsk:
			result.Permission = *v.Decision
		default:
			return invalid
		}
	}
	if v.Reason != nil || v.Decision == nil && v.Updated == nil && v.Context == nil {
		return invalid
	}
	if v.Updated != nil {
		result.Replacement, err = domain.DecodeHookReplacement(context, v.Updated)
		if err != nil {
			return invalid
		}
	}
	if v.Context != nil {
		result.Feedback, err = domain.NewHookFeedbackCandidate(*v.Context)
		if err != nil {
			return invalid
		}
		if policy != domain.HookFeedbackModel {
			invalid.Code = domain.HookFeedbackNotAllowed
			return invalid
		}
	}
	return result
}

// classifyHookExit 先按 stdout 上限和进程退出码分类，保持各事件的阻断约定。
func classifyHookExit(exit int, stdout []byte, blockOnExitTwo bool) (domain.HookParsedOutput, bool) {
	switch {
	case len(stdout) > domain.MaxHookOutputBytes:
		return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookOutputLimit}, true
	case exit == 2 && blockOnExitTwo:
		return domain.HookParsedOutput{Status: domain.HookBlock, Code: domain.HookDenied}, true
	case exit != 0:
		return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookExitFailed}, true
	default:
		return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookOutputInvalid}, false
	}
}

func hookOutputObject(stdout []byte) ([]byte, map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return trimmed, nil, nil
	}
	members, err := codec.ObjectMembers(trimmed)
	return trimmed, members, err
}
