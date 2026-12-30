package context

import (
	"errors"

	"easycode/internal/domain"
)

func (p ProviderProfile) AgentRole() domain.AgentRole { return p.role }

// ForAgent 冻结推理策略，仅允许缩小输出上限。
func (p ProviderProfile) ForAgent(role domain.AgentRole, b Budget) (ProviderProfile, error) {
	if !role.Valid() || p.role != "" || p.workMode != domain.WorkModeDefault {
		return ProviderProfile{}, errors.New("invalid agent parent")
	}
	s := p.InferenceSettings()
	n := uint64(domain.MaxAgentOutputTokens)
	if output := s.MaxOutputTokens(); output != 0 {
		n = min(n, output)
	}
	if b.Enabled() {
		n = min(n, b.ReservedOutput())
	}
	if n == 0 {
		return ProviderProfile{}, errors.New("subagent output budget required")
	}
	s, err := s.WithOutputLimit(n)
	if err != nil || b.ValidateInference(s) != nil {
		return ProviderProfile{}, errors.New("unsupported subagent inference settings")
	}
	p.role = role
	return p.WithInferenceSettings(s)
}
