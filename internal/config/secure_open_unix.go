//go:build darwin || linux

package config

import (
	"os"

	"golang.org/x/sys/unix"
)

func openConfigFileNoFollow(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

// SecureOpenSupported 表示构建包含安全配置打开适配，不检查运行环境。
const SecureOpenSupported = true
