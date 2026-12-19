package tool

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ValidateFrozenResult 检查进入 Session/Provider 的最终事实，禁止候选材料夹带模型不可见正文。
func ValidateFrozenResult(result InvocationResult) error {
	if err := result.Validate(); err != nil {
		return err
	}
	switch result.capability {
	case CapabilityGlob:
		return result.globMetadata.ValidateVisible(result.preview)
	case CapabilityGrep:
		return result.grepMetadata.ValidateVisible(result.preview)
	default:
		return nil
	}
}

// ValidateSearchSaving 验证搜索保存来源，不能据此授予读取权限。
func ValidateSearchSaving(id InvocationID, saving ArtifactSaving) error {
	if err := saving.Validate(); err != nil {
		return err
	}
	if d, ok := saving.Descriptor(); ok && (d.Stream() != ArtifactSearchResult || d.InvocationID() != id) {
		return errors.New("search artifact mismatch")
	}
	return nil
}

// ValidateVisible 核对冻结路径均已呈现在模型正文中。
func (m GlobResultMetadata) ValidateVisible(preview ModelPreview) error {
	return validateVisibleLines(preview, m.matches)
}

// ValidateVisible 按实际模式渲染冻结匹配，禁止持久化不可见内容。
func (m GrepResultMetadata) ValidateVisible(preview ModelPreview) error {
	lines := make([]string, len(m.matches))
	for i, match := range m.matches {
		lines[i] = RenderGrepMatch(m.mode, match)
	}
	return validateVisibleLines(preview, lines)
}

func validateVisibleLines(preview ModelPreview, lines []string) error {
	if len(lines) > 1000 {
		return errors.New("too many frozen search matches")
	}
	// 逐项消费有序的完整行，不能把目录后缀或前一项已匹配的行当作另一条匹配。
	remaining := preview.text
	for _, line := range lines {
		if utf8.RuneCountInString(line) > MaxSearchLineCodePoints {
			return errors.New("frozen search match exceeds line limit")
		}
		row := line + "\n"
		if rest, ok := strings.CutPrefix(remaining, row); ok {
			remaining = rest
			continue
		}
		_, rest, ok := strings.Cut(remaining, "\n"+row)
		if !ok {
			return errors.New("frozen search metadata contains hidden text")
		}
		remaining = rest
	}
	return nil
}
