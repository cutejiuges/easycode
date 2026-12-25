//go:build !darwin

package builtin

import (
	"context"

	"easycode/internal/domain"
	"easycode/internal/executor/process"
)

type unsupportedHookLauncher struct{}

func newHookProcessLauncher(*Workspace, CommandEnvironment) hookProcessLauncher {
	return unsupportedHookLauncher{}
}
func (unsupportedHookLauncher) preflight(context.Context) domain.HookCode {
	return domain.HookUnsupported
}
func (unsupportedHookLauncher) startHook(context.Context, domain.HookDeclaration, bool) (process.Handle, error) {
	return nil, process.Unsupported
}

// HookProcessSupported 表示构建包含Hook 进程适配，不检查运行环境。
const HookProcessSupported = false
