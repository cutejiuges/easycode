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

// AgentHost 只向普通会话提供显式发布与打开能力。子运行时不持有该端口。
type AgentHost interface {
	PublishAgent(context.Context, session.AgentOrigin) (*session.JournalWriter, session.Publication, error)
	OpenAgent(context.Context, session.AgentOrigin, domain.InferenceSettings) (AgentResources, error)
}

// AgentResources 成功交接后由子操作独占，连接关闭可以独立中断活动流。
type AgentResources struct {
	Bound         BoundConversation
	Tools         tool.Binding
	Store         tool.TextOutputStore
	References    *tool.ArtifactReferences
	CloseProvider func() error
	CloseStorage  func() error
}

type AgentCleanupError struct{}

func (AgentCleanupError) Error() string { return "subagent resource cleanup failed" }

var errAgentBudget = errors.New("subagent budget exceeded")
var errAgentTimeout = errors.New("subagent deadline exceeded")

func agentConfig(r *Runtime, p contextplan.ProviderProfile) (session.AgentConfig, error) {
	c, err := tool.AgentCatalog(p.AgentRole())
	if err != nil {
		return session.AgentConfig{}, err
	}
	v, err := c.View(p.Family())
	if err != nil {
		return session.AgentConfig{}, err
	}
	s := p.InferenceSettings()
	t := s.Thinking()
	cfg := session.AgentConfig{
		Service: r.serviceID, Family: p.Family(), Wire: r.providerWire,
		Model: p.Model(), Output: s.MaxOutputTokens(),
		Thinking: t.Mode(), Budget: t.BudgetTokens(), Display: t.Display(),
		AnthropicEffort: s.AnthropicEffort(), OpenAIEffort: s.OpenAIEffort(), Summary: s.Summary(),
		Instructions: domain.ContentFingerprint([]byte(contextplan.ExecutionInstructions(p.WorkMode(), p.AgentRole()))),
		Tools:        v.Fingerprint(), Project: r.projectInstructions.Revision(),
	}
	return cfg, cfg.Validate()
}

// executeAgent 在普通独占位置等待。持久化不明时只保留前缀，不以普通错误结果覆盖。
func (g *toolGroup) executeAgent(ctx context.Context, call *toolExecutionCall, allowance int) (tool.InvocationResult, bool, error) {
	inv := call.original
	input, _ := inv.Agent()
	r := g.session
	fail := func(code string) (tool.InvocationResult, bool, error) {
		result := tool.NewInvocationErrorResult(inv, tool.AgentStatus(code), code, tool.AgentFailure(code))
		err := g.persistToolResult(context.WithoutCancel(ctx), call.origin.TurnID, &result)
		return result, false, errors.Join(err, ctx.Err())
	}
	fatal := func(err error) (tool.InvocationResult, bool, error) {
		r.blockExecution()
		return tool.InvocationResult{}, false, fault.Wrap(fault.CodeSessionWrite, "subagent completion could not be confirmed", err)
	}
	if ctx.Err() != nil {
		return fail("cancelled")
	}
	if g.resultBudget.BodyExhausted() {
		return fail("result_budget_exceeded")
	}
	if r.agentHost == nil || g.turn == nil {
		return fail("subagent_limit_exceeded")
	}
	profile, err := g.turn.op.profile.ForAgent(input.Role, r.budget)
	if err != nil {
		return fail("subagent_inference_unsupported")
	}
	cfg, err := agentConfig(r, profile)
	if err != nil {
		return fatal(err)
	}
	id, err := domain.GenerateThreadID()
	if err != nil || id == r.rootID {
		return fatal(errors.New("invalid subagent identity"))
	}
	slot, ok := r.tree.Reserve(&g.turn.agentBudget, r.threadID, call.readySequence, id)
	if !ok {
		return fail("subagent_limit_exceeded")
	}
	defer slot.Release()
	start := time.Now()
	child, cancel := context.WithTimeoutCause(ctx, subagent.Timeout, errAgentTimeout)
	defer cancel()
	link := domain.AgentLink{Child: id, Role: input.Role, Input: input.Digest(), Config: cfg.Digest(), Allowance: allowance}
	call.agent = &link
	admitted, admissionErr := g.admitToolExecution(child, call.origin.TurnID, inv)
	if !admitted {
		if admissionErr != nil {
			return fatal(admissionErr)
		}
		return fail("cancelled")
	}
	if !slot.Confirm() {
		return fatal(errors.New("subagent reservation lost"))
	}
	draft, err := session.NewAgentStartedDraft(call.origin.TurnID, inv.InvocationID(), link)
	if err != nil {
		return fatal(err)
	}
	origin := session.AgentOrigin{
		Root: r.rootID, Parent: call.origin, Invocation: inv.InvocationID(),
		Call: inv.ProviderCallID(), Started: call.admission.Sequence(),
		StartedDigest: domain.ContentFingerprint(draft.PayloadBytes()), Link: link, Config: cfg,
	}
	run := agentRun{slot: slot, trace: session.AgentTrace{Origin: origin}, start: start, observeParent: r.observe}
	if emit := g.emit; emit != nil {
		run.report = func(p protocol.AgentProgress) {
			if event, err := protocol.NewAgentProgress(p); err == nil {
				emit(r.decorate(event, origin.Parent.TurnID))
			}
		}
	}
	if admissionErr != nil {
		cancel()
	}
	result, err := r.executeChild(child, &run, profile, input.Prompt, inv)
	if err != nil || admissionErr != nil {
		return fatal(errors.Join(err, admissionErr))
	}
	if !slot.Finish() {
		return fatal(errors.New("subagent already finished"))
	}
	if result.AgentResult().Receipt == nil {
		return fail(result.Code())
	}
	call.ticket, err = g.resultBudget.Reserve(tool.CapabilityAgent, false)
	if err != nil || call.ticket.BaseAllowance() != result.Budget().Allowance() {
		return fatal(errors.New("subagent budget changed"))
	}
	if err = g.appendFrozenResult(context.WithoutCancel(ctx), call.origin.TurnID, &result); err != nil {
		return fatal(err)
	}
	return result, false, ctx.Err()
}

func (r *Runtime) childRuntime(a *agentRun, resources AgentResources, p contextplan.ProviderProfile) (*Runtime, error) {
	o := a.trace.Origin
	view, err := resources.Tools.Catalog().View(p.Family())
	if err != nil || view.Fingerprint() != o.Config.Tools {
		return nil, errors.New("invalid subagent tools")
	}
	return newRuntime(resources.Bound, Config{
		SessionID: o.Parent.SessionID, ThreadID: o.Link.Child, ParentThreadID: o.Parent.ThreadID,
		InitialTaskProgress: domain.NewNoTaskProgress(), Journal: a,
		ContextProfile: p, ContextBudget: r.budget, ContextPlanner: r.planner,
		ProviderWire: o.Config.Wire, ToolBinding: resources.Tools,
		TextOutputStore:    resources.Store,
		ArtifactReferences: resources.References, ProjectInstructions: r.projectInstructions,
	}, a)
}

// run 使用私有事件出口，原文、用量和缓存快照不会进入宿主队列。
func (a *agentRun) run(ctx context.Context, r *Runtime, prompt string) error {
	id, err := domain.GenerateInputID()
	if err != nil {
		return err
	}
	input, err := domain.NewUserInput(id, prompt)
	if err != nil {
		return err
	}
	op := operation{session: r, profile: r.profile, catalog: r.toolCatalog, emit: func(protocol.Event) {}}
	return op.runTurn(ctx, []domain.UserInput{input}, nil)
}
