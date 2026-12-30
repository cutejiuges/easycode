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
	p.distro, err = selectBubblewrap(namespaces)
	if err != nil {
		return nil, process.SandboxUnavailable
	}
	if err = p.verifySources(ctx); err != nil {
		return nil, err
	}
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
	if p.distro != nil {
		if err = p.distro.configure(cmd, p); err != nil {
			return nil, process.SandboxUnavailable
		}
	} else {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  unix.CLONE_NEWUSER | unix.CLONE_NEWPID | unix.CLONE_NEWNS | unix.CLONE_NEWNET | unix.CLONE_NEWIPC | unix.CLONE_NEWUTS,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: uid, Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: gid, Size: 1}},
			Setsid:      true, PidFD: &p.pidfd,
		}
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
	if p.pidfd < 0 || unix.PidfdSendSignal(p.pidfd, 0, nil, 0) != nil || p.distro == nil && !separateNamespaces(namespaces, strconv.Itoa(cmd.Process.Pid)) {
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
		_ = ctrl.Close()
		err := cmd.Wait()
		if p.distro != nil {
			if _, e := p.innerAlive(-1); e != nil {
				return nil, process.CleanupUnknown
			}
		}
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
	distro         *linuxBubblewrap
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
	if p.distro != nil {
		p.distro.close()
	}
	_ = unix.Close(p.control)
	if p.pidfd >= 0 {
		_ = unix.Close(p.pidfd)
	}
}
func (p *linuxProcess) Stdin() io.WriteCloser { return nil }
func (p *linuxProcess) Stdout() io.ReadCloser { return p.out }
func (p *linuxProcess) Stderr() io.ReadCloser { return p.errout }

// 身份未接管时，外层可能先退。准备端仅由外层和 PID 1 持有，二者均关闭才有 HUP。
// 身份接管后等待 pidfd，不以控制通道断开推断进程已退出。
func (p *linuxProcess) innerAlive(timeout int) (bool, error) {
	target := unix.PollFd{Fd: int32(p.control)}
	if fd := p.distro.inner.Load(); fd > 0 {
		target = unix.PollFd{Fd: int32(fd), Events: unix.POLLIN}
	}
	n, err := linuxPoll([]unix.PollFd{target}, timeout)
	return n == 0, err
}

func (p *linuxProcess) GroupAlive() (bool, error) {
	n, err := linuxPoll([]unix.PollFd{{Fd: int32(p.pidfd), Events: unix.POLLIN}}, 0)
	if n == 0 || err != nil || p.distro == nil {
		return n == 0, err
	}
	return p.innerAlive(0)
}

// pidfd 对已经退出、尚未被等待的进程也可能接受信号。不能把这类成功算作本次强停。
func killLinuxProcess(fd int) (bool, error) {
	live := linuxAlive(fd)
	err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
	if err == unix.ESRCH {
		return false, nil
	}
	return live && err == nil, err
}

func (b *linuxBubblewrap) stopInner(control int) error {
	if b.inner.CompareAndSwap(0, -1) {
		_ = unix.Shutdown(control, unix.SHUT_WR)
	} else if fd := b.inner.Load(); fd > 0 {
		var err error
		b.killed, err = killLinuxProcess(int(fd))
		return err
	}
	return nil
}

func (p *linuxProcess) Terminate(force bool) error {
	if !force {
		return p.recordControlEvent(stopRequested)
	}
	var innerErr, err error
	if p.distro != nil {
		innerErr = p.distro.stopInner(p.control)
	}
	p.killed, err = killLinuxProcess(p.pidfd)
	if err != nil {
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
	}
	return errors.Join(innerErr, err)
}

// 外层可能先等到 PID 1 被终止并按信号返回退出码。仅凭退出码不能认定主动停止。
func (p *linuxProcess) confirmedKill(status syscall.WaitStatus) bool {
	return p.killed && status.Signal() == unix.SIGKILL ||
		p.distro != nil && p.distro.killed && status.ExitStatus() == 128+int(unix.SIGKILL)
}

func (p *linuxProcess) Wait() (int, error) {
	defer p.closeControl()
	defer p.grant.close()
	err := p.cmd.Wait()
	if p.distro != nil {
		if _, e := p.innerAlive(-1); e != nil {
			return 0, process.CleanupUnknown
		}
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, process.CleanupUnknown
	}
	if err != nil && p.confirmedKill(p.cmd.ProcessState.Sys().(syscall.WaitStatus)) {
		// 已收到的真实退出不因收尾时外层尚未退出而被覆盖。
		if p.phase == commandExited {
			return p.code, nil
		}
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
