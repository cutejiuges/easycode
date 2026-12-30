package builtin

import (
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

// SandboxPlan 是执行边界独占的不可变能力计划；绝对路径不得向上层持久化。
type SandboxPlan struct {
	root, workdir, temporary, cache string
	revision, candidateFingerprint  string
	readRoots, writeRoots           []string
}

// SandboxPlanner 只将已验证候选和描述符解析的工作区路径组合为能力计划。
type SandboxPlanner struct{}

// NewSandboxPlanner 纯内存构造固定的最小隔离策略。
func NewSandboxPlanner() *SandboxPlanner { return &SandboxPlanner{} }

// Plan 不访问文件系统；调用方必须在显式启动阶段提供实际打开描述符的路径。
func (*SandboxPlanner) Plan(candidate tool.ExecCandidate, workspaceRoot string) (SandboxPlan, error) {
	fixed := NewExecPlanner()
	if candidate.Validate() != nil || candidate.Shell() != fixed.shell ||
		candidate.Sandbox() != fixed.sandbox ||
		!candidate.Environment().Equal(fixed.environment) ||
		!filepath.IsAbs(workspaceRoot) || filepath.Clean(workspaceRoot) != workspaceRoot || !utf8.ValidString(workspaceRoot) || strings.ContainsRune(workspaceRoot, 0) {
		return SandboxPlan{}, process.SandboxUnavailable
	}
	plan := assembleSandboxPlan(candidate.Invocation().Input(), workspaceRoot, fixed.sandbox.Revision())
	plan.candidateFingerprint = candidate.Fingerprint()
	return plan, nil
}

// assembleSandboxPlan 只组装执行视图。正式命令仍在 Plan 中完整验证并绑定候选身份。
func assembleSandboxPlan(input tool.ExecInput, workspaceRoot, revision string) SandboxPlan {
	temp, cache := workspaceRoot, filepath.Join(workspaceRoot, ".cache", "go-build")
	if runtime.GOOS == "linux" {
		temp, cache = "/tmp", "/tmp/go-build"
	}
	return SandboxPlan{
		root: workspaceRoot, workdir: input.Workdir(), temporary: temp, cache: cache,
		revision:   revision,
		readRoots:  CommandReadRoots(workspaceRoot),
		writeRoots: []string{workspaceRoot},
	}
}

// CommandReadRoots 返回当前命令策略的读取根；布局检查与实际 sandbox 共用此策略。
func CommandReadRoots(workspaceRoot string) []string {
	if runtime.GOOS == "linux" {
		return []string{"/bin", "/usr/bin", "/lib", "/usr/lib", "/lib64", "/usr/lib64", "/usr/libexec", "/usr/include", "/usr/share", "/usr/local/go", workspaceRoot}
	}
	return []string{"/System", "/usr", "/bin", "/sbin", "/Library", "/Applications", "/opt/homebrew", "/private/etc", "/dev", workspaceRoot}
}

func (plan SandboxPlan) Workspace() string            { return plan.root }
func (plan SandboxPlan) Workdir() string              { return plan.workdir }
func (plan SandboxPlan) TemporaryDirectory() string   { return plan.temporary }
func (plan SandboxPlan) CacheDirectory() string       { return plan.cache }
func (plan SandboxPlan) Revision() string             { return plan.revision }
func (plan SandboxPlan) CandidateFingerprint() string { return plan.candidateFingerprint }
func (plan SandboxPlan) ReadRoots() []string          { return append([]string(nil), plan.readRoots...) }
func (plan SandboxPlan) WriteRoots() []string         { return append([]string(nil), plan.writeRoots...) }
func (plan SandboxPlan) NetworkAllowed() bool         { return false }
