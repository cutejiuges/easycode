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
	origin       branchOrigin
	target       session.Identity
	title        domain.SessionTitle
	admit        func(session.Identity) bool
	publication  session.Publication
}

// branchOrigin 对应唯一的派生方式。新根不绑定来源或源 writer。
type branchOrigin interface {
	prepare(context.Context, *session.Repository, *journalCreation, session.RootJournalConfig) (*session.JournalStage, session.LoadResult, error)
}

type currentBranch session.RootJournalConfig
type historicalBranch session.HistoricalCut

func (source currentBranch) prepare(ctx context.Context, repo *session.Repository, c *journalCreation, _ session.RootJournalConfig) (*session.JournalStage, session.LoadResult, error) {
	return repo.PrepareBranch(ctx, c.branchSource, c.target.ThreadID, c.title, session.RootJournalConfig(source))
}

func (cut historicalBranch) prepare(ctx context.Context, repo *session.Repository, c *journalCreation, _ session.RootJournalConfig) (*session.JournalStage, session.LoadResult, error) {
	return repo.PrepareHistoricalBranch(ctx, c.branchSource, c.target.ThreadID, c.title, session.HistoricalCut(cut))
}

func (t *historyTransfer) prepare(ctx context.Context, repo *session.Repository, c *journalCreation, target session.RootJournalConfig) (*session.JournalStage, session.LoadResult, error) {
	return repo.PrepareTransfer(ctx, c.branchSource, c.target.ThreadID, t.tip, target.ServiceID)
}

func (s *summaryTransfer) prepare(ctx context.Context, repo *session.Repository, c *journalCreation, target session.RootJournalConfig) (*session.JournalStage, session.LoadResult, error) {
	return repo.PrepareSummaryFork(ctx, c.branchSource, c.target.ThreadID, target, s.fork)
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
	config := rootConfig(binding, model, creationCWD)
	if creation.origin == nil {
		stage, loaded, err = service.repository.PrepareRoot(ctx, creation.target, config, creation.title)
	} else {
		stage, loaded, err = creation.origin.prepare(ctx, service.repository, creation, config)
	}
	if err != nil {
		if session.IsStageCleanupFailure(err) {
			service.recovery.cleanup(err)
		}
		switch {
		case session.IsBranchSourceEmpty(err):
			return assembledSession{}, fault.Wrap(fault.CodeInvalidInput, "current session has no committed user input", err)
		case session.IsHistoricalCutStale(err):
			message := "historical branch selection expired; reopen rewind"
			switch creation.origin.(type) {
			case *historyTransfer, *summaryTransfer:
				message = "source history changed. Reopen /model and review again."
			}
			return assembledSession{}, fault.Wrap(fault.CodeInvalidInput, message, err)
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
	if creation.origin == nil {
		validated, err = emptySession(binding, loaded.Identity, creationCWD)
		validated.title = creation.title
	} else {
		validated, _, err = service.restore(ctx, binding, model, creation.target.ThreadID, loaded)
		// 跨服务分支已经独立验证源和复制见证，目标自身的恢复错误不应停用源。
		switch creation.origin.(type) {
		case currentBranch, historicalBranch:
			if err != nil && fault.Project(err).Code == fault.CodeSessionCorruption {
				return assembledSession{}, fault.Wrap(fault.CodeSessionCorruption, "source session committed history is invalid", creation.branchSource.MarkBranchSourceUnsafe(err))
			}
		}
	}
	if err != nil {
		return assembledSession{}, err
	}
	if s, ok := creation.origin.(*summaryTransfer); ok && (validated.imported == nil || *validated.imported != s.text || validated.identity != creation.target || validated.parentThreadID != s.fork.Tip.ThreadID()) {
		return assembledSession{}, fault.New(fault.CodeSessionCorruption, "saved summary differs from the authorized branch")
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
