//go:build linux && (amd64 || arm64)

package linuxfs

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// SameEntry 还要求是同一挂载，不能按 inode 接受另一处绑定。
func SameEntry(a, b int) bool {
	left, e := MountID(a)
	right, err := MountID(b)
	return e == nil && err == nil && left == right && SameObject(a, b)
}

// Regular 在固定对象上检查类型、链接数、特殊权限及文件能力。匿名暂存的链接数为零。
func Regular(file *os.File, links uint64) (unix.Stat_t, error) {
	fd := int(file.Fd())
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&06000 != 0 || uint64(st.Nlink) != links {
		return st, os.ErrPermission
	}
	// O_PATH 不触发设备或管道的打开语义，通过固定句柄查询同一文件的扩展属性。
	if _, err := unix.Getxattr("/proc/self/fd/"+strconv.Itoa(fd), "security.capability", nil); err != unix.ENODATA {
		return st, os.ErrPermission
	}
	return st, nil
}

// VerifyFile 限定相对目录、挂载和实际映像，拒绝所有链接与身份替换。
func VerifyFile(file, dir *os.File, relative string) (unix.Stat_t, error) {
	st, err := Regular(file, 1)
	if err != nil {
		return st, err
	}
	current, err := unix.Openat2(int(dir.Fd()), relative, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return st, err
	}
	defer unix.Close(current)
	if !SameEntry(int(file.Fd()), current) {
		return st, os.ErrPermission
	}
	return st, nil
}
