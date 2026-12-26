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

// pickerOperations 由同一个交接 worker 串行使用。仅复用工作区环境，配置由本次操作的目标决定。
type pickerOperations struct {
	paths       dataPaths
	cwd         string
	pluginDirs  []string
	environment *chatEnvironment
}

func newPickerOperations(paths dataPaths, cwd string, pluginDirs []string, environment *chatEnvironment) *pickerOperations {
	return &pickerOperations{
		paths: paths, cwd: cwd,
		pluginDirs: append([]string(nil), pluginDirs...), environment: environment,
	}
}

type resumeTarget struct {
	cfg *config.Config
	cwd string
}

func (p *pickerOperations) execute(ctx, lifetime context.Context, request tui.PickerRequest, target resumeTarget) pickerExecution {
	result := tui.PickerResult{Request: request}
	if ctx.Err() != nil {
		result.Error = "Session picker operation cancelled"
		return pickerExecution{result: result}
	}
	switch {
	case request.Operation == tui.PickerResume || (request.Operation == tui.PickerOpen && request.ThreadID.Valid()):
		return p.finishPickerCandidate(ctx, lifetime, pickerExecution{result: result}, nil, target)
	case request.Operation == tui.PickerPreview:
		deps := defaultPreviewDependencies()
		if p.environment.roots != nil {
			deps.open = p.environment.borrowRepository(ctx)
			deps.closeRepository = keepBorrowedRepository
		}
		var err error
		result.Preview, result.Fatal, err = previewSession(ctx, p.paths.sessionRoot, request.ThreadID, deps)
		if err != nil {
			result.Error = "Session preview is unavailable"
		}
	}
	return pickerExecution{result: result}
}

// creationSelection 只从 worker 已确认的源、历史切点或一次性目标生成。
type creationSelection struct {
	target   *config.Config
	rewind   *rewindCandidate
	transfer *historyTransfer
	summary  *summaryTransfer
}

func (p *pickerOperations) create(
	ctx, lifetime context.Context,
	request tui.PickerRequest,
	source *chatResources,
	selection creationSelection,
	admit creationAdmission,
) pickerExecution {
	execution := pickerExecution{result: tui.PickerResult{Request: request}}
	creation := &journalCreation{title: request.Title, admit: func(identity session.Identity) bool {
		return admit(identity, selection.target)
	}}
	var err error
	if request.Operation == tui.PickerFresh {
		creation.target, err = session.GenerateRootIdentity()
		if source.creationCWD != p.cwd {
			execution.result.SourceCWD = source.creationCWD
		}
	} else {
		writer, ok := source.writer.(*session.JournalWriter)
		if !ok {
			execution.result.Error = "Source session journal is unavailable"
			return execution
		}
		creation.branchSource = writer
		if selection.rewind != nil {
			draft, err := source.transcriptQueries.rewindDraft(ctx, request.RewindSelection, *selection.rewind)
			if err != nil {
				execution.result.Error = "Historical prompt is unavailable; reopen rewind"
				return execution
			}
			execution.draft = draft
			creation.origin = historicalBranch(selection.rewind.cut)
		} else if selection.transfer == nil && selection.summary == nil {
			creation.origin = currentBranch(rootConfig(source.binding, source.target.Provider.Model, source.creationCWD))
		}
		creation.target.SessionID = source.identity.SessionID
		if selection.summary != nil {
			creation.target.ThreadID = selection.summary.thread
			creation.origin = selection.summary
		} else if selection.transfer != nil {
			creation.target.ThreadID = selection.transfer.thread
			creation.origin = selection.transfer
		} else {
			creation.target.ThreadID, err = domain.GenerateThreadID()
		}
	}
	if err != nil {
		execution.result.Error = "Session identity could not be generated"
		return execution
	}
	return p.finishPickerCandidate(ctx, lifetime, execution, creation, resumeTarget{cfg: selection.target})
}

// finishPickerCandidate 统一候选的资源、控制循环与首屏装配。发布事实独立于后续准备结果。
func (p *pickerOperations) finishPickerCandidate(ctx, lifetime context.Context, execution pickerExecution, creation *journalCreation, target resumeTarget) pickerExecution {
	request := execution.result.Request
	cwd := p.cwd
	attempt := &recoveryAttempt{}
	execution.recovery = attempt
	hooks := chatResourceHooks{
		interactiveApprovals: true, recovery: attempt, pluginDirs: p.pluginDirs, pluginCWD: cwd,
		environment: p.environment, creation: creation, expectedResumeCWD: target.cwd,
	}
	if request.Source.Valid() && request.Operation != tui.PickerFresh {
		hooks.expectedResumeCWD = cwd
	}
	resources, err := openChatResourcesWithHooks(ctx, lifetime, headless.ModeInteractive, target.cfg, p.paths, string(request.ThreadID), false, cwd, hooks)
	if creation != nil {
		execution.publication = creation.publication
	}
	if err != nil {
		execution.result.Error = pickerFailure(err)
		if errors.Is(err, errResumeDirectory) && !request.Source.Valid() {
			execution.result.Error = "Session directory changed. Refresh and select again."
		} else if errors.Is(err, errResumeDirectory) && creation == nil {
			execution.result.DirectoryMismatch = true
			execution.result.Error = "Use the session's creation directory and compatible configuration"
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
