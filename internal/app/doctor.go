package app

import (
	"easycode/internal/config"
	"easycode/internal/session"
	"easycode/internal/tool/builtin"
)

// DoctorReport 仅包含脱敏配置结论和编译时支持范围。
type DoctorReport struct {
	Configuration                                                      config.Inspection
	SecureOpen, SessionStorage, Workspace, CommandSandbox, HookProcess bool
}

// RunDoctor 不启动聊天或探测运行环境，即使配置无效仍提供平台说明。
func RunDoctor(selection config.Selection) (DoctorReport, error) {
	report, err := config.Inspect(selection)
	return DoctorReport{
		Configuration: report, SecureOpen: config.SecureOpenSupported,
		SessionStorage: session.StorageSupported, Workspace: builtin.WorkspaceSupported,
		CommandSandbox: builtin.CommandSandboxSupported, HookProcess: builtin.HookProcessSupported,
	}, err
}
