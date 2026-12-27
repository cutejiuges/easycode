package app

import (
	"context"
	"os"

	"easycode/internal/config"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/extension/plugin"
	"easycode/internal/extension/skill"
	"easycode/internal/fault"
	"easycode/internal/protocol"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/tool"
	"easycode/internal/tool/builtin"
)

// chatPlan 仅在本次装配期间传递已解析的配置与只读快照，不持有活动资源。
type chatPlan struct {
	settings         config.ProviderSettings
	binding          providerBinding
	profile          contextplan.ProviderProfile
	instructions     domain.ProjectInstructionsSnapshot
	interactive      bool
	budget           contextplan.Budget
	compactionTokens uint64
}

func loadChatPlan(cfg config.Config, cwd string, hooks chatResourceHooks) (chatPlan, error) {
	if err := plugin.ValidateDirectories(hooks.pluginDirs); err != nil {
		return chatPlan{}, fault.New(fault.CodeInvalidInput, err.Error())
	}
	instructions, err := projectInstructionSnapshot(cwd, hooks.environment)
	if err != nil {
		return chatPlan{}, err
	}
	settings, err := cfg.ResolveProvider()
	if err != nil {
		return chatPlan{}, err
	}
	binding, err := bindProvider(cfg.Provider.Family)
	if err != nil {
		return chatPlan{}, err
	}
	profile, err := contextplan.NewProviderProfile(cfg.Provider.Family, cfg.Provider.Model)
	if err != nil {
		return chatPlan{}, fault.Wrap(fault.CodeInvalidConfiguration, "context profile is invalid", err)
	}
	profile, err = profile.WithInferenceSettings(settings.Inference)
	if err != nil {
		return chatPlan{}, err
	}
	return chatPlan{settings: settings, binding: binding, profile: profile, instructions: instructions,
		interactive: hooks.interactiveApprovals, budget: cfg.ContextBudget, compactionTokens: cfg.CompactionOutputTokens()}, nil
}

func bindChatTools(roots *chatRoots, tools workspaceTools, reader artifactRangeReader, skillSource *skill.Local, env builtin.CommandEnvironment, hooks chatResourceHooks, checkSource func(context.Context, *os.File) error) (tool.Binding, error) {
	readArtifactExecutor, err := builtin.NewReadArtifactExecutor(reader)
	if err != nil {
		return tool.Binding{}, err
	}
	var execExecutor tool.ExecExecutor
	if hooks.newExecExecutor != nil {
		execExecutor, err = hooks.newExecExecutor(roots.workspace, env, tool.RenderExecOutput)
	} else {
		var outputStore tool.CommandOutputStore = artifactOutputStore{store: reader.store}
		if hooks.wrapOutputStore != nil {
			outputStore = hooks.wrapOutputStore(outputStore)
		}
		execExecutor, err = builtin.NewExecExecutor(roots.workspace, env, tool.RenderExecOutput, outputStore, checkSource)
	}
	if err != nil {
		return tool.Binding{}, fault.New(fault.CodeInvalidConfiguration, "Exec executor is unavailable")
	}
	execExecutor = &commandArtifactBoundary{layout: roots.layout, executor: execExecutor}
	toolBinding, err := tool.NewBinding(tool.Components{
		Read: tools.read, Glob: tools.glob, Grep: tools.grep,
		PreparePatch: tools.patchPrepare, Patch: tools.patch,
		PrepareWrite: tools.writePrepare, Write: tools.write,
		PrepareExec: tools.execPrepare, Exec: execExecutor, Policy: tools.policy,
		ReadArtifact: readArtifactExecutor, Skill: skillExecutor{skillSource},
		Question: builtin.NewQuestionExecutor(), Task: builtin.NewTaskExecutor(),
	})
	if err != nil {
		return tool.Binding{}, fault.New(fault.CodeInvalidConfiguration, "tool catalog is invalid")
	}
	return toolBinding, nil
}

func bindChatQueries(assembled *assembledSession, reader artifactRangeReader, catalog tool.CatalogSnapshot, cleanup *resourceCleanup) (*transcriptQueries, error) {
	queries := newTranscriptQueries(assembled.identity.ThreadID, reader)
	queries.changes.turn = assembled.latestLocalTurn
	if assembled.imported != nil {
		cursor := protocol.NewImportedSummaryTranscriptListItem().Cursor
		queries.nodes.restored = []transcriptNode{{cursor: cursor, imported: assembled.imported}}
		queries.lastSequence = cursor.Sequence
	}
	cleanup.add(queries.Close)
	for _, state := range assembled.stops {
		if err := queries.StopHooksCommitted(state); err != nil {
			return nil, err
		}
	}
	if err := queries.bindTranscript(assembled.projector, catalog, assembled.nativeCommits, assembled.tools, assembled.compactions); err != nil {
		return nil, err
	}
	return queries, nil
}

func (plan chatPlan) runtimeConfig(assembled *assembledSession, restored bool, journal chatRuntimeJournal,
	toolBinding tool.Binding, queries *transcriptQueries, reader artifactRangeReader,
) chatRuntime.Config {
	return chatRuntime.Config{
		InitialSessionTitle: assembled.title,
		InitialTaskProgress: assembled.tasks,
		InvocationHistory:   assembled.invocations,
		ParentThreadID:      assembled.parentThreadID,
		ThreadUsage:         assembled.threadUsage,
		ArtifactReferences:  reader.references,
		TextOutputStore:     artifactOutputStore{store: reader.store},
		ToolHistory:         queries,
		HookHistory:         queries,
		NativeBatchHistory:  queries,
		StopHistory:         queries,
		SessionID:           assembled.identity.SessionID, ThreadID: assembled.identity.ThreadID,
		Journal: journal, ContextProfile: plan.profile, RestoredCacheBaseline: restored,
		ProviderWire:         plan.binding.wire,
		ToolBinding:          toolBinding,
		InteractiveQuestions: plan.interactive,
		InteractiveApprovals: plan.interactive,
		ProjectInstructions:  plan.instructions,
		CompactionHistory:    queries, CompactionOutputTokens: plan.compactionTokens,
		ContextBudget: plan.budget, ContextPlanner: contextplan.NewPlanner(),
	}
}
