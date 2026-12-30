//go:build linux && (amd64 || arm64)

// Package linuxfs 在安装与命令执行之间共享 Linux 文件和挂载身份核验。
package linuxfs

import (
	"bufio"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// 挂载点路径只用于定位。实际授权绑定原目录、所在文件系统和挂载关系。
type Mount struct {
	ID                       uint64
	Device, root, Path, Kind string
	Shared                   bool
}

type Mounts []Mount

func ReadMounts(pid string) (Mounts, error) {
	f, err := os.Open("/proc/" + pid + "/mountinfo")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ParseMounts(f)
}

func ParseMounts(f io.Reader) (Mounts, error) {
	// 普通挂载路径直接引用本行。仅在本次解析确有转义时建立一次解码器。
	var escapes *strings.Replacer
	unescape := func(path string) string {
		if !strings.ContainsRune(path, '\\') {
			return path
		}
		if escapes == nil {
			escapes = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
		}
		return escapes.Replace(path)
	}
	var table Mounts
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		left, right, ok := strings.Cut(scan.Text(), " - ")
		kind, _, hasKind := strings.Cut(right, " ")
		if !ok || !hasKind {
			return nil, os.ErrPermission
		}
		var fields [5]string
		for i := range fields {
			fields[i], left, ok = strings.Cut(left, " ")
			if !ok {
				return nil, os.ErrPermission
			}
		}
		id, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, err
		}
		// 从属挂载也可能同时共享。只在可选字段中识别共享关系。
		_, optional, _ := strings.Cut(left, " ")
		mount := Mount{ID: id, Device: fields[2], root: unescape(fields[3]), Path: unescape(fields[4]), Kind: kind}
		for field := range strings.FieldsSeq(optional) {
			if key, _, ok := strings.Cut(field, ":"); ok && key == "shared" {
				mount.Shared = true
			}
		}
		table = append(table, mount)
	}
	return table, scan.Err()
}

func MountID(fd int) (uint64, error) {
	var st unix.Statx_t
	if unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st) != nil || st.Mask&unix.STATX_MNT_ID == 0 {
		return 0, os.ErrPermission
	}
	return st.Mnt_id, nil
}

func (table Mounts) Allows(path string, id uint64, device bool) bool {
	var found Mount
	prefix := path + "/"
	for _, m := range table {
		if m.ID == id {
			found = m
		}
		if strings.HasPrefix(m.Path, prefix) {
			return false
		}
	}
	if found.ID == 0 || found.root != "/" || (found.Path != "/" && found.Path != path && !strings.HasPrefix(path, found.Path+"/")) {
		return false
	}
	// 只接纳普通本地目录和受信设备目录，拒绝额外绑定及未能归属的别名。
	switch found.Kind {
	case "tmpfs", "ext2", "ext3", "ext4", "btrfs", "xfs", "overlay", "f2fs":
	case "devtmpfs":
		if !device {
			return false
		}
	default:
		return false
	}
	for _, m := range table {
		if m.ID != found.ID && (m.Device == found.Device || m.Path == found.Path) {
			return false
		}
	}
	return true
}

func SameObject(a, b int) bool {
	var x, y unix.Stat_t
	return unix.Fstat(a, &x) == nil && unix.Fstat(b, &y) == nil && x.Dev == y.Dev && x.Ino == y.Ino && x.Mode&unix.S_IFMT == y.Mode&unix.S_IFMT
}
