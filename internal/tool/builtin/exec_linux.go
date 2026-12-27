//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"os"

	"easycode/internal/executor/process"
)

// CommandSandboxSupported 只表示构建含有适配器，不探测当前账号或内核。
const CommandSandboxSupported = true

func newPlatformProcessLauncher(workspace *Workspace, environment CommandEnvironment, checkSource func(context.Context, *os.File) error) processLauncher {
	return linuxLauncher{workspace, environment, checkSource}
}

// RunCommandChild 在 CLI 初始化之前处理本次调用的内部入口。
func RunCommandChild(arguments []string) (bool, error) {
	if len(arguments) == 0 {
		return false, nil
	}
	switch arguments[0] {
	case "--internal-command-child":
		if len(arguments) != 1 {
			return true, process.SandboxUnavailable
		}
		return true, runLinuxInit()
	case "--internal-git-child":
		return true, process.Unsupported
	default:
		return false, nil
	}
}
