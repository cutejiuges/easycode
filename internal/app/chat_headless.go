package app

import (
	"context"
	"errors"
	"io"
	"time"

	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
)

// 仅首个尚未处理的停止事实需要唤醒宿主。通知不能阻塞接纳或中断。
type stopNotice chan time.Time

func (notice stopNotice) signal() {
	select {
	case notice <- time.Now():
	default:
	}
}

type singleControl struct {
	session     *chatRuntime.ChatSession
	stopped     stopNotice
	interrupted bool
}

func (control *singleControl) Submit(ctx context.Context, prompt string) (<-chan protocol.Event, error) {
	return control.session.Submit(ctx, prompt)
}

func (control *singleControl) Interrupt() {
	if !control.interrupted {
		control.interrupted = true
		control.stopped.signal()
		control.session.Interrupt()
	}
}

// preparedControl 在接纳前串行准备附件。仅已接纳的整会话关闭启动计时。
type preparedControl struct {
	loop    *chatRuntime.AgentLoop
	runtime *chatRuntime.Runtime
	stopped stopNotice
}

func (p preparedControl) Run(ctx context.Context) error        { return p.loop.Run(ctx) }
func (p preparedControl) Ready() <-chan struct{}               { return p.loop.Ready() }
func (p preparedControl) Outputs() <-chan protocol.ControlItem { return p.loop.Outputs() }
func (p preparedControl) CloseInput(ctx context.Context) error { return p.loop.CloseInput(ctx) }

func (p preparedControl) Submit(ctx context.Context, c protocol.Command) (protocol.CommandResult, error) {
	prepared, err := p.runtime.PrepareInput(ctx, c)
	if err != nil {
		if fault.Project(err).Code == fault.CodeInvalidInput {
			return p.loop.RejectInputPreparation(ctx, c)
		}
		return protocol.CommandResult{}, err
	}
	result, err := p.loop.Submit(ctx, prepared)
	if err == nil && c.Kind() == protocol.CommandShutdown && result.Status() == protocol.CommandStatusAccepted {
		p.stopped.signal()
	}
	return result, err
}

func (p preparedControl) Stop(ctx context.Context) error {
	p.stopped.signal()
	return p.loop.Stop(ctx)
}

func (resources *chatResources) startupFailed(err error) Outcome {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return runtimeFailure(withCleanup(err, resources.close(ctx)))
}

func runSingle(ctx context.Context, options Options, resources *chatResources, timeout time.Duration) Outcome {
	if err := resources.session.Start(ctx); err != nil {
		return resources.startupFailed(err)
	}
	control := &singleControl{session: resources.session, stopped: make(stopNotice, 1)}
	return resources.runHeadless(ctx, options.Mode, control.stopped, nil, resources.session.Done(), timeout, func() headless.Result {
		return headless.Run(ctx, control, headless.RunConfig{
			Mode: options.Mode, Prompt: options.Prompt,
			SessionID: resources.identity.SessionID, ThreadID: resources.identity.ThreadID,
			Resumed: resources.resumed, Output: options.Output,
		})
	})
}

func runStreamJSON(ctx context.Context, options Options, resources *chatResources, timeout time.Duration) Outcome {
	input, inputOK := options.Input.(io.ReadCloser)
	outputCloser, outputOK := options.Output.(io.Closer)
	if !inputOK || !outputOK {
		return resources.startupFailed(fault.New(fault.CodeTurnFailed, "stream transport is not configured"))
	}
	loop, err := chatRuntime.NewAgentLoop(resources.runtime, chatRuntime.DefaultAgentLoopConfig())
	if err != nil {
		return resources.startupFailed(err)
	}
	control := preparedControl{loop: loop, runtime: resources.runtime, stopped: make(stopNotice, 1)}
	runner, err := headless.NewStreamRunner(control, headless.StreamRunConfig{
		SessionID: resources.identity.SessionID, ThreadID: resources.identity.ThreadID,
		Resumed: resources.resumed, Input: input, Output: options.Output, OutputCloser: outputCloser,
	})
	if err != nil {
		return resources.startupFailed(fault.New(fault.CodeTurnFailed, "stream runner is not configured"))
	}
	return resources.runHeadless(ctx, headless.ModeStreamJSON, control.stopped, loop.Ready(), loop.Done(), timeout, func() headless.Result {
		return runner.Run(ctx)
	})
}

// 运行器保留输出和排空责任。宿主在启动前取得关闭权，其他关闭者只能等最终结果。
func (resources *chatResources) runHeadless(ctx context.Context, mode headless.Mode, stopped stopNotice, ready, done <-chan struct{},
	timeout time.Duration, run func() headless.Result,
) Outcome {
	owner := resources.claimShutdown()
	if owner == nil {
		return runtimeFailure(fault.New(fault.CodeTurnFailed, "chat resources are closed"))
	}
	finished := make(chan headless.Result, 1)
	go func() { finished <- run() }()
	var result headless.Result
	var first time.Time
	select {
	case result = <-finished:
		finished = nil
	case <-ctx.Done():
		first = time.Now()
	case first = <-stopped:
	}
	// 运行器返回或父取消与停止通知同时就绪时，仍使用较早的通知时刻。
	select {
	case observed := <-stopped:
		if first.IsZero() || observed.Before(first) {
			first = observed
		}
	default:
	}
	if first.IsZero() {
		first = time.Now()
	}
	resources.stopPreparing()
	deadline, cancel := context.WithDeadline(context.Background(), first.Add(timeout))
	defer cancel()
	var early error
	if finished != nil {
		select {
		case result = <-finished:
		case <-deadline.Done():
			select {
			case result = <-finished:
			default:
				if controlRunning(ready, done) {
					early = errors.Join(deadline.Err(), owner.closeProvider())
				}
				result = <-finished
			}
		}
	}
	// 已经升级或仅剩运行器交付时不重开等待窗口，直接等待同一批清理完成。
	cleanup := deadline
	if deadline.Err() != nil && (early != nil || !controlRunning(ready, done)) {
		cleanup = context.Background()
	}
	if result.TransportCloseFailed {
		early = errors.Join(early, fault.New(fault.CodeTurnFailed, "close headless transport failed"))
	}
	return outcomeFromHeadless(mode, result, owner.finish(cleanup, early))
}

func controlRunning(ready, done <-chan struct{}) bool {
	if ready != nil {
		select {
		case <-ready:
		default:
			return false
		}
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

func outcomeFromHeadless(mode headless.Mode, result headless.Result, cleanup error) Outcome {
	if result.Completed {
		if cleanup != nil {
			outcome := runtimeFailure(cleanup)
			// 流式正常排空可能未输出终态，仍按原协议报告清理故障。
			if mode == headless.ModeJSON || mode == headless.ModeText {
				outcome.Report = ReportDiagnosticOnly
			}
			return outcome
		}
		return Outcome{Class: ExitSuccess}
	}
	report := ReportPending
	if result.OutputUnavailable {
		report = ReportOutputUnavailable
	} else if result.Reported {
		report = ReportComplete
	}
	return Outcome{Class: ExitRuntimeFailure, Report: report, Failure: result.Failure}
}
