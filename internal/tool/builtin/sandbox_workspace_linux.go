//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"crypto/rand"
	"io"
	"os"

	"easycode/internal/executor/linuxfs"
	"golang.org/x/sys/unix"
)

// checkDirectory 独占已打开的临时根和空目录。临时根从不加入授权视图。
type checkDirectory struct {
	parent    *os.File
	name      string
	workspace *Workspace
}

func (d *checkDirectory) create() error {
	parent, err := openLinuxPath("/tmp")
	if err != nil {
		return err
	}
	d.parent = parent
	fd := int(parent.Fd())
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Uid != 0 || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&unix.S_ISVTX == 0 {
		return os.ErrPermission
	}
	name := "easycode-check-" + rand.Text()
	table, err := linuxfs.ReadMounts("self")
	mid, e := linuxfs.MountID(fd)
	if err != nil || e != nil || !table.Allows("/tmp/"+name, mid, false) {
		return os.ErrPermission
	}
	if err = unix.Mkdirat(fd, name, 0700); err != nil {
		return err
	}
	d.name = name
	f, err := d.open()
	if err != nil {
		return err
	}
	d.workspace = &Workspace{rootPath: f.Name(), handle: &unixWorkspaceHandle{root: f}}
	return d.verify()
}

func (d *checkDirectory) open() (*os.File, error) {
	fd, err := unix.Openat2(int(d.parent.Fd()), d.name, &unix.OpenHow{Flags: unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_RDONLY, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "/tmp/"+d.name), nil
}

// 每次从父目录独立打开，不能复用已读至结尾的目录偏移。
func (d *checkDirectory) verify() error {
	current, err := d.open()
	if err != nil {
		return err
	}
	defer current.Close()
	fd := int(current.Fd())
	held := d.workspace.handle.(*unixWorkspaceHandle).root
	var st unix.Stat_t
	if !linuxfs.SameEntry(fd, int(held.Fd())) || unix.Fstat(fd, &st) != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&07777 != 0700 {
		return os.ErrPermission
	}
	if _, err = current.Readdirnames(1); err != io.EOF {
		return os.ErrPermission
	}
	return nil
}

// 来源种类、安装身份与挂载在共享执行链核验。独立检查只接受同一空工作区、固定系统目录与只供核对的安装父目录。
func (d *checkDirectory) checkSource(ctx context.Context, source *os.File) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fd := int(source.Fd())
	if linuxfs.SameObject(fd, int(d.workspace.handle.(*unixWorkspaceHandle).root.Fd())) {
		return d.verify()
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0022 != 0 || st.Uid != 0 && st.Uid != uint32(os.Geteuid()) {
		return os.ErrPermission
	}
	return nil
}

func (d *checkDirectory) cleanup() bool {
	if d.parent == nil {
		return true
	}
	ok := d.name == ""
	if d.workspace != nil {
		ok = d.verify() == nil && unix.Unlinkat(int(d.parent.Fd()), d.name, unix.AT_REMOVEDIR) == nil
		if d.workspace.Close() != nil {
			ok = false
		}
	}
	return d.parent.Close() == nil && ok
}
