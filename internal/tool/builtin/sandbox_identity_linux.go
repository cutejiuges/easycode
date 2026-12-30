//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"encoding/binary"
	"os"

	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

func setLinuxIdentityOptions(fd, value int) error {
	for _, opt := range []int{unix.SO_PASSCRED, unix.SO_PASSPIDFD} {
		if e := unix.SetsockoptInt(fd, unix.SOL_SOCKET, opt, value); e != nil {
			return e
		}
	}
	return nil
}

// 只接收第一条消息的内核附件。异常消息同样需要归还已安装的描述符。
func readLinuxIdentity(fd int) (int, int, error) {
	var data [2]byte
	var oob [128]byte
	n, size, flags, _, err := unix.Recvmsg(fd, data[:], oob[:], unix.MSG_CMSG_CLOEXEC)
	if err != nil {
		return 0, -1, err
	}
	msgs, err := unix.ParseSocketControlMessage(oob[:size])
	valid := err == nil && n == 2 && data == [2]byte{innerIdentity, 0} && flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) == 0 && len(msgs) == 2
	var cred *unix.Ucred
	pidfd := -1
	for _, m := range msgs {
		if m.Header.Level != unix.SOL_SOCKET {
			valid = false
			continue
		}
		switch m.Header.Type {
		case unix.SCM_CREDENTIALS:
			cred, err = unix.ParseUnixCredentials(&m)
			valid = valid && err == nil
		case unix.SCM_PIDFD:
			if len(m.Data) != 4 {
				valid = false
				continue
			}
			next := int(int32(binary.NativeEndian.Uint32(m.Data)))
			if pidfd >= 0 {
				_ = unix.Close(pidfd)
				valid = false
			}
			pidfd = next
		case unix.SCM_RIGHTS:
			rights, _ := unix.ParseUnixRights(&m)
			for _, other := range rights {
				_ = unix.Close(other)
			}
			valid = false
		default:
			valid = false
		}
	}
	if !valid || cred == nil || cred.Pid <= 1 || cred.Uid != uint32(os.Getuid()) || cred.Gid != uint32(os.Getgid()) || pidfd < 3 {
		if pidfd >= 0 {
			_ = unix.Close(pidfd)
		}
		return 0, -1, process.SandboxUnavailable
	}
	return int(cred.Pid), pidfd, nil
}

func linuxAlive(pidfd int) bool {
	if pidfd < 0 {
		return false
	}
	n, e := linuxPoll([]unix.PollFd{{Fd: int32(pidfd), Events: unix.POLLIN}}, 0)
	return e == nil && n == 0
}

func (b *linuxBubblewrap) handoff(ctx context.Context, p *linuxProcess, fds []unix.PollFd) error {
	if _, err := linuxPoll(fds, -1); err != nil || fds[0].Revents != 0 || fds[1].Revents != unix.POLLIN {
		return process.SandboxUnavailable
	}
	pid, fd, err := readLinuxIdentity(p.control)
	if err != nil {
		return err
	}
	b.pid = pid
	if setLinuxIdentityOptions(p.control, 0) != nil || !linuxAlive(fd) || b.verifyInner(p) != nil {
		_ = unix.Close(fd)
		return process.SandboxUnavailable
	}
	// 内层在等准备帧。核对后仍须排除重复通知和任一端退出，才可向已确认身份探测信号权限。
	if n, e := linuxPoll(fds, 0); e != nil || n != 0 || !linuxAlive(fd) || unix.PidfdSendSignal(fd, 0, nil, 0) != nil {
		_ = unix.Close(fd)
		return process.SandboxUnavailable
	}
	if !b.inner.CompareAndSwap(0, int64(fd)) {
		// 强停已登记，观察者仍负责等待迟到的已核验身份，不能只等待外层。
		defer unix.Close(fd)
		_ = unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0)
		if _, err := linuxPoll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, -1); err != nil {
			return process.CleanupUnknown
		}
		return process.SandboxUnavailable
	}
	// 整个读根移动后，旧目录句柄仍能打开相同程序。发送正文前必须确认读根仍在授权位置。
	if err := p.verifySources(ctx); err != nil {
		return err
	}
	if n, err := linuxPoll(fds, 0); err != nil || n != 0 || !linuxAlive(fd) {
		return process.SandboxUnavailable
	}
	return ctx.Err()
}
