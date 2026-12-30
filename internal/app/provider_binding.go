package app

import (
	"context"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/provider/anthropic"
	"easycode/internal/provider/openai"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
)

type providerResource interface {
	provider.Factory
	Close() error
}

// onlineProvider 只在装配点组合在线操作，不扩大会话工厂及只读历史接口。
type onlineProvider interface {
	providerResource
	Probe(context.Context) provider.ProbeResult
}

// branchHistoryReader 在装配边界组合原生回放、源端选文与目标编码，预览仅用只读子集。
type branchHistoryReader interface {
	provider.StoredHistoryReader
	AgentHistory(context.Context, string, []provider.RestoreRecord, string) (provider.AgentProjector, error)
	provider.ImportedSummaryReader
	SelectForkSummary(provider.CheckpointEnvelope) (domain.ContextSummary, error)
}

// providerBinding 以同一协议身份选择在线工厂和无凭据的只读策略。
type providerBinding struct {
	wire    string
	open    func(config.Provider, config.ProviderSettings) (onlineProvider, error)
	history branchHistoryReader
}

func bindProvider(family domain.ProviderFamily) (providerBinding, error) {
	wire := family.Wire()
	switch family {
	case domain.ProviderAnthropic:
		return providerBinding{wire: wire, open: openAnthropic, history: anthropic.NewHistoryReader()}, nil
	case domain.ProviderOpenAI:
		return providerBinding{wire: wire, open: openOpenAI, history: openai.NewHistoryReader()}, nil
	default:
		return providerBinding{}, fault.New(fault.CodeProviderUnavailable, "provider is unavailable")
	}
}

func openAnthropic(target config.Provider, settings config.ProviderSettings) (onlineProvider, error) {
	return anthropic.New(anthropic.Config{
		BaseURL:     target.BaseURL,
		APIKey:      target.APIKey,
		Model:       target.Model,
		CachePolicy: settings.Cache,
		Inference:   settings.Inference,
	})
}

func openOpenAI(target config.Provider, settings config.ProviderSettings) (onlineProvider, error) {
	instance, err := openai.New(openai.Config{
		BaseURL:     target.BaseURL,
		APIKey:      target.APIKey,
		Model:       target.Model,
		CachePolicy: settings.Cache,
		Inference:   settings.Inference,
	})
	if err == nil && instance.Capabilities().ReasoningSummary != (settings.Inference.Summary() != "") {
		_ = instance.Close()
		return nil, fault.New(fault.CodeInvalidConfiguration, "reasoning capability is inconsistent")
	}
	return instance, err
}

// sessionProvider 仅持有创建与恢复会话需要的工厂和原生证据接口。
type sessionProvider struct {
	serviceID domain.ServiceID
	factory   provider.Factory
	settings  config.ProviderSettings
	wire      string
	history   branchHistoryReader
}

func (binding providerBinding) bindSession(factory provider.Factory, settings config.ProviderSettings, serviceID domain.ServiceID) sessionProvider {
	return sessionProvider{serviceID: serviceID, factory: factory, settings: settings, wire: binding.wire, history: binding.history}
}

func bindTranscriptProjector(conversation provider.Conversation) provider.TranscriptProjector {
	projector, _ := conversation.(provider.TranscriptProjector)
	return projector
}

func (binding sessionProvider) validateConversation(c provider.Conversation) error {
	if c == nil {
		return fault.New(fault.CodeProviderUnavailable, "provider conversation is not configured")
	}
	if c.Family() != binding.factory.Family() || c.Family().Wire() != binding.wire {
		return fault.New(fault.CodeInvalidConfiguration, "provider conversation identity mismatch")
	}
	return nil
}

// bindOnline 在只读还原完成后、首次日志变更前绑定实际会话。只读回退点无需接管。
func (binding sessionProvider) bindOnline(ctx context.Context, target *assembledSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	bound, err := chatRuntime.BindConversation(target.conversation, binding.settings.Cache, binding.settings.AutoCompaction)
	if err != nil {
		return err
	}
	projector := bindTranscriptProjector(target.conversation)
	if projector == nil {
		return fault.New(fault.CodeInvalidConfiguration, "transcript projection is required")
	}
	if plan, ok := target.pendingTurn.(session.StopRecoveryPlan); ok {
		if err := bound.CheckStopRecovery(plan); err != nil {
			return err
		}
	}
	target.bound, target.projector = bound, projector
	return nil
}
