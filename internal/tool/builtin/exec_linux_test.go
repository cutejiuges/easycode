//go:build linux && (amd64 || arm64)

package builtin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easycode/internal/executor/linuxfs"
	"easycode/internal/executor/process"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// 切换发生在选中和复核之间。即使原句柄仍可用，也不能接受消失或同名替代的程序。
func TestLinuxPinnedProgram(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "bwrap")
	if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	dir, err := openLinuxPath(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	f, err := openLinuxPath(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	check := func(system bool) error { return verifyLinuxFile(f, dir, "bwrap", system) }
	if check(true) == nil || check(false) != nil {
		t.Fatal("unexpected system or workspace access")
	}
	// 目录检查只报告拒绝，调用方须区分检查期间的取消和真实的存储冲突。
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := verifyLinuxSystemFile(ctx, "/easycode", f, nil, func(context.Context, *os.File) error {
		cancel()
		return os.ErrPermission
	}); err != context.Canceled {
		t.Fatal("lost cancellation during directory check", err)
	}
	if err = os.Chmod(name, os.ModeSetuid|0755); err != nil || check(false) == nil {
		t.Fatal("accepted privileged program", err)
	}
	if err = os.Chmod(name, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(name, name+".old"); err != nil {
		t.Fatal(err)
	}
	if check(false) == nil {
		t.Fatal("accepted removed program")
	}
	if err = os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if check(false) == nil {
		t.Fatal("accepted replacement")
	}
}

func TestLinuxPreparedMounts(t *testing.T) {
	table, err := linuxfs.ParseMounts(strings.NewReader("11 1 1:1 / /workspace rw master:3 propagate_from:4 - ext4 root rw\n12 1 1:1 / /work\\040dir\\134040 ro master:3 shared:7 - ext4 root rw\n"))
	if err != nil || len(table) != 2 || table[0].Shared || !table[1].Shared || table[1].Path != `/work dir\040` {
		t.Fatal("unexpected mount propagation", err)
	}
	table[1].Path, table[1].Device = "/workspace", "2:2"
	if checkSourceMount(table, linuxSource{path: "/workspace", mountID: 11}) == nil {
		t.Fatal("accepted stacked mount")
	}
	zero, err := openLinuxPath("/dev/zero")
	if err != nil {
		t.Fatal(err)
	}
	defer zero.Close()
	if matchLinuxBinding("/dev/null", int(zero.Fd()), int(zero.Fd())) {
		t.Fatal("accepted wrong device")
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0777); err != nil {
		t.Fatal(err)
	}
	if dir, err := trustedLinuxDirectory(parent); err == nil {
		dir.Close()
		t.Fatal("trusted replaceable directory")
	}
}

func TestLinuxRejectsUnboundEntryAndInvalidReceipt(t *testing.T) {
	for _, args := range [][]string{{"--internal-command-child"}, {"--internal-command-child", "extra"}, {"--internal-git-child"}} {
		if handled, err := RunCommandChild(args); !handled || err == nil {
			t.Fatal("unbound child accepted")
		}
	}
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(pair[0])
	defer unix.Close(pair[1])
	// 没有内核身份、截断的报文和附加文件都不能成为执行许可。
	for _, payload := range [][]byte{{innerIdentity, 0}, {innerIdentity, 0, 0}} {
		if _, err := unix.Write(pair[1], payload); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readLinuxIdentity(pair[0]); err == nil {
			t.Fatal("accepted invalid identity")
		}
	}
	var pipe [2]int
	if unix.Pipe2(pipe[:], unix.O_CLOEXEC|unix.O_NONBLOCK) != nil {
		t.Fatal("pipe failed")
	}
	defer unix.Close(pipe[0])
	err = unix.Sendmsg(pair[1], []byte{innerIdentity, 0}, unix.UnixRights(pipe[1]), nil, 0)
	unix.Close(pipe[1])
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = readLinuxIdentity(pair[0]); err == nil {
		t.Fatal("accepted attached file")
	}
	if n, e := unix.Read(pipe[0], make([]byte, 1)); n != 0 || e != nil {
		t.Fatal("leaked received descriptor", e)
	}
	p := linuxProcess{}
	advance := func(kind byte) error {
		return p.advance(t.Context(), kind, 0, func() bool { t.Fatal("duplicate release"); return false })
	}
	if advance(innerIdentity) != process.CleanupUnknown || advance(commandStopped) != process.CleanupUnknown {
		t.Fatal("invalid frame accepted before preparation")
	}
	p.phase = releaseCommand
	if advance(commandExited) != process.CleanupUnknown || advance(commandStarted) != nil || advance(commandStarted) != process.CleanupUnknown || advance(commandExited) != nil || advance(commandExited) != process.CleanupUnknown {
		t.Fatal("invalid receipt sequence")
	}
}

func TestLinuxApprovalBindsActualSandbox(t *testing.T) {
	inv := processTestCandidate(t).Invocation()
	candidate, err := NewExecPlanner().Prepare(inv)
	if err != nil || candidate.Sandbox().Revision() != "linux-workspace-offline-user-cli-inbound" || candidate.Environment().Revision() != "linux-minimal-command-environment" {
		t.Fatal("wrong Linux approval profile", err)
	}
	env, _ := tool.NewEnvironmentPolicy("minimal-command-environment", nil)
	profile, _ := tool.NewSandboxProfile("darwin-workspace-offline", false, true)
	foreign, err := tool.NewExecCandidate(inv, candidate.Shell(), env, profile)
	if err != nil || candidate.Fingerprint() == foreign.Fingerprint() {
		t.Fatal("platform missing from approval")
	}
	planner := NewSandboxPlanner()
	if _, err := planner.Plan(foreign, "/src"); err == nil {
		t.Fatal("another platform's approval accepted")
	}
	previous, _ := tool.NewSandboxProfile("linux-workspace-offline-cli-inbound", false, true)
	prior, err := tool.NewExecCandidate(inv, candidate.Shell(), candidate.Environment(), previous)
	if err != nil || prior.Fingerprint() == candidate.Fingerprint() {
		t.Fatal("old approval still matches")
	}
	if _, err = planner.Plan(prior, "/src"); err == nil {
		t.Fatal("accepted previous sandbox")
	}
	first, err := planner.Plan(candidate, "/src")
	other, e := planner.Plan(candidate, "/elsewhere")
	if err != nil || e != nil || first.CandidateFingerprint() != other.CandidateFingerprint() {
		t.Fatal("workspace affected candidate")
	}
}

// 许可、已确认启动和完成回收是三个独立事实。
func TestLinuxFixedCheckReceipts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if e := CheckSandbox(ctx); !e.Uncertain || e.Stage != CheckNotRun {
		t.Fatal(e)
	}
	c := fixedCheck{}
	c.settle(process.Result{StartError: os.ErrInvalid}, false)
	if !c.evidence.Uncertain {
		t.Fatal(c.evidence)
	}
	c = fixedCheck{child: &linuxProcess{phase: releaseCommand}}
	c.settle(process.Result{Started: true, WaitError: process.CleanupUnknown, Uncertain: true}, false)
	if c.evidence.Shell != StartUnknown || !c.evidence.Uncertain {
		t.Fatal(c.evidence)
	}
	c = fixedCheck{child: &linuxProcess{phase: launchFailed}}
	c.settle(process.Result{Started: true, WaitError: process.StartFailed}, false)
	if c.evidence.Shell != NotStarted || c.evidence.Uncertain || c.evidence.Stage != CheckLaunch {
		t.Fatal(c.evidence)
	}
	c = fixedCheck{child: &linuxProcess{phase: commandExited}}
	c.settle(process.Result{Started: true, ExitKnown: true, Uncertain: true}, true)
	if c.evidence.Shell != Started || !c.evidence.ExitKnown || !c.evidence.CleanupUnknown {
		t.Fatal(c.evidence)
	}
	c = fixedCheck{child: &linuxProcess{phase: sandboxReady}}
	c.settle(process.Result{Started: true, Cancelled: true, WaitError: process.ConfirmedStop}, false)
	if c.evidence.Shell != NotStarted || !c.evidence.Uncertain {
		t.Fatal(c.evidence)
	}
}

func TestLinuxPrivateCheckCleanup(t *testing.T) {
	var first, second checkDirectory
	if err := first.create(); err != nil {
		t.Fatal(err)
	}
	if err := second.create(); err != nil {
		first.cleanup()
		t.Fatal(err)
	}
	defer func() {
		if !second.cleanup() {
			t.Error("lost concurrent check")
		}
	}()
	path := first.workspace.rootPath
	if os.Rename(path, path+".moved") != nil || os.Mkdir(path, 0700) != nil {
		first.cleanup()
		t.Fatal("failed to exchange directories")
	}
	defer os.Remove(path + ".moved")
	if first.cleanup() || os.Remove(path) != nil {
		t.Fatal("removed the replacement directory")
	}
}
