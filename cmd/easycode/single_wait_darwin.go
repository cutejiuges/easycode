package main

import "golang.org/x/sys/unix"

// Darwin 的 poll 可能漏报命名 FIFO 的对端关闭。select 同时观察数据端和唤醒端。
const maxPipeWaitFD = unix.FD_SETSIZE - 1

func (pipe *singlePipe) waitReady(wake int, events int16) error {
	var read, write unix.FdSet
	read.Set(wake)
	if events == unix.POLLIN {
		read.Set(pipe.fd)
	} else {
		write.Set(pipe.fd)
	}
	_, err := unix.Select(max(pipe.fd, wake)+1, &read, &write, nil, nil)
	return err
}
