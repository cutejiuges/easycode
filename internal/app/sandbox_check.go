package app

import (
	"context"
	"fmt"
	"time"

	"easycode/internal/tool/builtin"
)

// SandboxReport 仅供用户显式请求的离线检查，不参与工具审批或历史恢复。
type SandboxReport struct {
	Evidence builtin.SandboxEvidence
	Result   SandboxAvailability
	Next     string
}

type SandboxAvailability uint8

const (
	SandboxUnknown SandboxAvailability = iota
	SandboxUnavailable
	SandboxAvailable
)

// CheckCommandSandbox 在资源创建前确定一次总期限。清理等待不受工作期限截断。
func CheckCommandSandbox(ctx context.Context) SandboxReport {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	e := builtin.CheckSandbox(ctx)
	deadline, _ := ctx.Deadline()
	if ctx.Err() != nil || !time.Now().Before(deadline) {
		e.Uncertain = true
	}
	return sandboxReport(e)
}

func sandboxReport(e builtin.SandboxEvidence) SandboxReport {
	r := SandboxReport{Evidence: e, Result: SandboxUnknown, Next: "Inspect the local state before continuing."}
	if e.Uncertain || e.CleanupUnknown || e.Shell == builtin.StartUnknown || e.Stage == builtin.CheckNotRun {
		return r
	}
	if e.ExitKnown || e.Shell == builtin.Started || e.Stage == builtin.CheckExit {
		if !e.ExitKnown || e.Shell != builtin.Started || e.Stage != builtin.CheckExit || e.Isolation == builtin.NoIsolationSelected {
			return r
		}
		if e.ExitCode == 0 {
			r.Result, r.Next = SandboxAvailable, ""
			return r
		}
		r.Next = "See the Linux guide for local command requirements."
	} else {
		switch e.Stage {
		case builtin.CheckUnsupported:
			r.Next = "Use a Linux amd64 or arm64 build."
		case builtin.CheckAccount:
			r.Next = "Use an ordinary account."
		case builtin.CheckWorkspace:
			r.Next = "Check whether a private temporary directory can be created."
		case builtin.CheckProgram:
			r.Next = "Verify the installation and check the trusted executable by full path."
		default:
			r.Next = "Once configured, continue with chat and file tools."
		}
	}
	r.Result = SandboxUnavailable
	return r
}

// Text 只格式化有限状态，不能引用系统错误、路径或模型配置。
func (r SandboxReport) Text() string {
	e := r.Evidence
	installation := [...]string{"Not checked", "User", "System package path", "Local system path", "Other"}[e.Installation]
	isolation := [...]string{"Not selected", "Native", "System Bubblewrap"}[e.Isolation]
	component := [...]string{"Not checked", "Missing at expected location", "File observed"}
	shell := [...]string{"Not started", "Unknown", "Started"}[e.Shell]
	stage := [...]string{"Not checked", "Unsupported build", "Account refused", "Temporary workspace", "Installation refused", "Source checks", "Preparation", "Identity handoff", "Final view", "Launch", "Exit"}[e.Stage]
	if e.ExitKnown {
		stage = fmt.Sprintf("Exit %d", e.ExitCode)
	}
	cleanup := "Complete"
	if e.CleanupUnknown {
		cleanup = "Unknown"
	} else if e.Stage == builtin.CheckUnsupported || e.Stage == builtin.CheckAccount || e.Stage == builtin.CheckNotRun {
		cleanup = "Not required"
	}
	result := [...]string{"Unknown", "Unavailable", "Available"}[r.Result]
	msg := fmt.Sprintf("Installation    %s\nIsolation       %s\nSystem rule     %s\nSystem tool     %s\nShell           %s\nLast confirmed  %s\nCleanup         %s\nResult          %s\nScope           Fixed offline command in an empty workspace only.\n", installation, isolation, component[e.Rule], component[e.Tool], shell, stage, cleanup, result)
	if r.Next != "" {
		msg += "Next            " + r.Next + "\n"
	}
	return msg
}
