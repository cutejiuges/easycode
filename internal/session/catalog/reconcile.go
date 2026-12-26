package catalog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"easycode/internal/domain"
	"easycode/internal/session"
)

// JournalCloseError 表示协调取得的日志租约未能成功关闭，宿主不能安全地重试刷新。
type JournalCloseError struct{ Err error }

func (*JournalCloseError) Error() string   { return "close session journal for catalog failed" }
func (e *JournalCloseError) Unwrap() error { return e.Err }

// Reconcile 从当前 JSONL 事实源完整重建本次可查询投影。
func (catalog *Catalog) Reconcile(ctx context.Context, repository *session.Repository) (ReconciliationReport, error) {
	return catalog.reconcile(ctx, repository, session.NewReplayPlanner().PlanMetadata)
}

func (catalog *Catalog) reconcile(
	ctx context.Context, repository *session.Repository,
	replay func(context.Context, session.LoadResult) (session.ReplayMetadata, error),
) (ReconciliationReport, error) {
	if err := catalog.ready(ctx); err != nil {
		return ReconciliationReport{}, err
	}
	if repository == nil {
		return ReconciliationReport{}, fmt.Errorf("session repository is required")
	}
	locations, err := repository.EnumerateJournals(ctx)
	if err != nil {
		return ReconciliationReport{}, fmt.Errorf("enumerate session journals: %w", err)
	}

	// 只有被占用的日志需要沿用旧投影，不为正常刷新复制整份目录。
	var previous map[domain.ThreadID]int
	next := make([]Entry, 0, len(locations))
	report := ReconciliationReport{Present: len(locations)}
	loader := session.NewLoader()
	projector := NewProjector()
	for _, location := range locations {
		lease, err := repository.Open(ctx, location.ThreadID)
		if err != nil {
			switch {
			case session.IsJournalBusy(err):
				report.Busy++
				if previous == nil {
					previous = make(map[domain.ThreadID]int, len(catalog.entries))
					for i := range catalog.entries {
						previous[catalog.entries[i].ThreadID] = i
					}
				}
				if i, exists := previous[location.ThreadID]; exists {
					next = append(next, catalog.entries[i])
				} else {
					report.BusyUnindexed = true
				}
			case errors.Is(err, fs.ErrNotExist):
				report.Invalid++
			default:
				return ReconciliationReport{}, fmt.Errorf("open session journal for catalog: %w", err)
			}
			continue
		}

		loaded, projectErr := loader.Load(ctx, lease)
		var entry Entry
		if projectErr == nil {
			var meta session.ReplayMetadata
			meta, projectErr = replay(ctx, loaded)
			if projectErr == nil && ctx.Err() == nil {
				entry, projectErr = projector.Project(location.RelativePath, loaded, meta)
			}
		}
		closeErr := lease.Close()
		if err := finishJournal(ctx, projectErr, closeErr); err != nil {
			return ReconciliationReport{}, err
		}
		if projectErr != nil {
			report.Invalid++
			continue
		}
		next = append(next, entry)
		report.Valid++
	}
	if err := catalog.publish(ctx, next); err != nil {
		return ReconciliationReport{}, err
	}
	return report, nil
}

// finishJournal 在租约关闭后区分整次协调中止与仅排除当前日志的校验失败。
func finishJournal(ctx context.Context, operationErr, closeErr error) error {
	if err := ctx.Err(); err != nil && !errors.Is(operationErr, err) {
		operationErr = errors.Join(operationErr, err)
	}
	if closeErr != nil {
		return errors.Join(operationErr, &JournalCloseError{Err: closeErr})
	}
	if errors.Is(operationErr, context.Canceled) || errors.Is(operationErr, context.DeadlineExceeded) {
		return operationErr
	}
	return nil
}
