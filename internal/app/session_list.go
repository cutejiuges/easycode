package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"easycode/internal/domain"
	"easycode/internal/fault"
	"easycode/internal/session"
	"easycode/internal/session/catalog"
)

// SessionListOptions 描述独立本地列表入口，不包含聊天配置或输入流。
type SessionListOptions struct {
	All                bool
	Limit              int
	Search             string
	Cursor             string
	SessionDataRoot    string
	SessionCatalogPath string
	Output             io.Writer
	ErrorOutput        io.Writer
}

type sessionListCatalog interface {
	Open(context.Context) error
	Reconcile(context.Context, *session.Repository) (catalog.ReconciliationReport, error)
	Snapshot(context.Context) (catalog.DiscoverySnapshot, error)
	Close() error
}

// sessionListDependencies 将显式存储生命周期与应用编排分离。
type sessionListDependencies struct {
	workingDirectory func() (string, error)
	openRepository   func(string) (*session.Repository, error)
	closeRepository  func(*session.Repository) error
	newCatalog       func(catalog.Config) (sessionListCatalog, error)
}

// ListSessions 协调本地索引并输出列表，不创建聊天资源。
func ListSessions(ctx context.Context, options SessionListOptions) Outcome {
	return listSessions(ctx, options, defaultSessionListDependencies())
}

func listSessions(ctx context.Context, options SessionListOptions, deps sessionListDependencies) Outcome {
	if options.Output == nil || options.ErrorOutput == nil {
		return usageFailure("session list output writers are required")
	}
	if options.Limit < 1 || options.Limit > catalog.MaximumListLimit {
		return usageFailure("session list limit must be between 1 and 200")
	}
	if ctx == nil || ctx.Err() != nil {
		return sessionListFailure("session listing was cancelled")
	}
	cursor, err := parseSessionCursor(options.Cursor)
	if err != nil {
		return usageFailure("invalid session cursor")
	}
	query := catalog.ListQuery{Scope: catalog.ListAllDirectories, Search: options.Search}
	if err := query.Validate(); err != nil {
		return usageFailure("session list query is invalid")
	}
	if !options.All {
		cwd, err := deps.workingDirectory()
		if err != nil {
			return sessionListFailure("current working directory is unavailable")
		}
		normalized, err := session.NormalizeCreationCWD(cwd)
		if err != nil {
			return sessionListFailure("session list directory is invalid")
		}
		query.Scope = catalog.ListCurrentDirectory
		query.CreationCWD = normalized
	}
	paths, err := resolveDataPaths(options.SessionDataRoot, options.SessionCatalogPath)
	if err != nil {
		return sessionListFailure("session list data paths are unavailable")
	}
	matches, report, err := loadSessionList(ctx, paths, query, cursor.thread, deps)
	if err != nil {
		return sessionListFailure("session listing failed")
	}
	result, next, err := sessionListPage(ctx, matches, query, cursor, options.Limit)
	if errors.Is(err, errSessionListChanged) {
		return sessionListFailure("Session list changed or cursor no longer applies. Retry without --cursor.")
	}
	if err != nil {
		return sessionListFailure("session listing failed")
	}
	if ctx.Err() != nil {
		return sessionListFailure("session listing was cancelled")
	}
	warning := formatSessionListWarning(report)
	if warning != "" {
		if err := writeSessionListText(options.ErrorOutput, warning); err != nil {
			return sessionListOutputFailure()
		}
	}
	if ctx.Err() != nil {
		return sessionListFailure("session listing was cancelled")
	}
	if err := writeSessionListText(options.Output, formatSessionList(query, result, next)); err != nil {
		return sessionListOutputFailure()
	}
	if ctx.Err() != nil {
		return sessionListFailure("session listing was cancelled")
	}
	return Outcome{Class: ExitSuccess}
}

func loadSessionList(ctx context.Context, paths dataPaths, query catalog.ListQuery, preferred domain.ThreadID, deps sessionListDependencies) (catalog.Matches, catalog.ReconciliationReport, error) {
	snapshot, err := loadSessionCatalog(ctx, paths, deps)
	if err != nil {
		return catalog.Matches{}, catalog.ReconciliationReport{}, err
	}
	matches, err := snapshot.view.Match(ctx, query, preferred)
	return matches, snapshot.report, err
}

type catalogSnapshot struct {
	view          catalog.DiscoverySnapshot
	report        catalog.ReconciliationReport
	cleanupFailed bool
}

// finishSessionRead 在内部资源和仓库均已释放后决定是否交付列表或预览。
// 读取已失败时保留其原始原因。读取成功后，清理失败不能掩盖清理期间的取消。
func finishSessionRead(ctx context.Context, readErr, resourceErr, repositoryErr error) (bool, error) {
	if readErr == nil {
		readErr = ctx.Err()
	}
	return resourceErr != nil || repositoryErr != nil, errors.Join(readErr, resourceErr, repositoryErr)
}

// loadSessionCatalog 只在本次协调及所有持有资源的清理均成功后交付视图。
func loadSessionCatalog(ctx context.Context, paths dataPaths, deps sessionListDependencies) (snapshot catalogSnapshot, resultErr error) {
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	repository, err := deps.openRepository(paths.sessionRoot)
	if err != nil {
		return snapshot, err
	}
	var catalogCloseErr error
	defer func() {
		failed, err := finishSessionRead(ctx, resultErr, catalogCloseErr, deps.closeRepository(repository))
		if err != nil {
			snapshot = catalogSnapshot{cleanupFailed: failed || catalog.IsCleanupFailure(err)}
			resultErr = err
		}
	}()
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	instance, err := deps.newCatalog(catalog.Config{SnapshotPath: paths.catalogPath})
	if err != nil {
		return snapshot, err
	}
	defer func() { catalogCloseErr = instance.Close() }()
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	if err := instance.Open(ctx); err != nil {
		return snapshot, err
	}
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	snapshot.report, err = instance.Reconcile(ctx, repository)
	if err != nil {
		return snapshot, err
	}
	snapshot.view, err = instance.Snapshot(ctx)
	return snapshot, err
}

func defaultSessionListDependencies() sessionListDependencies {
	return sessionListDependencies{workingDirectory: os.Getwd, openRepository: session.OpenOrCreateRepository, closeRepository: func(repo *session.Repository) error { return repo.Close() }, newCatalog: func(config catalog.Config) (sessionListCatalog, error) { return catalog.New(config) }}
}

func sessionListFailure(message string) Outcome {
	return runtimeFailure(fault.New(fault.CodeSessionCatalog, message))
}
func sessionListOutputFailure() Outcome {
	return runtimeFailure(fault.New(fault.CodeOutput, "write session list output failed"))
}

func writeSessionListText(writer io.Writer, text string) error {
	n, err := io.WriteString(writer, text)
	if err == nil && n != len(text) {
		return io.ErrShortWrite
	}
	return err
}

func formatSessionListWarning(report catalog.ReconciliationReport) string {
	if report.Busy == 0 && report.Invalid == 0 {
		return ""
	}
	return fmt.Sprintf("Warning: storage-wide scan found %d busy and %d invalid journals; indexed metadata may be stale and sessions may be missing.\n", report.Busy, report.Invalid)
}
