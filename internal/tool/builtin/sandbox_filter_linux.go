//go:build linux && (amd64 || arm64)

package builtin

import (
	"runtime"
	"unsafe"

	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 锁定 UID 0 的特殊待遇和身份切换规则。先清除能力上限，最后交还当前能力。
func dropLinuxPrivileges() error {
	const secureBits = 1 | 2 | 4 | 8
	if unix.Prctl(unix.PR_SET_SECUREBITS, secureBits, 0, 0, 0) != nil {
		return process.SandboxUnavailable
	}
	for i := uintptr(0); i < 64; i++ {
		err := unix.Prctl(unix.PR_CAPBSET_DROP, i, 0, 0, 0)
		if err == unix.EINVAL {
			break
		}
		if err != nil {
			return err
		}
		if v, e := unix.PrctlRetInt(unix.PR_CAPBSET_READ, i, 0, 0, 0); e != nil || v != 0 {
			return process.SandboxUnavailable
		}
	}
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return err
	}
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capset(&hdr, &caps[0]); err != nil {
		return err
	}
	if err := unix.Capget(&hdr, &caps[0]); err != nil || caps != [2]unix.CapUserData{} {
		return process.SandboxUnavailable
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if v, e := unix.PrctlRetInt(unix.PR_GET_SECUREBITS, 0, 0, 0, 0); e != nil || v != secureBits {
		return process.SandboxUnavailable
	}
	if v, e := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0); e != nil || v != 1 {
		return process.SandboxUnavailable
	}
	return nil
}

// 本机 seccomp_data 先是调用号，再是 ABI、指令地址、六个 64 位参数。
// 只允许常规线程或同空间子进程。扩展参数结构不能在经典 BPF 内安全解引用。
func installLinuxFilter() error {
	const (
		load       = unix.BPF_LD | unix.BPF_W | unix.BPF_ABS
		equal      = unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K
		ret        = unix.BPF_RET | unix.BPF_K
		allow      = unix.SECCOMP_RET_ALLOW
		reject     = unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)
		cloneFlags = 0xff | unix.CLONE_VM | unix.CLONE_FS | unix.CLONE_FILES | unix.CLONE_SIGHAND | unix.CLONE_PIDFD | unix.CLONE_VFORK | unix.CLONE_THREAD | unix.CLONE_SYSVSEM | unix.CLONE_SETTLS | unix.CLONE_PARENT_SETTID | unix.CLONE_CHILD_SETTID | unix.CLONE_CHILD_CLEARTID
	)
	auditArch, extra := linuxABI()
	program := []unix.SockFilter{
		{Code: load, K: 4},
		{Code: equal, K: auditArch, Jt: 1},
		{Code: ret, K: unix.SECCOMP_RET_KILL_PROCESS},
		{Code: load, K: 0},
		{Code: equal, K: unix.SYS_CLONE3, Jf: 1},
		{Code: ret, K: unix.SECCOMP_RET_ERRNO | uint32(unix.ENOSYS)},
		{Code: equal, K: unix.SYS_CLONE, Jf: 6},
		{Code: load, K: 20},
		{Code: equal, K: 0, Jf: 3},
		{Code: load, K: 16},
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: ^uint32(cloneFlags), Jt: 1},
		{Code: ret, K: allow},
		{Code: ret, K: reject},
	}
	// 未列出的调用（包括 x32、套接字、挂载、跨进程内存、密钥服务与 io_uring）一律拒绝。
	calls := []uint32{
		unix.SYS_READ, unix.SYS_WRITE, unix.SYS_READV, unix.SYS_WRITEV,
		unix.SYS_CLOSE, unix.SYS_CLOSE_RANGE, unix.SYS_OPENAT, unix.SYS_OPENAT2,
		unix.SYS_FSTAT, unix.SYS_NEWFSTATAT, unix.SYS_STATX, unix.SYS_FSTATFS,
		unix.SYS_STATFS, unix.SYS_LSEEK, unix.SYS_PREAD64, unix.SYS_PWRITE64,
		unix.SYS_PREADV, unix.SYS_PWRITEV, unix.SYS_PREADV2, unix.SYS_PWRITEV2,
		unix.SYS_DUP, unix.SYS_DUP3, unix.SYS_PIPE2, unix.SYS_FCNTL,
		unix.SYS_IOCTL, unix.SYS_FLOCK, unix.SYS_FTRUNCATE, unix.SYS_TRUNCATE,
		unix.SYS_FALLOCATE, unix.SYS_FCHMOD, unix.SYS_FCHMODAT, unix.SYS_FCHMODAT2,
		unix.SYS_FCHOWN, unix.SYS_FCHOWNAT, unix.SYS_FACCESSAT, unix.SYS_FACCESSAT2,
		unix.SYS_FSYNC, unix.SYS_FDATASYNC, unix.SYS_UMASK, unix.SYS_GETDENTS64,
		unix.SYS_MKDIRAT, unix.SYS_UNLINKAT, unix.SYS_LINKAT, unix.SYS_SYMLINKAT,
		unix.SYS_READLINKAT, unix.SYS_RENAMEAT, unix.SYS_RENAMEAT2, unix.SYS_UTIMENSAT,
		unix.SYS_CHDIR, unix.SYS_FCHDIR, unix.SYS_GETCWD, unix.SYS_COPY_FILE_RANGE,
		unix.SYS_SENDFILE, unix.SYS_SPLICE, unix.SYS_TEE, unix.SYS_GETXATTR,
		unix.SYS_LGETXATTR, unix.SYS_FGETXATTR, unix.SYS_LISTXATTR, unix.SYS_FLISTXATTR,
		unix.SYS_LLISTXATTR, unix.SYS_GETRANDOM, unix.SYS_BRK, unix.SYS_MREMAP,
		unix.SYS_MADVISE, unix.SYS_MMAP, unix.SYS_MPROTECT, unix.SYS_MUNMAP,
		unix.SYS_MSYNC, unix.SYS_MINCORE, unix.SYS_MEMBARRIER, unix.SYS_MEMFD_CREATE,
		unix.SYS_GETPID, unix.SYS_GETTID, unix.SYS_GETPPID, unix.SYS_GETUID,
		unix.SYS_GETGID, unix.SYS_GETEUID, unix.SYS_GETEGID, unix.SYS_GETGROUPS,
		unix.SYS_SETPGID, unix.SYS_GETPGID, unix.SYS_GETSID, unix.SYS_SETSID,
		unix.SYS_UNAME, unix.SYS_SYSINFO, unix.SYS_GETRLIMIT, unix.SYS_PRLIMIT64,
		unix.SYS_GETRUSAGE, unix.SYS_TIMES, unix.SYS_GETTIMEOFDAY, unix.SYS_CLOCK_GETTIME,
		unix.SYS_CLOCK_GETRES, unix.SYS_NANOSLEEP, unix.SYS_CLOCK_NANOSLEEP, unix.SYS_SETITIMER,
		unix.SYS_GETITIMER, unix.SYS_SCHED_GETAFFINITY, unix.SYS_SCHED_YIELD, unix.SYS_FUTEX,
		unix.SYS_FUTEX_WAITV, unix.SYS_SET_TID_ADDRESS, unix.SYS_SET_ROBUST_LIST, unix.SYS_RSEQ,
		unix.SYS_SIGALTSTACK, unix.SYS_RT_SIGPROCMASK, unix.SYS_RT_SIGRETURN, unix.SYS_RT_SIGACTION,
		unix.SYS_RT_SIGPENDING, unix.SYS_RT_SIGSUSPEND, unix.SYS_RT_SIGTIMEDWAIT, unix.SYS_TGKILL,
		unix.SYS_TKILL, unix.SYS_KILL, unix.SYS_WAIT4, unix.SYS_WAITID,
		unix.SYS_EXECVE, unix.SYS_EXECVEAT, unix.SYS_EXIT, unix.SYS_EXIT_GROUP,
		unix.SYS_PPOLL, unix.SYS_PSELECT6, unix.SYS_EPOLL_CREATE1, unix.SYS_EPOLL_CTL,
		unix.SYS_EPOLL_PWAIT, unix.SYS_EVENTFD2, unix.SYS_TIMERFD_CREATE, unix.SYS_TIMERFD_SETTIME,
		unix.SYS_TIMERFD_GETTIME, unix.SYS_INOTIFY_INIT1, unix.SYS_INOTIFY_ADD_WATCH, unix.SYS_INOTIFY_RM_WATCH,
		unix.SYS_RESTART_SYSCALL,
	}
	for _, nr := range append(calls, extra...) {
		program = append(program, unix.SockFilter{Code: equal, K: nr, Jf: 1}, unix.SockFilter{Code: ret, K: allow})
	}
	program = append(program, unix.SockFilter{Code: ret, K: reject})
	f := unix.SockFprog{Len: uint16(len(program)), Filter: &program[0]}
	err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&f)), 0, 0)
	runtime.KeepAlive(program)
	return err
}
