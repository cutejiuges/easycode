// Package config 负责读取、校验和合并应用配置。
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/secret"
)

const (
	// DefaultPathDisplay 是 CLI 和文档展示的默认配置路径。
	DefaultPathDisplay = "~/.config/easycode/config.json"
	maxConfigBytes     = 1 << 20
)

// Provider 描述当前选择的模型服务配置。
type Provider struct {
	Family  domain.ProviderFamily
	BaseURL string
	APIKey  secret.Value
	Model   string
}

// Config 是应用运行所需的顶层配置。
type Config struct {
	Provider         Provider
	ContextBudget    contextplan.Budget
	compactionOutput optionalUint64
	autoCompact      optionalBool
	cachePolicy      domain.CachePolicy
	inference        inferenceFields
}

type fileConfig struct {
	provider         string
	baseURL          string
	apiKey           string
	model            string
	budget           contextplan.Budget
	compactionOutput optionalUint64
	autoCompact      optionalBool
	cachePolicy      domain.CachePolicy
	inference        inferenceFields
}

type optionalUint64 struct {
	value   uint64
	present bool
}

type configFileOpener interface {
	Open(string) (*os.File, error)
}

type platformConfigFileOpener struct{}

func (platformConfigFileOpener) Open(path string) (*os.File, error) {
	return openConfigFileNoFollow(path)
}

// Load 从默认或显式 JSON 文件读取配置，再使用非空环境变量逐字段覆盖。
func Load(path string) (Config, error) {
	loaded, _, err := loadConfig(path, platformConfigFileOpener{}, os.Getenv)
	return loaded, err
}

// LoadProvider 在一次完整启动校验中同时取得有效目标和无凭据的检查结论。
func LoadProvider(path string) (Provider, Inspection, error) {
	loaded, report, err := loadConfig(path, platformConfigFileOpener{}, os.Getenv)
	return loaded.Provider, report, err
}

func loadConfig(path string, opener configFileOpener, getenv func(string) string) (Config, Inspection, error) {
	resolved, explicit, err := resolvePath(path)
	report := Inspection{Explicit: explicit, Stage: CheckFile}
	if err != nil {
		return Config{}, report, err
	}
	values, found, err := loadFileWithOpener(resolved, explicit, opener, &report.Stage)
	if err != nil {
		return Config{}, report, err
	}
	report.FileLoaded = found
	loaded := mergeEnvironment(values.toConfig(), getenv, &report)
	if err := loaded.resolveProvider(&report); err != nil {
		return Config{}, report, err
	}
	return loaded, report, nil
}

// LoadFromEnv 从环境变量读取最小 provider 配置。
func LoadFromEnv() Config {
	return mergeEnvironment(Config{}, os.Getenv, &Inspection{})
}

// DefaultPath 返回当前用户 home 下的默认配置路径。
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", fault.New(fault.CodeInvalidConfiguration, "user home directory is unavailable")
	}
	return filepath.Join(home, ".config", "easycode", "config.json"), nil
}

func resolvePath(path string) (string, bool, error) {
	if path == "" {
		resolved, err := DefaultPath()
		return resolved, false, err
	}
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", true, fault.New(fault.CodeInvalidConfiguration, "configuration file path is required")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", true, fault.New(fault.CodeInvalidConfiguration, "user home directory is unavailable")
		}
		if trimmed == "~" {
			return filepath.Clean(home), true, nil
		}
		trimmed = filepath.Join(home, trimmed[2:])
	} else if strings.HasPrefix(trimmed, "~") {
		return "", true, fault.New(fault.CodeInvalidConfiguration, "configuration file path has an unsupported home expansion")
	}
	return filepath.Clean(trimmed), true, nil
}

func loadFileWithOpener(path string, explicit bool, opener configFileOpener, stage *CheckStage) (fileConfig, bool, error) {
	if opener == nil {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file opener is unavailable")
	}
	file, err := opener.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit {
			return fileConfig{}, false, nil
		}
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file is unavailable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file is unreadable")
	}
	if !info.Mode().IsRegular() {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file must be a regular file")
	}
	if info.Size() > maxConfigBytes {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file is too large")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file is unreadable")
	}
	if len(content) > maxConfigBytes {
		return fileConfig{}, false, fault.New(fault.CodeInvalidConfiguration, "configuration file is too large")
	}
	*stage = CheckStructure
	decoded, err := decodeFile(content, stage)
	if err != nil {
		return fileConfig{}, false, err
	}
	*stage = CheckPermissions
	if decoded.apiKey != "" && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fileConfig{}, false, fault.New(
			fault.CodeInvalidConfiguration,
			"configuration file permissions must be user-private; run chmod 600",
		)
	}
	return decoded, true, nil
}

func decodeFile(content []byte, stage *CheckStage) (fileConfig, error) {
	members, err := codec.ObjectMembers(content)
	if err != nil {
		return fileConfig{}, invalidFileError()
	}
	decoded := fileConfig{}
	var window, reservedOutput, safetyMargin, output optionalUint64
	var thinking *thinkingFields
	var emptyInferenceOption bool
	anthropic, cacheKey, transport := string(domain.AnthropicCacheDisabled), string(domain.OpenAICacheOmit), string(domain.OpenAIHTTPSSE)
	for key, rawValue := range members {
		switch key {
		case "anthropic_thinking":
			thinking, err = decodeThinking(rawValue)
		case "anthropic_effort", "openai_reasoning_effort", "openai_reasoning_summary":
			var value string
			value, err = decodeStringField(rawValue)
			emptyInferenceOption = emptyInferenceOption || value == ""
			switch key {
			case "anthropic_effort":
				decoded.inference.anthropicEffort = domain.AnthropicEffort(value)
			case "openai_reasoning_effort":
				decoded.inference.openaiEffort = domain.OpenAIEffort(value)
			case "openai_reasoning_summary":
				decoded.inference.summary = domain.ReasoningSummary(value)
			}
		case "max_output_tokens":
			output, err = decodeUint64Field(rawValue)
		case "anthropic_prompt_cache":
			anthropic, err = decodeStringField(rawValue)
		case "openai_prompt_cache_key":
			cacheKey, err = decodeStringField(rawValue)
		case "openai_transport":
			transport, err = decodeStringField(rawValue)
		case "provider":
			decoded.provider, err = decodeStringField(rawValue)
		case "base_url":
			decoded.baseURL, err = decodeStringField(rawValue)
		case "api_key":
			decoded.apiKey, err = decodeStringField(rawValue)
		case "model":
			decoded.model, err = decodeStringField(rawValue)
		case "context_window_tokens":
			window, err = decodeUint64Field(rawValue)
		case "reserved_output_tokens":
			reservedOutput, err = decodeUint64Field(rawValue)
		case "context_safety_margin_tokens":
			safetyMargin, err = decodeUint64Field(rawValue)
		case "auto_compact":
			decoded.autoCompact, err = decodeAutoCompact(rawValue)
		case "compaction_output_tokens":
			decoded.compactionOutput, err = decodeUint64Field(rawValue)
		default:
			return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "configuration file contains an unknown field")
		}
		if err != nil {
			return fileConfig{}, err
		}
	}
	if len(members) == 0 {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "configuration file must not be empty")
	}

	// 成员遍历无序，全文件结构通过后才能报告独立约束错误。
	*stage = CheckConstraints
	if thinking != nil {
		decoded.inference.thinking, err = thinking.settings()
		if err != nil {
			return fileConfig{}, err
		}
	}
	if emptyInferenceOption {
		return fileConfig{}, invalidInference()
	}
	if output.present && (output.value == 0 || output.value > domain.MaxInferenceOutputTokens) {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "inference max_output_tokens must be between 1 and 65536")
	}
	decoded.inference.output = output.value
	decoded.cachePolicy, err = domain.NewCachePolicy(domain.AnthropicCacheMode(anthropic), domain.OpenAICacheKeyMode(cacheKey), domain.OpenAITransportMode(transport))
	if err != nil {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "cache policy is invalid")
	}
	budget, err := decodeContextBudget(window, reservedOutput, safetyMargin)
	if err != nil {
		return fileConfig{}, err
	}
	decoded.budget = budget
	if decoded.autoCompact.present && decoded.autoCompact.value && !budget.Enabled() {
		return fileConfig{}, fault.New(fault.CodeInvalidConfiguration, "auto compact requires a context window")
	}
	if err := validateCompactionOutput(decoded.compactionOutput, budget); err != nil {
		return fileConfig{}, err
	}
	return decoded, nil
}

func decodeStringField(rawValue json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(rawValue)
	if len(trimmed) < 2 || trimmed[0] != '"' {
		return "", fault.New(fault.CodeInvalidConfiguration, "configuration file string field is invalid")
	}
	var value string
	if err := codec.Unmarshal(trimmed, &value); err != nil {
		return "", fault.New(fault.CodeInvalidConfiguration, "configuration file string field is invalid")
	}
	return value, nil
}

func decodeUint64Field(rawValue json.RawMessage) (optionalUint64, error) {
	trimmed := strings.TrimSpace(string(rawValue))
	if trimmed == "" {
		return optionalUint64{}, fault.New(fault.CodeInvalidConfiguration, "configuration file token budget field is invalid")
	}
	for _, character := range trimmed {
		if character < '0' || character > '9' {
			return optionalUint64{}, fault.New(fault.CodeInvalidConfiguration, "configuration file token budget field must be an unsigned integer")
		}
	}
	value, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil {
		return optionalUint64{}, fault.New(fault.CodeInvalidConfiguration, "configuration file token budget field is out of range")
	}
	return optionalUint64{value: value, present: true}, nil
}

func decodeContextBudget(window, reservedOutput, safetyMargin optionalUint64) (contextplan.Budget, error) {
	if !window.present {
		if reservedOutput.present || safetyMargin.present {
			return contextplan.Budget{}, fault.New(fault.CodeInvalidConfiguration, "context token reserves require a context window")
		}
		return contextplan.DisabledBudget(), nil
	}
	budget, err := contextplan.NewBudget(window.value, reservedOutput.value, safetyMargin.value)
	if err != nil {
		return contextplan.Budget{}, fault.New(fault.CodeInvalidConfiguration, "context token budget is invalid")
	}
	return budget, nil
}

func invalidFileError() error {
	return fault.New(fault.CodeInvalidConfiguration, "configuration file is invalid JSON")
}

func (values fileConfig) toConfig() Config {
	return Config{Provider: Provider{
		Family:  domain.ProviderFamily(strings.ToLower(strings.TrimSpace(values.provider))),
		BaseURL: strings.TrimSpace(values.baseURL),
		APIKey:  secret.New(strings.TrimSpace(values.apiKey)),
		Model:   strings.TrimSpace(values.model),
	}, ContextBudget: values.budget, compactionOutput: values.compactionOutput, autoCompact: values.autoCompact, cachePolicy: values.cachePolicy, inference: values.inference}
}

func mergeEnvironment(base Config, getenv func(string) string, report *Inspection) Config {
	value := strings.TrimSpace(getenv("EASYCODE_PROVIDER"))
	report.Provider = fieldSource(base.Provider.Family != "", value != "")
	if value != "" {
		base.Provider.Family = domain.ProviderFamily(strings.ToLower(value))
	}
	value = strings.TrimSpace(getenv("EASYCODE_BASE_URL"))
	report.BaseURL = fieldSource(base.Provider.BaseURL != "", value != "")
	if value != "" {
		base.Provider.BaseURL = value
	}
	value = strings.TrimSpace(getenv("EASYCODE_API_KEY"))
	report.APIKey = fieldSource(!base.Provider.APIKey.Empty(), value != "")
	if value != "" {
		base.Provider.APIKey = secret.New(value)
	}
	value = strings.TrimSpace(getenv("EASYCODE_MODEL"))
	report.Model = fieldSource(base.Provider.Model != "", value != "")
	if value != "" {
		base.Provider.Model = value
	}
	return base
}

// ProviderSettings 保存一次完整配置校验得到的运行策略。
type ProviderSettings struct {
	Inference      domain.InferenceSettings
	Cache          domain.CachePolicy
	AutoCompaction contextplan.AutoCompactionPolicy
}

// ResolveProvider 校验启动请求所需的配置并返回已解析的运行策略。
func (config Config) ResolveProvider() (ProviderSettings, error) {
	var report Inspection
	if err := config.resolveProvider(&report); err != nil {
		return ProviderSettings{}, err
	}
	return report.Settings, nil
}

func (config Config) resolveProvider(report *Inspection) error {
	report.Stage = CheckProvider

	if config.Provider.Family == "" {
		return fault.New(fault.CodeInvalidConfiguration, "provider is required. Set provider in the configuration file or EASYCODE_PROVIDER.")
	}
	if !config.Provider.Family.Valid() {
		return fault.New(fault.CodeInvalidConfiguration, "provider must be anthropic or openai. Check provider or EASYCODE_PROVIDER.")
	}
	report.Family = config.Provider.Family
	report.Stage = CheckBaseURL
	if config.Provider.BaseURL == "" {
		return fault.New(fault.CodeInvalidConfiguration, "base_url is required. Set base_url or EASYCODE_BASE_URL.")
	}
	parsedURL, err := url.Parse(config.Provider.BaseURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" || parsedURL.Hostname() == "" {
		return fault.New(fault.CodeInvalidConfiguration, "base_url must be an HTTP or HTTPS URL with a host. Check base_url or EASYCODE_BASE_URL.")
	}
	// 原串中的分隔符也能识别空查询和空片段，路径里的 %3F 和 %23 仍是普通数据。
	if parsedURL.User != nil || strings.ContainsAny(config.Provider.BaseURL, "?#") {
		return fault.New(fault.CodeInvalidConfiguration, "base_url must not contain userinfo, query, or fragment. Check base_url or EASYCODE_BASE_URL.")
	}
	report.Stage = CheckAPIKey
	if config.Provider.APIKey.Empty() {
		return fault.New(fault.CodeInvalidConfiguration, "api_key is required. Set api_key or EASYCODE_API_KEY.")
	}
	report.Stage = CheckModel
	if config.Provider.Model == "" {
		return fault.New(fault.CodeInvalidConfiguration, "model is required. Set model or EASYCODE_MODEL.")
	}
	report.Stage = CheckInference
	inference, err := config.InferenceSettings()
	if err != nil {
		return err
	}
	report.Settings.Inference = inference
	report.Stage = CheckCache
	cache := config.CachePolicy()
	if err := cache.ValidateFamily(config.Provider.Family); err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "cache or transport policy does not match provider")
	}
	report.Settings.Cache = cache
	report.Stage = CheckBudget
	auto, err := config.AutoCompactionPolicy()
	if err != nil {
		return err
	}
	if err := validateCompactionOutput(config.compactionOutput, config.ContextBudget); err != nil {
		return err
	}
	if err := config.ContextBudget.Validate(); err != nil {
		return fault.New(fault.CodeInvalidConfiguration, "context token budget is invalid")
	}
	report.Settings.AutoCompaction = auto
	report.Budget = config.ContextBudget
	report.SummaryOutput = config.CompactionOutputTokens()
	report.Stage = ChecksPassed
	return nil
}

// ValidateProvider 校验启动真实模型请求前必须具备的字段。
func (config Config) ValidateProvider() error {
	_, err := config.ResolveProvider()
	return err
}

// String 返回可安全输出的配置摘要。
func (config Config) String() string {
	window, enabled := config.ContextBudget.EffectiveInputLimit()
	return fmt.Sprintf(
		"provider=%s base_url=%s api_key=%s model=%s context_budget_enabled=%t effective_input_limit=%d",
		config.Provider.Family,
		safeBaseURL(config.Provider.BaseURL),
		config.Provider.APIKey,
		config.Provider.Model,
		enabled,
		window,
	)
}

func safeBaseURL(rawURL string) string {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "<invalid>"
	}
	parsedURL.User = nil
	parsedURL.RawQuery = ""
	parsedURL.Fragment = ""
	return parsedURL.String()
}

// CachePolicy 返回纯内存的有效缓存和传输配置。
func (config Config) CachePolicy() domain.CachePolicy {
	return domain.WithDefaultCachePolicy(config.cachePolicy)
}
