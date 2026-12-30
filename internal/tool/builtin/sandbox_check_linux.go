//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"easycode/internal/executor/linuxfs"
	"easycode/internal/executor/linuxinstall"
	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

// fixedCheck 只在本次 Run 期间持有状态，观察者结束后才读取最终阶段。
type fixedCheck struct {
	dir      checkDirectory
	evidence SandboxEvidence
	child    *linuxProcess
}

// CheckSandbox 的唯一输入是调用者的截止时间和取消信号。
func CheckSandbox(ctx context.Context) SandboxEvidence {
	deadline, ok := ctx.Deadline()
	if !ok || ctx.Err() != nil || time.Until(deadline) <= 0 {
		return SandboxEvidence{Uncertain: true}
	}
	if !linuxinstall.OrdinaryCaller() {
		return SandboxEvidence{Stage: CheckAccount}
	}
	c := fixedCheck{evidence: SandboxEvidence{Installation: runningInstallation(), Stage: CheckWorkspace}}
	if ctx.Err() == nil && c.dir.create() == nil {
		c.run(ctx, time.Until(deadline))
	}
	if !c.dir.cleanup() {
		c.evidence.CleanupUnknown = true
	}
	if ctx.Err() != nil {
		c.evidence.Uncertain = true
	}
	return c.evidence
}

func (c *fixedCheck) run(ctx context.Context, remaining time.Duration) {
	if remaining <= 0 {
		c.evidence.Uncertain = true
		return
	}
	ready := false
	owner, err := process.New(process.Config{
		Launcher: c, Clock: process.WallClock{}, Timeout: remaining,
		Stdout: io.Discard, Stderr: io.Discard, Ready: func(time.Time) { ready = true },
	})
	if err != nil {
		c.evidence.Uncertain = true
		return
	}
	result := owner.Run(ctx)
	<-owner.Done()
	c.settle(result, ready)
}

func runningInstallation() InstallationKind {
	path, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return UncheckedInstall
	}
	switch path {
	case linuxPublicCLI:
		return SystemInstall
	case "/usr/bin/easycode":
		return PackageInstall
	}
	file, err := os.Open("/proc/self/exe")
	if err != nil {
		return UncheckedInstall
	}
	defer file.Close()
	table, err := linuxfs.ReadMounts("self")
	if err != nil {
		return UncheckedInstall
	}
	dir, err := linuxinstall.OpenUserProgram(path, file, table)
	if err != nil {
		return OtherInstall
	}
	_ = dir.Close()
	return UserInstall
}

func (c *fixedCheck) Start(ctx context.Context) (process.Handle, error) {
	input, err := tool.NewExecInput("/bin/true", "", 3000)
	if err != nil {
		return nil, err
	}
	launcher := linuxLauncher{c.dir.workspace, OpenCommandEnvironment(), c.dir.checkSource}
	plan := assembleSandboxPlan(input, c.dir.workspace.rootPath, NewExecPlanner().sandbox.Revision())
	c.evidence.Stage = CheckSources
	c.child, err = launcher.startPlan(ctx, plan, input.Command(), &c.evidence)
	if err != nil {
		return nil, err
	}
	return c.child, nil
}

// 启动受管进程不能证明目标运行。只有内层回执、所有者的就绪通知和真实等待相符才确认退出。
func (c *fixedCheck) settle(r process.Result, ready bool) {
	e := &c.evidence
	e.CleanupUnknown = r.Uncertain || r.DrainExpired || r.StdoutError != nil || r.StderrError != nil || r.StdinError != nil || errors.Is(r.StartError, process.CleanupUnknown)
	e.Uncertain = r.TimedOut || r.Cancelled || r.AlreadyAccepted
	if !r.Started {
		e.Uncertain = e.Uncertain || ready || r.ExitKnown || !confirmedStartFailure(r.StartError)
		return
	}
	p := c.child
	switch p.phase {
	case commandStarted, commandExited:
		e.Shell = Started
		if ready && p.phase == commandExited && r.ExitKnown && r.WaitError == nil && r.ExitCode == p.code {
			e.Stage, e.ExitCode, e.ExitKnown = CheckExit, p.code, true
		} else {
			e.Uncertain = true
		}
	case releaseCommand:
		e.Shell, e.Uncertain = StartUnknown, true
	default:
		if p.phase == launchFailed {
			e.Stage = CheckLaunch
		}
		e.Uncertain = e.Uncertain || ready || r.ExitKnown || !confirmedStartFailure(r.WaitError)
	}
}

func confirmedStartFailure(err error) bool {
	return errors.Is(err, process.StartFailed) || errors.Is(err, process.SandboxUnavailable) || errors.Is(err, process.UnsafeLayout)
}
