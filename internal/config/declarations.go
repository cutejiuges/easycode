package config

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/secret"
)

// targetDraft 把单目标和命名项的结构检查同独立约束分开，避免成员顺序左右首错。
type targetDraft struct {
	cfg                                                Config
	reference                                          string
	secretDeclared, hasReference, emptyInferenceOption bool
	window, reservedOutput, safetyMargin, output       optionalUint64
	thinking                                           *thinkingFields
	anthropic, cacheKey, transport                     string
	transportSet                                       bool
}

func decodeFile(content []byte, explicit bool, stage *CheckStage) (fileConfig, error) {
	members, err := codec.ObjectMembers(content)
	if err != nil {
		return fileConfig{}, invalidFileError()
	}
	raw, named := members["profiles"]
	if !named {
		draft, err := decodeTarget(members, false)
		if err != nil {
			return fileConfig{}, err
		}
		*stage = CheckConstraints
		if err := draft.validate(); err != nil {
			return fileConfig{}, err
		}
		return fileConfig{single: draft.cfg, secretDeclared: draft.secretDeclared}, nil
	}
	for key := range members {
		if key != "profiles" && key != "default_profile" {
			return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "named profiles cannot be mixed with other configuration fields")
		}
	}
	def, hasDefault := members["default_profile"]
	var defaultName string
	if hasDefault {
		defaultName, err = decodeStringField(def)
		if err != nil {
			return fileConfig{}, err
		}
	}
	items, err := codec.ObjectMembers(raw)
	if err != nil || len(items) == 0 || len(items) > 64 {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "profiles must declare between 1 and 64 named targets")
	}
	names := slices.Sorted(maps.Keys(items))
	drafts := make([]targetDraft, len(names))
	for i, name := range names {
		fields, err := codec.ObjectMembers(items[name])
		if err != nil {
			return fileConfig{}, invalidFileError()
		}
		drafts[i], err = decodeTarget(fields, true)
		if err != nil {
			return fileConfig{}, err
		}
	}
	*stage = CheckConstraints
	if hasDefault && items[defaultName] == nil {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "default_profile must select an existing profile")
	}
	catalog := Profiles{items: make([]*profile, len(names))}
	for i, name := range names {
		draft := &drafts[i]
		if !ValidProfileName(name) {
			return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "profile name is invalid or reserved")
		}
		if draft.hasReference && !validKeyReference(draft.reference) {
			return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "api_key_env must name a dedicated EASYCODE_KEY_ variable")
		}
		if err := draft.validate(); err != nil {
			return fileConfig{}, err
		}
		draft.cfg.ProfileName = name
		draft.cfg.Explicit = explicit
		catalog.items[i] = &profile{cfg: draft.cfg, reference: draft.reference, transportSet: draft.transportSet}
		if name == defaultName {
			catalog.fileDefault = catalog.items[i]
		}
	}
	return fileConfig{profiles: catalog}, nil
}

func decodeTarget(members map[string]json.RawMessage, named bool) (targetDraft, error) {
	d := targetDraft{anthropic: string(domain.AnthropicCacheDisabled), cacheKey: string(domain.OpenAICacheOmit), transport: string(domain.OpenAIHTTPSSE)}
	decoded := &d.cfg
	if named {
		if members["provider"] == nil || members["base_url"] == nil || members["model"] == nil || (members["api_key"] == nil) == (members["api_key_env"] == nil) {
			return d, fault.New(fault.CodeInvalidConfiguration, "each profile must declare provider, base_url, model and exactly one of api_key and api_key_env")
		}
	}
	for key, rawValue := range members {
		var err error
		switch key {
		case "anthropic_thinking":
			d.thinking, err = decodeThinking(rawValue)
		case "anthropic_effort", "openai_reasoning_effort", "openai_reasoning_summary":
			var value string
			value, err = decodeStringField(rawValue)
			d.emptyInferenceOption = d.emptyInferenceOption || value == ""
			switch key {
			case "anthropic_effort":
				decoded.inference.anthropicEffort = domain.AnthropicEffort(value)
			case "openai_reasoning_effort":
				decoded.inference.openaiEffort = domain.OpenAIEffort(value)
			case "openai_reasoning_summary":
				decoded.inference.summary = domain.ReasoningSummary(value)
			}
		case "max_output_tokens":
			d.output, err = decodeUint64Field(rawValue)
		case "anthropic_prompt_cache":
			d.anthropic, err = decodeStringField(rawValue)
		case "openai_prompt_cache_key":
			d.cacheKey, err = decodeStringField(rawValue)
		case "openai_transport":
			d.transportSet = true
			d.transport, err = decodeStringField(rawValue)
		case "provider":
			var value string
			value, err = decodeStringField(rawValue)
			decoded.Provider.Family = domain.ProviderFamily(strings.ToLower(strings.TrimSpace(value)))
		case "base_url":
			var value string
			value, err = decodeStringField(rawValue)
			decoded.Provider.BaseURL = strings.TrimSpace(value)
		case "api_key":
			var value string
			value, err = decodeStringField(rawValue)
			d.secretDeclared = value != ""
			decoded.Provider.APIKey = secret.New(strings.TrimSpace(value))
		case "api_key_env":
			if !named {
				return d, invalidFileError()
			}
			d.hasReference = true
			d.reference, err = decodeStringField(rawValue)
		case "model":
			var value string
			value, err = decodeStringField(rawValue)
			decoded.Provider.Model = strings.TrimSpace(value)
		case "context_window_tokens":
			d.window, err = decodeUint64Field(rawValue)
		case "reserved_output_tokens":
			d.reservedOutput, err = decodeUint64Field(rawValue)
		case "context_safety_margin_tokens":
			d.safetyMargin, err = decodeUint64Field(rawValue)
		case "auto_compact":
			decoded.autoCompact, err = decodeAutoCompact(rawValue)
		case "compaction_output_tokens":
			decoded.compactionOutput, err = decodeUint64Field(rawValue)
		default:
			return d, fault.New(fault.CodeInvalidConfiguration, "configuration file contains an unknown field")
		}
		if err != nil {
			return d, err
		}
	}
	if len(members) == 0 {
		return d, fault.New(fault.CodeInvalidConfiguration, "configuration file must not be empty")
	}

	return d, nil
}

func (d *targetDraft) validate() error {
	decoded := &d.cfg
	var err error
	if d.thinking != nil {
		decoded.inference.thinking, err = d.thinking.settings()
		if err != nil {
			return err
		}
	}
	if d.emptyInferenceOption {
		return invalidInference()
	}
	if d.output.present && (d.output.value == 0 || d.output.value > domain.MaxInferenceOutputTokens) {
		return fault.New(fault.CodeInvalidConfiguration, "inference max_output_tokens must be between 1 and 65536")
	}
	decoded.inference.output = d.output.value
	decoded.cachePolicy, err = domain.NewCachePolicy(domain.AnthropicCacheMode(d.anthropic), domain.OpenAICacheKeyMode(d.cacheKey), domain.OpenAITransportMode(d.transport))
	if err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "cache policy is invalid")
	}
	budget, err := decodeContextBudget(d.window, d.reservedOutput, d.safetyMargin)
	if err != nil {
		return err
	}
	decoded.ContextBudget = budget
	if decoded.autoCompact.present && decoded.autoCompact.value && !budget.Enabled() {
		return fault.New(fault.CodeInvalidConfiguration, "auto compact requires a context window")
	}
	return validateCompactionOutput(decoded.compactionOutput, budget)
}
