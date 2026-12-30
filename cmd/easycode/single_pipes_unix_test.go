//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"easycode/internal/codec"
	"easycode/internal/session"
)

func cliPipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return r, w
}

// 子进程在安装信号处理和归还资源后各通知一次，父进程核对完毕再允许退出。
func startPipeProcess(t *testing.T, cmd *exec.Cmd) (ready, release *os.File) {
	t.Helper()
	ready, notify := cliPipe(t)
	gate, release := cliPipe(t)
	cmd.ExtraFiles = []*os.File{notify, gate}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	notify.Close()
	var status [1]byte
	if _, err := io.ReadFull(ready, status[:]); err != nil || status[0] != 'R' {
		t.Fatal("signal handler not ready", err)
	}
	return ready, release
}

// 只确认子进程已借入且描述符未就绪，不能据此判断它是否已进入系统等待。
func waitPipeBackpressure(t *testing.T, ctx context.Context, fd int32, events int16) {
	t.Helper()
	fds := []unix.PollFd{{Fd: fd, Events: events}}
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		n, err := unix.Poll(fds, 0)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 && flags&unix.O_NONBLOCK != 0 {
			return
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	t.Fatal("pipe condition not reached")
}

func TestSinglePipeSignalAndLease(t *testing.T) {
	for _, mode := range []string{"stdin", "json", "print"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			answer := strings.Repeat("x", 384<<10)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				writeCLIAnswer(w, answer, mode == "print")
				if mode == "json" {
					<-r.Context().Done()
				}
			}))
			defer server.Close()
			home := t.TempDir()
			cmd := headlessProcess(ctx, home, "pipe-"+mode, writeCLIConfig(t, server.URL))
			cmd.Dir = t.TempDir()
			input, send := cliPipe(t)
			receive, output := cliPipe(t)
			cmd.Stdin, cmd.Stdout = input, output
			var diag bytes.Buffer
			cmd.Stderr = &diag
			fd, events, sig := int32(output.Fd()), int16(unix.POLLOUT), syscall.SIGTERM
			if mode == "stdin" {
				if _, err := send.WriteString("partial"); err != nil {
					t.Fatal(err)
				}
				fd, events, sig = int32(input.Fd()), unix.POLLIN, syscall.SIGINT
			} else {
				send.Close()
			}
			returned, release := startPipeProcess(t, cmd)
			var status [1]byte
			waitPipeBackpressure(t, ctx, fd, events)

			root := filepath.Join(home, ".easycode", "sessions")
			var checkLease func() []byte
			if mode != "stdin" {
				repo, err := session.OpenOrCreateRepository(root)
				if err != nil {
					t.Fatal(err)
				}
				defer repo.Close()
				files, err := repo.EnumerateJournals(ctx)
				if err != nil || len(files) != 1 {
					t.Fatal("missing session", err)
				}
				thread := files[0].ThreadID
				if held, err := repo.Open(ctx, thread); !session.IsJournalBusy(err) {
					if held != nil {
						held.Close()
					}
					t.Fatal("lease released while blocked", err)
				}
				path, err := repo.JournalPath(thread)
				if err != nil {
					t.Fatal(err)
				}
				checkLease = func() []byte {
					lease, err := repo.Open(ctx, thread)
					if err != nil {
						t.Fatal(err)
					}
					loaded, err := session.NewLoader().Load(ctx, lease)
					if closeErr := lease.Close(); err != nil || closeErr != nil || loaded.NeedsRepair() {
						t.Fatal("journal not clean after cancellation", err, closeErr)
					}
					plan, err := session.NewReplayPlanner().Plan(ctx, loaded)
					if err != nil || len(plan.Turns) != 1 || plan.TurnRecovery() != nil {
						t.Fatal("unexpected recovery", err)
					}
					if mode == "print" {
						if plan.Turns[0].State != session.ReplayedTurnCompleted || len(plan.SampleUsages) != 1 {
							t.Fatal("successful terminal or usage lost")
						}
						if n, ok := plan.SampleUsages[0].Usage.Output().Value(); !ok || n != 5 {
							t.Fatal("wrong output usage")
						}
					} else if plan.Turns[0].State != session.ReplayedTurnFailed {
						t.Fatal("wrong durable terminal")
					}
					raw, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					return raw
				}
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(returned, status[:]); err != nil || status[0] != 1 {
				t.Fatalf("run did not return failure: %d, %v", status, err)
			}
			if checkLease != nil && !bytes.Equal(checkLease(), checkLease()) {
				t.Fatal("reopening changed the journal")
			}
			release.Close()
			if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != 1 {
				t.Fatal("unexpected process exit", err)
			}
			output.Close()
			data, err := io.ReadAll(receive)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "stdin" {
				if _, err := os.Stat(root); !os.IsNotExist(err) || calls.Load() != 0 || len(data) != 0 || !strings.Contains(diag.String(), "input_read_failed") {
					t.Fatal("incomplete input admitted")
				}
				return
			}
			if calls.Load() != 1 || len(data) == 0 || !strings.Contains(diag.String(), "output_failed") {
				t.Fatal("wrong delivery result")
			}
			if mode == "print" {
				if len(data) >= len(answer) || !strings.HasPrefix(answer, string(data)) {
					t.Fatal("invalid text prefix")
				}
			} else {
				parts := bytes.Split(data, []byte{'\n'})
				if len(parts) != 3 || !codec.Valid(parts[0]) || !bytes.Contains(parts[0], []byte("thread.started")) ||
					!codec.Valid(parts[1]) || !bytes.Contains(parts[1], []byte("turn.started")) ||
					!bytes.Contains(parts[2], []byte("assistant.text.delta")) || !bytes.HasSuffix(parts[2], []byte("xxx")) {
					t.Fatal("broken JSON prefix or extra frame")
				}
			}
		})
	}
}

func TestSingleFIFODirectionAndEOF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prompt")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var diag bytes.Buffer
	code := run(t.Context(), []string{"--print", "--config", path + ".missing", "hello"}, nil, r, &diag, true)
	if code != 1 || !strings.Contains(diag.String(), "output_failed") {
		t.Fatal("read-only stdout reached configuration", code, diag.String())
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var pipes singlePipes
	defer pipes.finish(io.Discard, false)
	stream, err := pipes.borrow(ctx, r, os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	w, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 精确复现首次非阻塞读返回 EAGAIN 后、进入等待前最后一个写端关闭。
	pipe := stream.(*singlePipe)
	var b [1]byte
	_, readErr := unix.Read(pipe.fd, b[:])
	if err := w.Close(); err != nil || readErr != unix.EAGAIN {
		t.Fatal("FIFO did not start empty with an open peer", readErr, err)
	}
	if err := pipe.wait(unix.POLLIN); err != nil {
		t.Fatal(err)
	}
	if n, err := pipe.Read(b[:]); n != 0 || err != io.EOF {
		t.Fatal("FIFO peer closure did not deliver EOF", n, err)
	}
}

func TestSingleSocketDiagnostics(t *testing.T) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, peer := os.NewFile(uintptr(pair[0]), "out"), os.NewFile(uintptr(pair[1]), "peer")
	defer out.Close()
	defer peer.Close()
	fd, err := unix.Dup(pair[0])
	if err != nil {
		t.Fatal(err)
	}
	merged := os.NewFile(uintptr(fd), "merged")
	defer merged.Close()
	if independentDiagnostic(out, merged) != io.Discard || independentDiagnostic(out, peer) != peer {
		t.Fatal("incorrect socket diagnostic isolation")
	}

	// 同一端点先按本地用法普通归还，再按单次命令最后归还。对端始终不读。
	checkSocketWake(t, out, peer, false)
	checkSocketWake(t, out, peer, true)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var stdout bytes.Buffer
	cmd := headlessProcess(ctx, t.TempDir(), "pipe-json", "")
	cmd.Stdout, cmd.Stderr = &stdout, out
	ready, release := startPipeProcess(t, cmd)
	var status [1]byte
	waitPipeBackpressure(t, ctx, int32(pair[0]), unix.POLLOUT)
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(ready, status[:]); err != nil || status[0] != 1 {
		t.Fatal("blocked socket diagnostic", err)
	}
	if flags, err := unix.FcntlInt(uintptr(pair[0]), unix.F_GETFL, 0); err != nil || flags&unix.O_NONBLOCK != 0 {
		t.Fatal("socket flags changed", err)
	}
	release.Close()
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 1 || stdout.Len() != 0 {
		t.Fatal("unexpected socket exit or stdout", err)
	}
	// 只有在真实标准错误描述符上断开对端，才能捕获 SIGPIPE 导致的异常退出。
	peer.Close()
	cmd = headlessProcess(ctx, t.TempDir(), "usage", "")
	cmd.Stderr = out
	if data, err := cmd.Output(); cmd.ProcessState.ExitCode() != 1 || len(data) != 0 {
		t.Fatal("broken socket diagnostic", err)
	}
}

func checkSocketWake(t *testing.T, out, peer *os.File, diagnosticLast bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fd := out.Fd()
	var socket unix.Stat_t
	if err := unix.Fstat(int(fd), &socket); err != nil {
		t.Fatal(err)
	}
	borrowed := -1
	var pipes singlePipes
	writer, err := pipes.output(ctx, out)
	defer func() {
		diagnostic := io.Discard
		if diagnosticLast {
			diagnostic = writer
		}
		if err := pipes.finish(diagnostic, false); err != nil {
			t.Error("socket cleanup failed", err)
		}
		// 标志复原不能证明副本已关闭。编号可能已被其他资源复用。
		var current unix.Stat_t
		if err := unix.Fstat(borrowed, &current); err != unix.EBADF && (err != nil || current.Dev == socket.Dev && current.Ino == socket.Ino) {
			t.Errorf("borrowed socket not released (diagnostic last %t): %v", diagnosticLast, err)
		}
		if flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0); err != nil || flags&unix.O_NONBLOCK != 0 {
			t.Error("socket not restored before reuse", err)
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	pipe := writer.(*singlePipe)
	borrowed = pipe.fd
	if flags, err := unix.FcntlInt(uintptr(pipe.fd), unix.F_GETFL, 0); err != nil || flags&unix.O_NONBLOCK == 0 {
		t.Fatal("socket write would block", err)
	}
	block := fillNonblockingOutput(t, pipe.fd)
	// 隔离快速取消检查，验证写端依赖唤醒端就绪。不能据此区分阻塞等待和零超时轮询。
	// 超时关闭对端仅用于解阻。
	pipes.cancelled = nil
	guard := time.AfterFunc(3*time.Second, func() { peer.Close() })
	cancel()
	n, err := writer.Write(block)
	if !guard.Stop() || n != 0 || err != context.Canceled {
		t.Fatal("socket write did not wake on cancellation", n, err)
	}
}

func TestSinglePipeCancellationAndOwnership(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, w := cliPipe(t)
	fd := int(w.Fd())
	alias, err := unix.Dup(fd)
	if err != nil {
		t.Fatal(err)
	}
	merged := os.NewFile(uintptr(alias), "merged")
	defer merged.Close()
	var normal singlePipes
	if independentDiagnostic(w, merged) != io.Discard {
		t.Fatal("merged diagnostics would corrupt stdout")
	}
	for _, args := range [][]string{{"--json", "--unknown"}, {"--print", "--resume="}, {"--json", "--json=invalid"}} {
		if run(ctx, args, nil, w, merged, false) != 2 {
			t.Fatal(args)
		}
	}
	for _, args := range [][]string{{"--json", "--config=", "X"}, {"--json", "X", "Y"}, {"--print", "-"}} {
		var stdout bytes.Buffer
		if run(ctx, args, strings.NewReader(" "), &stdout, r, false) != 1 || stdout.Len() != 0 {
			t.Fatal("read-only diagnostic pipe", args)
		}
		if run(ctx, args, strings.NewReader(" "), w, merged, false) != 2 {
			t.Fatal("suppressed diagnostic changed exit code", args)
		}
	}
	if n, err := unix.Poll([]unix.PollFd{{Fd: int32(r.Fd()), Events: unix.POLLIN}}, 0); err != nil || n != 0 {
		t.Fatal("early diagnostic reached stdout", err)
	}
	// 正常完成先撤销回调，随后取消同一根上下文只能唤醒下一次借入。
	if _, err := normal.output(ctx, w); err != nil {
		t.Fatal(err)
	}
	if err := normal.finish(io.Discard, false); err != nil {
		t.Fatal(err)
	}
	var p singlePipes
	out, err := p.output(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := p.input(ctx, r).Read(make([]byte, 1)); err != context.Canceled {
		t.Fatal("cancelled input was not stopped", err)
	}
	if _, err := out.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	n, err := out.Write(make([]byte, 512<<10))
	if err == nil || n == 0 {
		t.Fatal("missing blocked partial write")
	}
	for _, command := range []string{"doctor", "install", "sandbox"} {
		if run(ctx, []string{command, "--help"}, nil, w, io.Discard, false) != 1 {
			t.Fatal("cancelled help reported success on a full pipe")
		}
	}
	if _, err := io.CopyN(io.Discard, r, int64(n+2)); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Write([]byte("retry")); err == nil {
		t.Fatal("failed output reopened")
	}
	if err := p.finish(io.Discard, false); err != nil {
		t.Fatal(err)
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil || flags&unix.O_NONBLOCK != 0 {
		t.Fatal("borrowed pipe not restored", err)
	}
	r.Close()
	if run(ctx, []string{"--help"}, nil, io.Discard, w, false) != 1 {
		t.Fatal("broken help pipe reported success")
	}
}

func fillNonblockingOutput(t *testing.T, fd int) []byte {
	t.Helper()
	block := make([]byte, 4096)
	var err error
	for err == nil || err == unix.EINTR {
		_, err = unix.Write(fd, block)
	}
	if err != unix.EAGAIN {
		t.Fatal("expected backpressure", err)
	}
	return block
}

func TestProbeBlockedOutput(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(407) }))
	defer server.Close()
	path := writeCLIConfig(t, server.URL)
	for _, notice := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, output := cliPipe(t)
		fd := int(output.Fd())
		if err := unix.SetNonblock(fd, true); err != nil {
			t.Fatal(err)
		}
		fillNonblockingOutput(t, fd)
		if err := unix.SetNonblock(fd, false); err != nil {
			t.Fatal(err)
		}
		cmd := headlessProcess(ctx, t.TempDir(), "pipe-probe", path)
		cmd.Dir = t.TempDir()
		cmd.Stdin, _ = cliPipe(t)
		var other bytes.Buffer
		sig, want := syscall.SIGINT, int32(0)
		if notice {
			cmd.Stderr, cmd.Stdout = output, &other
		} else {
			cmd.Stdout, cmd.Stderr = output, &other
			sig, want = syscall.SIGTERM, 1
		}
		ready, release := startPipeProcess(t, cmd)
		waitPipeBackpressure(t, ctx, int32(fd), unix.POLLOUT)
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		var status [1]byte
		if _, err := io.ReadFull(ready, status[:]); err != nil || status[0] != 1 {
			t.Fatal("probe did not stop", err)
		}
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0); err != nil || flags&unix.O_NONBLOCK != 0 {
			t.Fatal("pipe flags not restored")
		}
		release.Close()
		if err := cmd.Wait(); err == nil || cmd.ProcessState.ExitCode() != 1 || calls.Load() != want || strings.Contains(other.String(), "proxy credentials") || notice != (other.Len() == 0) {
			t.Fatal("unexpected delivery or replay")
		}
	}
}
