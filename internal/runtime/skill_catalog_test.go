package runtime

import (
	"context"
	"easycode/internal/domain"
	"easycode/internal/tool"
)

type catalogSkillExecutor struct {
	observe func([]domain.SkillAttachment)
}

func (e catalogSkillExecutor) Execute(_ context.Context, v tool.SkillInvocation, skills []domain.SkillAttachment) tool.InvocationResult {
	if e.observe != nil {
		e.observe(skills)
	}
	p, _ := tool.NewModelPreview("Skill failed: not_found")
	result, _ := tool.NewSkillInvocationResult(v, tool.ResultError, "not_found", p, domain.SkillAttachment{})
	return result
}
