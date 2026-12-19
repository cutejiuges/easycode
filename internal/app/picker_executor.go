package app

import (
	"context"
	"errors"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/session"
	"easycode/internal/tui"
)

// pickerOperations 由同一个交接 worker 串行使用。发现、恢复和创建共用启动时冻结的配置与目录。
type pickerOperations struct {
	config      config.Config
	discovery   pickerDiscovery
	pluginDirs  []string
	environment *chatEnvironment
}

func newPickerOperations(cfg config.Config, paths dataPaths, cwd string, pluginDirs []string, environment *chatEnvironment) *pickerOperations {
	return &pickerOperations{
		config: cfg, discovery: pickerDiscovery{paths: paths, cwd: cwd},
		pluginDirs: append([]string(nil), pluginDirs...), environment: environment,
	}
}

func (p *pickerOperations) execute(ctx, lifetime context.Context, request tui.PickerRequest) pickerExecution {
	discovery := &p.discovery
	result := tui.PickerResult{Request: request}
	if ctx.Err() != nil {
		result.Error = "Session picker operation cancelled"
		return pickerExecution{result: result}
	}
	if request.Operation == tui.PickerOpen {
		discovery.snapshot = nil
	}
	switch {
	case request.Operation == tui.PickerResume || (request.Operation == tui.PickerOpen && request.ThreadID.Valid()):
		return p.finishPickerCandidate(ctx, lifetime, pickerExecution{result: result}, nil)
	case request.Operation == tui.PickerPreview:
		deps := defaultPreviewDependencies()
		if p.environment.roots != nil {
			deps.open = p.environment.borrowRepository(ctx)
			deps.closeRepository = keepBorrowedRepository
		}
		var err error
		result.Preview, result.Fatal, err = previewSession(ctx, discovery.paths.sessionRoot, request.ThreadID, deps)
		if err != nil {
			result.Error = "Session preview is unavailable"
		}
	default:
		if p.environment.roots != nil {
			deps := defaultSessionListDependencies()
			deps.openRepository = p.environment.borrowRepository(ctx)
			deps.closeRepository = keepBorrowedRepository
			discovery.dependencies = &deps
			defer func() { discovery.dependencies = nil }()
		}
		var err error
		result, err = discovery.list(ctx, request)
		if err != nil {
			result.Error = "Session discovery failed; refresh to retry"
		}
	}
	return pickerExecution{result: result}
}

func (p *pickerOperations) create(
	ctx, lifetime context.Context,
	request tui.PickerRequest,
	source *chatResources,
	selection *rewindCandidate,
	admit func(session.Identity) bool,
) pickerExecution {
	execution := pickerExecution{result: tui.PickerResult{Request: request}}
	creation := &journalCreation{title: request.Title, admit: admit}
	var err error
	if request.Operation == tui.PickerFresh {
		creation.target, err = session.GenerateRootIdentity()
		if source.creationCWD != p.discovery.cwd {
			execution.result.SourceCWD = source.creationCWD
		}
	} else {
		writer, ok := source.writer.(*session.JournalWriter)
		if !ok {
			execution.result.Error = "Source session journal is unavailable"
			return execution
		}
		creation.branchSource = writer
		if selection != nil {
			draft, err := source.transcriptQueries.rewindDraft(ctx, request.RewindSelection, *selection)
			if err != nil {
				execution.result.Error = "Historical prompt is unavailable; reopen rewind"
				return execution
			}
			execution.draft = draft
			creation.historical = &selection.cut
		}
		creation.target.SessionID = source.identity.SessionID
		creation.target.ThreadID, err = domain.GenerateThreadID()
	}
	if err != nil {
		execution.result.Error = "Session identity could not be generated"
		return execution
	}
	return p.finishPickerCandidate(ctx, lifetime, execution, creation)
}

// finishPickerCandidate 统一候选的资源、控制循环与首屏装配。发布事实独立于后续准备结果。
func (p *pickerOperations) finishPickerCandidate(ctx, lifetime context.Context, execution pickerExecution, creation *journalCreation) pickerExecution {
	request := execution.result.Request
	cwd := p.discovery.cwd
	attempt := &recoveryAttempt{}
	execution.recovery = attempt
	hooks := chatResourceHooks{
		interactiveApprovals: true, recovery: attempt, pluginDirs: p.pluginDirs, pluginCWD: cwd,
		environment: p.environment, creation: creation,
	}
	if request.Source.Valid() && request.Operation != tui.PickerFresh {
		hooks.expectedResumeCWD = cwd
	}
	resources, err := openChatResourcesWithHooks(ctx, lifetime, headless.ModeInteractive, p.config, p.discovery.paths, string(request.ThreadID), false, cwd, hooks)
	if creation != nil {
		execution.publication = creation.publication
	}
	if err != nil {
		execution.result.Error = pickerFailure(err)
		if errors.Is(err, errResumeDirectory) && creation == nil {
			execution.result.DirectoryMismatch = true
			execution.result.Error = "From the session's creation directory, run easycode --resume " +
				string(request.ThreadID) + " with compatible configuration"
		}
		execution.result.Fatal = attempt.cleanupErr != nil || session.IsBranchSourceUnsafe(err) || (!request.Source.Valid() && attempt.fatal())
		return execution
	}
	execution.resources = resources
	if ctx.Err() != nil {
		execution.result.Error = "Session recovery cancelled"
		if creation != nil {
			execution.result.Error = pickerCancellation(request).Error
		}
		return execution
	}
	model, err := assembleChatModel(lifetime, resources)
	if err == nil {
		model, err = model.LoadInitialTranscript(ctx)
	}
	if err != nil {
		execution.result.Error = "Target session could not be prepared"
		execution.result.Fatal = !request.Source.Valid() && attempt.fatal()
		return execution
	}
	execution.result.Chat = &model
	return execution
}

func (e *chatEnvironment) borrowRepository(ctx context.Context) func(string) (*session.Repository, error) {
	return func(string) (*session.Repository, error) {
		if err := e.roots.layout.Check(ctx); err != nil {
			return nil, fault.New(fault.CodeSessionCatalog, "unsafe_storage_layout")
		}
		return e.roots.repository, nil
	}
}

func keepBorrowedRepository(*session.Repository) error { return nil }
