package builtin

import (
	"context"
	"os"

	"easycode/internal/domain"
	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

type darwinHookLauncher struct{ launcher *darwinProcessLauncher }

func newHookProcessLauncher(workspace *Workspace, environment CommandEnvironment) hookProcessLauncher {
	return darwinHookLauncher{&darwinProcessLauncher{workspace: workspace, environment: environment}}
}
func (l darwinHookLauncher) preflight(ctx context.Context) domain.HookCode {
	if ctx.Err() != nil {
		return domain.HookCancelled
	}
	if l.launcher.environment.executable == "" {
		return domain.HookSandboxUnavailable
	}
	f, err := os.Open("/usr/bin/sandbox-exec")
	if err != nil {
		return domain.HookSandboxUnavailable
	}
	defer f.Close()
	s, err := f.Stat()
	if err != nil || !s.Mode().IsRegular() || s.Mode().Perm()&0111 == 0 {
		return domain.HookSandboxUnavailable
	}
	return domain.HookOK
}
func (l darwinHookLauncher) startHook(ctx context.Context, d domain.HookDeclaration, delegated bool) (process.Handle, error) {
	if d.Validate() != nil {
		return nil, process.SandboxUnavailable
	}
	if delegated {
		return l.startDelegated(ctx, d)
	}
	return l.launcher.startSpec(ctx, commandLaunchSpec{
		command: d.Command, pipeInput: true, policy: hookLaunchPolicy{d.Reference.Fingerprint},
	})
}

// startDelegated 固定系统目录及最小环境，不打开工作区，不把工作区句柄传给子进程。
func (l darwinHookLauncher) startDelegated(ctx context.Context, d domain.HookDeclaration) (process.Handle, error) {
	if !d.Delegatable {
		return nil, process.SandboxUnavailable
	}
	const root = "/bin"
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, process.SandboxUnavailable
	}
	directory := os.NewFile(uintptr(fd), root)
	defer directory.Close()
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Uid != 0 || stat.Mode&0022 != 0 {
		return nil, process.SandboxUnavailable
	}
	plan := SandboxPlan{root: root, workdir: ".", revision: domain.HookDelegatedSandboxPolicy, candidateFingerprint: d.Reference.Fingerprint}
	spec := commandLaunchSpec{command: d.Command, pipeInput: true}
	return l.launcher.startBound(ctx, spec, directory, plan, []string{domain.HookDelegatedPath, domain.HookDelegatedLocale})
}

// HookProcessSupported 表示构建包含Hook 进程适配，不检查运行环境。
const HookProcessSupported = true
