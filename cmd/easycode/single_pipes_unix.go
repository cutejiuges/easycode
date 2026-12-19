//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"

	"easycode/internal/fault"
)

// singlePipes 借入标准流，仅持有副本。回调只触碰唤醒写端，所有读写串行进行。
type singlePipes struct {
	owned     []*singlePipe
	cancelled <-chan struct{}
	wake      *os.File
	stop      func() error
}

type singlePipe struct {
	owner   *singlePipes
	fd      int
	restore bool
	failed  bool
	hungUp  bool
}

// 等 ResolvePrompt 确认需要 stdin 后才借入，参数冲突时不改变描述符标志。
type promptRead func([]byte) (int, error)

func (read promptRead) Read(b []byte) (int, error) { return read(b) }

func (p *singlePipes) input(ctx context.Context, r io.Reader) io.Reader {
	file, ok := r.(*os.File)
	if !ok {
		return r
	}
	var stream io.Reader
	return promptRead(func(b []byte) (int, error) {
		if stream == nil {
			reader, err := p.borrow(ctx, file, os.O_RDONLY)
			if err != nil {
				return 0, err
			}
			stream = reader
		}
		return stream.Read(b)
	})
}

func (p *singlePipes) output(ctx context.Context, w io.Writer) (io.Writer, error) {
	if file, ok := w.(*os.File); ok {
		return p.borrow(ctx, file, os.O_WRONLY)
	}
	return w, nil
}

func (p *singlePipes) borrow(ctx context.Context, file *os.File, access int) (io.ReadWriter, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeNamedPipe == 0 {
		return file, nil
	}
	return p.borrowPipe(ctx, file, access)
}

func (p *singlePipes) borrowPipe(ctx context.Context, file *os.File, access int) (io.ReadWriter, error) {
	raw, err := file.SyscallConn()
	if err != nil {
		return nil, err
	}
	var fd int
	if controlErr := raw.Control(func(original uintptr) {
		fd, err = unix.FcntlInt(original, unix.F_DUPFD_CLOEXEC, 3)
	}); controlErr != nil {
		return nil, controlErr
	}
	if err != nil {
		return nil, err
	}
	pipe := &singlePipe{fd: fd, owner: p}
	p.owned = append(p.owned, pipe)
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return nil, err
	}
	// 只读端也能复制并切换非阻塞位，必须在回合接纳前识别错误的重定向。
	if mode := flags & unix.O_ACCMODE; mode != access && mode != unix.O_RDWR {
		return nil, unix.EBADF
	}
	if flags&unix.O_NONBLOCK == 0 {
		if err := unix.SetNonblock(fd, true); err != nil {
			return nil, err
		}
		pipe.restore = true
	}
	if p.wake == nil {
		if err := p.arm(ctx); err != nil {
			return nil, err
		}
	}
	// 先确认数据端和取消通知都能加入等待集合，不能在首次阻塞时才发现越界。
	if fd > maxPipeWaitFD || p.wake.Fd() > maxPipeWaitFD {
		return nil, unix.EINVAL
	}
	return pipe, nil
}

// 关闭写端使等待者持续看到挂断，取消与开始等待之间没有丢失通知的窗口。
func (p *singlePipes) arm(ctx context.Context) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	p.wake = r
	p.cancelled = ctx.Done()
	done := make(chan struct{})
	var closeErr error
	stop := context.AfterFunc(ctx, func() {
		closeErr = w.Close()
		close(done)
	})
	p.stop = func() error {
		if stop() {
			return w.Close()
		}
		<-done
		return closeErr
	}
	return nil
}

func (p *singlePipes) cancelledNow() bool {
	select {
	case <-p.cancelled:
		return true
	default:
		return false
	}
}

func (pipe *singlePipe) wait(events int16) error {
	p := pipe.owner
	if p.wake == nil {
		return io.ErrClosedPipe
	}
	wake := int(p.wake.Fd())
	for !p.cancelledNow() {
		if err := pipe.waitReady(wake, events); err != unix.EINTR {
			return err
		}
	}
	return context.Canceled
}

func (pipe *singlePipe) Read(b []byte) (int, error) {
	for {
		if pipe.owner.cancelledNow() {
			return 0, context.Canceled
		}
		n, err := unix.Read(pipe.fd, b)
		switch err {
		case nil:
			if n == 0 && len(b) != 0 {
				return 0, io.EOF
			}
			pipe.hungUp = false
			return n, nil
		case unix.EINTR:
			continue
		case unix.EAGAIN:
			if err := pipe.wait(unix.POLLIN); err != nil {
				return 0, err
			}
		default:
			return 0, err
		}
	}
}

func (pipe *singlePipe) Write(b []byte) (int, error) {
	if pipe.failed {
		return 0, io.ErrClosedPipe
	}
	written := 0
	for written < len(b) {
		n, err := unix.Write(pipe.fd, b[written:])
		if n > 0 {
			pipe.hungUp = false
			written += n
		}
		switch err {
		case nil:
			if n > 0 {
				continue
			}
			err = io.ErrShortWrite
		case unix.EINTR:
			if !pipe.owner.cancelledNow() {
				continue
			}
			err = context.Canceled
		case unix.EAGAIN:
			if err = pipe.wait(unix.POLLOUT); err == nil {
				continue
			}
		}
		pipe.failed = true
		return written, err
	}
	return written, nil
}

func (pipe *singlePipe) release() error {
	var err error
	if pipe.restore {
		err = unix.SetNonblock(pipe.fd, false)
	}
	return errors.Join(err, unix.Close(pipe.fd))
}

// 诊断端最先借入、最后释放。清理时不再进入等待，也不重试已经失败的报告。
func (p *singlePipes) finish(diagnostic io.Writer, report bool) error {
	var err error
	if p.wake != nil {
		err = errors.Join(p.stop(), p.wake.Close())
		p.wake = nil
	}
	last, _ := diagnostic.(*singlePipe)
	for i := len(p.owned) - 1; i >= 0; i-- {
		if p.owned[i] != last {
			err = errors.Join(err, p.owned[i].release())
		}
	}
	if err != nil && report {
		_, _ = fmt.Fprintf(diagnostic, "error: %s: close headless transport failed\n", fault.CodeTurnFailed)
	}
	if last != nil {
		err = errors.Join(err, last.release())
	}
	return err
}
