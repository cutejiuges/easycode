package runtime

import (
	"context"
	"errors"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// AgentHost 只向普通会话提供显式发布与打开能力。子运行时不持有该端口。
type AgentHost interface {
	PublishAgent(context.Context, session.AgentOrigin, func()) (*session.JournalWriter, session.Publication, error)
	OpenAgent(context.Context, session.AgentOrigin, domain.InferenceSettings, func()) (AgentResources, error)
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

func agentConfig(r *Runtime, p contextplan.ProviderProfile, prompt string) (session.AgentConfig, uint64, error) {
	c, err := tool.AgentCatalog(p.AgentRole())
	if err != nil {
		return session.AgentConfig{}, 0, err
	}
	v, err := c.View(p.Family())
	if err != nil {
		return session.AgentConfig{}, 0, err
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
	return cfg, p.AgentInitialCost(v, r.projectInstructions, prompt, r.budget), cfg.Validate()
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
