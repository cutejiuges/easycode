package app

import (
	"context"

	"easycode/internal/executor/linuxinstall"
)

// InstallUser 只为已确认的安装给出检查入口，安装本身不启动目标。
func InstallUser(ctx context.Context) (string, bool) {
	const next = "Shell           Not checked\nNext            \"$HOME/.local/bin/easycode\" sandbox check\n"
	switch linuxinstall.Install(ctx) {
	case linuxinstall.Installed:
		return "Installation    Installed\n" + next, true
	case linuxinstall.AlreadyInstalled:
		return "Installation    Already installed\n" + next, true
	case linuxinstall.Unsupported:
		return "User installation requires Linux amd64 or arm64.\n", false
	case linuxinstall.Occupied:
		return "Installation stopped. The destination is occupied. Verify the existing file before updating.\n", false
	case linuxinstall.Unknown:
		return "Installation state unknown. Inspect the destination before retrying.\n", false
	default:
		return "Installation failed. Check the ordinary account, home directory and filesystem. Existing files were not replaced.\n", false
	}
}
