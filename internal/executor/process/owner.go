// Package process 提供与工具和 Hook 语义无关的单进程资源所有权。
package process

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// Failure 是平台 adapter 可以返回的安全基础设施分类。
type Failure string

const (
	Unsupported        Failure = "unsupported_platform"
	SandboxUnavailable Failure = "sandbox_unavailable"
	UnsafeLayout       Failure = "unsafe_storage_layout"
	StartFailed        Failure = "process_start_failed"
	ConfirmedStop      Failure = "confirmed_stop"
	CleanupUnknown     Failure = "process_cleanup_uncertain"
)

func (f Failure) Error() string { return string(f) }

// Handle 保持原进程组身份至最终 Wait；适配器不得暴露 PID。
type Handle interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	Stderr() io.ReadCloser
	ObserveExit(ctx context.Context, tryRelease func() bool, ready, draining func()) error
	Wait() (int, error)
	Terminate(bool) error
	GroupAlive() (bool, error)
}
type Launcher interface {
	Start(context.Context) (Handle, error)
}
type Timer interface {
	Channel() <-chan time.Time
	Stop()
}
type Clock interface {
	Now() time.Time
	Timer(time.Duration) Timer
}

// WallClock 在显式 Run 生命周期内提供真实计时。
type WallClock struct{}
type wallTimer struct{ timer *time.Timer }

func (WallClock) Now() time.Time              { return time.Now() }
func (WallClock) Timer(d time.Duration) Timer { return wallTimer{time.NewTimer(d)} }
func (t wallTimer) Channel() <-chan time.Time { return t.timer.C }
func (t wallTimer) Stop()                     { t.timer.Stop() }

// Config 的输出接收器分别只由一个 reader 调用；其清理属于外层业务 owner。
type Config struct {
	Ready          func(time.Time)
	Stopping       func()
	Draining       func()
	Launcher       Launcher
	Clock          Clock
	Input          []byte
	Stdout, Stderr io.Writer
	Timeout        time.Duration
}

// Result 区分已知退出、I/O 失败和资源状态，不解释业务输出。
type Result struct {
	Started, AlreadyAccepted                                    bool
	ExitCode                                                    int
	ExitKnown                                                   bool
	Cancelled, TimedOut, Uncertain, DrainExpired                bool
	StartError, WaitError, StdinError, StdoutError, StderrError error
}

// Owner 的 Done 只有在直接进程和全部 I/O goroutine 收口后关闭。
type Owner struct {
	config   Config
	mu       sync.Mutex
	accepted bool
	done     chan struct{}
}

func New(config Config) (*Owner, error) {
	if config.Launcher == nil || config.Clock == nil || config.Stdout == nil || config.Stderr == nil || config.Timeout <= 0 {
		return nil, errors.New("invalid process owner configuration")
	}
	config.Input = append([]byte(nil), config.Input...)
	return &Owner{config: config, done: make(chan struct{})}, nil
}
func (o *Owner) Done() <-chan struct{} { return o.done }

// Run 显式接收一次执行，取消和超时均不能移交或丢弃资源所有权。
func (o *Owner) Run(ctx context.Context) Result {
	o.mu.Lock()
	if o.accepted {
		o.mu.Unlock()
		return Result{AlreadyAccepted: true}
	}
	o.accepted = true
	o.mu.Unlock()
	defer close(o.done)
	var r Result
	if ctx == nil || ctx.Err() != nil {
		r.Cancelled = true
		return r
	}
	h, err := o.config.Launcher.Start(ctx)
	if err != nil {
		r.StartError = err
		return r
	}
	r.Started = true
	deadline := o.config.Clock.Now().Add(o.config.Timeout)
	timeout := o.config.Clock.Timer(o.config.Timeout)
	defer timeout.Stop()
	stdin, stdout, stderr := h.Stdin(), h.Stdout(), h.Stderr()
	if stdout == nil || stderr == nil {
		r.Uncertain = true
	}
	outDone, errDone := make(chan error, 1), make(chan error, 1)
	read := func(source io.ReadCloser, sink io.Writer, ch chan error) {
		if source == nil {
			ch <- errors.New("missing process output")
			return
		}
		_, err := io.Copy(sink, source)
		ch <- err
	}
	go read(stdout, o.config.Stdout, outDone)
	go read(stderr, o.config.Stderr, errDone)
	var inDone chan error
	if len(o.config.Input) > 0 {
		inDone = make(chan error, 1)
		go func() {
			if stdin == nil {
				inDone <- errors.New("missing process input")
				return
			}
			_, err := io.Copy(stdin, bytes.NewReader(o.config.Input))
			closeErr := stdin.Close()
			inDone <- errors.Join(err, closeErr)
		}()
	} else if stdin != nil {
		_ = stdin.Close()
	}
	exitDone := make(chan error, 1)
	// 观察者只请求放行。由当前循环串行决定放行、停止和退出，禁止在收到许可前启动命令。
	request := make(chan struct{})
	stopped := make(chan struct{})
	permit := make(chan bool, 1)
	tryRelease := func() bool {
		select {
		case <-stopped:
			return false
		case request <- struct{}{}:
			return <-permit
		}
	}
	ready := func() {
		if o.config.Ready != nil {
			o.config.Ready(deadline)
		}
	}
	var exited atomic.Bool
	draining := sync.OnceFunc(func() {
		exited.Store(true)
		if o.config.Draining != nil {
			o.config.Draining()
		}
	})
	// 发出停止请求时进程可能仍在运行。观察失败时等最终 Wait 返回再进入排空。
	go func() {
		err := h.ObserveExit(ctx, tryRelease, ready, draining)
		if err == nil {
			draining()
		}
		exitDone <- err
	}()
	released := false
	outCh, errCh, inCh := (<-chan error)(outDone), (<-chan error)(errDone), (<-chan error)(inDone)
	observed := false
wait:
	for {
		select {
		case <-request:
			switch {
			case released:
				r.Uncertain = true
			case ctx.Err() != nil:
				r.Cancelled = true
			case !o.config.Clock.Now().Before(deadline):
				r.TimedOut = true
			default:
				released = true
				permit <- true
				continue
			}
			permit <- false
			break wait
		case err := <-exitDone:
			observed = true
			r.Uncertain = r.Uncertain || err != nil
			break wait
		case <-ctx.Done():
			r.Cancelled = !exited.Load()
			break wait
		case <-timeout.Channel():
			r.TimedOut = !exited.Load()
			break wait
		case r.StdoutError = <-outCh:
			outCh = nil
			if r.StdoutError != nil {
				break wait
			}
		case r.StderrError = <-errCh:
			errCh = nil
			if r.StderrError != nil {
				break wait
			}
		case r.StdinError = <-inCh:
			inCh = nil
			if r.StdinError != nil {
				break wait
			}
		}
	}
	close(stopped)
	if !exited.Load() && o.config.Stopping != nil {
		o.config.Stopping()
	}
	if stdin != nil {
		_ = stdin.Close()
	}
	alive, probeErr := h.GroupAlive()
	r.Uncertain = r.Uncertain || probeErr != nil
	// 已确认停止的原组无需再发信号，避免 Darwin 对僵尸组返回 EPERM 而伪造清理不确定。
	if alive || probeErr != nil {
		// 信号请求可能与自然退出并发；清理事实由原组探测、最终 Wait 和流收口确认。
		_ = h.Terminate(false)
		grace := o.config.Clock.Timer(250 * time.Millisecond)
		<-grace.Channel()
		grace.Stop()
		alive, probeErr = h.GroupAlive()
		r.Uncertain = r.Uncertain || probeErr != nil
		if alive || probeErr != nil {
			if err := h.Terminate(true); err != nil {
				// 信号也可能落在自然退出之后。失败时立即复核原身份，保留最终等待责任。
				alive, probeErr = h.GroupAlive()
				r.Uncertain = r.Uncertain || alive || probeErr != nil
			}
		}
	}
	if !observed {
		r.Uncertain = (<-exitDone) != nil || r.Uncertain
	}
	close(exitDone)
	for attempt := 0; ; attempt++ {
		alive, probeErr = h.GroupAlive()
		if probeErr != nil || !alive || attempt == 40 {
			r.Uncertain = r.Uncertain || alive || probeErr != nil
			break
		}
		settle := o.config.Clock.Timer(25 * time.Millisecond)
		<-settle.Channel()
		settle.Stop()
	}
	r.ExitCode, r.WaitError = h.Wait()
	draining()
	r.ExitKnown = r.WaitError == nil
	if r.WaitError != nil {
		switch {
		case errors.Is(r.WaitError, CleanupUnknown):
			r.Uncertain = true
		case !released && ctx.Err() != nil && errors.Is(r.WaitError, ctx.Err()):
			// 准备复核可能因取消先结束观察。只认最终等待确认的放行前取消，保留已接纳的超时。
			r.Cancelled = !r.TimedOut
		case errors.Is(r.WaitError, ConfirmedStop):
			r.Uncertain = r.Uncertain || !(r.Cancelled || r.TimedOut)
		case errors.Is(r.WaitError, SandboxUnavailable), errors.Is(r.WaitError, UnsafeLayout), errors.Is(r.WaitError, StartFailed):
			// 已确认为用户进程启动前的拒绝，保留独立的清理结论。
		default:
			r.Uncertain = true
		}
	}
	drain := o.config.Clock.Timer(time.Second)
	for outCh != nil || errCh != nil || inCh != nil {
		select {
		case r.StdoutError = <-outCh:
			outCh = nil
		case r.StderrError = <-errCh:
			errCh = nil
		case r.StdinError = <-inCh:
			inCh = nil
		case <-drain.Channel():
			r.DrainExpired = true
			if stdout != nil {
				_ = stdout.Close()
			}
			if stderr != nil {
				_ = stderr.Close()
			}
			if stdin != nil {
				_ = stdin.Close()
			}
			if outCh != nil {
				r.StdoutError = <-outCh
				outCh = nil
			}
			if errCh != nil {
				r.StderrError = <-errCh
				errCh = nil
			}
			if inCh != nil {
				r.StdinError = <-inCh
				inCh = nil
			}
		}
	}
	drain.Stop()
	close(outDone)
	close(errDone)
	if inDone != nil {
		close(inDone)
	}
	if stdout != nil {
		_ = stdout.Close()
	}
	if stderr != nil {
		_ = stderr.Close()
	}
	r.Uncertain = r.Uncertain || r.DrainExpired
	return r
}
