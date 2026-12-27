package tool

import "easycode/internal/domain"

// inputHint 只包含固定文字，不能承载上游解析器或工具参数。
type inputHint string

const (
	hintSize      inputHint = "Input exceeds the byte limit."
	hintObject    inputHint = "Use the declared fields and types without null, duplicates or extra fields."
	hintWrite     inputHint = "Use a canonical workspace-relative file path without traversal or control characters."
	hintContent   inputHint = "Use UTF-8 file content without NUL characters."
	hintResource  inputHint = "Use a nonempty relative path for the skill resource."
	hintPatch     inputHint = "Use one complete Add File or Update File patch with LF line endings."
	hintEnd       inputHint = "Finish the patch with a separate *** End Patch line."
	hintAdd       inputHint = "Start every added line with + and include at least one line."
	hintHunk      inputHint = "Use a bare @@ header and prefix each update line with a space, + or -."
	hintDirectory inputHint = "Use . for the root or a relative directory such as src."
	hintGlob      inputHint = "Use a workspace-relative glob with valid pattern segments."
)

func (h inputHint) Error() string { return string(h) }

type inputFailure string

func (e inputFailure) Error() string { return string(e) }

// InputSummary 只对已声明且形态匹配的完整输入提供安全指引。
func InputSummary(err error) (string, bool) { s, ok := err.(inputFailure); return string(s), ok }

func safeInputError(f Facade, err error) error {
	if summary, ok := ExecInputSummary(f.family, err); ok {
		return inputFailure(summary)
	}
	hint, ok := err.(inputHint)
	if !ok {
		switch f.capability {
		case CapabilityTaskProgress:
			hint = "Use plan items with step and status, unique labels and at most one in_progress step."
			if f.family == domain.ProviderAnthropic {
				hint = "Use todos with content, activeForm and status, unique labels and at most one in_progress item."
			}
		case CapabilityQuestion:
			hint = "Provide 1-4 distinct questions with unique IDs and 2-4 distinct options each."
		case CapabilitySkill:
			hint = "Use a valid skill reference and either args or resource, or omit both."
		case CapabilityReadArtifact:
			hint = "Use a returned artifact ID, a nonnegative byte offset and a limit of 1-65536."
		default:
			hint = hintObject
		}
	}
	return inputFailure("Invalid " + f.name + " input. " + string(hint))
}
