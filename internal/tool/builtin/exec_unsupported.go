//go:build !darwin && (!linux || (!amd64 && !arm64))

package builtin

import (
	"context"
	"os"

	"easycode/internal/executor/process"
)

func newPlatformProcessLauncher(*Workspace, CommandEnvironment, func(context.Context, *os.File) error) processLauncher {
	return unsupportedProcessLauncher{}
}

// RunCommandChild 在没有安全adapter的平台拒绝内部启动入口。
func RunCommandChild(arguments []string) (bool, error) {
	if len(arguments) > 0 && (arguments[0] == "--internal-command-child" || arguments[0] == "--internal-git-child") {
		return true, process.Unsupported
	}
	return false, nil
}

// CommandSandboxSupported 表示构建包含前台命令沙箱适配，不检查运行环境。
const CommandSandboxSupported = false
