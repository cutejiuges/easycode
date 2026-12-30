//go:build linux && (amd64 || arm64)

package builtin

import (
	"os"
	"path/filepath"

	"easycode/internal/executor/linuxfs"
	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 在辅助进程自己的挂载空间内重新取得来源。旧空间的 FD 只能用作身份依据。
func cloneLinuxSource(table linuxfs.Mounts, target, path string, held int) (int, error) {
	file, err := openLinuxPath(path)
	if err != nil {
		return -1, err
	}
	defer func() { _ = file.Close() }()
	fd := int(file.Fd())
	mid, err := linuxfs.MountID(fd)
	src := linuxSource{target, path, file, mid}
	if err != nil || !linuxfs.SameObject(held, fd) || checkSourceMount(table, src) != nil {
		return -1, process.SandboxUnavailable
	}
	m, err := unix.OpenTree(fd, "", unix.OPEN_TREE_CLONE|unix.OPEN_TREE_CLOEXEC|unix.AT_EMPTY_PATH)
	if err != nil {
		return -1, err
	}
	flags := uint64(unix.MOUNT_ATTR_NOSUID)
	if target != "/workspace" {
		flags |= unix.MOUNT_ATTR_RDONLY
	}
	if linuxDevice(target) == 0 {
		flags |= unix.MOUNT_ATTR_NODEV
	}
	if err = unix.MountSetattr(m, "", unix.AT_EMPTY_PATH, &unix.MountAttr{Attr_set: flags}); err != nil {
		_ = unix.Close(m)
		return -1, err
	}
	return m, nil
}

type privateMount struct {
	target   string
	fd, held int
}

func (m privateMount) attach() error {
	target := "/tmp" + m.target
	var err error
	want := int64(unix.ST_NOSUID)
	if m.target != "/workspace" {
		want |= unix.ST_RDONLY
	}
	if linuxDevice(m.target) == 0 {
		want |= unix.ST_NODEV
		err = unix.Mkdir(target, 0755)
	} else {
		var file *os.File
		file, err = os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			err = file.Close()
		}
	}
	if err != nil {
		return err
	}
	if err = unix.MoveMount(m.fd, "", unix.AT_FDCWD, target, unix.MOVE_MOUNT_F_EMPTY_PATH); err != nil {
		return err
	}
	f, err := openLinuxPath(target)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	fd := int(f.Fd())
	var st unix.Statfs_t
	if !linuxfs.SameObject(m.held, fd) || unix.Fstatfs(fd, &st) != nil || st.Flags&want != want {
		return process.SandboxUnavailable
	}
	if m.target == "/workspace" && st.Flags&unix.ST_RDONLY != 0 {
		return process.SandboxUnavailable
	}
	return nil
}

// 所有挂载目标仅在私有 tmpfs 中创建。先克隆再覆盖 /tmp，允许工作区本身位于宿主临时目录。
func installLinuxView(root, workdir string, mask uint32) error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return err
	}
	table, err := linuxfs.ReadMounts("self")
	if err != nil {
		return err
	}
	var mounts []privateMount
	defer func() {
		for _, m := range mounts {
			_ = unix.Close(m.fd)
			_ = unix.Close(m.held)
		}
	}()
	for i, target := range linuxMountTargets() {
		if mask&(1<<i) == 0 {
			if requiredLinuxSource(target) {
				return process.SandboxUnavailable
			}
			continue
		}
		path := target
		switch {
		case target == "/workspace":
			path = root
		case linuxDevice(target) == 0:
			path, err = filepath.EvalSymlinks(target)
			if err != nil {
				return err
			}
		}
		held := sourceFD + len(mounts)
		fd, err := cloneLinuxSource(table, target, path, held)
		if err != nil {
			return err
		}
		mounts = append(mounts, privateMount{target, fd, held})
	}
	var st unix.Stat_t
	if unix.Lstat("/tmp", &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return process.SandboxUnavailable
	}
	if err = unix.Mount("tmpfs", "/tmp", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=755"); err != nil {
		return err
	}
	for _, name := range []string{"/tmp/old", "/tmp/dev", "/tmp/usr", "/tmp/usr/local", "/tmp/tmp"} {
		if err = unix.Mkdir(name, 0755); err != nil {
			return err
		}
	}
	for _, m := range mounts {
		if err = m.attach(); err != nil {
			return err
		}
	}
	if err = unix.Mount("tmpfs", "/tmp/tmp", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=700"); err != nil {
		return err
	}
	for _, name := range []string{"/tmp/tmp/home", "/tmp/tmp/go-build"} {
		if err = unix.Mkdir(name, 0700); err != nil {
			return err
		}
	}
	if err = unix.PivotRoot("/tmp", "/tmp/old"); err != nil {
		return err
	}
	if err = unix.Chdir("/"); err != nil {
		return err
	}
	if err = unix.Unmount("/old", unix.MNT_DETACH); err != nil {
		return err
	}
	if err = unix.MountSetattr(unix.AT_FDCWD, "/", 0, &unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY}); err != nil {
		return err
	}
	return enterLinuxWorkspace(workdir)
}

func enterLinuxWorkspace(workdir string) error {
	w, err := openLinuxPath("/workspace")
	if err != nil {
		return err
	}
	defer func() { _ = w.Close() }()
	cwd, err := linuxCwd(int(w.Fd()), workdir, cwdFD)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(cwd) }()
	if err = unix.Fchdir(cwd); err != nil {
		return err
	}
	if err = unix.Close(cwdFD); err != nil {
		return err
	}
	return checkLinuxCwd(workdir)
}

func checkLinuxCwd(workdir string) error {
	path, err := unix.Getwd()
	if err != nil || path != filepath.Join("/workspace", workdir) {
		return process.SandboxUnavailable
	}
	// 目录改名或被替换后，不得改用新位置继续运行。
	current, err := openLinuxPath(".")
	if err != nil {
		return err
	}
	defer func() { _ = current.Close() }()
	expected, err := openLinuxPath(path)
	if err != nil {
		return err
	}
	defer func() { _ = expected.Close() }()
	if !linuxfs.SameObject(int(current.Fd()), int(expected.Fd())) {
		return process.SandboxUnavailable
	}
	return nil
}
