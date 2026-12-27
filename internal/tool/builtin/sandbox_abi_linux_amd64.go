package builtin

import "golang.org/x/sys/unix"

// x86-64 同时保留该 ABI 上的传统文件及进程调用。
func linuxABI() (uint32, []uint32) {
	return unix.AUDIT_ARCH_X86_64, []uint32{unix.SYS_ACCESS, unix.SYS_ARCH_PRCTL, unix.SYS_CHMOD, unix.SYS_CHOWN,
		unix.SYS_CREAT, unix.SYS_DUP2, unix.SYS_FORK, unix.SYS_GETDENTS,
		unix.SYS_GETPGRP, unix.SYS_LCHOWN, unix.SYS_LINK, unix.SYS_LSTAT,
		unix.SYS_MKDIR, unix.SYS_OPEN, unix.SYS_PIPE, unix.SYS_POLL,
		unix.SYS_READLINK, unix.SYS_RENAME, unix.SYS_RMDIR, unix.SYS_SELECT,
		unix.SYS_STAT, unix.SYS_SYMLINK, unix.SYS_TIME, unix.SYS_UNLINK,
		unix.SYS_UTIME, unix.SYS_UTIMES, unix.SYS_VFORK, unix.SYS_EPOLL_WAIT,
		unix.SYS_ALARM, unix.SYS_PAUSE}
}
