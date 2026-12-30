//go:build linux && (amd64 || arm64) && linux_sandbox

package builtin

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// 进程所有者可能在观察协程第一次获得调度前就接纳取消。
func TestLinuxStopBeforePreparation(t *testing.T) {
	workspace := openFixtureWorkspace(t, t.TempDir())
	defer workspace.Close()
	launcher := linuxLauncher{workspace, OpenCommandEnvironment(), func(context.Context, *os.File) error { return nil }}
	candidate, err := NewExecPlanner().Prepare(processTestCandidate(t).Invocation())
	if err != nil {
		t.Fatal(err)
	}
	// 发行版路径还要分别覆盖工具转交退出码和身份已排队但未接收时强停。
	const (
		graceful = iota
		cancelCheck
		verified
		forwarded
		wrongInner
		replaced
		lateChange
		pending
	)
	for stage := graceful; stage <= pending; stage++ {
		h, err := launcher.start(t.Context(), candidate)
		if err != nil {
			t.Fatal(err)
		}
		p := h.(*linuxProcess)
		ctx := t.Context()
		want := error(process.ConfirmedStop)
		if stage == cancelCheck {
			// 交接时复核被取消，观察者应直接停止，不能把取消转成隔离失败或继续请求放行。
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			p.grant.check = func(context.Context, *os.File) error {
				cancel()
				return os.ErrPermission
			}
			want = context.Canceled
		}
		var stop error
		switch stage {
		case wrongInner:
			// 内层映像身份与进程不一致时直接拒绝，不发送正文。
			p.distro.image, p.distro.tool = p.distro.tool, p.distro.image
			want = process.SandboxUnavailable
		case replaced, lateChange:
			// 在交接或最后一次来源复核时使安装位置失配。
			seen := 0
			p.grant.check = func(_ context.Context, dir *os.File) error {
				if dir.Name() == workspace.rootPath {
					seen++
					if seen == stage-replaced+1 {
						p.distro.imagePath = "/untrusted/replacement"
					}
				}
				return nil
			}
			want = process.SandboxUnavailable
		default:
			stop = h.Terminate(false)
		}
		if stage == pending {
			poll := []unix.PollFd{{Fd: int32(p.control), Events: unix.POLLIN}}
			if n, err := linuxPoll(poll, 5000); n != 1 || err != nil || poll[0].Revents != unix.POLLIN {
				t.Error("missing identity", err)
			}
			if h.Terminate(true) != nil {
				t.Error("stop failed")
			}
		}
		observed := h.ObserveExit(ctx, func() bool {
			if stage == pending || stage == cancelCheck || want == process.SandboxUnavailable {
				t.Error("requested release after stop")
			}
			if p.distro != nil {
				for _, opt := range []int{unix.SO_PASSCRED, unix.SO_PASSPIDFD} {
					if v, e := unix.GetsockoptInt(p.control, unix.SOL_SOCKET, opt); e != nil || v != 0 {
						t.Error("identity reception still enabled", e)
					}
				}
			}
			if stage == verified || stage == forwarded {
				var killErr error
				if stage == forwarded {
					// 固定两次强停之间的调度窗口，让外层自行转交内层的退出码。
					killErr = p.distro.stopInner(p.control)
				} else {
					killErr = h.Terminate(true)
				}
				if killErr != nil {
					t.Error("kill failed", killErr)
				} else if n, err := linuxPoll([]unix.PollFd{{Fd: int32(p.pidfd), Events: unix.POLLIN}}, 5000); err != nil || n != 1 {
					t.Error("missing exit", err)
				}
			}
			return false
		}, func() { t.Error("unreleased shell reported ready") }, func() {})
		_, wait := h.Wait()
		_ = h.Stdout().Close()
		_ = h.Stderr().Close()
		if stop != nil || observed != nil || wait != want {
			t.Fatal("early cancellation lost", stage, stop, observed, wait)
		}
		if stage == verified && p.distro == nil {
			break
		}
	}
}

// 本组必须在支持用户命名空间的非特权 Linux 环境通过，拒绝执行不能算作通过。
func TestLinuxNativeForeground(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(root+"/src", 0700); err != nil {
		t.Fatal(err)
	}
	workspace := openFixtureWorkspace(t, root)
	defer workspace.Close()
	checks, denyAt := 0, 0
	executor, err := NewExecExecutor(workspace, OpenCommandEnvironment(), tool.RenderExecOutput, testCommandOutputStore{}, func(_ context.Context, f *os.File) error {
		if f.Name() == root {
			checks++
			if checks == denyAt {
				return os.ErrPermission
			}
		}
		return nil
	})
	if err != nil || checks != 0 {
		t.Fatal("source check during construction", err)
	}
	started := 0
	run := func(script string, ms int, stop bool) tool.InvocationResult {
		input, err := tool.NewExecInput(script, "src", ms)
		if err != nil {
			t.Fatal(err)
		}
		call, _ := tool.NewExecReadyCall("call_linux", input)
		inv, _ := tool.NewExecInvocation(processTestCandidate(t).Invocation().InvocationID(), call)
		candidate, err := NewExecPlanner().Prepare(inv)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		return executor.Execute(ctx, candidate, tool.ExecObserver{Ready: func(time.Time) { started++ }, Progress: func(p tool.ExecProgress) {
			if stop && strings.Contains(p.Recent(), "ready") {
				cancel()
			}
		}})
	}
	t.Setenv("BASH_ENV", root+"/src/.profile")
	if err := os.WriteFile(root+"/src/.profile", []byte("touch profile-loaded"), 0600); err != nil {
		t.Fatal(err)
	}
	res := run(`test "$PWD" = /workspace/src && test "$HOME" = /tmp/home && test -z "$BASH_ENV" && test ! -e /proc && ! read x || exit 3
 for dev in null zero random urandom; do test -c /dev/$dev || exit 4; done
 test ! -e /usr/local/bin || exit 5
 if test -e /.easycode-init; then test -r /.easycode-init && test -x /.easycode-init && test ! -w /.easycode-init || exit 6; fi
 echo checked | cat > marker
 echo token > /tmp/private
 echo stdout; echo stderr >&2; exit 125`, 10000, false)
	code, known := res.ExecMetadata().ExitCode()
	b, e := os.ReadFile(root + "/src/marker")
	if started != 1 || res.Status() != tool.ResultSuccess || !known || code != 125 || e != nil || string(b) != "checked\n" || res.ExecMetadata().Stdout().ObservedBytes() != 7 || res.ExecMetadata().Stderr().ObservedBytes() != 7 {
		t.Fatalf("command outcome %v %q %v %v", res.Code(), b, e, res.Preview().Text())
	}
	checks = 0
	res = run("test ! -e /tmp/private && test ! -e profile-loaded && test -e marker", 10000, false)
	if code, known = res.ExecMetadata().ExitCode(); !known || code != 0 {
		t.Fatal("temporary view was reused", res.Code())
	}
	// 发行版另有发送正文前的交接复核。始终在刚才成功路径的最后一次复核拒绝。
	if checks < 2 {
		t.Fatal("missing source recheck")
	}
	checks, denyAt = 0, checks
	if result := run("touch refused", 10000, false); result.Code() != "unsafe_storage_layout" || checks != denyAt {
		t.Fatal("lost final authorization", result.Code())
	}
	denyAt = 0
	if _, err := os.Stat(root + "/src/refused"); !os.IsNotExist(err) {
		t.Fatal("ran after denial")
	}
	for _, stop := range []bool{false, true} {
		res = run("trap '' TERM; echo ready; while :; do :; done", 1500, stop)
		want := "timed_out"
		if stop {
			want = "cancelled"
		}
		if res.Code() != want || res.ExecMetadata().Stdout().ObservedBytes() == 0 {
			t.Fatal("stop", stop, res.Code())
		}
	}
	workspace.hooks.afterOpenComponent = func(name string) {
		if name == "src" {
			if os.Rename(root+"/src", root+"/old") != nil || os.Mkdir(root+"/src", 0700) != nil {
				t.Error("swap failed")
			}
		}
	}
	if r := run("touch refused", 10000, false); r.Code() != "sandbox_unavailable" {
		t.Fatal("replaced cwd accepted", r.Code())
	}
	if err := os.Remove(root + "/src"); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, root+"/src"); err != nil {
		t.Fatal(err)
	}
	workspace.hooks.afterOpenComponent = nil
	if r := run("touch refused", 10000, false); r.Code() != "process_start_failed" {
		t.Fatal("link accepted", r.Code())
	}
	for _, d := range []string{root + "/old", outside} {
		if _, e := os.Stat(d + "/refused"); !os.IsNotExist(e) {
			t.Fatal("unexpected write")
		}
	}
}
