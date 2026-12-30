package app

import (
	"context"
	"errors"

	"easycode/internal/config"
	"easycode/internal/domain"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/session/artifact"
	"easycode/internal/tool"
	"easycode/internal/tool/builtin"
)

// agentHost 保留本会话选定的服务及同根只读工具，不向子线程转交宿主或父会话资源。
type agentHost struct {
	target   config.Provider
	settings config.ProviderSettings
	binding  providerBinding
	roots    *chatRoots
	read     tool.ReadExecutor
	glob     tool.GlobExecutor
	grep     tool.GrepExecutor
}

func (h *agentHost) PublishAgent(ctx context.Context, o session.AgentOrigin, abort func()) (*session.JournalWriter, session.Publication, error) {
	if err := h.roots.layout.Check(ctx); err != nil {
		return nil, session.NotPublished, err
	}
	return h.roots.repository.PublishAgent(ctx, o, abort)
}

func (h *agentHost) OpenAgent(ctx context.Context, o session.AgentOrigin, inference domain.InferenceSettings, abort func()) (out chatRuntime.AgentResources, err error) {
	if o.Config.Service != h.target.ServiceID() || o.Config.Model != h.target.Model || o.Config.Family != h.target.Family {
		return out, errors.New("agent provider mismatch")
	}
	store, err := artifact.Open(ctx, h.roots.layout, o.Link.Child)
	if err != nil {
		if artifact.CloseFailure(err) != nil {
			abort()
			return out, errors.Join(chatRuntime.AgentCleanupError{}, err)
		}
		return out, err
	}
	rollback := func(closeResource func() error) {
		if err == nil {
			return
		}
		if closeErr := closeResource(); closeErr != nil {
			abort()
			err = errors.Join(chatRuntime.AgentCleanupError{}, err, closeErr)
		}
	}
	defer rollback(store.Close)
	refs, err := tool.NewArtifactReferences(o.Link.Child, nil)
	if err != nil {
		return out, err
	}
	reader, err := builtin.NewReadArtifactExecutor(artifactRangeReader{store: store, references: refs})
	if err != nil {
		return out, err
	}
	tools, err := tool.NewAgentBinding(o.Link.Role, h.read, h.glob, h.grep, reader)
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	settings := h.settings
	settings.Inference = inference
	instance, err := h.binding.open(h.target, settings)
	if err != nil {
		return out, err
	}
	defer rollback(instance.Close)
	conversation, err := instance.NewConversation(o.Link.Child)
	if err != nil {
		return out, err
	}
	bound, err := chatRuntime.BindAgentConversation(conversation, settings.Cache)
	if err != nil {
		return out, err
	}
	return chatRuntime.AgentResources{Bound: bound, Tools: tools, Store: artifactOutputStore{store: store}, References: refs, CloseProvider: instance.Close, CloseStorage: store.Close}, nil
}
