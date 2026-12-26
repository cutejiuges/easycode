package config

import (
	"os"
	"slices"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/fault"
)

// Selection 分别选择配置文件和其中的整项模型设置。
type Selection struct {
	Path    string
	Profile string
}

// ProfileSource 只描述选择来源，无实际名称或地址。
type ProfileSource string

const (
	ProfileSingle      ProfileSource = "single target"
	ProfileCLI         ProfileSource = "command line"
	ProfileEnvironment ProfileSource = "environment"
	ProfileDefault     ProfileSource = "file default"
	ProfileInteractive ProfileSource = "interactive"
	ProfileMissing     ProfileSource = "missing"
)

// Profiles 持有单次加载的有序声明。每次选择只对值副本解析引用。
type Profiles struct {
	// 外层宿主的私有字段在格式化时会跳过 String 方法，不在目录中内嵌声明正文。
	items       []*profile
	fileDefault *profile
}

type profile struct {
	cfg          Config
	reference    string
	transportSet bool
}

func (Profiles) String() string     { return "[model profiles]" }
func (p Profiles) GoString() string { return p.String() }

// ProfileEntry 是未经准备的本地声明。模型原值仅供宿主计算安全展示值。
type ProfileEntry struct {
	Name      string `json:"-"`
	Default   bool
	Family    domain.ProviderFamily
	Model     string `json:"-"`
	Effort    string
	Window    uint64
	Transport domain.OpenAITransportMode
}

// String 和 GoString 防止调试目录时绕过宿主对模型名的安全投影。
func (ProfileEntry) String() string     { return "[profile entry]" }
func (e ProfileEntry) GoString() string { return e.String() }

// Entries 仅返回声明的有限策略，未知值不回显，也不检索引用。
func (p Profiles) Entries() []ProfileEntry {
	entries := make([]ProfileEntry, len(p.items))
	for i, item := range p.items {
		cfg := item.cfg
		entry := ProfileEntry{Name: cfg.ProfileName, Default: item == p.fileDefault,
			Family: cfg.Provider.Family, Model: cfg.Provider.Model, Window: cfg.ContextBudget.Window()}
		if item.transportSet {
			entry.Transport = cfg.CachePolicy().Transport()
		}
		switch entry.Family {
		case domain.ProviderOpenAI:
			entry.Effort = string(cfg.inference.openaiEffort)
		case domain.ProviderAnthropic:
			entry.Effort = string(cfg.inference.anthropicEffort)
		default:
			entry.Family = "invalid"
		}
		if entry.Effort != "" {
			levels, _ := domain.EffortLevels(entry.Family)
			if !slices.Contains(levels, domain.EffortLevel(entry.Effort)) {
				entry.Effort = "invalid"
			}
		}
		entries[i] = entry
	}
	return entries
}

func (p Profiles) selectName(name string, getenv func(string) string) (string, ProfileSource) {
	if name != "" {
		return name, ProfileCLI
	}
	if env := getenv("EASYCODE_PROFILE"); strings.TrimSpace(env) != "" {
		return env, ProfileEnvironment
	}
	if p.fileDefault != nil {
		return p.fileDefault.cfg.ProfileName, ProfileDefault
	}
	if len(p.items) > 0 {
		return "", ProfileMissing
	}
	return "", ProfileSingle
}

// Prepare 显式准备交互选中的一项。不会重载文件或修改当前选择。
func (p Profiles) Prepare(name string) (Config, error) {
	return p.prepare(name, &Inspection{Selection: ProfileInteractive}, os.Getenv)
}

func (p Profiles) prepare(name string, report *Inspection, getenv func(string) string) (Config, error) {
	if report.Selection == ProfileMissing {
		return Config{}, fault.New(fault.CodeInvalidConfiguration, "profile selection is required. Set --profile, EASYCODE_PROFILE or default_profile.")
	}
	i, ok := slices.BinarySearchFunc(p.items, name, func(item *profile, target string) int {
		return strings.Compare(item.cfg.ProfileName, target)
	})
	if !ok {
		return Config{}, fault.New(fault.CodeInvalidConfiguration, "profile selection is invalid. Check the selected file and profile name.")
	}
	item := p.items[i]
	cfg := item.cfg
	cfg.ProfileSource = report.Selection
	report.Provider, report.BaseURL, report.APIKey, report.Model = SourceFile, SourceFile, SourceFile, SourceFile
	if item.reference != "" {
		report.APIKey = SourceReference
	}
	if err := cfg.resolveProvider(report, item.reference, getenv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func asciiUpper(b byte) bool        { return 'A' <= b && b <= 'Z' }
func asciiLetter(b byte) bool       { return asciiUpper(b) || 'a' <= b && b <= 'z' }
func digitOrUnderscore(b byte) bool { return b == '_' || '0' <= b && b <= '9' }

// ValidProfileName 按原始 ASCII 字节匹配，保留本地查询参数 current。
func ValidProfileName(name string) bool {
	if len(name) == 0 || len(name) > 64 || !asciiLetter(name[0]) || name == "current" {
		return false
	}
	for i := 1; i < len(name); i++ {
		if c := name[i]; !asciiLetter(c) && !digitOrUnderscore(c) && c != '-' {
			return false
		}
	}
	return true
}

func validKeyReference(name string) bool {
	suffix, ok := strings.CutPrefix(name, "EASYCODE_KEY_")
	if !ok || len(suffix) == 0 || len(suffix) > 64 {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if !asciiUpper(suffix[i]) && !digitOrUnderscore(suffix[i]) {
			return false
		}
	}
	return true
}
