package app

import (
	"context"
	"sync"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/extension/plugin"
	"easycode/internal/fault"
	"easycode/internal/headless"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/session/artifact"
	"easycode/internal/tool"
	"easycode/internal/tool/builtin"
)

type chatResourceHooks struct {
	pluginDirs             []string
	pluginCWD              string
	pluginOptions          plugin.Options
	loadHooks              func(context.Context, string, string) (domain.HookSnapshot, error)
	newHookRunner          func(*builtin.Workspace, builtin.CommandEnvironment, builtin.HookOutputParser) (chatRuntime.HookRunner, error)
	recovery               *recoveryAttempt
	afterContinueSelection func(domain.ThreadID)
	interactiveApprovals   bool
	newExecExecutor        func(*builtin.Workspace, builtin.CommandEnvironment, tool.ExecOutputRenderer) (tool.ExecExecutor, error)
	wrapOutputStore        func(tool.CommandOutputStore) tool.CommandOutputStore
	environment            *chatEnvironment
	expectedResumeCWD      string
	creation               *journalCreation
}

type chatResources struct {
	closeMCP          func() error
	target            *config.Config
	binding           sessionProvider
	operations        *chatOperations
	creationCWD       string
	title             domain.SessionTitle
	inference         domain.InferenceSettings
	skills            []domain.SkillListEntry
	catalog           tool.CatalogSnapshot
	plugins           []domain.PluginListEntry
	pluginSources     *plugin.Sources
	fileSource        *workspaceInputSource
	identity          session.Identity
	provider          providerResource
	roots             *chatRoots
	service           *sessionService
	artifactStore     *artifact.Store
	transcriptQueries *transcriptQueries
	latestLocalTurn   domain.TurnID
	writer            managedJournal
	runtime           *chatRuntime.Runtime
	session           *chatRuntime.ChatSession
	history           domain.SemanticHistoryView
	repair            session.RepairReport
	resumed           bool
	sharedRoots       bool
	cancelLifetime    context.CancelFunc
	closeMu           sync.Mutex
	closeDone         chan struct{}
	closeErr          error
}

// 操作取消只影响本次装配。交付后输入源继续服从会话生命周期。
func openChatResourcesWithHooks(
	ctx, lifetime context.Context,
	mode headless.Mode,
	applicationConfig *config.Config,
	paths dataPaths,
	resumeThreadID string,
	continueSession bool,
	creationCWD string,
	hooks chatResourceHooks,
) (_ *chatResources, resultErr error) {
	plan, err := loadChatPlan(*applicationConfig, creationCWD, hooks)
	if err != nil {
		return nil, err
	}
	cleanup := &resourceCleanup{}
	defer func() {
		if resultErr != nil {
			closeErr := cleanup.close()
			hooks.recovery.cleanup(closeErr)
			resultErr = withCleanup(resultErr, closeErr)
		}
	}()
	roots, err := acquireChatRoots(ctx, paths.sessionRoot, creationCWD, hooks.environment, cleanup)
	if err != nil {
		return nil, err
	}
	tools, err := newWorkspaceTools(roots.workspace)
	if err != nil {
		return nil, err
	}
	service := newSessionService(roots.repository)
	service.recovery = hooks.recovery
	service.expectedResumeCWD = hooks.expectedResumeCWD
	if continueSession {
		id, err := selectContinueThread(ctx, paths, roots.repository, *applicationConfig, plan.binding.wire, creationCWD)
		if err != nil {
			return nil, err
		}
		resumeThreadID = string(id)
		service.expectedResumeCWD, err = session.NormalizeCreationCWD(creationCWD)
		if err != nil {
			return nil, fault.New(fault.CodeSessionCatalog, "session catalog selector is invalid")
		}
		if hooks.afterContinueSelection != nil {
			hooks.afterContinueSelection(id)
		}
	}
	target := applicationConfig.Provider
	providerInstance, err := plan.binding.open(target, plan.settings)
	if err != nil {
		return nil, err
	}
	cleanup.add(providerInstance.Close)
	binding := plan.binding.bindSession(providerInstance, plan.settings, target.ServiceID())
	if creation := hooks.creation; creation != nil {
		if summary, ok := creation.origin.(*summaryTransfer); ok {
			if err := summary.preflight(plan, hooks.environment, rootConfig(binding, target.Model, creationCWD)); err != nil {
				return nil, err
			}
		}
	}
	assembled, err := service.openTarget(ctx, binding,
		target.Model, creationCWD, resumeThreadID, hooks.creation, roots.layout)
	if err != nil {
		return nil, err
	}
	cleanup.addContext(func(ctx context.Context) error {
		return hooks.recovery.finishStartupWriter(ctx, assembled.writer)
	})
	if assembled.agentLeases != nil {
		cleanup.add(assembled.releaseAgents)
	}
	if err := roots.repository.CheckThreadSpace(assembled.identity.ThreadID, false); err != nil {
		return nil, fault.New(fault.CodeSessionCorruption, "session thread namespace conflict")
	}
	reader, err := openChatArtifacts(ctx, roots.layout, &assembled, hooks.recovery, cleanup)
	if err != nil {
		return nil, err
	}
	extensions, skillSource := hooks.environment.chatSources()
	toolBinding, err := bindChatTools(roots, tools, reader, skillSource, builtin.OpenCommandEnvironment(), hooks, commandSources(roots.layout, applicationConfig, paths.catalogPath))
	if err != nil {
		return nil, err
	}
	queries, err := bindChatQueries(&assembled, reader, toolBinding.Catalog(), cleanup)
	if err != nil {
		return nil, err
	}
	restored := resumeThreadID != "" || hooks.creation != nil && hooks.creation.origin != nil
	journal := hooks.recovery.journalForRecovery(assembled.writer)
	runtimeConfig := plan.runtimeConfig(&assembled, restored, journal, toolBinding, queries, reader)
	runtimeConfig.AgentHost = &agentHost{target: target, settings: plan.settings, binding: plan.binding, roots: roots, read: tools.read, glob: tools.glob, grep: tools.grep}
	runtimeConfig.RootThreadID = assembled.rootThreadID
	runtimeConfig.ServiceID = binding.serviceID
	source, closeMCP := attachMCP(creationCWD, plan, binding.serviceID, toolBinding.Catalog(), paths, applicationConfig)
	if closeMCP != nil {
		cleanup.add(closeMCP)
		runtimeConfig.MCP = source
	}
	runtimeInstance, err := chatRuntime.New(assembled.bound, runtimeConfig)
	if err != nil {
		return nil, err
	}
	if err := recoverChatRuntime(ctx, runtimeInstance, &assembled, journal, hooks.recovery); err != nil {
		return nil, err
	}
	if err := assembled.finishAgents(hooks.recovery, nil); err != nil {
		return nil, err
	}
	if extensions == nil {
		extensions, err = loadChatExtensions(ctx, skillSource, roots.layout, creationCWD, hooks, cleanup)
		if err != nil {
			return nil, err
		}
	}
	fileSource, err := startChatInputs(ctx, lifetime, runtimeInstance, roots, extensions, creationCWD, restored, hooks, cleanup)
	if err != nil {
		return nil, err
	}
	resources := &chatResources{closeMCP: closeMCP, target: applicationConfig, binding: binding, inference: plan.settings.Inference, title: assembled.title,
		fileSource: fileSource,
		plugins:    extensions.views,
		roots:      roots, artifactStore: reader.store, transcriptQueries: queries, latestLocalTurn: assembled.latestLocalTurn,
		identity: assembled.identity, creationCWD: assembled.creationCWD,
		provider: providerInstance, service: service, writer: assembled.writer,
		catalog: toolBinding.Catalog(), skills: skillSource.Entries(), runtime: runtimeInstance, history: assembled.history,
		repair: assembled.repair, resumed: restored, sharedRoots: hooks.environment != nil,
	}
	if mode != headless.ModeStreamJSON {
		resources.session = chatRuntime.NewChatSession(runtimeInstance)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := lifetime.Err(); err != nil {
		return nil, err
	}
	if hooks.environment == nil {
		resources.pluginSources = extensions.owner
	} else {
		hooks.environment.extensions = extensions
	}
	cleanup.release()
	return resources, nil
}

func (service *sessionService) openTarget(ctx context.Context, binding sessionProvider, model, cwd, resumeID string, creation *journalCreation, layout *artifact.Layout) (assembledSession, error) {
	if creation != nil {
		return service.createStaged(ctx, binding, model, cwd, creation, layout.Check)
	}
	if resumeID == "" {
		return service.create(ctx, binding, model, cwd)
	}
	threadID, err := domain.ParseThreadID(resumeID)
	if err != nil {
		return assembledSession{}, fault.New(fault.CodeSessionNotFound, "resume thread ID is invalid")
	}
	return service.resume(ctx, binding, model, threadID)
}

func openChatArtifacts(ctx context.Context, layout *artifact.Layout, assembled *assembledSession, attempt *recoveryAttempt, cleanup *resourceCleanup) (artifactRangeReader, error) {
	artifactStore, err := artifact.Open(ctx, layout, assembled.identity.ThreadID)
	if err != nil {
		closeErr := artifact.CloseFailure(err)
		attempt.cleanup(closeErr)
		return artifactRangeReader{}, withCleanup(fault.New(fault.CodeSessionWrite, "artifact storage is unavailable"), closeErr)
	}
	cleanup.add(artifactStore.Close)
	descriptors := session.ToolArtifactReferences(assembled.identity.ThreadID, assembled.tools)
	artifactReferences, err := tool.NewArtifactReferences(assembled.identity.ThreadID, descriptors)
	if err != nil {
		return artifactRangeReader{}, fault.New(fault.CodeSessionCorruption, "artifact references are invalid")
	}
	maintenance, err := artifactStore.CleanWithReport(ctx, descriptors)
	attempt.artifactMaintenance(maintenance)
	if err != nil {
		return artifactRangeReader{}, fault.New(fault.CodeSessionWrite, "artifact cleanup failed")
	}
	return artifactRangeReader{store: artifactStore, references: artifactReferences}, nil
}

func recoverChatRuntime(ctx context.Context, runtimeInstance *chatRuntime.Runtime, assembled *assembledSession, journal chatRuntimeJournal, attempt *recoveryAttempt) error {
	var err error
	if assembled.pendingTurn != nil {
		// 工具补偿接管后会等待确定结果。交接前已观察到取消就不再启动。
		if err := ctx.Err(); err != nil {
			return err
		}
		switch recovery := assembled.pendingTurn.(type) {
		case session.ToolRecoveryPlan:
			attempt.mutating()
			err = runtimeInstance.ReconcileToolTurn(ctx, recovery)
		case session.StopRecoveryPlan:
			attempt.mutating()
			err = runtimeInstance.ReconcileStopTurn(ctx, recovery)
		default:
			return fault.New(fault.CodeSessionCorruption, "invalid runtime recovery decision")
		}
		if err != nil {
			return err
		}
		assembled.history = assembled.conversation.ProjectHistory()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := appendHookClosures(ctx, journal, assembled.hookRecovery); err != nil {
		return fault.Wrap(fault.CodeSessionWrite, "close interrupted async hook failed", err)
	}
	if b := assembled.pendingCommand; b.Receipt != 0 {
		attempt.mutating()
		if err := runtimeInstance.ReconcileBackgroundCommand(ctx, b); err != nil {
			return err
		}
	}
	if b := assembled.pendingAgent; b != nil {
		attempt.mutating()
		if err := runtimeInstance.ReconcileBackgroundAgent(ctx, b.source, b.origin, b.result); err != nil {
			return err
		}
	} else if assembled.agentHigh > 0 {
		if err := runtimeInstance.RestoreAgentReport(assembled.agentHigh, assembled.pendingReport); err != nil {
			return err
		}
	}
	attempt.finishJournalRecovery()
	return ctx.Err()
}

func startChatInputs(ctx, lifetime context.Context, runtimeInstance *chatRuntime.Runtime, roots *chatRoots,
	extensions *chatExtensions, creationCWD string, restored bool, hooks chatResourceHooks, cleanup *resourceCleanup,
) (*workspaceInputSource, error) {
	skillSource := extensions.skills
	fileSource, err := newWorkspaceInputSource(roots.workspace, skillInputPreparer{skillSource})
	if err != nil {
		return nil, err
	}
	if err := fileSource.Start(lifetime); err != nil {
		return nil, err
	}
	cleanup.addWait(fileSource.Close)
	if err := runtimeInstance.InstallInputSources(skillSource.Catalog(), fileSource); err != nil {
		return nil, err
	}
	if err := installChatHooks(ctx, runtimeInstance, roots.workspace, roots.layout, creationCWD, extensions.hooks, hooks); err != nil {
		return nil, err
	}
	if hooks.interactiveApprovals {
		source := domain.SessionStartStartup
		if restored {
			source = domain.SessionStartResume
		}
		if err := runtimeInstance.InstallSessionStartSource(source); err != nil {
			return nil, err
		}
	}
	return fileSource, nil
}
