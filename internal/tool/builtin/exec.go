package builtin

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sort"
	"strings"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

// CommandEnvironment 保存显式捕获的最小环境，实际值不进入工具契约。
type CommandEnvironment struct {
	entries    []string
	executable string
}

// OpenCommandEnvironment 在应用生命周期中显式读取宿主环境。
func OpenCommandEnvironment() CommandEnvironment {
	if runtime.GOOS == "linux" {
		return CommandEnvironment{executable: "/proc/self/exe", entries: linuxCommandEnvironment()}
	}
	environment := filterCommandEnvironment(os.Environ())
	environment.executable, _ = os.Executable()
	return environment
}

func filterCommandEnvironment(source []string) CommandEnvironment {
	values := make(map[string]string)
	for _, entry := range source {
		name, value, found := strings.Cut(entry, "=")
		if !found || strings.ContainsRune(value, 0) {
			continue
		}
		switch name {
		case "PATH", "LANG", "LC_ALL", "LC_CTYPE", "LC_MESSAGES", "LC_NUMERIC":
			values[name] = value
		}
	}
	if values["PATH"] == "" {
		values["PATH"] = "/usr/bin:/bin:/usr/sbin:/sbin"
	}
	values["NO_COLOR"], values["TERM"], values["PAGER"], values["GIT_PAGER"] = "1", "dumb", "cat", "cat"
	values["GIT_TERMINAL_PROMPT"] = "0"
	entries := make([]string, 0, len(values))
	for key, value := range values {
		entries = append(entries, key+"="+value)
	}
	sort.Strings(entries)
	return CommandEnvironment{entries: entries}
}

// Linux 的辅助进程和命令都不能接受调用者的加载器、代理或用户启动设置。
func linuxCommandEnvironment() []string {
	return []string{"GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GOCACHE=/tmp/go-build", "HOME=/tmp/home", "LANG=C", "LC_ALL=C", "NO_COLOR=1", "PAGER=cat", "PATH=/usr/local/go/bin:/usr/bin:/bin", "TERM=dumb", "TMPDIR=/tmp"}
}

// ExecPlanner 在内存中冻结命令候选，不进行目录或进程操作。
type ExecPlanner struct {
	shell       tool.ShellProfile
	environment tool.EnvironmentPolicy
	sandbox     tool.SandboxProfile
}

// NewExecPlanner 创建首版固定前台命令策略。
func NewExecPlanner() *ExecPlanner {
	shell, _ := tool.NewShellProfile("posix-sh-nonlogin", "/bin/sh")
	sandboxID, environmentID := "unsupported-command", "no-command-environment"
	var inherit []string
	switch runtime.GOOS {
	case "linux":
		sandboxID, environmentID = "linux-workspace-offline-user-cli-inbound", "linux-minimal-command-environment"
	case "darwin":
		sandboxID, environmentID = "darwin-workspace-offline", "minimal-command-environment"
		inherit = []string{"PATH", "LANG", "LC_ALL", "LC_CTYPE", "LC_MESSAGES", "LC_NUMERIC"}
	}
	environment, _ := tool.NewEnvironmentPolicy(environmentID, inherit)
	sandbox, _ := tool.NewSandboxProfile(sandboxID, false, true)
	return &ExecPlanner{shell: shell, environment: environment, sandbox: sandbox}
}

// Prepare 仅组合已验证输入与固定profile。
func (planner *ExecPlanner) Prepare(invocation tool.ExecInvocation) (tool.ExecCandidate, error) {
	return tool.NewExecCandidate(invocation, planner.shell, planner.environment, planner.sandbox)
}

// ExecExecutor 组合工作区、环境快照与平台启动边界。
type ExecExecutor struct {
	launcher    processLauncher
	renderer    tool.ExecOutputRenderer
	outputStore tool.CommandOutputStore
}

// NewExecExecutor 纯内存构造命令执行器。
func NewExecExecutor(workspace *Workspace, environment CommandEnvironment, renderer tool.ExecOutputRenderer, outputStore tool.CommandOutputStore, checkSource func(context.Context, *os.File) error) (*ExecExecutor, error) {
	if workspace == nil || workspace.handle == nil || len(environment.entries) == 0 || renderer == nil || outputStore == nil || checkSource == nil {
		return nil, errors.New("command workspace and environment are required")
	}
	return &ExecExecutor{launcher: newPlatformProcessLauncher(workspace, CommandEnvironment{entries: append([]string(nil), environment.entries...), executable: environment.executable}, checkSource), renderer: renderer, outputStore: outputStore}, nil
}

// Execute 持有唯一执行owner直到最终清理；progress回调只在宿主路径调用。
func (executor *ExecExecutor) Execute(ctx context.Context, candidate tool.ExecCandidate, observer tool.ExecObserver) tool.InvocationResult {
	execution, err := newProcessExecution(executor.launcher, process.WallClock{}, candidate, executor.renderer)
	if err != nil {
		return tool.NewExecErrorResult(candidate.Invocation(), tool.ResultError, "invalid_candidate", "Exec failed: invalid_candidate")
	}
	execution.outputStore = executor.outputStore
	execution.observer = observer
	result := make(chan tool.InvocationResult, 1)
	go func() { result <- execution.Run(ctx); close(result) }()
	for range execution.Notifications() {
		if observer.Progress != nil {
			observer.Progress(execution.Progress())
		}
	}
	value := <-result
	<-execution.Done()
	return value
}
