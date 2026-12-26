package builtin

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"easycode/internal/domain"
)

func TestGitLinkedWorkspaceScope(t *testing.T) {
	main := t.TempDir()
	gitFixture(t, main, "init", "-q")
	base := filepath.Join(main, "internal", "tui")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	writeBuiltinFixture(t, base+"/file", []byte("old\n"), 0600)
	writeBuiltinFixture(t, main+"/.gitignore", []byte("ignored\n"), 0600)
	gitFixture(t, main, "add", ".")
	gitFixture(t, main, "commit", "-qm", "test: Seed isolated worktree // 建立隔离工作树样本")
	linked := filepath.Join(t.TempDir(), "linked")
	gitFixture(t, main, "worktree", "add", "-q", "--relative-paths", "--detach", linked)
	writeBuiltinFixture(t, base+"/file", []byte("main\n"), 0600)
	gitFixture(t, main, "commit", "-qam", "test: Move main baseline // 更新主仓库基线")
	dir := filepath.Join(linked, "internal", "tui")
	writeBuiltinFixture(t, dir+"/file", []byte("staged\n"), 0600)
	gitFixture(t, dir, "add", "file")
	writeBuiltinFixture(t, dir+"/ignored", nil, 0600)
	writeBuiltinFixture(t, dir+"-old", []byte("[sample]\nname = outside\n"), 0600)
	q, workspace := gitReviewFixture(t, dir)
	list, err := q.List(t.Context(), nil)
	if err != nil || list.Count(domain.GitStaged) != 1 || list.Find(domain.GitStaged, "file") != 0 || list.Count(domain.GitUntracked) != 0 {
		t.Fatal("wrong worktree scope", err)
	}
	detail, err := q.Detail(t.Context(), domain.GitDiffSelection{List: list, Source: domain.GitStaged})
	if err != nil || len(detail.Lines) != 3 || detail.Lines[1].Text != "old" || detail.Lines[2].Text != "staged" {
		t.Fatal("wrong linked baseline", detail, err)
	}
	id := list.(*gitObservation).repository
	// 用同一份真实沙箱核对兄弟与主工作树内容、私有管理文件均不可读。
	sandbox := func(args ...string) ([]byte, error) {
		cmd := exec.Command("/usr/bin/sandbox-exec", append([]string{"-p", id.sandbox(), gitExecutable, "--git-dir=" + id.admin, "--work-tree=" + id.tree}, args...)...)
		cmd.Dir = id.workspace
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		return cmd.Output()
	}
	allowed := id.workspace + "/sample"
	for _, path := range []string{allowed, id.workspace + "-old", main + "/sample", id.admin + "/sample"} {
		writeBuiltinFixture(t, path, []byte("[sample]\nname = fixture\n"), 0600)
		raw, err := sandbox("config", "--file", path, "--get", "sample.name")
		if (err == nil && string(raw) == "fixture\n") != (path == allowed) {
			t.Fatal("wrong sandbox read permissions", path == allowed, err)
		}
	}
	if _, err := sandbox("config", "--file", allowed, "sample.name", "modified"); err == nil {
		t.Fatal("workspace writable")
	}
	// 绕开生产命令白名单和协议禁用，只核对同一份沙箱本身也阻止本地 TCP。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan bool, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err == nil
	}()
	_, err = sandbox("ls-remote", "git://"+listener.Addr().String()+"/fixture")
	_ = listener.Close()
	connected := <-accepted
	close(accepted)
	if connected || err == nil {
		t.Fatal("unexpected network access")
	}
	private, err := os.Stat(id.common)
	if err != nil {
		t.Fatal(err)
	}
	privateQuery := NewWorkspaceGitDiff(workspace, func(_ context.Context, f *os.File) error {
		info, err := f.Stat()
		if err != nil || os.SameFile(info, private) {
			return errors.New("private source")
		}
		return nil
	})
	if _, err := privateQuery.List(t.Context(), nil); err != domain.GitScopeLost {
		t.Fatal("unchecked common source", err)
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := q.List(t.Context(), nil); err != domain.GitScopeLost {
		t.Fatal("accepted moved root", err)
	}
	q, _ = gitReviewFixture(t, dir)
	writeBuiltinFixture(t, id.admin+"/gitdir", []byte("wrong\n"), 0600)
	if _, err := q.List(t.Context(), nil); err != domain.GitScopeLost {
		t.Fatal("broken back reference", err)
	}
}

func TestGitFiltersAndBoundedProcess(t *testing.T) {
	dir := t.TempDir()
	gitFixture(t, dir, "init", "-q")
	writeBuiltinFixture(t, dir+"/file", []byte("old"), 0600)
	gitFixture(t, dir, "add", "file")
	writeBuiltinFixture(t, dir+"/file", []byte("modified"), 0600)
	writeBuiltinFixture(t, dir+"/.gitattributes", []byte("file filter=a=b diff=driver\n"), 0600)
	for _, name := range []string{"monitor", "post-index-change"} {
		writeBuiltinFixture(t, dir+"/"+name, []byte("#!/bin/sh\ntouch ran\n"), 0700)
	}
	gitFixture(t, dir, "config", "core.hooksPath", dir)
	for _, key := range []string{"filter.a=b.clean", "filter.a=b.process", "core.fsmonitor", "diff.external", "diff.driver.textconv"} {
		gitFixture(t, dir, "config", key, dir+"/monitor")
	}
	gitFixture(t, dir, "config", "filter.a=b.required", "true")
	t.Setenv("GIT_INDEX_FILE", dir+"/wrong")
	t.Setenv("GIT_CONFIG_GLOBAL", dir+"/wrong")
	t.Setenv("GIT_WORK_TREE", dir+"/wrong")
	t.Setenv("GIT_DIR", dir+"/wrong")
	q, w := gitReviewFixture(t, dir)
	read := func(path string) []byte {
		raw, err := os.ReadFile(dir + "/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	index := read(".git/index")
	ctx, cancel := context.WithTimeout(t.Context(), domain.GitDiffTimeout)
	defer cancel()
	repo, err := openGitRepository(ctx, w, q.check, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.close()
	s, err := repo.status(ctx, "")
	if err != nil || !repo.limited || s.Find(domain.GitUnstaged, "file") < 0 {
		t.Fatal("filter not isolated", err)
	}
	prefix, partial, err := repo.run(ctx, nil, 64, gitStatusArgs(".")...)
	if err != nil || !partial || string(prefix) != s.raw[:64] {
		t.Fatal("untrusted partial result", err)
	}
	// 为本次子进程注入诊断，正常的状态命令也不能把诊断当成有效结果。
	repo.env = append(repo.env, "GIT_TRACE=1")
	if data, partial, err := repo.run(ctx, nil, gitStatusBytes, gitStatusArgs(".")...); err != domain.GitQueryFailed || partial || data != nil {
		t.Fatal("accepted diagnostic output", err)
	}
	if _, err := os.Stat(dir + "/ran"); !errors.Is(err, os.ErrNotExist) || !bytes.Equal(index, read(".git/index")) || string(read("file")) != "modified" {
		t.Fatal("review caused a side effect")
	}
	if err := os.Mkdir(dir+"/child", 0700); err != nil {
		t.Fatal(err)
	}
	writeBuiltinFixture(t, dir+"/child/.git", []byte("invalid"), 0600)
	inner, _ := gitReviewFixture(t, dir+"/child")
	if _, err := inner.List(ctx, nil); err != domain.GitScopeLost {
		t.Fatal("invalid nearest marker", err)
	}
	gitFixture(t, dir, "config", "include.path", dir+"/other")
	if err := repo.checkScope(ctx); err != domain.GitScopeLost {
		t.Fatal("accepted changed permissions", err)
	}
	if _, err := q.List(ctx, nil); err != domain.GitScopeLost {
		t.Fatal("accepted config redirection", err)
	}
}

func TestGitCancelAtAdmissionWaitsForChild(t *testing.T) {
	directory, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable, "--internal-git-child", "unused", "unused", "unused", "status")
	launcher := darwinProcessLauncher{beforeRelease: func(_ int, _, _ *os.File) error {
		cancel()
		return nil
	}}
	if handle, err := launcher.startChild(ctx, directory, cmd, true, false); err == nil || handle != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != -1 {
		t.Fatal("cancelled child released or abandoned", err)
	}
}

// Git 将初始化后的模块管理文件移到父仓库。若沙箱无法解析模块 HEAD，
// status 仍会成功退出，但会遗漏未暂存的指针变更。
func TestGitReviewTracksSubmoduleCommitOnly(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "pkg", "mod")
	if err := os.MkdirAll(module, 0700); err != nil {
		t.Fatal(err)
	}
	gitFixture(t, root, "init", "-q")
	gitFixture(t, module, "init", "-q")
	writeBuiltinFixture(t, module+"/file", []byte("initial"), 0600)
	gitFixture(t, module, "add", "file")
	gitFixture(t, module, "commit", "-qm", "test: Seed module // 建立子模块样本")
	writeBuiltinFixture(t, root+"/.gitmodules", []byte("[submodule \"library\"]\npath = pkg/mod\nurl = ../local\n"), 0600)
	gitFixture(t, root, "add", ".")
	gitFixture(t, root, "commit", "-qm", "test: Track module // 记录子模块指针")
	gitFixture(t, root, "submodule", "absorbgitdirs", "pkg/mod")
	q, _ := gitReviewFixture(t, filepath.Dir(module))
	writeBuiltinFixture(t, module+"/file", []byte("change"), 0600)
	list, err := q.List(t.Context(), nil)
	if err != nil || list.Partial() || list.Count(domain.GitUnstaged) != 0 || list.Count(domain.GitUntracked) != 0 {
		t.Fatal("internal modification escaped submodule", err)
	}
	gitFixture(t, module, "commit", "-qam", "test: Advance module // 更新子模块指针")
	gitFixture(t, module, "pack-refs", "--all")
	list, err = q.List(t.Context(), list)
	if err != nil || list.Partial() || list.Count(domain.GitUnstaged) != 1 || list.Find(domain.GitUnstaged, "mod") != 0 {
		t.Fatal("submodule commit disappeared", err)
	}
	gitFixture(t, module, "symbolic-ref", "HEAD", "refs/heads/absent")
	if next, err := q.List(t.Context(), list); err != domain.GitScopeLost || next != nil {
		t.Fatal("unrelated packed reference accepted", err)
	}
}
