package config

import (
	"encoding/json"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
)

// inferenceFields 在环境覆盖前保留用户选择，不预先绑定 family。
type inferenceFields struct {
	thinking        domain.ThinkingSettings
	anthropicEffort domain.AnthropicEffort
	openaiEffort    domain.OpenAIEffort
	summary         domain.ReasoningSummary
	output          uint64
}

type thinkingFields struct {
	mode, display string
	hasDisplay    bool
	budget        optionalUint64
}

func decodeThinking(raw json.RawMessage) (*thinkingFields, error) {
	members, err := codec.ObjectMembers(raw)
	if err != nil {
		return nil, invalidInference()
	}
	if _, present := members["type"]; !present {
		return nil, invalidInference()
	}
	var f thinkingFields
	for key, value := range members {
		switch key {
		case "type":
			f.mode, err = decodeStringField(value)
		case "display":
			f.hasDisplay = true
			f.display, err = decodeStringField(value)
		case "budget_tokens":
			f.budget, err = decodeUint64Field(value)
		default:
			return nil, invalidInference()
		}
		if err != nil {
			return nil, invalidInference()
		}
	}
	return &f, nil
}

func (f thinkingFields) settings() (domain.ThinkingSettings, error) {
	// 显式提供的空值与省略不同。数值范围和选项组合交给领域构造器。
	thinking, err := domain.NewThinkingSettings(domain.ThinkingMode(f.mode), f.budget.value, domain.ThinkingDisplay(f.display))
	if err != nil || f.mode == "" || f.hasDisplay && f.display == "" || f.budget.present && f.mode != "enabled" {
		return domain.ThinkingSettings{}, fault.New(fault.CodeInvalidConfiguration,
			"inference settings are invalid. Check anthropic_thinking type, display and budget_tokens for enabled thinking.")
	}
	return thinking, nil
}

func invalidInference() error {
	return fault.New(fault.CodeInvalidConfiguration, "inference configuration is invalid")
}

// InferenceSettings 在最终 family 确定后解析冻结策略，调用不读取文件或环境。
func (config Config) InferenceSettings() (domain.InferenceSettings, error) {
	f := config.inference
	var settings domain.InferenceSettings
	var err error
	switch config.Provider.Family {
	case domain.ProviderAnthropic:
		if f.openaiEffort != "" || f.summary != "" {
			return settings, fault.New(fault.CodeInvalidConfiguration, "inference settings do not match provider")
		}
		settings, err = domain.NewAnthropicInference(f.thinking, f.anthropicEffort, f.output)
	case domain.ProviderOpenAI:
		if f.thinking.Mode() != domain.ThinkingOmit || f.anthropicEffort != "" {
			return settings, fault.New(fault.CodeInvalidConfiguration, "inference settings do not match provider")
		}
		settings, err = domain.NewOpenAIInference(f.openaiEffort, f.summary, f.output)
	default:
		return settings, fault.New(fault.CodeInvalidConfiguration, "inference settings do not match provider")
	}
	if err != nil {
		return domain.InferenceSettings{}, invalidInference()
	}
	if config.ContextBudget.ValidateInference(settings) != nil {
		return domain.InferenceSettings{}, fault.New(fault.CodeInvalidConfiguration, "inference output does not fit the context budget. Check max_output_tokens and reserved_output_tokens.")
	}
	return settings, nil
}
