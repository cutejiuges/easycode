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
	for _, force := range []bool{false, true} {
		h, err := launcher.start(t.Context(), candidate)
		if err != nil {
			t.Fatal(err)
		}
		stop := h.Terminate(false)
		observed := h.ObserveExit(t.Context(), func() bool {
			// 模拟复核期间宽限期耗尽。用 pidfd 确认退出后再交还放行决定。
			if force {
				fd := h.(*linuxProcess).pidfd
				if h.Terminate(true) != nil {
					t.Error("kill failed")
				} else if n, err := linuxPoll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 5000); err != nil || n != 1 {
					t.Error("missing exit", err)
				}
			}
			return false
		}, func() { t.Error("unreleased shell reported ready") }, func() {})
		_, wait := h.Wait()
		_ = h.Stdout().Close()
		_ = h.Stderr().Close()
		if stop != nil || observed != nil || wait != process.ConfirmedStop {
			t.Fatal("early cancellation lost", force, stop, observed, wait)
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
	checks := 0
	deny := false
	executor, err := NewExecExecutor(workspace, OpenCommandEnvironment(), tool.RenderExecOutput, testCommandOutputStore{}, func(_ context.Context, f *os.File) error {
		if f.Name() == root {
			checks++
			if deny && checks == 2 {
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
 echo checked | cat > marker
 echo token > /tmp/private
 echo stdout; echo stderr >&2; exit 125`, 10000, false)
	code, known := res.ExecMetadata().ExitCode()
	b, e := os.ReadFile(root + "/src/marker")
	if started != 1 || res.Status() != tool.ResultSuccess || !known || code != 125 || e != nil || string(b) != "checked\n" || res.ExecMetadata().Stdout().ObservedBytes() != 7 || res.ExecMetadata().Stderr().ObservedBytes() != 7 {
		t.Fatalf("command outcome %v %q %v %v", res.Code(), b, e, res.Preview().Text())
	}
	res = run("test ! -e /tmp/private && test ! -e profile-loaded && test -e marker", 10000, false)
	if code, known = res.ExecMetadata().ExitCode(); !known || code != 0 {
		t.Fatal("temporary view was reused", res.Code())
	}
	checks, deny = 0, true
	if result := run("touch refused", 10000, false); result.Code() != "unsafe_storage_layout" || checks != 2 {
		t.Fatal("lost final authorization", result.Code())
	}
	deny = false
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
