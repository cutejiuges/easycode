package runtime

import (
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/tool"
)

// BoundConversation 将实际会话与核对过的操作和策略一起交给 Runtime。
type BoundConversation struct {
	conversation provider.Conversation
	operations   providerOperations
	cache        domain.CachePolicy
	auto         contextplan.AutoCompactionPolicy
}

// BindConversation 在接管日志之前核对在线操作，保留按需启用的能力。
func BindConversation(c provider.Conversation, cache domain.CachePolicy, auto contextplan.AutoCompactionPolicy) (BoundConversation, error) {
	return bindExecution(c, cache, auto, false)
}

// BindAgentConversation 仅要求读取调用实际需要的结构化协议和终答投影。
func BindAgentConversation(c provider.Conversation, cache domain.CachePolicy) (BoundConversation, error) {
	return bindExecution(c, cache, contextplan.AutoCompactionPolicy{}, true)
}
func bindExecution(c provider.Conversation, cache domain.CachePolicy, auto contextplan.AutoCompactionPolicy, agent bool) (BoundConversation, error) {
	if c == nil {
		return BoundConversation{}, fault.New(fault.CodeProviderUnavailable, "provider conversation is not configured")
	}
	cache = domain.WithDefaultCachePolicy(cache)
	if err := cache.ValidateFamily(c.Family()); err != nil {
		return BoundConversation{}, fault.Wrap(fault.CodeInvalidConfiguration, "cache policy does not match provider conversation", err)
	}
	ops := bindProviderOperations(c, agent)
	caps := c.Capabilities()
	required := tool.CatalogWireRequirements(c.Family())
	if agent {
		required = tool.WireRequirements{Structured: true}
	}
	_, automatic := auto.Threshold()
	switch {
	case agent && ops.agentAnswer == nil:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "missing subagent projector")
	case !caps.Streaming:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "streaming is required")
	case ops.inputEncoding == nil || ops.userInputs == nil:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "user input encoding and preparation are required")
	case required.Structured && !caps.FunctionTools || required.CustomFreeform && !caps.CustomTools || required.FilePatch && !caps.FilePatch:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "provider does not support the tool catalog")
	case ops.toolOutputs == nil:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "tool output preflight and preparation are required")
	case automatic && ops.compaction == nil:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "automatic compaction requires a compaction kernel")
	case (cache.Transport() == domain.OpenAIWebSocketAuto || caps.PreviousResponse) && ops.continuation == nil:
		return BoundConversation{}, fault.New(fault.CodeInvalidConfiguration, "response continuation requires a reset operation")
	}
	return BoundConversation{conversation: c, operations: ops, cache: cache, auto: auto}, nil
}

// ForkSummarySource 仅读取已装配的原生来源，用于核对交接前的持久窗口。
func (bound BoundConversation) ForkSummarySource() (provider.CompactionSource, error) {
	if bound.operations.forkSummary == nil {
		return provider.CompactionSource{}, fault.New(fault.CodeProviderUnavailable, "summary generation is unavailable")
	}
	return bound.operations.forkSummary.ForkSummarySource()
}

// CheckStopRecovery 仅核对已冻结且尚未交付的反馈，不依赖新会话的 Hook 配置。
func (bound BoundConversation) CheckStopRecovery(plan session.StopRecoveryPlan) error {
	return bound.operations.checkStopRecovery(plan.State())
}

func (ops providerOperations) checkStopRecovery(state session.ReplayedStop) error {
	if state.PendingFeedback() && ops.stop == nil {
		return fault.New(fault.CodeInvalidConfiguration, "pending stop feedback requires continuation preparation")
	}
	return nil
}

// providerOperations 从实际会话取得操作，动态能力由对应入口判断。
type providerOperations struct {
	inputEncoding provider.UserInputEncoder
	userInputs    provider.UserInputPreparer
	reports       provider.AgentContextPreparer
	async         provider.AsyncContextPreparer
	toolOutputs   provider.ToolResultPreparer
	stopEncoding  provider.StopFeedbackEncoder
	stop          provider.StopContinuationPreparer
	sessionStart  provider.SessionStartPreparer
	compaction    provider.CompactionKernel
	forkSummary   provider.ForkSummaryGenerator
	continuation  provider.ContinuationResetter
	agentAnswer   provider.AgentProjector
	planProposal  provider.PlanProposalProjector
}

func bindProviderOperations(conversation provider.Conversation, agent bool) providerOperations {
	var operations providerOperations
	operations.inputEncoding, _ = conversation.(provider.UserInputEncoder)
	operations.userInputs, _ = conversation.(provider.UserInputPreparer)
	operations.toolOutputs, _ = conversation.(provider.ToolResultPreparer)
	operations.continuation, _ = conversation.(provider.ContinuationResetter)
	if agent {
		operations.agentAnswer, _ = conversation.(provider.AgentProjector)
		return operations
	}
	operations.reports, _ = conversation.(provider.AgentContextPreparer)
	operations.async, _ = conversation.(provider.AsyncContextPreparer)
	operations.stopEncoding, _ = conversation.(provider.StopFeedbackEncoder)
	operations.stop, _ = conversation.(provider.StopContinuationPreparer)
	operations.sessionStart, _ = conversation.(provider.SessionStartPreparer)
	operations.compaction, _ = conversation.(provider.CompactionKernel)
	operations.forkSummary, _ = conversation.(provider.ForkSummaryGenerator)
	operations.planProposal, _ = conversation.(provider.PlanProposalProjector)
	return operations
}

// checkHookBindings 只校验当前宿主中可达的送模路径，授权仍由每次执行决定。
func (r *Runtime) checkHookBindings(snapshot domain.HookSnapshot, availability domain.HookCode, source domain.SessionStartSource) error {
	if !r.interactiveApprovals || availability != domain.HookOK || len(snapshot.Diagnostics()) != 0 {
		return nil
	}
	ops := r.providerOperations
	for _, d := range snapshot.Declarations() {
		ref := d.Reference
		if ref.Feedback != domain.HookFeedbackModel {
			continue
		}
		if ref.Event == domain.HookSessionStart && !d.Scope.MatchesSessionStart(source) &&
			(ops.compaction == nil || !d.Scope.MatchesSessionStart(domain.SessionStartCompact)) {
			continue
		}
		switch {
		case ref.Async:
			if ops.async == nil {
				return fault.New(fault.CodeInvalidConfiguration, "async hook feedback requires context preparation")
			}
		case ref.Event == domain.HookStop && (ops.stopEncoding == nil || ops.stop == nil):
			return fault.New(fault.CodeInvalidConfiguration, "stop feedback requires encoding and continuation preparation")
		case ref.Event == domain.HookSessionStart && ops.sessionStart == nil:
			return fault.New(fault.CodeInvalidConfiguration, "session start feedback requires context preparation")
		}
	}
	return nil
}
