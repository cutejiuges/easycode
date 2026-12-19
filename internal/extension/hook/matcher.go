package hook

import (
	"strings"

	"easycode/internal/domain"
)

// declarationScope 只解释声明文件中的拼写。无条件组在严格解码时已禁止 matcher 字段。
func declarationScope(event domain.HookEvent, matcher string) (domain.HookScope, error) {
	switch {
	case event.Tool():
		m, err := toolMatcher(matcher)
		if err != nil {
			return domain.HookScope{}, err
		}
		return domain.NewToolHookScope(m)
	case event.Observer():
		return domain.NewObservationHookScope(event, matcher)
	case event == domain.HookPreCompact || event == domain.HookPostCompact:
		return domain.ParseCompactionHookScope(matcher)
	case event == domain.HookSessionStart:
		return domain.ParseSessionStartHookScope(matcher)
	case event == domain.HookStop:
		return domain.NewStopHookScope(), nil
	case event == domain.HookUserPromptSubmit:
		return domain.NewUserPromptSubmitHookScope(), nil
	default:
		return domain.HookScope{}, domain.HookConfigInvalid
	}
}

// toolMatcher 拒绝重复字面，别名合并到同一个规范能力位。
func toolMatcher(text string) (domain.HookMatcher, error) {
	if text == "*" {
		return domain.HookMatchAll, nil
	}
	seen := make(map[string]bool)
	var m domain.HookMatcher
	for name := range strings.SplitSeq(text, "|") {
		if seen[name] {
			return 0, domain.HookConfigInvalid
		}
		seen[name] = true
		switch name {
		case "Edit", "apply_patch":
			m |= domain.HookMatchPatch
		case "Write":
			m |= domain.HookMatchWrite
		case "Bash", "exec_command":
			m |= domain.HookMatchExec
		default:
			return 0, domain.HookConfigInvalid
		}
	}
	return m, nil
}
