package builtin

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"easycode/internal/domain"
)

func gitFixture(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(gitExecutable, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ATTR_NOSYSTEM=1", "GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture git %s: %v %s", args[0], err, output)
	}
}

func TestGitReviewSourceTransitions(t *testing.T) {
	dir := t.TempDir()
	q, _ := gitReviewFixture(t, dir)
	if _, err := q.List(t.Context(), nil); err != domain.GitNotRepository {
		t.Fatal("expected non-repository", err)
	}
	gitFixture(t, dir, "init", "-q")
	list, err := q.List(t.Context(), nil)
	if err != nil || list.Partial() || list.Count(domain.GitUntracked) != 0 {
		t.Fatal("empty repository", err)
	}
	write := func(name string) {
		writeBuiltinFixture(t, filepath.Join(dir, name), []byte("content"), 0600)
	}
	write("gone")
	write("old")
	gitFixture(t, dir, "add", "gone", "old")
	gitFixture(t, dir, "commit", "-qm", "test: Seed isolated review fixture // 建立隔离的审阅样本")
	gitFixture(t, dir, "checkout", "--detach", "-q")
	gitFixture(t, dir, "rm", "--cached", "-q", "gone")
	gitFixture(t, dir, "mv", "old", "new")
	write("intent")
	gitFixture(t, dir, "add", "-N", "intent")
	list, err = q.List(t.Context(), list)
	if err != nil {
		t.Fatal(err)
	}
	if list.Count(domain.GitStaged) != 3 || list.Find(domain.GitStaged, "old") < 0 || list.Find(domain.GitStaged, "new") < 0 || list.Find(domain.GitUntracked, "gone") < 0 || list.Find(domain.GitStaged, "gone") < 0 {
		t.Fatal("lost independent changes", list.Page(domain.GitStaged, 0), list.Page(domain.GitUntracked, 0))
	}
	intent := domain.GitDiffSelection{List: list, Source: domain.GitUnstaged, Index: list.Find(domain.GitUnstaged, "intent")}
	detail, err := q.Detail(t.Context(), intent)
	if err != nil || detail.Added != 1 || detail.Removed != 0 {
		t.Fatal("intent to add", err, detail)
	}
	// 刷新期间换成另一个合法仓库，同名选择也不能跨仓库复用。
	if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, "previous")); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, dir, "init", "-q")
	if replacement, err := q.List(t.Context(), list); err != domain.GitScopeLost || replacement != nil {
		t.Fatal("refresh followed a replaced repository", err)
	}
	list.Retire()
	if _, err := q.Detail(t.Context(), intent); err != domain.GitFileChanged {
		t.Fatal("stale selection", err)
	}
}

func gitReviewFixture(t *testing.T, dir string) (*WorkspaceGitDiff, *Workspace) {
	t.Helper()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := OpenWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Close() })
	return NewWorkspaceGitDiff(workspace, func(context.Context, *os.File) error { return nil }), workspace
}

func TestGitNestedWorktreeIsOneUntrackedBoundary(t *testing.T) {
	root := t.TempDir()
	gitFixture(t, root, "init", "-q")
	if err := os.Mkdir(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "sub/tracked"} {
		writeBuiltinFixture(t, filepath.Join(root, name), []byte("inner content"), 0600)
	}
	gitFixture(t, root, "add", ".")
	gitFixture(t, root, "commit", "-qm", "test: Set nested baseline // 建立嵌套工作树基线")
	gitFixture(t, root, "worktree", "add", "-q", "--detach", "other")
	gitFixture(t, root, "-C", "sub", "init", "-q")
	writeBuiltinFixture(t, filepath.Join(root, "sub/tracked"), []byte("nested edit"), 0600)
	q, _ := gitReviewFixture(t, root)
	list, err := q.List(t.Context(), nil)
	if err != nil || list.Partial() || list.Count(domain.GitUntracked) != 1 || list.Find(domain.GitUntracked, "other/") != 0 {
		t.Fatal("linked worktree crossed the parent review boundary", err)
	}
	d, err := q.Detail(t.Context(), domain.GitDiffSelection{List: list, Source: domain.GitUntracked})
	if err != nil || d.Notice == "" || len(d.Lines) != 0 {
		t.Fatal("nested contents were previewed", err)
	}
	d, err = q.Detail(t.Context(), domain.GitDiffSelection{List: list, Source: domain.GitUnstaged, Index: list.Find(domain.GitUnstaged, "sub/tracked")})
	if err != nil || d.Notice == "" || len(d.Lines) != 0 {
		t.Fatal("tracked name used to read a nested workspace", err)
	}
	// 即使没有 .gitmodules，索引也可以直接跟踪关联工作树的提交。
	gitFixture(t, root, "add", "other")
	gitFixture(t, root, "commit", "-qm", "test: Track worktree // 记录关联工作树指针")
	gitFixture(t, root, "-C", "other", "commit", "--allow-empty", "-qm", "test: Move worktree // 更新关联工作树指针")
	writeBuiltinFixture(t, root+"/normal", nil, 0600)
	next, err := q.List(t.Context(), list)
	if err != nil || !next.Partial() || next.Find(domain.GitUntracked, "normal") < 0 {
		t.Fatal("unverified external Gitlink was treated as complete or hid other entries", err)
	}
}

func TestGitCleanupFailureSurvivesPanelCancellation(t *testing.T) {
	root := t.TempDir()
	gitFixture(t, root, "init", "-q")
	q, _ := gitReviewFixture(t, root)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := q.query(ctx, nil, func(context.Context, *gitRepository) error {
		cancel()
		return domain.GitCleanupFailed
	})
	if err != domain.GitCleanupFailed || q.CleanupError() != domain.GitCleanupFailed {
		t.Fatal("cancellation hid unconfirmed process cleanup", err)
	}
	if _, err := q.List(t.Context(), nil); err != domain.GitCleanupFailed {
		t.Fatal("new review admitted after cleanup failure", err)
	}
}
