//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 从受信根逐级打开并核对目录。后续解析使用同一个父目录句柄。
func trustedLinuxDirectory(path string) (*os.File, error) {
	f, err := openLinuxPath("/")
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd())
	rest := strings.TrimPrefix(path, "/")
	for {
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Uid != 0 || st.Mode&0022 != 0 {
			_ = f.Close()
			return nil, process.SandboxUnavailable
		}
		if rest == "" {
			return f, nil
		}
		var name string
		name, rest, _ = strings.Cut(rest, "/")
		fd, err = unix.Openat(fd, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		f = os.NewFile(uintptr(fd), path)
	}
}

// 只有已授权目录树内的映像可以由用户持有。额外公开的程序必须是指定系统安装文件。
func (b *linuxBubblewrap) verifyFiles(ctx context.Context, g *linuxGrant, table []linuxMount) error {
	for _, file := range []*os.File{b.rule, b.tool} {
		if err := verifyLinuxSystemFile(ctx, file.Name(), file, table, nil); err != nil {
			return err
		}
	}
	for _, source := range g.sources {
		if linuxDevice(source.target) != 0 {
			continue
		}
		if rel, ok := strings.CutPrefix(b.imagePath, source.path+"/"); ok {
			return verifyLinuxFile(b.image, source.file, rel, false)
		}
	}
	if b.imagePath != linuxPublicCLI {
		return process.SandboxUnavailable
	}
	return verifyLinuxSystemFile(ctx, linuxPublicCLI, b.image, table, g.check)
}

func verifyLinuxSystemFile(ctx context.Context, path string, file *os.File, table []linuxMount, check func(context.Context, *os.File) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := trustedLinuxDirectory(filepath.Dir(path))
	if err != nil {
		return process.SandboxUnavailable
	}
	defer dir.Close()
	if check != nil {
		if err := checkLinuxStorage(ctx, dir, check); err != nil {
			return err
		}
	}
	mid, err := mountID(int(file.Fd()))
	if err != nil || checkSourceMount(table, linuxSource{path, path, file, mid}) != nil {
		return process.SandboxUnavailable
	}
	return verifyLinuxFile(file, dir, filepath.Base(path), true)
}

func verifyLinuxFile(file, dir *os.File, relative string, system bool) error {
	fd := int(file.Fd())
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&06000 != 0 || st.Nlink != 1 {
		return process.SandboxUnavailable
	}
	if system && (st.Uid != 0 || st.Mode&0022 != 0 || file.Name() != linuxSystemRule && st.Mode&5 != 5) {
		return process.SandboxUnavailable
	}
	// O_PATH 不触发设备或管道的打开语义。通过本进程的固定句柄查询同一文件的扩展属性。
	if _, err := unix.Getxattr("/proc/self/fd/"+strconv.Itoa(fd), "security.capability", nil); err != unix.ENODATA {
		return process.SandboxUnavailable
	}
	current, err := unix.Openat2(int(dir.Fd()), relative, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return process.SandboxUnavailable
	}
	defer unix.Close(current)
	oldID, e := mountID(fd)
	id, err := mountID(current)
	if e != nil || err != nil || id != oldID || !sameLinuxObject(fd, current) {
		return process.SandboxUnavailable
	}
	return nil
}
