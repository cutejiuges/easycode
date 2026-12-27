//go:build linux && (amd64 || arm64)

package builtin

import (
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

const (
	controlFD = 3 + iota
	outputFD
	errorFD
	cwdFD
	sourceFD
)

func linuxHandshake() (tool.ExecInput, string, uint32, error) {
	invalid := process.SandboxUnavailable
	if os.Getpid() != 1 || os.Getppid() != 0 || os.Getuid() != 0 || os.Getgid() != 0 {
		return tool.ExecInput{}, "", 0, invalid
	}
	peer, err := unix.GetsockoptUcred(controlFD, unix.SOL_SOCKET, unix.SO_PEERCRED)
	if err != nil || peer.Pid != 0 || peer.Uid != 0 || peer.Gid != 0 {
		return tool.ExecInput{}, "", 0, invalid
	}
	kind, err := unix.GetsockoptInt(controlFD, unix.SOL_SOCKET, unix.SO_TYPE)
	if err != nil || kind != unix.SOCK_SEQPACKET {
		return tool.ExecInput{}, "", 0, invalid
	}
	if _, err := linuxPoll([]unix.PollFd{{Fd: controlFD, Events: unix.POLLIN}}, -1); err != nil {
		return tool.ExecInput{}, "", 0, invalid
	}
	var packet [80 << 10]byte
	n, err := unix.Read(controlFD, packet[:])
	if err != nil || n <= 0 || n == len(packet) {
		return tool.ExecInput{}, "", 0, invalid
	}
	params := strings.Split(string(packet[:n]), "\x00")
	var parent [6]uint64
	if len(params) != 6+len(parent) || !filepath.IsAbs(params[3]) || filepath.Clean(params[3]) != params[3] || params[3] == "/" {
		return tool.ExecInput{}, "", 0, invalid
	}
	for i, encoded := range params[6:] {
		parent[i], err = strconv.ParseUint(encoded, 10, 64)
		if err != nil || parent[i] == 0 {
			return tool.ExecInput{}, "", 0, invalid
		}
	}
	if !separateNamespaces(parent, "self") {
		return tool.ExecInput{}, "", 0, invalid
	}
	for i, attr := range []string{"uid_map", "gid_map"} {
		data, e := os.ReadFile("/proc/self/" + attr)
		fields := strings.Fields(string(data))
		if e != nil || len(fields) != 3 || fields[0] != "0" || fields[1] == "0" || fields[1] != params[i] || fields[2] != "1" {
			return tool.ExecInput{}, "", 0, invalid
		}
	}
	groups, e := os.ReadFile("/proc/self/setgroups")
	if e != nil || strings.TrimSpace(string(groups)) != "deny" {
		return tool.ExecInput{}, "", 0, invalid
	}
	for _, fd := range []int{outputFD, errorFD} {
		var st unix.Stat_t
		flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if err != nil || flags&unix.O_ACCMODE != unix.O_WRONLY || unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFIFO {
			return tool.ExecInput{}, "", 0, invalid
		}
	}
	if sameLinuxObject(outputFD, errorFD) {
		return tool.ExecInput{}, "", 0, invalid
	}
	mask, e := strconv.ParseUint(params[2], 10, len(linuxMountTargets()))
	if e != nil {
		return tool.ExecInput{}, "", 0, invalid
	}
	// 宿主传入一份已打开的工作目录和与掩码等量的 O_PATH 来源。
	for fd := cwdFD; fd < sourceFD+bits.OnesCount32(uint32(mask)); fd++ {
		var st unix.Stat_t
		flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if err != nil || unix.Fstat(fd, &st) != nil || (fd == cwdFD && st.Mode&unix.S_IFMT != unix.S_IFDIR) || (fd >= sourceFD && flags&unix.O_PATH == 0) {
			return tool.ExecInput{}, "", 0, invalid
		}
	}
	input, e := tool.NewExecInput(params[5], params[4], 0)
	return input, params[3], uint32(mask), e
}

// runLinuxInit 只能在专属 PID 空间的早期入口调用，整个准备与派生过程锁定到同一线程。
func runLinuxInit() error {
	input, root, mask, err := linuxHandshake()
	if err != nil {
		return process.SandboxUnavailable
	}
	runtime.LockOSThread()
	if installLinuxView(root, input.Workdir(), mask) != nil ||
		unix.CloseRange(3, 1<<32-1, unix.CLOSE_RANGE_CLOEXEC) != nil ||
		dropLinuxPrivileges() != nil || installLinuxFilter() != nil {
		return sendLinuxFrame(controlFD, sandboxDenied, 0)
	}
	if err = sendLinuxFrame(controlFD, sandboxReady, 0); err != nil {
		return err
	}
	poll := []unix.PollFd{{Fd: controlFD, Events: unix.POLLIN}}
	if _, err = linuxPoll(poll, -1); err != nil || poll[0].Revents&unix.POLLHUP != 0 {
		return process.SandboxUnavailable
	}
	frame, _, err := readLinuxFrame(controlFD)
	if err != nil {
		return err
	}
	if frame == stopCommand {
		return sendLinuxFrame(controlFD, commandStopped, 0)
	}
	if frame != releaseCommand || checkLinuxCwd(input.Workdir()) != nil {
		return sendLinuxFrame(controlFD, sandboxDenied, 0)
	}
	if n, err := linuxPoll(poll, 0); err != nil || n != 0 {
		return sendLinuxFrame(controlFD, commandStopped, 0)
	}
	// 只允许系统只读目录内的 Shell，不能经链接把启动器指向工程或临时文件。
	shell, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		return sendLinuxFrame(controlFD, launchFailed, 0)
	}
	if dir := filepath.Dir(shell); dir != "/bin" && dir != "/usr/bin" {
		return sendLinuxFrame(controlFD, sandboxDenied, 0)
	}
	return superviseLinuxShell(input.Command())
}

// PID 1 是本空间内唯一的等待者。首进程终止时内核会停止仍在运行的其他后代。
func superviseLinuxShell(command string) error {
	pidfd := -1
	attr := syscall.ProcAttr{Env: linuxCommandEnvironment(), Files: []uintptr{0, outputFD, errorFD}, Sys: &syscall.SysProcAttr{Setpgid: true, PidFD: &pidfd}}
	pid, err := syscall.ForkExec("/bin/sh", []string{"/bin/sh", "-c", command}, &attr)
	_ = unix.Close(outputFD)
	_ = unix.Close(errorFD)
	if err != nil {
		return sendLinuxFrame(controlFD, launchFailed, 0)
	}
	if pidfd < 0 {
		return process.CleanupUnknown
	}
	defer func() { _ = unix.Close(pidfd) }()
	if err := sendLinuxFrame(controlFD, commandStarted, 0); err != nil {
		return err
	}
	fds := []unix.PollFd{{Fd: controlFD, Events: unix.POLLIN}, {Fd: int32(pidfd), Events: unix.POLLIN}}
	for {
		// pidfd 唤醒前台退出，周期性非阻塞等待仅用于回收提前成为孤儿的后代。
		if _, err := linuxPoll(fds, 100); err != nil {
			return err
		}
		if fds[0].Revents != 0 {
			kind, _, err := readLinuxFrame(controlFD)
			if err != nil || kind != stopCommand {
				return process.CleanupUnknown
			}
			if err := unix.Kill(-pid, unix.SIGTERM); err != nil && err != unix.ESRCH {
				return err
			}
		}
		for {
			var status unix.WaitStatus
			id, err := unix.Wait4(-1, &status, unix.WNOHANG, nil)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return err
			}
			if id == 0 {
				break
			}
			if id != pid {
				continue
			}
			if status.Signaled() {
				return sendLinuxFrame(controlFD, commandExited, 128+byte(status.Signal()))
			}
			if status.Exited() {
				return sendLinuxFrame(controlFD, commandExited, byte(status.ExitStatus()))
			}
			return process.CleanupUnknown
		}
	}
}
