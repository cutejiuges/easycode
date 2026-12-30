//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"

	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 仅本次调用使用的定长控制帧，与用户双流、持久化记录完全分离。
const (
	sandboxReady byte = iota + 1
	releaseCommand
	commandStarted
	commandExited
	sandboxDenied
	launchFailed
	stopCommand
	commandStopped
	innerIdentity
)

const (
	releaseSent uint32 = 1 << iota
	stopRequested
)

// 准备和放行帧由观察者独占。所有者可能先接纳停止，也可能在放行写入后才停止。
// 已获许可时只由后到的一方发一次停止帧，避免跨协程抢写、丢失停止或倒置帧序。
func (p *linuxProcess) recordControlEvent(event uint32) error {
	const both = releaseSent | stopRequested
	before := p.controlEvents.Or(event)
	if before != both && before|event == both {
		return sendLinuxFrame(p.control, stopCommand, 0)
	}
	return nil
}

func linuxPoll(fds []unix.PollFd, ms int) (int, error) {
	for {
		n, err := unix.Poll(fds, ms)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return 0, err
		}
		for _, f := range fds {
			if f.Revents&(unix.POLLNVAL|unix.POLLERR) != 0 {
				return 0, process.CleanupUnknown
			}
		}
		return n, nil
	}
}
func sendLinuxFrame(fd int, kind, value byte) error {
	n, err := unix.Write(fd, []byte{kind, value})
	if err != nil || n != 2 {
		return process.CleanupUnknown
	}
	return nil
}

func readLinuxFrame(fd int) (byte, byte, error) {
	var buf [3]byte
	n, err := unix.Read(fd, buf[:])
	if err != nil {
		return 0, 0, err
	}
	if n == 0 {
		return 0, 0, nil
	}
	if n != 2 || buf[0] == 0 || (buf[0] != commandExited && buf[1] != 0) {
		return 0, 0, process.CleanupUnknown
	}
	return buf[0], buf[1], nil
}

// 在收到就绪通知后复查宿主来源。失联时关闭写方向，仍以 pidfd 确认退出。
func (p *linuxProcess) ObserveExit(ctx context.Context, tryRelease func() bool, started, draining func()) error {
	fds := []unix.PollFd{{Fd: int32(p.pidfd), Events: unix.POLLIN}, {Fd: int32(p.control), Events: unix.POLLIN}}
	if _, err := linuxPoll(fds, 0); err != nil || fds[0].Revents != 0 {
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
		// 还没有授予准备许可，用户命令确定未启动。最终等待仍核实辅助进程回收。
		p.failure = process.SandboxUnavailable
		return nil
	}
	if b := p.distro; b != nil {
		if p.grant.evidence != nil {
			p.grant.evidence.Stage = CheckHandoff
		}
		if err := b.handoff(ctx, p, fds); err != nil {
			_ = unix.Shutdown(p.control, unix.SHUT_WR)
			p.failure = process.SandboxUnavailable
			if err == process.CleanupUnknown {
				return err
			}
			if err == process.UnsafeLayout || err == ctx.Err() {
				p.failure = err
			}
			return nil
		}
	}
	if p.grant.evidence != nil {
		p.grant.evidence.Stage = CheckPreparation
	}
	if n, err := unix.Write(p.control, p.prepare); err != nil || n != len(p.prepare) {
		p.failure = process.SandboxUnavailable
		_ = unix.Shutdown(p.control, unix.SHUT_WR)
	}
	p.prepare = nil
	for {
		if _, err := linuxPoll(fds, -1); err != nil {
			return err
		}
		// 首进程已退出时，队列内可能还同时留有启动和退出两个回执。
		if fds[1].Revents != 0 {
			kind, value, err := readLinuxFrame(p.control)
			if err == unix.EINTR || err == unix.EAGAIN {
				continue
			}
			if err != nil {
				return err
			}
			if kind == 0 {
				fds[1].Fd = -1
				if p.phase == 0 || p.phase == sandboxReady {
					p.failure = process.SandboxUnavailable
				}
				if p.phase == releaseCommand || p.phase == commandStarted {
					// KILL 的关闭也会表现为 EOF，最终 Wait 依据真实信号判定。
					_ = unix.Shutdown(p.control, unix.SHUT_WR)
					return nil
				}
			} else {
				if err := p.advance(ctx, kind, value, tryRelease); err != nil {
					return err
				}
				switch kind {
				case commandStarted:
					started()
				case commandExited:
					draining()
				}
				continue
			}
		}
		if fds[0].Revents != 0 {
			return nil
		}
	}
}

func (p *linuxProcess) advance(ctx context.Context, kind, value byte, tryRelease func() bool) error {
	switch {
	case p.phase == 0 && kind == sandboxReady:
		p.phase = sandboxReady
		if p.grant.evidence != nil {
			p.grant.evidence.Stage = CheckView
		}
		if p.failure == nil {
			p.failure = p.verifySources(ctx)
		}
		if b := p.distro; b != nil && p.failure == nil {
			if b.verifyView(p.grant) != nil || !linuxAlive(int(b.inner.Load())) || !linuxAlive(p.pidfd) {
				p.failure = process.SandboxUnavailable
			}
		}
		if p.failure != nil || !tryRelease() {
			// 宽限期可能在来源复核时已耗尽。迟到的转发不能覆盖 pidfd 与 Wait 的停止证据。
			if sendLinuxFrame(p.control, stopCommand, 0) != nil {
				_ = unix.Shutdown(p.control, unix.SHUT_WR)
			}
			return nil
		}
		if p.grant.evidence != nil {
			p.grant.evidence.Stage = CheckLaunch
		}
		p.phase = releaseCommand
		if err := sendLinuxFrame(p.control, releaseCommand, 0); err != nil {
			return err
		}
		_ = p.recordControlEvent(releaseSent)
		return nil
	case (p.phase == 0 || p.phase == releaseCommand) && kind == sandboxDenied:
	case p.phase == releaseCommand && (kind == commandStarted || kind == launchFailed):
	case p.phase == commandStarted && kind == commandExited:
		p.code = int(value)
	case kind == commandStopped && (p.phase == sandboxReady || p.phase == releaseCommand):
	default:
		return process.CleanupUnknown
	}
	p.phase = kind
	return nil
}
