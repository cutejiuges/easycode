// Package config 负责读取、校验和合并应用配置。
package config

import (
	"bytes"
	"encoding/json"
	"errors"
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
	BaseURL string       `json:"-"`
	APIKey  secret.Value `json:"-"`
	Model   string       `json:"-"`
}

// String 和 GoString 也保护探测入口单独持有的连接配置。
func (Provider) String() string     { return "[provider configuration]" }
func (p Provider) GoString() string { return p.String() }

// Config 是应用运行所需的顶层配置。
type Config struct {
	Provider         Provider `json:"-"`
	ProfileName      string   `json:"-"`
	ProfileSource    ProfileSource
	Explicit         bool
	ContextBudget    contextplan.Budget
	sourcePath       string
	sourceInfo       os.FileInfo
	compactionOutput optionalUint64
	autoCompact      optionalBool
	cachePolicy      domain.CachePolicy
	inference        inferenceFields
}

type fileConfig struct {
	opened         os.FileInfo
	single         Config
	profiles       Profiles
	secretDeclared bool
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

// Load 解析一次目标，非交互入口不保留其他声明。
func Load(selection Selection) (Config, error) {
	cfg, _, _, err := loadConfig(selection, platformConfigFileOpener{}, os.Getenv)
	return cfg, err
}

// LoadInteractive 同时交付冻结的活动配置和交互可选的本地声明。
func LoadInteractive(selection Selection) (Config, Profiles, error) {
	cfg, profiles, _, err := loadConfig(selection, platformConfigFileOpener{}, os.Getenv)
	if err == nil && runtime.GOOS == "linux" {
		path, e := filepath.Abs(cfg.sourcePath)
		if e != nil {
			return Config{}, Profiles{}, fault.New(fault.CodeInvalidConfiguration, "configuration location is unavailable")
		}
		cfg.sourcePath = path
		for _, item := range profiles.items {
			item.cfg.sourcePath, item.cfg.sourceInfo = path, cfg.sourceInfo
		}
	}
	return cfg, profiles, err
}

// SourceFileIdentity 供宿主隔离已选配置，不重新读取文件或暴露配置内容。
func (cfg Config) SourceFileIdentity() (string, os.FileInfo) { return cfg.sourcePath, cfg.sourceInfo }

// LoadProvider 在一次完整启动校验中同时取得有效目标和无凭据的检查结论。
func LoadProvider(selection Selection) (Provider, Inspection, error) {
	cfg, _, report, err := loadConfig(selection, platformConfigFileOpener{}, os.Getenv)
	return cfg.Provider, report, err
}

func loadConfig(selection Selection, opener configFileOpener, getenv func(string) string) (Config, Profiles, Inspection, error) {
	resolved, explicit, err := resolvePath(selection.Path)
	report := Inspection{Explicit: explicit, Stage: CheckFile}
	if err != nil {
		return Config{}, Profiles{}, report, err
	}
	values, found, err := loadFileWithOpener(resolved, explicit, opener, &report.Stage)
	if err != nil {
		return Config{}, Profiles{}, report, err
	}
	report.FileLoaded = found
	report.Stage = CheckSelection
	name, source := values.profiles.selectName(selection.Profile, getenv)
	report.Selection = source
	var cfg Config
	if source == ProfileSingle {
		cfg = mergeEnvironment(values.single, getenv, &report)
		cfg.ProfileSource, cfg.Explicit = source, explicit
		err = cfg.resolveProvider(&report, "", nil)
	} else {
		cfg, err = values.profiles.prepare(name, &report, getenv)
	}
	if err != nil {
		return Config{}, Profiles{}, report, err
	}
	cfg.sourcePath, cfg.sourceInfo = resolved, values.opened
	return cfg, values.profiles, report, nil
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
	decoded, err := decodeFile(content, explicit, stage)
	if err != nil {
		return fileConfig{}, false, err
	}
	*stage = CheckPermissions
	if (decoded.profiles.items != nil || decoded.secretDeclared) && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fileConfig{}, false, fault.New(
			fault.CodeInvalidConfiguration,
			"configuration file permissions must be user-private; run chmod 600",
		)
	}
	decoded.opened = info
	return decoded, true, nil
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
	if err := config.resolveProvider(&report, "", nil); err != nil {
		return ProviderSettings{}, err
	}
	return report.Settings, nil
}

func (config *Config) resolveProvider(report *Inspection, reference string, getenv func(string) string) error {
	invalid := func(reason, field, variable string) error {
		if config.ProfileName != "" {
			return fault.New(fault.CodeInvalidConfiguration, reason+". Check "+field+" in the selected profile.")
		}
		return fault.New(fault.CodeInvalidConfiguration, reason+". Check "+field+" or "+variable+".")
	}
	report.Stage = CheckProvider

	if config.Provider.Family == "" {
		return invalid("provider is required", "provider", "EASYCODE_PROVIDER")
	}
	if !config.Provider.Family.Valid() {
		return invalid("provider must be anthropic or openai", "provider", "EASYCODE_PROVIDER")
	}
	report.Family = config.Provider.Family
	report.Stage = CheckBaseURL
	if config.Provider.BaseURL == "" {
		return invalid("base_url is required", "base_url", "EASYCODE_BASE_URL")
	}
	if _, err := config.Provider.serviceURL(); err != nil {
		return invalid(err.Error(), "base_url", "EASYCODE_BASE_URL")
	}
	report.Stage = CheckAPIKey
	if reference != "" {
		config.Provider.APIKey = secret.New(strings.TrimSpace(getenv(reference)))
	}
	if config.Provider.APIKey.Empty() {
		if reference != "" {
			return fault.New(fault.CodeInvalidConfiguration, "api_key is required. Check api_key_env in the selected profile.")
		}
		return invalid("api_key is required", "api_key", "EASYCODE_API_KEY")
	}
	report.Stage = CheckModel
	if config.Provider.Model == "" {
		return invalid("model is required", "model", "EASYCODE_MODEL")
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

// String 和 GoString 隔离用户声明、路由与凭据，诊断只使用 Inspection。
func (Config) String() string     { return "[configuration]" }
func (c Config) GoString() string { return c.String() }

// serviceURL 只返回固定错误。先核对原始主机边界，避免解析器将 IPv6 方括号前的多余主机名丢弃。
func (p Provider) serviceURL() (*url.URL, error) {
	raw := strings.TrimSpace(p.BaseURL)
	_, rest, _ := strings.Cut(raw, "://")
	authority, _, _ := strings.Cut(rest, "/")
	// 原串中的分隔符也能识别空查询和空片段，路径里的 %3F 和 %23 仍是普通数据。
	if strings.Contains(authority, "@") || strings.ContainsAny(raw, "?#") {
		return nil, errors.New("base_url must not contain userinfo, query, or fragment")
	}
	const invalidHost = "base_url must be an HTTP or HTTPS URL with a host"
	if strings.HasPrefix(authority, "[") {
		if strings.Count(authority, "[") != 1 || strings.Count(authority, "]") != 1 {
			return nil, errors.New(invalidHost)
		}
	} else if strings.ContainsAny(authority, "[]") || strings.Count(authority, ":") > 1 {
		return nil, errors.New(invalidHost)
	}
	base, err := url.Parse(raw)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Hostname() == "" {
		return nil, errors.New(invalidHost)
	}
	if port := base.Port(); port != "" || strings.HasSuffix(authority, ":") {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, errors.New("base_url port must be between 1 and 65535")
		}
	}
	return base, nil
}

// ServiceID 取协议端点拼接前的转义前缀，忽略传输方式、凭据和字面尾斜杠。
func (p Provider) ServiceID() domain.ServiceID {
	base, err := p.serviceURL()
	if err != nil {
		return ""
	}
	return domain.ServiceID(domain.ContentFingerprint([]byte(strings.TrimRight(base.String(), "/"))))
}

// CachePolicy 返回纯内存的有效缓存和传输配置。
func (config Config) CachePolicy() domain.CachePolicy {
	return domain.WithDefaultCachePolicy(config.cachePolicy)
}
