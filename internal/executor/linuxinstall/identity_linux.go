//go:build linux && (amd64 || arm64)

package linuxinstall

import (
	"os"
	"path/filepath"
	"strings"

	"easycode/internal/executor/linuxfs"
	"golang.org/x/sys/unix"
)

// OrdinaryCaller 要求单一普通身份且没有进程能力。
func OrdinaryCaller() bool {
	r, u, s := unix.Getresuid()
	rg, g, sg := unix.Getresgid()
	if u == 0 || g == 0 || r != u || s != u || rg != g || sg != g {
		return false
	}
	groups, err := unix.Getgroups()
	if err != nil {
		return false
	}
	for _, group := range groups {
		if group == 0 {
			return false
		}
	}
	var caps [2]unix.CapUserData
	return unix.Capget(&unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}, &caps[0]) == nil && caps == [2]unix.CapUserData{}
}

const program = "easycode"
const layout = "/.local/bin/" + program

// OpenUserProgram 从已固定的运行映像定位安装目录。返回的目录由执行者持有并核对私有存储。
func OpenUserProgram(path string, image *os.File, table linuxfs.Mounts) (*os.File, error) {
	home, ok := strings.CutSuffix(path, layout)
	if !ok {
		return nil, os.ErrPermission
	}
	dir, err := openBin(home, table, false)
	if err != nil {
		return nil, err
	}
	if _, ok := userProgram(image, dir); !ok {
		_ = dir.Close()
		return nil, os.ErrPermission
	}
	return dir, nil
}

func userProgram(image, dir *os.File) (unix.Stat_t, bool) {
	st, err := linuxfs.VerifyFile(image, dir, program)
	return st, err == nil && st.Uid == uint32(os.Geteuid()) && st.Mode&0522 == 0500
}

func openBin(home string, table linuxfs.Mounts, create bool) (*os.File, error) {
	if !filepath.IsAbs(home) || home == "/" || filepath.Clean(home) != home {
		return nil, os.ErrPermission
	}
	dir, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	uid := uint32(os.Geteuid())
	if !safeDirectory(dir, 0, false) {
		_ = dir.Close()
		return nil, os.ErrPermission
	}
	rest := home[1:]
	for rest != "" {
		var component string
		component, rest, _ = strings.Cut(rest, "/")
		dir, err = descend(dir, component, uid, rest != "", false)
		if err != nil {
			return nil, err
		}
	}
	id, err := linuxfs.MountID(int(dir.Fd()))
	if err != nil || !table.Allows(home+layout, id, false) {
		_ = dir.Close()
		return nil, os.ErrPermission
	}
	for _, component := range []string{".local", "bin"} {
		dir, err = descend(dir, component, uid, false, create)
		if err != nil {
			return nil, err
		}
		actual, e := linuxfs.MountID(int(dir.Fd()))
		if e != nil || actual != id {
			_ = dir.Close()
			return nil, os.ErrPermission
		}
	}
	return dir, nil
}

func safeDirectory(dir *os.File, uid uint32, allowRoot bool) bool {
	var st unix.Stat_t
	return unix.Fstat(int(dir.Fd()), &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR && st.Mode&0022 == 0 && (st.Uid == uid || allowRoot && st.Uid == 0)
}

// descend 接管父目录，仅在安装阶段按需创建最后两级，并同步新目录项。
func descend(parent *os.File, name string, uid uint32, ancestor, create bool) (*os.File, error) {
	defer parent.Close()
	fd := int(parent.Fd())
	flags := unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if ancestor {
		flags |= unix.O_PATH
	}
	child, err := unix.Openat(fd, name, flags, 0)
	if err == unix.ENOENT && create {
		if err = unix.Mkdirat(fd, name, 0700); err != nil && err != unix.EEXIST {
			return nil, err
		}
		if err = parent.Sync(); err != nil {
			return nil, err
		}
		child, err = unix.Openat(fd, name, flags, 0)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(child), filepath.Join(parent.Name(), name))
	if !safeDirectory(f, uid, ancestor) {
		_ = f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}
