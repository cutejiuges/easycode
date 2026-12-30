package main

import (
	"context"
	"io"

	"easycode/internal/app"
)

// 根帮助和两个离线入口共用首用说明。路径只展示写法，不读取实际环境。
const setupGuide = `Use an ordinary account on Linux amd64 or arm64. No model is required.
Install the verified executable with install --user. This does not overwrite
files, change PATH or test the Shell. After success, optionally run
  "$HOME/.local/bin/easycode" sandbox check
For other installations, use the verified executable's full path.
The fixed offline check does not verify a project or authorize commands.
Configuration, chat and file tools do not require a successful check.`

const installUsage = "Usage: easycode install --user\nSee easycode install --help.\n"
const installHelp = "Usage: easycode install --user\n\n" + setupGuide + "\n"

func runInstall(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return writeCLIText(ctx, stdout, installHelp, 0)
	}
	if len(args) != 1 || args[0] != "--user" {
		return writeCLIText(ctx, stderr, installUsage, 2)
	}
	message, ok := app.InstallUser(ctx)
	if !ok {
		return writeCLIText(ctx, stderr, message, 1)
	}
	return writeCLIText(ctx, stdout, message, 0)
}

const sandboxUsage = "Usage: easycode sandbox check\nSee easycode sandbox --help.\n"
const sandboxHelp = `Usage: easycode sandbox check

Run /bin/true once in a private empty workspace without loading configuration.
Exit codes: 0 available, 1 unavailable, unknown or output failed, 2 invalid usage.

` + setupGuide + "\n"

func runSandbox(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "check" {
		args = args[1:]
		if len(args) == 0 {
			report := app.CheckCommandSandbox(ctx)
			code := 1
			if report.Result == app.SandboxAvailable {
				code = 0
			}
			return writeCLIText(ctx, stdout, report.Text(), code)
		}
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return writeCLIText(ctx, stdout, sandboxHelp, 0)
	}
	return writeCLIText(ctx, stderr, sandboxUsage, 2)
}
