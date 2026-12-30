// Package runtime 实现共享会话、回合提交与宿主控制。
package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	"easycode/internal/provider"
	"easycode/internal/session"
	"easycode/internal/subagent"
	"easycode/internal/tool"
)

const (
	maxSamplesPerTurn      = 16
	maxToolCallsPerTurn    = tool.MaxBudgetCalls
	maxParallelReadWorkers = 8
)

// Emitter 接收 Runtime 产生的共享语义事件。
type Emitter func(protocol.Event)

// Journal 是 Runtime 所需的最小 durable Session 能力。
type Journal interface {
	AppendBatch(context.Context, []session.RecordDraft) ([]session.Record, error)
	Poisoned() bool
}

// TurnIDGenerator 为每个被接受的 turn 分配稳定 UUIDv7 标识。
type TurnIDGenerator func() (domain.TurnID, error)

// InvocationIDGenerator 为durable ready call分配UUIDv7身份。
type InvocationIDGenerator func() (tool.InvocationID, error)
type ApprovalRequestIDGenerator func() (tool.ApprovalRequestID, error)

// ContextPlanner 是 Runtime 在 Provider 副作用前使用的纯内存规划能力。
type ContextPlanner interface {
	Plan(contextplan.PlanningInput) (contextplan.ContextPlan, error)
}

// Config 固定一个 Session-bound Runtime 的身份与 durable 边界。
type Config struct {
	AgentHost                 AgentHost
	RootThreadID              domain.ThreadID
	ServiceID                 domain.ServiceID
	MCP                       MCPSource
	InitialSessionTitle       domain.SessionTitle
	InitialTaskProgress       domain.TaskProgressState
	InteractiveQuestions      bool
	GenerateQuestionRequestID func() (domain.QuestionRequestID, error)
	CompactionHistory         CompactionHistoryObserver
	CompactionOutputTokens    uint64
	TextOutputStore           tool.TextOutputStore
	ToolHistory               ToolHistoryObserver
	HookHistory               HookHistoryObserver
	StopHistory               StopHistoryObserver
	NativeBatchHistory        NativeBatchHistoryObserver
	ArtifactReferences        *tool.ArtifactReferences
	SessionID                 domain.SessionID
	ThreadID                  domain.ThreadID
	ParentThreadID            domain.ThreadID
	ThreadUsage               domain.ThreadUsage
	Journal                   Journal
	GenerateTurnID            TurnIDGenerator
	GenerateInvocationID      InvocationIDGenerator
	InvocationHistory         session.InvocationHistory
	RestoredCacheBaseline     bool
	ContextProfile            contextplan.ProviderProfile
	ProviderWire              string
	ToolBinding               tool.Binding
	GenerateApprovalRequestID ApprovalRequestIDGenerator
	InteractiveApprovals      bool
	ProjectInstructions       domain.ProjectInstructionsSnapshot
	ContextBudget             contextplan.Budget
	ContextPlanner            ContextPlanner
}

// Runtime 持有一条会话级 Provider Conversation 和同一 thread journal。
type Runtime struct {
	agents               agentSlot
	agentHost            AgentHost
	rootID               domain.ThreadID
	serviceID            domain.ServiceID
	agent                *agentRun
	tree                 *subagent.Tree
	commands             commandSlot
	mcp                  MCPSource
	background           hookBackground
	initialSessionTitle  domain.SessionTitle
	tasks                taskProgressProjection
	interactiveQuestions bool
	newQuestionRequestID func() (domain.QuestionRequestID, error)
	questions            questionState

	hooks                        hookState
	skillInstallation            skillInstallation
	inputPreparer                InputPreparer
	userInputCommitted           func(domain.UserInput) (protocol.Event, error)
	skillCatalog                 domain.SkillCatalog
	cachePolicy                  domain.CachePolicy
	restoredCacheBaseline        bool
	cache                        cacheDiagnostics
	autoCompactionFailures       uint8
	autoCompactionFailedRevision uint64
	autoCompactionPolicy         contextplan.AutoCompactionPolicy
	compactionHistory            CompactionHistoryObserver
	compactionOutputTokens       uint64
	compactionDeadline           func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	textOutputStore              tool.TextOutputStore
	toolHistory                  ToolHistoryObserver
	hookHistory                  HookHistoryObserver
	stopHistory                  StopHistoryObserver
	nativeBatchHistory           NativeBatchHistoryObserver
	sessionStartSource           domain.SessionStartSource
	artifactReferences           *tool.ArtifactReferences
	conversation                 provider.Conversation
	providerOperations           providerOperations
	providerWire                 string
	journal                      Journal
	sessionID                    domain.SessionID
	threadID                     domain.ThreadID
	parentThreadID               domain.ThreadID
	threadUsage                  *domain.ThreadUsage
	newTurnID                    TurnIDGenerator
	newInvocationID              InvocationIDGenerator
	invocations                  invocationLedger
	profile                      contextplan.ProviderProfile
	tools                        tool.Components
	toolCatalog                  tool.CatalogSnapshot
	planToolCatalog              tool.CatalogSnapshot
	newApprovalRequestID         ApprovalRequestIDGenerator
	interactiveApprovals         bool
	readObservations             readObservations
	approvals                    approvalState
	projectInstructions          domain.ProjectInstructionsSnapshot
	budget                       contextplan.Budget
	planner                      ContextPlanner
	control                      atomic.Uint32
	active                       atomic.Bool
	executionBlocked             atomic.Bool
}

// New 创建已绑定稳定 Session 身份的共享 Runtime。
func New(bound BoundConversation, config Config) (*Runtime, error) {
	return newRuntime(bound, config, nil)
}
func newRuntime(bound BoundConversation, config Config, agent *agentRun) (*Runtime, error) {
	conversation := bound.conversation
	if conversation == nil {
		return nil, fault.New(fault.CodeInvalidConfiguration, "bound provider conversation is required")
	}
	if (bound.operations.agentAnswer != nil) != (agent != nil) {
		return nil, fault.New(fault.CodeInvalidConfiguration, "provider execution role mismatch")
	}
	if !config.SessionID.Valid() || !config.ThreadID.Valid() || config.ParentThreadID != "" &&
		(!config.ParentThreadID.Valid() || config.ParentThreadID == config.ThreadID) {
		return nil, fault.New(fault.CodeTurnFailed, "runtime session identity is invalid")
	}
	if config.InitialSessionTitle != "" && config.InitialSessionTitle.Validate() != nil {
		return nil, fault.New(fault.CodeSessionCorruption, "session title is invalid")
	}
	if config.Journal == nil {
		return nil, fault.New(fault.CodeSessionWrite, "session journal is not configured")
	}
	if err := config.ContextProfile.Validate(); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime context profile is invalid", err)
	}
	if config.ContextProfile.WorkMode() != domain.WorkModeDefault {
		return nil, fault.New(fault.CodeInvalidConfiguration, "runtime work mode must start in default")
	}
	if config.ContextProfile.Family() != conversation.Family() {
		return nil, fault.New(fault.CodeInvalidConfiguration, "runtime context profile provider does not match conversation")
	}
	if config.ProviderWire != conversation.Family().Wire() {
		return nil, fault.New(fault.CodeInvalidConfiguration, "runtime provider wire does not match conversation")
	}
	catalog := config.ToolBinding.Catalog()
	if err := catalog.Validate(); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime tool catalog is invalid", err)
	}
	if _, err := catalog.View(conversation.Family()); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime tool catalog Provider view is invalid", err)
	}
	var planCatalog tool.CatalogSnapshot
	var tree *subagent.Tree
	if agent == nil {
		if config.ContextProfile.AgentRole() != "" {
			return nil, fault.New(fault.CodeInvalidConfiguration, "subagent requires private execution")
		}
		var err error
		planCatalog, err = catalog.ForPlanMode()
		if err != nil {
			return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime plan tool catalog is invalid", err)
		}
		if config.AgentHost != nil {
			if !config.RootThreadID.Valid() || !config.ServiceID.Valid() {
				return nil, fault.New(fault.CodeInvalidConfiguration, "invalid subagent root")
			}
			tree = subagent.NewTree(config.ThreadID)
		}
	} else if catalog.ValidateExecution(domain.WorkModeDefault, agent.trace.Origin.Link.Role) != nil || config.AgentHost != nil || config.ContextProfile.AgentRole() != agent.trace.Origin.Link.Role {
		return nil, fault.New(fault.CodeInvalidConfiguration, "invalid private tool catalog")
	}
	if config.GenerateQuestionRequestID == nil {
		config.GenerateQuestionRequestID = domain.GenerateQuestionRequestID
	}
	if err := config.InitialTaskProgress.Validate(); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime task progress is invalid", err)
	}
	if config.GenerateApprovalRequestID == nil {
		config.GenerateApprovalRequestID = tool.GenerateApprovalRequestID
	}
	projectInstructions, err := config.ProjectInstructions.Clone()
	if err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime project instructions are invalid", err)
	}
	if err := config.ContextBudget.ValidateInference(config.ContextProfile.InferenceSettings()); err != nil {
		return nil, fault.Wrap(fault.CodeInvalidConfiguration, "runtime context budget is invalid", err)
	}
	if config.ContextPlanner == nil {
		return nil, fault.New(fault.CodeInvalidConfiguration, "runtime context planner is not configured")
	}
	if config.CompactionOutputTokens == 0 {
		config.CompactionOutputTokens = 4096
	}
	if config.CompactionOutputTokens > 65536 {
		return nil, fault.New(fault.CodeInvalidConfiguration, "compaction output tokens are invalid")
	}
	if config.GenerateTurnID == nil {
		config.GenerateTurnID = domain.GenerateTurnID
	}
	if config.GenerateInvocationID == nil {
		config.GenerateInvocationID = tool.GenerateInvocationID
	}
	if config.ArtifactReferences == nil {
		var err error
		config.ArtifactReferences, err = tool.NewArtifactReferences(config.ThreadID, nil)
		if err != nil {
			return nil, fault.New(fault.CodeInvalidConfiguration, "artifact references are invalid")
		}
	}
	usage := config.ThreadUsage
	r := &Runtime{tree: tree, agentHost: config.AgentHost, agent: agent, rootID: config.RootThreadID, serviceID: config.ServiceID,
		commands:               commandSlot{wake: make(chan struct{}, 1)},
		background:             newHookBackground(),
		parentThreadID:         config.ParentThreadID,
		threadUsage:            &usage,
		initialSessionTitle:    config.InitialSessionTitle,
		tasks:                  taskProgressProjection{state: config.InitialTaskProgress.Clone()},
		autoCompactionPolicy:   bound.auto,
		compactionHistory:      config.CompactionHistory,
		compactionDeadline:     context.WithTimeout,
		compactionOutputTokens: config.CompactionOutputTokens,
		toolHistory:            config.ToolHistory,
		hookHistory:            config.HookHistory,
		stopHistory:            config.StopHistory,
		nativeBatchHistory:     config.NativeBatchHistory,
		interactiveQuestions:   config.InteractiveQuestions, newQuestionRequestID: config.GenerateQuestionRequestID,
		userInputCommitted: protocol.NewUserInputCommitted,
		textOutputStore:    config.TextOutputStore,
		artifactReferences: config.ArtifactReferences,
		conversation:       conversation, providerOperations: bound.operations, providerWire: config.ProviderWire, journal: config.Journal,
		sessionID: config.SessionID, threadID: config.ThreadID, newTurnID: config.GenerateTurnID,
		newInvocationID: config.GenerateInvocationID,
		invocations:     invocationLedger{history: config.InvocationHistory, committed: make(map[tool.InvocationID]struct{})},
		cachePolicy:     bound.cache, restoredCacheBaseline: config.RestoredCacheBaseline,
		profile: config.ContextProfile,
		mcp:     config.MCP, toolCatalog: catalog, planToolCatalog: planCatalog, tools: config.ToolBinding.Components(),
		newApprovalRequestID: config.GenerateApprovalRequestID, interactiveApprovals: config.InteractiveApprovals, projectInstructions: projectInstructions,
		budget: config.ContextBudget, planner: config.ContextPlanner,
	}
	if agent == nil {
		r.agents.wake = make(chan struct{}, 1)
		if tree != nil {
			r.journal = agentJournal{Journal: config.Journal, slot: &r.agents}
		}
	}
	return r, nil
}

// releaseFailedContinuation 在失败或取消的操作收口时，由原 worker 清除瞬态续写资格。
func (runtime *Runtime) releaseFailedContinuation(ctx context.Context, operationErr error) {
	if operationErr == nil && ctx.Err() == nil {
		return
	}
	if resetter := runtime.providerOperations.continuation; resetter != nil {
		// 已有操作错误；若会话有其他 owner，由它负责在当前生命周期收口。
		_ = resetter.ResetContinuation()
	}
}

func (runtime *Runtime) validateTurnRequest(ctx context.Context, emit Emitter) error {
	if ctx == nil {
		return fault.New(fault.CodeTurnFailed, "turn context is required")
	}
	if emit == nil {
		return fault.New(fault.CodeTurnFailed, "event emitter is required")
	}
	if runtime == nil || runtime.conversation == nil {
		return fault.New(fault.CodeProviderUnavailable, "provider conversation is not configured")
	}
	if runtime.executionUnavailable() {
		return fault.New(fault.CodeSessionWrite, "session journal is poisoned")
	}
	return nil
}

func (runtime *Runtime) beginTurn(ctx context.Context, emit Emitter) (domain.TurnID, error) {
	turnID, err := runtime.newTurnID()
	if err != nil || !turnID.Valid() {
		if err == nil {
			err = fmt.Errorf("generated turn ID is invalid")
		}
		failure := fault.Wrap(fault.CodeTurnFailed, "turn identity generation failed", err)
		return turnID, failure
	}
	activation, err := runtime.hookActivation()
	if err != nil {
		runtime.emitFailure(emit, turnID, err, nil)
		return turnID, err
	}
	startedDraft, err := session.NewTurnStartedDraft(turnID, activation)
	if err != nil {
		failure := fault.Wrap(fault.CodeTurnFailed, "build turn start failed", err)
		runtime.emitFailure(emit, turnID, failure, nil)
		return turnID, failure
	}
	if _, err := runtime.journal.AppendBatch(ctx, []session.RecordDraft{startedDraft}); err != nil {
		// writer 未接纳的取消没有开始事实，也没有待补的失败终态。
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) && !runtime.journal.Poisoned() {
			failure := fault.Wrap(fault.CodeUserCancelled, "turn was cancelled", err)
			runtime.emitFailure(emit, turnID, failure, nil)
			return turnID, failure
		}
		failure := fault.Wrap(fault.CodeSessionWrite, "persist turn start failed", err)
		runtime.blockExecution()
		runtime.emitFailure(emit, turnID, failure, nil)
		return turnID, failure
	}
	emit(runtime.decorate(protocol.NewTurnStarted(), turnID))
	return turnID, nil
}

func (runtime *Runtime) failTurn(ctx context.Context, emit Emitter, turnID domain.TurnID, cause error, presentation *samplePresentationState) error {
	code, message, cancelled := failureSummary(cause)
	if runtime.agent != nil {
		code = fault.Code(runtime.agent.failure(cause))
		message = ""
		cancelled = code == "subagent_cancelled"
	}
	if !runtime.executionUnavailable() {
		failureDraft, draftErr := session.NewTurnFailedDraft(turnID, session.TurnFailedPayload{
			Code: string(code), Message: message, Cancelled: cancelled,
		})
		if draftErr != nil {
			failure := fault.Wrap(fault.CodeSessionWrite, "build turn failure failed", draftErr)
			runtime.blockExecution()
			runtime.emitFailure(emit, turnID, failure, presentation)
			return failure
		}
		_, err := runtime.journal.AppendBatch(ctx, []session.RecordDraft{failureDraft})
		if err != nil {
			failure := fault.Wrap(fault.CodeSessionWrite, "persist turn failure failed", err)
			runtime.blockExecution()
			runtime.emitFailure(emit, turnID, failure, presentation)
			return failure
		}
	}
	runtime.emitFailure(emit, turnID, cause, presentation)
	return cause
}

func (runtime *Runtime) decorate(event protocol.Event, turnID domain.TurnID) protocol.Event {
	event.SessionID = runtime.sessionID
	event.ThreadID = runtime.threadID
	event.TurnID = turnID
	return event
}

func (runtime *Runtime) emitFailure(emit Emitter, turnID domain.TurnID, err error, state *samplePresentationState) {
	code, message, cancelled := failureSummary(err)
	event, buildErr := protocol.NewTurnFailed(string(code), message, cancelled)
	if state != nil {
		event, buildErr = protocol.NewTurnSampleFailed(string(code), message, cancelled, state.resolution)
		if buildErr != nil {
			// 超长外部错误不能挤掉已提交的终态，使用接纳前已核验的有界摘要。
			event, buildErr = protocol.NewTurnSampleFailed("turn_failed", "turn failed", cancelled, state.resolution)
		}
	}
	if buildErr != nil {
		return
	}
	emit(runtime.decorate(event, turnID))
}

func failureSummary(err error) (fault.Code, string, bool) {
	summary := fault.Project(err)
	return summary.Code, summary.Message, summary.Cancelled
}
