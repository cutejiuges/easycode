//go:build linux && (amd64 || arm64)

package builtin

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 挂载点路径只用于定位。实际授权绑定原目录、所在文件系统和挂载关系。
type linuxMount struct {
	id                       uint64
	device, root, path, kind string
	shared                   bool
}
type linuxSource struct {
	target, path string
	file         *os.File
	mountID      uint64
}

func readMounts(pid string) ([]linuxMount, error) {
	f, err := os.Open("/proc/" + pid + "/mountinfo")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return parseLinuxMounts(f)
}

func parseLinuxMounts(f io.Reader) ([]linuxMount, error) {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var table []linuxMount
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		left, right, ok := strings.Cut(scan.Text(), " - ")
		fields := strings.SplitN(left, " ", 6)
		kind, _, hasKind := strings.Cut(right, " ")
		if !ok || !hasKind || len(fields) < 6 {
			return nil, process.SandboxUnavailable
		}
		id, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, err
		}
		// 从属挂载也可能同时共享。只在可选字段中识别共享关系。
		_, optional, _ := strings.Cut(fields[5], " ")
		mount := linuxMount{id: id, device: fields[2], root: unescape.Replace(fields[3]), path: unescape.Replace(fields[4]), kind: kind}
		for field := range strings.FieldsSeq(optional) {
			if key, _, ok := strings.Cut(field, ":"); ok && key == "shared" {
				mount.shared = true
			}
		}
		table = append(table, mount)
	}
	return table, scan.Err()
}

func mountID(fd int) (uint64, error) {
	var st unix.Statx_t
	if unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st) != nil || st.Mask&unix.STATX_MNT_ID == 0 {
		return 0, process.SandboxUnavailable
	}
	return st.Mnt_id, nil
}

func checkSourceMount(table []linuxMount, s linuxSource) error {
	var found linuxMount
	for _, m := range table {
		if m.id == s.mountID {
			found = m
		}
		if strings.HasPrefix(m.path, s.path+"/") {
			return process.SandboxUnavailable
		}
	}
	if found.id == 0 || found.root != "/" || (found.path != "/" && found.path != s.path && !strings.HasPrefix(s.path, found.path+"/")) {
		return process.SandboxUnavailable
	}
	// 只接纳普通本地目录和受信设备目录，拒绝额外绑定及未能归属的别名。
	switch found.kind {
	case "tmpfs", "ext2", "ext3", "ext4", "btrfs", "xfs", "overlay", "f2fs":
	case "devtmpfs":
		if !strings.HasPrefix(s.target, "/dev/") {
			return process.SandboxUnavailable
		}
	default:
		return process.SandboxUnavailable
	}
	for _, m := range table {
		if m.id != found.id && (m.device == found.device || m.path == found.path) {
			return process.SandboxUnavailable
		}
	}
	return nil
}

func sameLinuxObject(a, b int) bool {
	var x, y unix.Stat_t
	return unix.Fstat(a, &x) == nil && unix.Fstat(b, &y) == nil && x.Dev == y.Dev && x.Ino == y.Ino && x.Mode&unix.S_IFMT == y.Mode&unix.S_IFMT
}

func openLinuxPath(name string) (*os.File, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, name, &unix.OpenHow{Flags: unix.O_CLOEXEC | unix.O_PATH, Resolve: unix.RESOLVE_NO_SYMLINKS})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func linuxCwd(root int, dir string, expected int) (int, error) {
	if dir == "" {
		dir = "."
	}
	fd, err := unix.Openat2(root, dir, &unix.OpenHow{Flags: unix.O_DIRECTORY | unix.O_CLOEXEC | unix.O_PATH, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return -1, err
	}
	if !sameLinuxObject(fd, expected) {
		_ = unix.Close(fd)
		return -1, process.SandboxUnavailable
	}
	return fd, nil
}

func (s linuxSource) verify(table []linuxMount) error {
	fd := int(s.file.Fd())
	path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil || path != s.path {
		return process.SandboxUnavailable
	}
	if s.target != "/workspace" && linuxDevice(s.target) == 0 {
		resolved, e := systemDirectory(s.target)
		if e != nil || resolved != s.path {
			return process.SandboxUnavailable
		}
	}
	if err = checkSourceMount(table, s); err != nil {
		return err
	}
	reopened, err := openLinuxPath(path)
	if err != nil {
		return err
	}
	defer func() { _ = reopened.Close() }()
	mid, err := mountID(int(reopened.Fd()))
	if err != nil || mid != s.mountID || !sameLinuxObject(fd, int(reopened.Fd())) {
		return process.SandboxUnavailable
	}
	return nil
}

func systemDirectory(name string) (string, error) {
	// 仅接受发行版常见的合并目录别名，不允许借别名扩大系统读根。
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	if resolved != name && !((name == "/bin" || name == "/lib" || name == "/lib64") && resolved == "/usr"+name) {
		return "", process.SandboxUnavailable
	}
	dir, e := trustedLinuxDirectory(resolved)
	if e != nil {
		return "", e
	}
	_ = dir.Close()
	return resolved, nil
}

func linuxDevices() []string {
	return []string{"/dev/null", "/dev/zero", "/dev/random", "/dev/urandom"}
}
func linuxMountTargets() []string { return append(CommandReadRoots("/workspace"), linuxDevices()...) }

// 收集来源和子进程核对缺项使用同一规则，不依赖系统目录在列表中的位置。
func requiredLinuxSource(target string) bool {
	switch target {
	case "/bin", "/usr/bin", "/lib", "/usr/lib", "/workspace":
		return true
	}
	return linuxDevice(target) != 0
}

func linuxDevice(path string) uint32 {
	switch path {
	case "/dev/null":
		return 3
	case "/dev/zero":
		return 5
	case "/dev/random":
		return 8
	case "/dev/urandom":
		return 9
	}
	return 0
}

func openLinuxSource(target, path string) (linuxSource, error) {
	f, err := openLinuxPath(path)
	if err != nil {
		return linuxSource{}, err
	}
	fd := int(f.Fd())
	id, err := mountID(fd)
	var st unix.Stat_t
	valid := err == nil && unix.Fstat(fd, &st) == nil
	if minor := linuxDevice(target); minor != 0 {
		valid = valid && st.Mode&unix.S_IFMT == unix.S_IFCHR && st.Rdev == unix.Mkdev(1, minor) && st.Uid == 0
	} else {
		valid = valid && st.Mode&unix.S_IFMT == unix.S_IFDIR && (target == "/workspace" || st.Uid == 0 && st.Mode&0022 == 0)
	}
	if !valid {
		_ = f.Close()
		return linuxSource{}, process.SandboxUnavailable
	}
	return linuxSource{target, path, f, id}, nil
}

// linuxGrant 持有同一批宿主对象，供启动、发行版交接和放行时复核。
type linuxGrant struct {
	mask    uint32
	sources []linuxSource
	cwd     *unixWorkspaceNode
	check   func(context.Context, *os.File) error
}

func (g *linuxGrant) close() {
	for _, s := range g.sources {
		_ = s.file.Close()
	}
	_ = g.cwd.close()
}

func (g *linuxGrant) collect(plan SandboxPlan, root *os.File) error {
	roots := plan.ReadRoots()
	for index, name := range roots {
		path, target := name, name
		if index == len(roots)-1 {
			target = "/workspace"
		} else {
			var err error
			path, err = systemDirectory(name)
			if errors.Is(err, os.ErrNotExist) && !requiredLinuxSource(target) {
				if _, e := os.Lstat(name); errors.Is(e, os.ErrNotExist) {
					continue
				}
			}
			if err != nil {
				return process.SandboxUnavailable
			}
			if name == plan.Workspace() || path == plan.Workspace() || strings.HasPrefix(path, plan.Workspace()+"/") || strings.HasPrefix(plan.Workspace(), path+"/") {
				return process.SandboxUnavailable
			}
		}
		s, err := openLinuxSource(target, path)
		if err != nil {
			return process.SandboxUnavailable
		}
		g.sources = append(g.sources, s)
		g.mask |= 1 << index
		if target == "/workspace" && !sameLinuxObject(int(root.Fd()), int(s.file.Fd())) {
			return process.SandboxUnavailable
		}
	}
	for index, name := range linuxDevices() {
		g.mask |= 1 << (len(roots) + index)
		s, e := openLinuxSource(name, name)
		if e != nil {
			return process.SandboxUnavailable
		}
		g.sources = append(g.sources, s)
	}
	return nil
}

func (p *linuxProcess) verifySources(ctx context.Context) error {
	table, err := readMounts("self")
	if err != nil {
		return process.SandboxUnavailable
	}
	if err = p.grant.verify(ctx, p.workdir, table); err != nil {
		return err
	}
	if p.distro != nil {
		return p.distro.verifyFiles(ctx, p.grant, table)
	}
	return nil
}

// 工作区、系统读根和公开程序所在目录使用相同的存储检查和取消判据。
func checkLinuxStorage(ctx context.Context, source *os.File, check func(context.Context, *os.File) error) error {
	if err := check(ctx, source); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return process.UnsafeLayout
	}
	return nil
}

func (g *linuxGrant) verify(ctx context.Context, workdir string, table []linuxMount) error {
	for _, s := range g.sources {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.verify(table); err != nil {
			return process.SandboxUnavailable
		}
		if linuxDevice(s.target) != 0 {
			continue
		}
		if err := checkLinuxStorage(ctx, s.file, g.check); err != nil {
			return err
		}
		if s.target == "/workspace" {
			fd, e := linuxCwd(int(s.file.Fd()), workdir, int(g.cwd.handle.Fd()))
			if e != nil {
				return process.SandboxUnavailable
			}
			_ = unix.Close(fd)
		}
	}
	return nil
}
