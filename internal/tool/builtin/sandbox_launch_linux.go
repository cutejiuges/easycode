//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

type linuxLauncher struct {
	workspace   *Workspace
	environment CommandEnvironment
	check       func(context.Context, *os.File) error
}

func unprivilegedCaller() bool {
	r, u, s := unix.Getresuid()
	rg, g, sg := unix.Getresgid()
	if u == 0 || g == 0 || r != u || s != u || rg != g || sg != g {
		return false
	}
	groups, err := unix.Getgroups()
	if err != nil {
		return false
	}
	for _, group := range groups {
		if group == 0 {
			return false
		}
	}
	var caps [2]unix.CapUserData
	return unix.Capget(&unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}, &caps[0]) == nil && caps == [2]unix.CapUserData{}
}

func (l linuxLauncher) start(ctx context.Context, candidate tool.ExecCandidate) (process.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !unprivilegedCaller() {
		return nil, process.SandboxUnavailable
	}
	root := l.workspace.handle.(*unixWorkspaceHandle).root
	path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(root.Fd())))
	if err != nil || path == "/" {
		return nil, process.SandboxUnavailable
	}
	plan, err := NewSandboxPlanner().Plan(candidate, path)
	if err != nil {
		return nil, err
	}
	dir, err := l.workspace.handle.openDirectory(plan.Workdir(), l.workspace.hooks)
	if err != nil {
		return nil, process.StartFailed
	}
	grant := &linuxGrant{cwd: dir.(*unixWorkspaceNode), check: l.check}
	h, err := l.launch(ctx, grant, plan, candidate.Invocation().Input().Command(), root)
	if err != nil {
		grant.close()
		return nil, err
	}
	return h, nil
}

func (l linuxLauncher) launch(ctx context.Context, g *linuxGrant, plan SandboxPlan, command string, root *os.File) (*linuxProcess, error) {
	if err := g.collect(plan, root); err != nil {
		return nil, err
	}
	if err := g.verify(ctx, plan.Workdir()); err != nil {
		return nil, err
	}
	namespaces, err := namespaceIdentities("self")
	if err != nil {
		return nil, process.SandboxUnavailable
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return nil, process.SandboxUnavailable
	}
	ctrl := os.NewFile(uintptr(pair[1]), "child-control")
	defer func() { _ = ctrl.Close() }()
	p := &linuxProcess{grant: g, control: pair[0], pidfd: -1, workdir: plan.Workdir()}
	handed := false
	defer func() {
		if !handed {
			p.closeControl()
			if p.out != nil {
				_ = p.out.Close()
			}
			if p.errout != nil {
				_ = p.errout.Close()
			}
		}
	}()
	var out, stderr *os.File
	p.out, out, err = os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = out.Close() }()
	p.errout, stderr, err = os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = stderr.Close() }()
	cmd := exec.Command(l.environment.executable, "--internal-command-child")
	cmd.Dir = "/"
	cmd.Env = l.environment.entries
	cmd.ExtraFiles = []*os.File{ctrl, out, stderr, g.cwd.handle}
	for _, s := range g.sources {
		cmd.ExtraFiles = append(cmd.ExtraFiles, s.file)
	}
	uid, gid := os.Geteuid(), os.Getegid()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNS | unix.CLONE_NEWNET | unix.CLONE_NEWIPC | unix.CLONE_NEWUTS,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: uid, Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: gid, Size: 1}},
		Setsid:      true, PidFD: &p.pidfd,
	}
	params := []string{strconv.Itoa(uid), strconv.Itoa(gid), strconv.FormatUint(uint64(g.mask), 10), plan.Workspace(), plan.Workdir(), command}
	for _, id := range namespaces {
		params = append(params, strconv.FormatUint(id, 10))
	}
	p.prepare = []byte(strings.Join(params, "\x00"))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, process.SandboxUnavailable
	}
	p.cmd = cmd
	// 交接前没有发送准备帧。关闭对端即可让等待准备的辅助入口退出。
	if p.pidfd < 0 || unix.PidfdSendSignal(p.pidfd, 0, nil, 0) != nil || !separateNamespaces(namespaces, strconv.Itoa(cmd.Process.Pid)) {
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
		err := cmd.Wait()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return nil, process.CleanupUnknown
		}
		return nil, process.SandboxUnavailable
	}
	handed = true
	return p, nil
}

func namespaceIdentities(pid string) ([6]uint64, error) {
	var ids [6]uint64
	for i, ns := range []string{"user", "mnt", "pid", "net", "ipc", "uts"} {
		var st unix.Stat_t
		if err := unix.Stat("/proc/"+pid+"/ns/"+ns, &st); err != nil {
			return ids, err
		}
		ids[i] = st.Ino
	}
	return ids, nil
}

func separateNamespaces(parent [6]uint64, pid string) bool {
	actual, err := namespaceIdentities(pid)
	if err != nil {
		return false
	}
	for i, id := range parent {
		if actual[i] == id {
			return false
		}
	}
	return true
}

// linuxProcess 的观察者独占协议读端与结果。信号和最终 Wait 只由宿主所有者调用。
type linuxProcess struct {
	cmd            *exec.Cmd
	out, errout    *os.File
	pidfd, control int
	grant          *linuxGrant
	prepare        []byte
	workdir        string
	controlEvents  atomic.Uint32
	phase          byte
	code           int
	failure        error
	killed         bool
}

func (p *linuxProcess) closeControl() {
	_ = unix.Close(p.control)
	if p.pidfd >= 0 {
		_ = unix.Close(p.pidfd)
	}
}
func (p *linuxProcess) Stdin() io.WriteCloser { return nil }
func (p *linuxProcess) Stdout() io.ReadCloser { return p.out }
func (p *linuxProcess) Stderr() io.ReadCloser { return p.errout }
func (p *linuxProcess) GroupAlive() (bool, error) {
	fds := []unix.PollFd{{Fd: int32(p.pidfd), Events: unix.POLLIN}}
	_, err := linuxPoll(fds, 0)
	return fds[0].Revents == 0, err
}
func (p *linuxProcess) Terminate(force bool) error {
	if !force {
		return p.recordControlEvent(stopRequested)
	}
	err := unix.PidfdSendSignal(p.pidfd, unix.SIGKILL, nil, 0)
	if err == nil {
		p.killed = true
	} else {
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
	}
	return err
}

func (p *linuxProcess) Wait() (int, error) {
	defer p.closeControl()
	defer p.grant.close()
	err := p.cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, process.CleanupUnknown
	}
	if err != nil && p.killed && p.cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() == unix.SIGKILL {
		return 0, process.ConfirmedStop
	}
	if p.failure != nil {
		return 0, p.failure
	}
	if err != nil {
		return 0, process.CleanupUnknown
	}
	switch p.phase {
	case commandExited:
		return p.code, nil
	case commandStopped:
		return 0, process.ConfirmedStop
	case launchFailed:
		return 0, process.StartFailed
	case sandboxDenied:
		return 0, process.SandboxUnavailable
	default:
		return 0, process.CleanupUnknown
	}
}
