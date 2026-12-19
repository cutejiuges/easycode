//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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

// 仅当输入已被读走或输出管道已满时才发信号。观察端不改变管道内容。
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
		if n == 0 {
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
			returned, notify := cliPipe(t)
			gate, release := cliPipe(t)
			cmd.Stdin, cmd.Stdout, cmd.ExtraFiles = input, output, []*os.File{notify, gate}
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
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					cmd.Process.Kill()
					cmd.Wait()
				}
			}()
			notify.Close()
			var status [1]byte
			if _, err := io.ReadFull(returned, status[:]); err != nil || status[0] != 'R' {
				t.Fatal("signal handler not ready", err)
			}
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
	if normal.diagnostic(ctx, w, merged) != io.Discard {
		t.Fatal("merged diagnostics would corrupt stdout")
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
}
