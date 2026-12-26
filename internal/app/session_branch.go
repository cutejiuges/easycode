package app

import (
	"context"
	"errors"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
)

// journalCreation 由交接 worker 持有，保留发布与后续装配各自的结果。
type journalCreation struct {
	branchSource *session.JournalWriter
	sourceConfig session.RootJournalConfig
	target       session.Identity
	title        domain.SessionTitle
	historical   *session.HistoricalCut
	transfer     *session.TransferTip
	admit        func(session.Identity) bool
	publication  session.Publication
}

func (service *sessionService) createStaged(
	ctx context.Context,
	binding sessionProvider,
	model, creationCWD string,
	creation *journalCreation,
	checkEnvironment func(context.Context) error,
) (_ assembledSession, resultErr error) {
	var stage *session.JournalStage
	var loaded session.LoadResult
	var err error
	if creation.branchSource == nil {
		config := rootConfig(binding, model, creationCWD)
		stage, loaded, err = service.repository.PrepareRoot(ctx, creation.target, config, creation.title)
	} else if creation.transfer != nil {
		stage, loaded, err = service.repository.PrepareTransfer(ctx, creation.branchSource, creation.target.ThreadID, *creation.transfer, binding.serviceID)
	} else if creation.historical == nil {
		stage, loaded, err = service.repository.PrepareBranch(ctx, creation.branchSource, creation.target.ThreadID, creation.title, creation.sourceConfig)
	} else {
		stage, loaded, err = service.repository.PrepareHistoricalBranch(ctx, creation.branchSource, creation.target.ThreadID, creation.title, *creation.historical)
	}
	if err != nil {
		if session.IsStageCleanupFailure(err) {
			service.recovery.cleanup(err)
		}
		switch {
		case session.IsBranchSourceEmpty(err):
			return assembledSession{}, fault.Wrap(fault.CodeInvalidInput, "current session has no committed user input", err)
		case session.IsHistoricalCutStale(err):
			return assembledSession{}, fault.Wrap(fault.CodeInvalidInput, "historical branch selection expired; reopen rewind", err)
		case session.IsBranchSourceUnsafe(err):
			return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "source session committed history is unavailable", err)
		case ctx.Err() != nil:
			return assembledSession{}, ctx.Err()
		default:
			return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "prepare session journal failed", err)
		}
	}
	defer func() {
		if stage != nil {
			closeErr := stage.Close()
			service.recovery.cleanup(closeErr)
			resultErr = withCleanup(resultErr, closeErr)
		}
	}()

	var validated assembledSession
	if creation.branchSource == nil {
		validated, err = emptySession(binding, loaded.Identity, creationCWD)
		validated.title = creation.title
	} else {
		validated, _, err = service.restore(ctx, binding, model, creation.target.ThreadID, loaded)
		// 跨服务分支已经独立验证源和复制见证，目标自身的恢复错误不应停用源。
		if creation.transfer == nil && err != nil && fault.Project(err).Code == fault.CodeSessionCorruption {
			return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "source session committed history is invalid", creation.branchSource.MarkBranchSourceUnsafe(err))
		}
	}
	if err != nil {
		return assembledSession{}, err
	}
	if err := binding.bindOnline(ctx, &validated); err != nil {
		return assembledSession{}, err
	}
	if err := stage.Sync(ctx); err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "sync staged session journal failed", err)
	}
	if err := checkEnvironment(ctx); err != nil {
		return assembledSession{}, fault.New(fault.CodeInvalidConfiguration, "session journal workspace or storage is unavailable")
	}
	if !creation.admit(creation.target) {
		return assembledSession{}, fault.New(fault.CodeUserCancelled, "session journal publication was not admitted")
	}
	creation.publication, err = stage.Publish()
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "publish session journal failed", err)
	}
	if err := ctx.Err(); err != nil {
		return assembledSession{}, err
	}
	lease, err := stage.TakeLease()
	if err != nil {
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "take session journal lease failed", err)
	}
	closeErr := stage.Close()
	stage = nil
	if closeErr != nil {
		closeErr = errors.Join(closeErr, lease.Close())
		service.recovery.cleanup(closeErr)
		return assembledSession{}, fault.Wrap(fault.CodeSessionWrite, "close session journal stage failed", closeErr)
	}
	writer, err := session.StartJournalWriter(lease, loaded.Identity, loaded.NextSequence)
	if err != nil {
		closeErr := lease.Close()
		service.recovery.cleanup(closeErr)
		return assembledSession{}, withCleanup(fault.Wrap(fault.CodeSessionWrite, "start session journal writer failed", err), closeErr)
	}
	validated.writer = writer
	return validated, nil
}
