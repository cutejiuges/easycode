//go:build linux && (amd64 || arm64)

package builtin

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	linuxSystemRule = "/etc/apparmor.d/bwrap-userns-restrict"
	linuxPublicCLI  = "/usr/local/bin/easycode"
	linuxInitPath   = "/.easycode-init"
	linuxSystemTool = "/usr/bin/bwrap"
)

type linuxBubblewrap struct {
	rule, tool, image *os.File
	installDir        *os.File
	imagePath         string
	namespaces        [6]uint64
	pid               int
	// 未接管为零。强停先登记为负值，观察者和停止方至多有一方接管信号。
	inner atomic.Int64
	// 只有宿主所有者发送强停并在最终等待时读取结果。
	killed bool
}

// 只在首次确认发行版布局不完整时保留原生准备。选中后任何失败均不再选路。
func selectBubblewrap(namespaces [6]uint64, check *SandboxEvidence) (*linuxBubblewrap, error) {
	rule, err := openLinuxPath(linuxSystemRule)
	if errors.Is(err, os.ErrNotExist) {
		if check != nil {
			check.Rule = Missing
			check.Isolation = NativeIsolation
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if check != nil {
		check.Rule = Observed
	}
	tool, err := openLinuxPath(linuxSystemTool)
	if err != nil {
		_ = rule.Close()
		if errors.Is(err, os.ErrNotExist) {
			if check != nil {
				check.Tool = Missing
				check.Isolation = NativeIsolation
			}
			return nil, nil
		}
		return nil, err
	}
	if check != nil {
		check.Tool = Observed
		check.Isolation = DistributionIsolation
	}
	image, err := os.Open("/proc/self/exe")
	if err != nil {
		_ = tool.Close()
		_ = rule.Close()
		return nil, err
	}
	b := &linuxBubblewrap{rule: rule, tool: tool, image: image, namespaces: namespaces}
	b.imagePath, err = os.Readlink("/proc/self/exe")
	if err != nil {
		b.close()
		return nil, err
	}
	return b, nil
}

func (b *linuxBubblewrap) close() {
	_ = b.rule.Close()
	_ = b.image.Close()
	if b.installDir != nil {
		_ = b.installDir.Close()
	}
	_ = b.tool.Close()
	if fd := b.inner.Load(); fd > 0 {
		_ = unix.Close(int(fd))
	}
}

// 每个绑定单独占用一个描述符。内层保留原件，直到目标身份已确认。
func (b *linuxBubblewrap) configure(cmd *exec.Cmd, p *linuxProcess) error {
	if err := setLinuxIdentityOptions(p.control, 1); err != nil {
		return err
	}
	add := func(f *os.File) string {
		fd := len(cmd.ExtraFiles) + 3
		cmd.ExtraFiles = append(cmd.ExtraFiles, f)
		return strconv.Itoa(fd)
	}
	cmd.Path = "/proc/self/fd/" + add(b.tool)
	cmd.Args = []string{linuxSystemTool, "--new-session", "--die-with-parent",
		"--unshare-user", "--unshare-pid", "--as-pid-1", "--unshare-net", "--unshare-ipc", "--unshare-uts",
		"--clearenv", "--cap-drop", "ALL"}
	cmd.SysProcAttr = &syscall.SysProcAttr{PidFD: &p.pidfd}
	for _, s := range p.grant.sources {
		if linuxDevice(s.target) != 0 {
			cmd.Args = append(cmd.Args, "--dev-bind", s.path, s.target)
			continue
		}
		flag := "--ro-bind-fd"
		if s.target == "/workspace" {
			flag = "--bind-fd"
		}
		cmd.Args = append(cmd.Args, flag, add(s.file), s.target)
	}
	cmd.Args = append(cmd.Args, "--ro-bind-fd", add(b.image), linuxInitPath,
		"--perms", "0700", "--tmpfs", "/tmp", "--perms", "0700", "--dir", "/tmp/home", "--perms", "0700", "--dir", "/tmp/go-build",
		"--remount-ro", "/", "--chdir", "/", "--", linuxInitPath, "--internal-command-child")
	return nil
}
