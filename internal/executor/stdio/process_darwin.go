package stdio

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

var errExit = errors.New("stdio process failed")

func start(ctx context.Context, program Program, preparation *Preparation) (*Process, error) {
	const launcher = "/usr/bin/sandbox-exec"
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !Protected(ctx, launcher, false) {
		return nil, errStart
	}
	profile, err := sandboxProfile(program, preparation)
	if err != nil {
		return nil, err
	}
	dir, err := localfile.Open(ctx, program.Directory, true, localfile.Options{})
	if err != nil {
		return nil, errStart
	}
	defer dir.Close()
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, errStart
	}
	unix.CloseOnExec(kq)
	var parent, child [3]*os.File
	handedOff := false
	defer func() {
		for _, f := range child {
			if f != nil {
				f.Close()
			}
		}
		if !handedOff {
			unix.Close(kq)
			for _, f := range parent {
				if f != nil {
					f.Close()
				}
			}
		}
	}()
	for i := range child {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, errStart
		}
		if i == 0 {
			child[i], parent[i] = r, w
		} else {
			child[i], parent[i] = w, r
		}
	}
	env := []string{"LC_ALL=C"}
	if preparation != nil {
		env = append(env, preparation.Environment...)
	}
	argv := append([]string{launcher, "-p", profile, program.Path}, program.Args...)
	pid, err := spawnPaused(ctx, dir, argv, env, child)
	if err != nil {
		return nil, err
	}
	if registerExit(kq, pid) != nil || ctx.Err() != nil || unix.Kill(pid, unix.SIGCONT) != nil {
		unix.Kill(pid, unix.SIGKILL)
		waitChild(pid)
		return nil, errStart
	}
	p := &Process{in: parent[0], out: parent[1], stop: make(chan struct{}), done: make(chan struct{})}
	handedOff = true
	go p.supervise(kq, pid, parent[2])
	return p, nil
}

func waitChild(pid int) error {
	var status unix.WaitStatus
	for {
		n, err := unix.Wait4(pid, &status, 0, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n != pid || !status.Exited() || status.ExitStatus() != 0 {
			return errExit
		}
		return nil
	}
}

// 保留组长身份，直到该组不再有仍能执行的成员。最终 Wait 后绝不按数字 PID 发信号。
func groupActive(pid int) (bool, error) {
	members, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pid)
	if err != nil {
		return true, errExit
	}
	const zombie = 5
	for _, m := range members {
		if m.Proc.P_stat != zombie {
			return true, nil
		}
	}
	return false, nil
}

func observe(kq int, pid int) error {
	var events [1]unix.Kevent_t
	for {
		n, err := unix.Kevent(kq, nil, events[:], nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || n != 1 || events[0].Ident != uint64(pid) || events[0].Fflags&unix.NOTE_EXIT == 0 {
			return errExit
		}
		return nil
	}
}

func (p *Process) supervise(kq, pid int, stderr *os.File) {
	defer close(p.done)
	defer unix.Close(kq)
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		defer stderr.Close()
		io.Copy(io.Discard, stderr)
	}()
	exited := make(chan error, 1)
	go func() { exited <- observe(kq, pid); close(exited) }()
	var observation error
	observed := false
	select {
	case <-p.stop:
	case observation = <-exited:
		observed = true
	}
	p.in.Close()
	deadline := time.Now().Add(500 * time.Millisecond)
	signal := unix.SIGTERM
	for {
		active, err := groupActive(pid)
		if !active {
			break
		}
		if err != nil {
			p.err = errExit
		}
		if !time.Now().Before(deadline) {
			if err := unix.Kill(-pid, signal); err != nil && !errors.Is(err, unix.ESRCH) {
				p.err = errExit
			}
			signal = unix.SIGKILL
			deadline = time.Now().Add(500 * time.Millisecond)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !observed {
		observation = <-exited
	}
	if waitChild(pid) != nil || observation != nil {
		p.err = errExit
	}
	<-drained
}
