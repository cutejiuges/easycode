package builtin

import (
	"context"
	"errors"
	"sync"
	"time"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

type processLauncher interface {
	start(context.Context, tool.ExecCandidate) (process.Handle, error)
}

// ProcessExecution 是一次命令的唯一owner；Run串行执行且只能接收一次。
type ProcessExecution struct {
	observer    tool.ExecObserver
	launcher    processLauncher
	clock       process.Clock
	candidate   tool.ExecCandidate
	renderer    tool.ExecOutputRenderer
	mu          sync.Mutex
	accepted    bool
	done        chan struct{}
	progress    *processProgress
	outputStore tool.CommandOutputStore
}

func newProcessExecution(launcher processLauncher, clock process.Clock, candidate tool.ExecCandidate, renderer tool.ExecOutputRenderer) (*ProcessExecution, error) {
	if launcher == nil || clock == nil || candidate.Validate() != nil || renderer == nil {
		return nil, errors.New("invalid process execution configuration")
	}
	return &ProcessExecution{launcher: launcher, clock: clock, candidate: candidate, renderer: renderer, done: make(chan struct{}), progress: newProcessProgress()}, nil
}

// Done 只在owner的进程等待和所有reader完成后关闭。
func (execution *ProcessExecution) Done() <-chan struct{} { return execution.done }

// Notifications 通知宿主读取最新快照；慢消费者只会合并中间帧。
func (execution *ProcessExecution) Notifications() <-chan struct{} { return execution.progress.notify }

// Progress 返回已存储的不可变快照，不读取时钟或执行I/O。
func (execution *ProcessExecution) Progress() tool.ExecProgress { return execution.progress.snapshot() }

func startFailureCode(err error) string {
	for _, kind := range []process.Failure{process.Unsupported, process.SandboxUnavailable, process.UnsafeLayout} {
		if errors.Is(err, kind) {
			return string(kind)
		}
	}
	return string(process.StartFailed)
}

// Run 接收一次执行，取消后仍持有所有goroutine并等待清理。
func (execution *ProcessExecution) Run(ctx context.Context) tool.InvocationResult {
	execution.mu.Lock()
	if execution.accepted {
		execution.mu.Unlock()
		return tool.NewExecErrorResult(execution.candidate.Invocation(), tool.ResultError, "execution_already_accepted", "Exec failed: execution_already_accepted")
	}
	execution.accepted = true
	execution.mu.Unlock()
	defer close(execution.done)
	defer close(execution.progress.notify)
	failed := func(status tool.ResultStatus, code string) tool.InvocationResult {
		return tool.NewExecErrorResult(execution.candidate.Invocation(), status, code, "Exec failed: "+code)
	}
	if ctx == nil || ctx.Err() != nil {
		return failed(tool.ResultCancelled, "cancelled")
	}
	started := execution.clock.Now()
	var capture tool.CommandOutputCapture
	var captureErr error
	if execution.outputStore != nil {
		capture, captureErr = execution.outputStore.StartCapture(ctx, execution.candidate.Invocation().InvocationID())
		if capture != nil {
			defer func() { _ = capture.Close() }()
		}
	}

	outWriter := &processOutputWriter{progress: execution.progress, clock: execution.clock, started: started}
	errWriter := &processOutputWriter{progress: execution.progress, stderr: true, clock: execution.clock, started: started}
	if capture != nil {
		outWriter.save = capture.WriteStdout
		errWriter.save = capture.WriteStderr
	}
	owner, err := process.New(process.Config{
		Ready: execution.observer.Ready, Stopping: execution.observer.Stopping, Draining: execution.observer.Draining,
		Launcher: execOwnerLauncher{execution.launcher, execution.candidate}, Clock: execution.clock,
		Stdout: outWriter, Stderr: errWriter, Timeout: time.Duration(execution.candidate.Invocation().Input().TimeoutMillis()) * time.Millisecond,
	})
	if err != nil {
		return failed(tool.ResultError, "process_start_failed")
	}
	owned := owner.Run(ctx)
	if owned.StartError != nil {
		switch {
		case errors.Is(owned.StartError, process.CleanupUnknown):
			return failed(tool.ResultOutcomeUncertain, "process_cleanup_uncertain")
		case errors.Is(owned.StartError, context.Canceled), errors.Is(owned.StartError, context.DeadlineExceeded):
			return failed(tool.ResultCancelled, "cancelled")
		default:
			return failed(tool.ResultError, startFailureCode(owned.StartError))
		}
	}
	if !owned.Started {
		return failed(tool.ResultCancelled, "cancelled")
	}
	cancelled, timedOut, uncertain := owned.Cancelled, owned.TimedOut, owned.Uncertain
	drainExpired := owned.DrainExpired
	notStarted := owned.WaitError != nil && !errors.Is(owned.WaitError, process.ConfirmedStop)
	stdout := outWriter.buffer.Snapshot()
	stderr := errWriter.buffer.Snapshot()

	execution.progress.update(nil, false, max(0, execution.clock.Now().Sub(started).Milliseconds()))
	uncertain = uncertain || drainExpired || owned.StdoutError != nil || owned.StderrError != nil
	// 未启动回执与实际用户输出不可能同时成立，矛盾时保留输出并报告不确定。
	uncertain = uncertain || notStarted && (stdout.Stats().ObservedBytes() != 0 || stderr.Stats().ObservedBytes() != 0)
	if notStarted && !uncertain {
		// 出口已确认两流 EOF，空流也要由持有预留的捕获器结算。
		if capture != nil {
			capture.Finish(true, true, false)
		}
		// 基础设施错误不冒充用户命令退出，也不回传可能含宿主路径的sandbox诊断。
		if cancelled {
			return failed(tool.ResultCancelled, "cancelled")
		}
		if timedOut {
			return failed(tool.ResultError, "timed_out")
		}
		return failed(tool.ResultError, startFailureCode(owned.WaitError))
	}
	status, code := tool.ResultSuccess, "ok"
	if cancelled {
		status, code = tool.ResultCancelled, "cancelled"
	}
	if timedOut {
		status, code = tool.ResultError, "timed_out"
	}
	if uncertain {
		status, code = tool.ResultOutcomeUncertain, "process_cleanup_uncertain"
	}
	if drainExpired {
		code = "output_cleanup_incomplete"
	}
	metadata, err := tool.NewExecResultMetadata(execution.candidate.Invocation().Input().Workdir(), owned.ExitCode, owned.ExitKnown, max(0, execution.clock.Now().Sub(started).Milliseconds()), stdout.Stats(), stderr.Stats(), timedOut, cancelled, false)
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	truncated := tool.ExecOutputNeedsSaving(stdout, stderr, execution.candidate.PreviewAllowance())
	needsSaving := truncated || drainExpired || owned.StdoutError != nil || owned.StderrError != nil
	var preview tool.ModelPreview
	if capture != nil {
		outSaving, errSaving := capture.Finish(owned.StdoutError == nil && !drainExpired, owned.StderrError == nil && !drainExpired, needsSaving)
		metadata, err = metadata.WithOutputSaving(outSaving, errSaving)
	} else if needsSaving && captureErr != nil {
		reason := "storage_unavailable"
		if errors.Is(captureErr, tool.ArtifactQuotaExceeded) {
			reason = "quota_exceeded"
		}
		saving, _ := tool.NewArtifactSaving(tool.ArtifactUnavailable, reason, tool.ArtifactDescriptor{})
		metadata, err = metadata.WithOutputSaving(saving, saving)
	}
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	preview, truncated, err = execution.renderer(stdout, stderr, metadata, execution.candidate.PreviewAllowance())
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	preview, err = tool.NewModelPreview("Exec outcome: " + string(status) + " (" + code + ")\n" + preview.Text())
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	updated, updateErr := tool.NewExecResultMetadata(metadata.Workdir(), owned.ExitCode, owned.ExitKnown, metadata.DurationMillis(), metadata.Stdout(), metadata.Stderr(), timedOut, cancelled, truncated)
	if updateErr == nil {
		metadata, err = updated.WithOutputSaving(metadata.StdoutSaving(), metadata.StderrSaving())
	} else {
		err = updateErr
	}
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	result, err := tool.NewExecInvocationResult(execution.candidate.Invocation(), status, code, preview, metadata)
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	reason := tool.BudgetPreserved
	if truncated {
		reason = tool.BudgetShortened
	}
	budget, budgetErr := tool.NewResultBudgetMetadata(execution.candidate.PreviewAllowance(), len(preview.Text()), reason)
	if budgetErr != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	result, err = result.WithBudget(budget)
	if err != nil {
		return failed(tool.ResultOutcomeUncertain, "invalid_process_result")
	}
	return result
}
