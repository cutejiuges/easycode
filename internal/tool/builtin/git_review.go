package builtin

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"

	"easycode/internal/domain"
)

// WorkspaceGitDiff 与工作区同寿命，跨聊天重绑共用一个准入位置。
// 观察数据归面板持有，宿主只保留准入和清理状态。
type WorkspaceGitDiff struct {
	workspace *Workspace
	check     func(context.Context, *os.File) error
	slot      chan struct{}
	mu        sync.Mutex
	pending   chan struct{}
	failed    atomic.Bool
}

// NewWorkspaceGitDiff 绑定已打开的工作区，第一次显式查询才检查仓库与沙箱。
func NewWorkspaceGitDiff(workspace *Workspace, check func(context.Context, *os.File) error) *WorkspaceGitDiff {
	return &WorkspaceGitDiff{workspace: workspace, check: check, slot: make(chan struct{}, 1)}
}

// CleanupError 在操作全部收口后供宿主核对，清理不确定的作业不能被后一次查询覆盖。
func (q *WorkspaceGitDiff) CleanupError() error {
	if q.failed.Load() {
		return domain.GitCleanupFailed
	}
	return nil
}

// reserve 只替换尚未进入的等待者。已撤销的延迟命令不能挤掉新请求。
func (q *WorkspaceGitDiff) reserve(done <-chan struct{}) chan struct{} {
	wait := make(chan struct{})
	q.mu.Lock()
	select {
	case <-done:
		q.mu.Unlock()
		return nil
	default:
	}
	old := q.pending
	q.pending = wait
	q.mu.Unlock()
	if old != nil {
		close(old)
	}
	return wait
}

// enter 在调用者栈上等待上次操作收口，取得位置后再次核对请求身份。
func (q *WorkspaceGitDiff) enter(ctx context.Context) error {
	done := ctx.Done()
	wait := q.reserve(done)
	if wait == nil {
		return ctx.Err()
	}
	var entered bool
	select {
	case <-wait:
		return context.Canceled
	case <-done:
	case q.slot <- struct{}{}:
		entered = true
	}
	q.mu.Lock()
	current := q.pending == wait
	if current {
		q.pending = nil
	}
	q.mu.Unlock()
	if !entered {
		return ctx.Err()
	}
	if !current {
		<-q.slot
		return context.Canceled
	}
	return nil
}

func (q *WorkspaceGitDiff) query(ctx context.Context, prior *gitObservation, read func(context.Context, *gitRepository) error) error {
	ctx, cancel := context.WithTimeout(ctx, domain.GitDiffTimeout)
	defer cancel()
	if err := q.enter(ctx); err != nil {
		return gitReviewError(err)
	}
	defer func() { <-q.slot }()
	if err := q.CleanupError(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return gitReviewError(err)
	}
	if prior != nil && prior.retired.Load() {
		return domain.GitFileChanged
	}
	repo, err := openGitRepository(ctx, q.workspace, q.check, prior)
	if err == nil {
		defer repo.close()
		err = read(ctx, repo)
		if !errors.Is(err, domain.GitCleanupFailed) && ctx.Err() == nil {
			if scopeErr := repo.checkScope(ctx); scopeErr != nil {
				err = scopeErr
			}
		}
	}
	if errors.Is(err, domain.GitCleanupFailed) {
		q.failed.Store(true)
		return domain.GitCleanupFailed
	}
	if err == nil {
		err = ctx.Err()
	}
	return gitReviewError(err)
}

func gitReviewError(err error) error {
	var failure domain.GitDiffFailure
	switch {
	case err == nil:
		return nil
	case errors.As(err, &failure):
		return failure
	case errors.Is(err, context.DeadlineExceeded):
		return domain.GitTimedOut
	case errors.Is(err, context.Canceled):
		return context.Canceled
	default:
		return domain.GitQueryFailed
	}
}

// List 首次打开时发现仓库，刷新时要求仍在同一范围，不能沿用另一个仓库的同名选择。
func (q *WorkspaceGitDiff) List(ctx context.Context, previous domain.GitDiffList) (domain.GitDiffList, error) {
	prior, _ := previous.(*gitObservation)
	if previous != nil && (prior == nil || prior.owner != q) {
		return nil, domain.GitScopeLost
	}
	var next *gitObservation
	err := q.query(ctx, prior, func(ctx context.Context, repo *gitRepository) error {
		o, err := repo.status(ctx, "")
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		o.owner, o.repository = q, repo.identity
		o.limited = o.limited || repo.limited
		next = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

// Detail 从本次观察取回原始记录，绝不把界面提供的文字当作路径或对象参数。
func (q *WorkspaceGitDiff) Detail(ctx context.Context, s domain.GitDiffSelection) (domain.GitDiffDetail, error) {
	var out domain.GitDiffDetail
	o, ok := s.List.(*gitObservation)
	if !ok || o == nil || o.owner != q || o.retired.Load() || s.Index < 0 || s.Index >= o.Count(s.Source) {
		return out, domain.GitFileChanged
	}
	err := q.query(ctx, o, func(ctx context.Context, repo *gitRepository) error {
		detail, err := repo.detail(ctx, q.workspace, o.head, s.Source, o.record(s.Source, s.Index))
		out = detail
		return err
	})
	if err != nil {
		return domain.GitDiffDetail{}, err
	}
	if o.retired.Load() {
		return domain.GitDiffDetail{}, domain.GitFileChanged
	}
	return out, nil
}
