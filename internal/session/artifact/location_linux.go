package artifact

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// CheckPrivateLocation 对照已加载的配置或独立索引位置与本次实际来源。
// 缺失目标只核对最近的已有祖先，不读取正文，也不创建目录。
func CheckPrivateLocation(source *os.File, path string, expected os.FileInfo) error {
	parent := filepath.Dir(path)
	for {
		dir, err := openDirectoryPath(parent, false)
		if errors.Is(err, os.ErrNotExist) && expected == nil && parent != filepath.Dir(parent) {
			parent = filepath.Dir(parent)
			continue
		}
		if err != nil {
			return errUnsafeLayout
		}
		defer func() { _ = dir.Close() }()
		if inside, err := descendsFrom(dir, source); err != nil || inside {
			return errUnsafeLayout
		}
		if parent != filepath.Dir(path) {
			return nil
		}
		fd, err := unix.Openat(int(dir.Fd()), filepath.Base(path), unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if errors.Is(err, os.ErrNotExist) && expected == nil {
			return nil
		}
		if err != nil {
			return errUnsafeLayout
		}
		f := os.NewFile(uintptr(fd), "private-file")
		defer func() { _ = f.Close() }()
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
			return errUnsafeLayout
		}
		if expected != nil {
			info, err := f.Stat()
			if err != nil || !os.SameFile(expected, info) {
				return errUnsafeLayout
			}
		}
		return nil
	}
}
