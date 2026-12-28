package stdio

import (
	"context"
	"os"
	"runtime"
	"syscall"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// Darwin 的 posix_spawn 可原子地关闭所有未列出的描述符。枚举父进程描述符后再启动
// 会留下并发打开的窗口。函数指针只绑定到系统库，配置和子进程不能指定符号。
type spawnAPI struct {
	attrInit, attrDestroy, filesInit, filesDestroy func(*uintptr) int32
	setFlags                                       func(*uintptr, int16) int32
	setGroup, changeDir                            func(*uintptr, int32) int32
	dup                                            func(*uintptr, int32, int32) int32
	spawn                                          func(*int32, *byte, *uintptr, *uintptr, **byte, **byte) int32
}

func bindSymbol[T any](target *T, symbol string) bool {
	addr, err := purego.Dlsym(purego.RTLD_DEFAULT, symbol)
	if err != nil {
		return false
	}
	purego.RegisterFunc(target, addr)
	return true
}

func (a *spawnAPI) bind() bool {
	return bindSymbol(&a.attrInit, "posix_spawnattr_init") && bindSymbol(&a.attrDestroy, "posix_spawnattr_destroy") &&
		bindSymbol(&a.filesInit, "posix_spawn_file_actions_init") && bindSymbol(&a.filesDestroy, "posix_spawn_file_actions_destroy") &&
		bindSymbol(&a.setFlags, "posix_spawnattr_setflags") && bindSymbol(&a.setGroup, "posix_spawnattr_setpgroup") &&
		bindSymbol(&a.changeDir, "posix_spawn_file_actions_addfchdir_np") &&
		bindSymbol(&a.dup, "posix_spawn_file_actions_adddup2") && bindSymbol(&a.spawn, "posix_spawn")
}

// 以挂起状态取得独立进程组。注册退出观察并复核接纳后才恢复子进程。
func spawnPaused(ctx context.Context, dir *os.File, argv, env []string, streams [3]*os.File) (int, error) {
	var api spawnAPI
	var attr, files uintptr
	if !api.bind() || api.attrInit(&attr) != 0 {
		return 0, errStart
	}
	defer api.attrDestroy(&attr)
	if api.filesInit(&files) != 0 {
		return 0, errStart
	}
	defer api.filesDestroy(&files)
	// 对应 Darwin sys/spawn.h 中的 SETPGROUP、START_SUSPENDED 和 CLOEXEC_DEFAULT。
	const setGroup, startSuspended, closeDefault = 0x2, 0x80, 0x4000
	if api.setFlags(&attr, setGroup|startSuspended|closeDefault) != 0 || api.setGroup(&attr, 0) != 0 ||
		api.changeDir(&files, int32(dir.Fd())) != 0 {
		return 0, errStart
	}
	for fd, f := range streams {
		if f.Fd() <= 2 || api.dup(&files, int32(f.Fd()), int32(fd)) != 0 {
			return 0, errStart
		}
	}
	args, err := syscall.SlicePtrFromStrings(argv)
	if err != nil {
		return 0, errStart
	}
	vars, err := syscall.SlicePtrFromStrings(env)
	if err != nil {
		return 0, errStart
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	var pid int32
	rc := api.spawn(&pid, args[0], &files, &attr, &args[0], &vars[0])
	runtime.KeepAlive(dir)
	runtime.KeepAlive(streams)
	if rc != 0 || pid <= 0 {
		return 0, errStart
	}
	return int(pid), nil
}

func registerExit(queue, pid int) error {
	event := unix.Kevent_t{Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_ONESHOT, Fflags: unix.NOTE_EXIT}
	if _, err := unix.Kevent(queue, []unix.Kevent_t{event}, nil, nil); err != nil {
		return errStart
	}
	return nil
}
