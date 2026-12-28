package stdio

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

func TestOwnedProcess(t *testing.T) {
	if len(os.Args) > 4 && os.Args[3] == "--mcp-probe" {
		fd, _ := strconv.Atoi(os.Args[4])
		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil || os.Getenv("MCP_INHERIT_MARK") != "" {
			fmt.Println("inherited")
			os.Exit(3)
		}
		if !deniedNetwork() {
			os.Exit(7)
		}
		fmt.Println("ready")
		io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	}
	t.Setenv("MCP_INHERIT_MARK", "private")
	dir := localfile.SystemPath(t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer marker.Close()
	fd, err := unix.FcntlInt(marker.Fd(), unix.F_DUPFD, 128)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if failed, err := Start(ctx, Program{Path: filepath.Join(dir, "missing"), Directory: dir}); err != nil {
		t.Fatal("sandbox launcher unavailable", err)
	} else {
		data, readErr := io.ReadAll(failed.Output())
		failed.Output().Close()
		if readErr != nil || len(data) != 0 || failed.Wait(ctx) != errExit {
			t.Fatal("launch failure entered protocol stream")
		}
	}
	p, err := Start(ctx, Program{Path: localfile.SystemPath(exe), Directory: dir, Args: []string{"-test.run=^TestOwnedProcess$", "--", "--mcp-probe", strconv.Itoa(fd)}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	defer p.Output().Close()
	out := bufio.NewReader(p.Output())
	if line, err := out.ReadString('\n'); line != "ready\n" || err != nil {
		t.Fatal("descriptor boundary", err, line)
	}
	if _, err = io.WriteString(p.Input(), "hello\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := out.ReadString('\n'); line != "hello\n" || err != nil {
		t.Fatal("echo", err)
	}
	early, stop := context.WithCancel(ctx)
	stop()
	if p.Wait(early) != context.Canceled {
		t.Fatal("lost owner")
	}
	if err := p.Input().Close(); err != nil {
		t.Fatal(err)
	}
	if err := p.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	p.Stop()
	p.Stop()
	<-p.Done()
}

func TestPreparationGroup(t *testing.T) {
	if len(os.Args) > 3 && os.Args[2] == "--" {
		switch os.Args[3] {
		case "worker":
			if !deniedNetwork() {
				os.Exit(8)
			}
			fmt.Println("holding")
			time.Sleep(time.Minute)
			os.Exit(4)
		case "leader":
			cmd := exec.Command(os.Args[0], "-test.run=^TestPreparationGroup$", "--", "worker")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if cmd.Start() != nil {
				os.Exit(5)
			}
			os.Exit(0)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe = localfile.SystemPath(exe)
	tmp := localfile.SystemPath(t.TempDir())
	dir := filepath.Join(tmp, "job")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	program := Program{Path: exe, Args: []string{"-test.run=^TestPreparationGroup$", "--", "leader"}, Directory: dir}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	p, err := StartPreparation(ctx, Preparation{Program: program, Temporary: tmp, Interpreters: []string{exe}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	defer p.Output().Close()
	r := bufio.NewReader(p.Output())
	if line, err := r.ReadString('\n'); err != nil || line != "holding\n" {
		t.Fatal("worker did not hold the pipe", err)
	}
	if err = p.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReadByte(); err != io.EOF {
		t.Fatal("descendant survived leader")
	}
}

// 要求系统明确拒绝，不能把端口上恰好没有监听者当作沙箱证据。
func deniedNetwork() bool {
	for _, target := range [][2]string{{"tcp4", "127.0.0.1:34861"}, {"tcp6", "[::1]:34861"}, {"tcp4", "192.0.2.1:34861"}, {"udp4", "127.0.0.1:34861"}, {"unix", "/private/var/run/syslog"}} {
		c, err := net.DialTimeout(target[0], target[1], time.Second)
		if err == nil {
			c.Close()
			return false
		}
		if !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) {
			return false
		}
	}
	return true
}
