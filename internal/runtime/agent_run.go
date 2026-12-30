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
	slot  *subagent.Reservation
	trace session.AgentTrace
	// 子执行器只接收两种投影出口，不持有父工具组、宿主或父写入器。
	report        func(protocol.AgentProgress)
	observeParent func(context.Context, domain.HookObservation)
	writer        Journal
	start         time.Time
	elapsed       int64
	cause         error
	invalid       bool
}

func (a *agentRun) Poisoned() bool { return a.invalid || a.writer.Poisoned() }
func (a *agentRun) AppendBatch(ctx context.Context, drafts []session.RecordDraft) ([]session.Record, error) {
	records, err := a.writer.AppendBatch(ctx, drafts)
	if err != nil {
		return nil, err
	}
	if err = a.trace.Accept(records); err != nil {
		a.invalid = true
		return nil, err
	}
	a.elapsed = time.Since(a.start).Milliseconds()
	if a.report != nil && a.trace.Started && a.trace.Terminal == 0 {
		a.progress(records[len(records)-1])
	}
	return records, nil
}

// 仅在读取准入或原生输入、工具配对提交后更新。采样的 ready 本身不增加读取次数。
func (a *agentRun) progress(record session.Record) {
	var phase string
	switch record.EventKind {
	case session.EventToolExecutionStarted:
		phase = "reading"
	case session.EventProviderNativeCommit:
		phase = "sampling"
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

// executeChild 将存储或清理错误与可交付的业务失败分离。关闭失败时调用方必须保留父前缀。
func (parent *Runtime) executeChild(ctx context.Context, a *agentRun, p contextplan.ProviderProfile, prompt string, inv tool.Invocation) (result tool.InvocationResult, err error) {
	failed := func() tool.InvocationResult {
		// 首输入前的失败若已写入，以当时的取消来源为准。
		if a.trace.Terminal == 0 {
			a.cause = context.Cause(ctx)
		}
		code := a.failure(nil)
		return tool.NewInvocationErrorResult(inv, tool.AgentStatus(code), code, tool.AgentFailure(code))
	}
	if ctx.Err() != nil {
		return failed(), nil
	}
	host := parent.agentHost
	o := a.trace.Origin
	writer, state, err := host.PublishAgent(ctx, o)
	if writer != nil {
		a.writer = writer
		defer func() { err = errors.Join(err, writer.Close(context.WithoutCancel(ctx))) }()
	}
	if err != nil {
		if state == session.NotPublished {
			return failed(), nil
		}
		return result, err
	}
	if ctx.Err() != nil {
		return failed(), nil
	}
	resources, err := host.OpenAgent(ctx, o, p.InferenceSettings())
	if err != nil {
		if errors.Is(err, AgentCleanupError{}) {
			return result, err
		}
		return failed(), nil
	}
	defer func() { err = errors.Join(err, resources.CloseStorage()) }()
	closeProvider := interruptOnCancel(ctx, resources.CloseProvider)
	defer func() { err = errors.Join(err, closeProvider()) }()
	if ctx.Err() != nil {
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
		return result, errors.New("subagent receipt write failed")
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
