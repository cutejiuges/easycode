package runtime

import (
	"context"
	"errors"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

// agentRun 不保存上下文。父调用在子操作和关闭动作全部返回前保持名额。
type agentRun struct {
	started   func(time.Time)
	withdrawn func()
	slot      *subagent.Reservation
	trace     session.AgentTrace
	// 子执行器只接收两种投影出口，不持有父工具组、宿主或父写入器。
	report        func(protocol.AgentProgress)
	observeParent func(context.Context, domain.HookObservation)
	writer        Journal
	start         time.Time
	elapsed       int64
	cause         error
	invalid       bool
	abort         func()
}

func (a *agentRun) Poisoned() bool { return a.invalid || a.writer.Poisoned() }
func (a *agentRun) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	started := a.trace.Started
	records, err := a.writer.AppendBatch(ctx, drafts)
	if err != nil {
		if a.writer.Poisoned() {
			a.abort()
		}
		return nil, err
	}
	if err = a.trace.Accept(records); err != nil {
		a.invalid = true
		a.abort()
		return nil, err
	}
	if !started && a.trace.Started && a.started != nil {
		a.started(time.Now())
	}
	if a.trace.Terminal != 0 {
		a.slot.WithdrawStop()
		if a.withdrawn != nil {
			a.withdrawn()
		}
	}
	a.elapsed = time.Since(a.start).Milliseconds()
	if a.report != nil && a.trace.Started && a.trace.Terminal == 0 {
		a.progress(records[len(records)-1])
	}
	return records, nil
}

// 仅在读取准入或原生输入、工具配对提交后更新。采样的 ready 本身不增加读取次数。
func (a *agentRun) progress(record session.Record) {
	var phase protocol.AgentProgressPhase
	switch record.EventKind {
	case session.EventToolExecutionStarted:
		phase = protocol.AgentReading
	case session.EventProviderNativeCommit:
		phase = protocol.AgentSampling
	default:
		return
	}
	stats, err := a.trace.Stats(a.elapsed)
	if err != nil {
		return
	}
	o := a.trace.Origin
	a.report(protocol.AgentProgress{InvocationID: string(o.Invocation), Child: o.Link.Child, Role: o.Link.Role, Sequence: record.Sequence, Phase: phase, Stats: stats})
}

func (a *agentRun) failure(err error) string {
	if a.cause != nil && !errors.Is(a.cause, errAgentTimeout) {
		return "subagent_cancelled"
	}
	if !a.trace.Started {
		return "subagent_start_failed"
	}
	if errors.Is(a.cause, errAgentTimeout) {
		return "subagent_timeout"
	}
	var f *fault.Error
	if errors.Is(err, errAgentBudget) || errors.As(err, &f) && (f.Code == fault.CodeContextLimitExceeded || f.Code == fault.CodeToolResultBudgetExceeded) {
		return "subagent_budget_exceeded"
	}
	return "subagent_run_failed"
}

// executeReservedAgent 在子资源全部关闭后结束执行。名额由前台收集者或接管回执的会话归还。
func (parent *Runtime) executeReservedAgent(ctx context.Context, a *agentRun, plan agentCandidate, releaseDeadline context.CancelFunc) (tool.InvocationResult, error) {
	input, _ := plan.inv.Agent()
	result, err := parent.executeChild(ctx, a, plan.profile, input.Prompt, plan.inv)
	if err != nil {
		a.abort()
	}
	releaseDeadline()
	if !a.slot.Finish() {
		a.abort()
		err = errors.Join(err, errors.New("subagent already finished"))
	}
	return result, err
}

// executeChild 将存储或清理错误与可交付的业务失败分离。关闭失败时调用方必须保留父前缀。
func (parent *Runtime) executeChild(ctx context.Context, a *agentRun, p contextplan.ProviderProfile, prompt string, inv tool.Invocation) (result tool.InvocationResult, err error) {
	failed := func() tool.InvocationResult {
		// 首输入前的失败若已写入，以当时的取消来源为准。
		if a.trace.Terminal == 0 {
			a.slot.WithdrawStop()
			a.cause = context.Cause(ctx)
		}
		return agentFailure(inv, a.failure(nil))
	}
	if ctx.Err() != nil || a.slot.Blocked() {
		return failed(), nil
	}
	host := parent.agentHost
	o := a.trace.Origin
	writer, state, err := host.PublishAgent(ctx, o, a.abort)
	if writer != nil {
		a.writer = writer
		defer func() {
			if err != nil {
				a.abort()
			}
			err = errors.Join(err, writer.Close(context.WithoutCancel(ctx)))
		}()
	}
	if err != nil {
		if state == session.NotPublished {
			return failed(), nil
		}
		a.abort()
		return result, err
	}
	if ctx.Err() != nil || a.slot.Blocked() {
		return failed(), nil
	}
	resources, err := host.OpenAgent(ctx, o, p.InferenceSettings(), a.abort)
	if err != nil {
		if errors.Is(err, AgentCleanupError{}) {
			a.abort()
			return result, err
		}
		return failed(), nil
	}
	defer func() { err = errors.Join(err, resources.CloseStorage()) }()
	closeProvider := interruptOnCancel(ctx, func() error {
		if a.withdrawn != nil && ctx.Err() != nil {
			a.withdrawn()
		}
		closeErr := resources.CloseProvider()
		if closeErr != nil {
			a.abort()
		}
		return closeErr
	})
	defer func() {
		if err != nil {
			a.abort()
		}
		err = errors.Join(err, closeProvider())
	}()
	if ctx.Err() != nil || a.slot.Blocked() {
		return failed(), nil
	}
	r, err := parent.childRuntime(a, resources, p)
	if err != nil {
		return failed(), nil
	}
	runErr := a.run(ctx, r, prompt)
	if r.executionUnavailable() || a.trace.Started && a.trace.Terminal == 0 {
		return result, errors.Join(errors.New("subagent journal incomplete"), runErr)
	}
	if !a.trace.Started {
		return failed(), nil
	}
	completion, err := a.trace.Complete(r.providerOperations.agentAnswer, a.elapsed)
	if err != nil {
		return result, err
	}
	draft, err := session.NewAgentFinishedDraft(a.trace.Turn, completion)
	if err != nil {
		return result, err
	}
	records, err := writer.AppendBatch(context.WithoutCancel(ctx), []session.RecordDraft{draft})
	if err != nil || len(records) != 1 {
		return result, errors.Join(errors.New("subagent receipt write failed"), err)
	}
	result, err = completion.Result(inv, records[0])
	if err != nil {
		return result, err
	}
	status := "failed"
	switch completion.Code {
	case "ok":
		status = "success"
	case "subagent_timeout":
		status = "timeout"
	case "subagent_cancelled":
		status = "cancelled"
	}
	a.observe(context.WithoutCancel(ctx), domain.HookSubagentStop, status)
	return result, nil
}

func (a *agentRun) observe(ctx context.Context, event domain.HookEvent, status string) {
	if a.slot.Blocked() {
		return
	}
	o := a.trace.Origin
	a.observeParent(ctx, domain.HookObservation{Event: event, TurnID: o.Parent.TurnID, Child: o.Link.Child, Role: o.Link.Role, Status: status})
}

// interruptOnCancel 在消费流之外发起关闭。主路径与取消路径由停止函数决定唯一执行者。
func interruptOnCancel(ctx context.Context, closeResource func() error) func() error {
	done := make(chan struct{})
	var err error
	stop := context.AfterFunc(ctx, func() { err = closeResource(); close(done) })
	return func() error {
		if stop() {
			return closeResource()
		}
		<-done
		return err
	}
}
