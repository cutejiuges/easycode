//go:build linux && (amd64 || arm64)

package linuxinstall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"strconv"

	"easycode/internal/executor/linuxfs"
	"golang.org/x/sys/unix"
)

// Install 只允许显式命令安装正在运行的映像，不从参数、工作区或 PATH 选择来源。
func Install(ctx context.Context) Result {
	if ctx.Err() != nil || !OrdinaryCaller() {
		return Refused
	}
	image, err := os.Open("/proc/self/exe")
	if err != nil {
		return Refused
	}
	defer image.Close()
	return publish(ctx, image, os.Getenv("HOME"), (*os.File).Sync)
}

// publish 的最后一次取消检查是接纳点。接纳后即使调用者取消，也要确认真实的落盘结果。
func publish(ctx context.Context, image *os.File, home string, syncFile func(*os.File) error) (result Result) {
	src, err := linuxfs.Regular(image, 1)
	if err != nil || src.Size <= 0 || ctx.Err() != nil {
		return Refused
	}
	table, err := linuxfs.ReadMounts("self")
	if err != nil {
		return Refused
	}
	dir, err := openBin(home, table, true)
	if err != nil {
		return Refused
	}
	defer dir.Close()
	fd := int(dir.Fd())
	var fs unix.Statfs_t
	if unix.Fstatfs(fd, &fs) != nil || fs.Flags&unix.ST_NOEXEC != 0 {
		return Refused
	}
	existing, err := unix.Openat(fd, program, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err == nil {
		defer unix.Close(existing)
		if _, ok := userProgram(image, dir); ok && linuxfs.SameEntry(existing, int(image.Fd())) {
			return AlreadyInstalled
		}
		return Occupied
	}
	if err != unix.ENOENT {
		return Refused
	}
	tmp, err := unix.Openat(fd, ".", unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, 0600)
	if err != nil {
		return Refused
	}
	staged := os.NewFile(uintptr(tmp), "anonymous")
	defer func() {
		if staged != nil && staged.Close() != nil {
			result = Unknown
		}
	}()
	if !copyImage(ctx, image, staged, src.Size) || staged.Chmod(0700) != nil || syncFile(staged) != nil {
		return Refused
	}
	info, err := linuxfs.Regular(staged, 0)
	if err != nil || info.Uid != uint32(os.Geteuid()) || info.Mode&07777 != 0700 || info.Size != src.Size {
		return Refused
	}
	// 固定只读身份使写端关闭后仍能复核同一对象。仅跟随本进程持有的内核句柄。
	link := "/proc/self/fd/" + strconv.Itoa(tmp)
	held, err := unix.Open(link, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return Refused
	}
	pin := os.NewFile(uintptr(held), program)
	defer pin.Close()
	if !linuxfs.SameEntry(held, tmp) || !sameDirectory(dir, home) || ctx.Err() != nil {
		return Refused
	}
	if err = unix.Linkat(unix.AT_FDCWD, link, fd, program, unix.AT_SYMLINK_FOLLOW); err != nil {
		if err == unix.EEXIST {
			return Occupied
		}
		return Refused
	}
	syncErr := syncFile(dir)
	closeErr := staged.Close()
	staged = nil
	if syncErr != nil || closeErr != nil || !sameDirectory(dir, home) {
		return Unknown
	}
	confirmed, ok := userProgram(pin, dir)
	if !ok || confirmed.Mode&07777 != 0700 {
		return Unknown
	}
	return Installed
}

func sameDirectory(original *os.File, home string) bool {
	table, err := linuxfs.ReadMounts("self")
	if err != nil {
		return false
	}
	current, err := openBin(home, table, false)
	if err != nil {
		return false
	}
	defer current.Close()
	return linuxfs.SameEntry(int(original.Fd()), int(current.Fd()))
}

// 只在安装时分块核对源与暂存内容，不在每次执行时重读整份程序。
func copyImage(ctx context.Context, image, staged *os.File, size int64) bool {
	want, got := sha256.New(), sha256.New()
	buf := make([]byte, 128<<10)
	for _, step := range []struct {
		from *os.File
		to   io.Writer
	}{{image, io.MultiWriter(staged, want)}, {staged, got}} {
		r := io.NewSectionReader(step.from, 0, size)
		for remaining := size; remaining > 0; {
			if ctx.Err() != nil {
				return false
			}
			n, err := r.Read(buf)
			if err != nil || n == 0 {
				return false
			}
			if wrote, e := step.to.Write(buf[:n]); e != nil || wrote != n {
				return false
			}
			remaining -= int64(n)
		}
	}
	return bytes.Equal(want.Sum(nil), got.Sum(nil))
}
