package main

import (
	"context"
	"io"
	"math"

	"golang.org/x/sys/unix"
)

// PollFd.Fd 是有符号 32 位描述符，不受 select 的集合长度限制。
const maxPipeWaitFD = math.MaxInt32

func (pipe *singlePipe) waitReady(wake int, events int16) error {
	fds := []unix.PollFd{{Fd: int32(pipe.fd), Events: events}, {Fd: int32(wake), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, -1)
	if err != nil {
		return err
	}
	if n == 0 {
		return io.ErrNoProgress
	}
	if (fds[0].Revents|fds[1].Revents)&unix.POLLNVAL != 0 {
		return unix.EBADF
	}
	if fds[1].Revents&(unix.POLLIN|unix.POLLHUP) != 0 {
		return context.Canceled
	}
	// 首次挂断后由真实读写区分剩余数据、EOF 和断管。仅在没有进度且持续挂断时停止。
	hungUp := fds[0].Revents&(unix.POLLHUP|unix.POLLERR) != 0
	if hungUp && pipe.hungUp {
		return io.ErrClosedPipe
	}
	pipe.hungUp = hungUp
	return nil
}
