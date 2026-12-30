//go:build linux && (amd64 || arm64)

package builtin

import (
	"os"
	"strconv"
	"strings"

	"easycode/internal/executor/linuxfs"
	"easycode/internal/executor/process"
	"golang.org/x/sys/unix"
)

// 由内外两端分别将实际挂载与同一批已打开来源比对。
func matchLinuxBinding(target string, actual, held int) bool {
	var st unix.Stat_t
	var fs unix.Statfs_t
	if !linuxfs.SameObject(actual, held) || unix.Fstatfs(actual, &fs) != nil || fs.Flags&unix.ST_NOSUID == 0 {
		return false
	}
	if minor := linuxDevice(target); minor != 0 {
		return unix.Fstat(actual, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFCHR && st.Rdev == unix.Mkdev(1, minor) && fs.Flags&unix.ST_NODEV == 0
	}
	return fs.Flags&unix.ST_NODEV != 0 && (fs.Flags&unix.ST_RDONLY != 0) == (target != "/workspace")
}

func checkPreparedView(workdir string, mask uint32) error {
	fd := sourceFD
	for i, target := range linuxMountTargets() {
		if mask&(1<<i) == 0 {
			if requiredLinuxSource(target) {
				return process.SandboxUnavailable
			}
			continue
		}
		f, err := openLinuxPath(target)
		if err != nil {
			return err
		}
		same := matchLinuxBinding(target, int(f.Fd()), fd)
		_ = f.Close()
		if !same || unix.Close(fd) != nil {
			return process.SandboxUnavailable
		}
		fd++
	}
	// 系统程序的执行句柄紧随来源，绑定使用的副本已由工具消费。
	if unix.Close(fd) != nil {
		return process.SandboxUnavailable
	}
	return enterLinuxWorkspace(workdir)
}

// 目标名称取自固定清单。数量相等且逐个消费，排除子挂载、遮盖及替换。
func (b *linuxBubblewrap) verifyView(g *linuxGrant) error {
	pid := strconv.Itoa(b.pid)
	table, err := linuxfs.ReadMounts(pid)
	if err != nil || len(table) != len(g.sources)+3 {
		return process.SandboxUnavailable
	}
	root, err := unix.Open("/proc/"+pid+"/root", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(root)
	allowed := map[string]*os.File{"/": nil, "/tmp": nil, linuxInitPath: b.image}
	for _, s := range g.sources {
		allowed[s.target] = s.file
	}
	for _, m := range table {
		file, ok := allowed[m.Path]
		if !ok {
			return process.SandboxUnavailable
		}
		delete(allowed, m.Path)
		fd, e := unix.Openat2(root, m.Path, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_SYMLINKS})
		if e != nil {
			return e
		}
		ok = matchesTarget(m, fd, file)
		_ = unix.Close(fd)
		if !ok {
			return process.SandboxUnavailable
		}
	}
	return nil
}

// 传播属性来自挂载表，必须与实际打开的目标属于同一挂载。相同对象可经不同挂载可见。
func matchesTarget(m linuxfs.Mount, fd int, source *os.File) bool {
	id, err := linuxfs.MountID(fd)
	if err != nil || id != m.ID || m.Shared {
		return false
	}
	if source != nil {
		return matchLinuxBinding(m.Path, fd, int(source.Fd()))
	}
	var fs unix.Statfs_t
	const flags = unix.ST_NOSUID | unix.ST_NODEV
	return m.Kind == "tmpfs" && unix.Fstatfs(fd, &fs) == nil &&
		fs.Flags&flags == flags && (fs.Flags&unix.ST_RDONLY != 0) == (m.Path == "/")
}

func matchesLinuxExecutable(dir string, expected *os.File) bool {
	fd, err := unix.Open(dir+"exe", unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	return linuxfs.SameObject(fd, int(expected.Fd()))
}

func (b *linuxBubblewrap) verifyInner(p *linuxProcess) error {
	outer := "/proc/" + strconv.Itoa(p.cmd.Process.Pid) + "/"
	pid := strconv.Itoa(b.pid)
	dir := "/proc/" + pid + "/"
	read := func(name string) string {
		v, err := os.ReadFile(name)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(v))
	}
	if read(outer+"attr/current") != "bwrap (enforce)" ||
		read(dir+"attr/current") != "bwrap//&unpriv_bwrap (enforce)" ||
		!separateNamespaces(b.namespaces, pid) || read(dir+"setgroups") != "deny" {
		return process.SandboxUnavailable
	}
	for i, name := range []string{"uid_map", "gid_map"} {
		fields := strings.Fields(read(dir + name))
		id := strconv.Itoa([]int{os.Getuid(), os.Getgid()}[i])
		if len(fields) != 3 || fields[0] != id || fields[1] != id || fields[2] != "1" {
			return process.SandboxUnavailable
		}
	}
	// 校验 proc 的各个字段，不能用进程名或部分匹配判断身份。
	const zero = "0000000000000000"
	required := map[string]string{
		"PPid": strconv.Itoa(p.cmd.Process.Pid), "NSpid": pid + "\t1", "NoNewPrivs": "1",
		"CapEff": zero, "CapPrm": zero, "CapInh": zero, "CapAmb": zero, "CapBnd": zero,
	}
	for line := range strings.Lines(read(dir + "status")) {
		key, v, _ := strings.Cut(line, ":")
		if expected, ok := required[key]; ok && strings.TrimSpace(v) == expected {
			delete(required, key)
		}
	}
	if len(required) != 0 {
		return process.SandboxUnavailable
	}
	if !matchesLinuxExecutable(outer, b.tool) || !matchesLinuxExecutable(dir, b.image) {
		return process.SandboxUnavailable
	}
	return b.verifyView(p.grant)
}
