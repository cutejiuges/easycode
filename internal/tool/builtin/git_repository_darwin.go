package builtin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"easycode/internal/domain"
	"easycode/internal/extension/localfile"
	"golang.org/x/sys/unix"
)

// gitRepositoryIdentity 绑定一次列表与后续详情。索引、HEAD 和正文另按来源复核。
type gitRepositoryIdentity struct {
	workspace, tree, admin, common              string
	rootID, treeID, markerID, adminID, commonID localfile.Identity
}

type gitRepository struct {
	directory   *os.File
	check       func(context.Context, *os.File) error
	identity    gitRepositoryIdentity
	prefix      string
	limited     bool
	permissions []readFileState
	links       []gitLink
	index       readFileState
	env         []string
}

func openGitRepository(ctx context.Context, workspace *Workspace, check func(context.Context, *os.File) error, prior *gitObservation) (*gitRepository, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if workspace == nil || workspace.handle == nil || check == nil {
		return nil, domain.GitScopeLost
	}
	node, err := workspace.handle.openDirectory("", workspace.hooks)
	if err != nil {
		return nil, domain.GitScopeLost
	}
	dir, ok := node.(*unixWorkspaceNode)
	if !ok {
		_ = node.close()
		return nil, domain.GitUnsupported
	}
	repo := &gitRepository{directory: dir.handle, check: check}
	repo.identity.workspace = localfile.SystemPath(workspace.rootPath)
	id, permissions, err := repo.discover(ctx, &repo.index)
	if err == nil && prior != nil && prior.repository != id {
		err = domain.GitScopeLost
	}
	if err == nil {
		repo.identity, repo.permissions = id, permissions
		if id.workspace != id.tree {
			repo.prefix = strings.TrimPrefix(id.workspace, id.tree+"/") + "/"
		}
		err = repo.prepareGit(ctx)
	}
	if err != nil {
		repo.close()
		if ctx.Err() != nil && !errors.Is(err, domain.GitCleanupFailed) {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return repo, nil
}

func (repo *gitRepository) close() { _ = repo.directory.Close() }

func (repo *gitRepository) checkScope(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var index readFileState
	id, permissions, err := repo.discover(ctx, &index)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || id != repo.identity || !slices.Equal(permissions, repo.permissions) {
		return domain.GitScopeLost
	}
	if index != repo.index {
		return domain.GitFileChanged
	}
	return nil
}

// discover 每次都从借用的工作区重新寻找最近边界，旧的路径字符串不能代替本次授权。
func (repo *gitRepository) discover(ctx context.Context, index *readFileState) (gitRepositoryIdentity, []readFileState, error) {
	var id gitRepositoryIdentity
	var err error
	id.workspace, err = darwinDirectoryPath(repo.directory)
	if err != nil || id.workspace != repo.identity.workspace || !utf8.ValidString(id.workspace) {
		return id, nil, domain.GitScopeLost
	}
	id.rootID, err = localfile.FileIdentity(repo.directory)
	if err != nil || repo.check(ctx, repo.directory) != nil {
		return id, nil, domain.GitScopeLost
	}
	id.tree, err = nearestGitTree(ctx, repo.directory, id.workspace)
	if err != nil {
		return id, nil, err
	}
	binding := gitBinding{identity: &id, check: repo.check}
	if err := binding.bind(ctx); err != nil {
		return id, nil, domain.GitScopeLost
	}
	*index = binding.index
	for _, link := range repo.links {
		current, err := binding.gitLink(ctx, link.root, false)
		if err != nil || current != link {
			return id, nil, domain.GitScopeLost
		}
	}
	return id, binding.permissions, nil
}

func nearestGitTree(ctx context.Context, root *os.File, path string) (string, error) {
	current := root
	defer func() {
		if current != root {
			_ = current.Close()
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var marker unix.Stat_t
		err := unix.Fstatat(int(current.Fd()), ".git", &marker, unix.AT_SYMLINK_NOFOLLOW)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, unix.ENOENT) || filepath.Base(path) == ".git" {
			return "", domain.GitScopeLost
		}
		if path == "/" {
			return "", domain.GitNotRepository
		}
		fd, err := openWorkspaceRelative(current, "..", unix.O_CLOEXEC|unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW, nil)
		if err != nil {
			return "", domain.GitScopeLost
		}
		if current != root {
			_ = current.Close()
		}
		current = os.NewFile(uintptr(fd), "git-parent")
		path = filepath.Dir(path)
		if actual, err := darwinDirectoryPath(current); err != nil || actual != path {
			return "", domain.GitScopeLost
		}
	}
}

// gitBinding 的权限证据只在本次查询使用，规则与关联文件在每次进程前后都要保持不变。
type gitBinding struct {
	identity    *gitRepositoryIdentity
	check       func(context.Context, *os.File) error
	permissions []readFileState
	index       readFileState
}

func (binding *gitBinding) bind(ctx context.Context) error {
	id := binding.identity
	for path := id.workspace; ; path = filepath.Dir(path) {
		// 祖先只放行规则文件，不把包含其他私有兄弟目录的整个祖先当作数据根。
		identity, err := binding.directory(ctx, path, false)
		if err != nil || path == id.workspace && identity != id.rootID {
			return domain.GitScopeLost
		}
		for _, name := range []string{".gitignore", ".gitattributes"} {
			if err := binding.rule(ctx, filepath.Join(path, name)); err != nil {
				return err
			}
		}
		if path == id.tree {
			id.treeID = identity
			break
		}
	}
	marker := filepath.Join(id.tree, ".git")
	file, err := openGitResource(ctx, marker, false)
	if err != nil {
		return err
	}
	defer file.Close()
	id.markerID, err = localfile.FileIdentity(file)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		id.admin, id.common = marker, marker
	} else if err := binding.linked(ctx, file, marker); err != nil {
		return err
	}
	id.commonID, err = binding.directory(ctx, id.common, true)
	if err != nil {
		return err
	}
	if id.admin == id.common {
		if id.commonID != id.markerID || !gitResourceAbsent(ctx, id.admin+"/commondir") {
			return domain.GitScopeLost
		}
		id.adminID = id.commonID
	}
	return binding.resources(ctx)
}

func (binding *gitBinding) resources(ctx context.Context) error {
	id := binding.identity
	for _, path := range []string{id.common + "/objects", id.common + "/refs"} {
		if _, err := binding.directory(ctx, path, false); err != nil {
			return err
		}
	}
	for _, name := range []string{"alternates", "http-alternates"} {
		if !gitResourceAbsent(ctx, id.common+"/objects/info/"+name) {
			return domain.GitScopeLost
		}
	}
	for _, path := range []string{id.common + "/config", id.admin + "/config.worktree", id.common + "/info/exclude", id.common + "/info/attributes", id.common + "/packed-refs", id.common + "/shallow"} {
		if err := binding.rule(ctx, path); err != nil {
			return err
		}
	}
	paths := []string{id.admin + "/HEAD", id.admin + "/index"}
	if id.admin != id.common {
		paths = append(paths, id.common+"/HEAD")
	}
	for _, path := range paths {
		file, err := openGitResource(ctx, path, false)
		if filepath.Base(path) == "index" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		state, err := readFileSnapshot(file)
		_ = file.Close()
		if err != nil {
			return err
		}
		if filepath.Base(path) == "index" {
			binding.index = state
		}
	}
	return nil
}

func (binding *gitBinding) linked(ctx context.Context, markerFile *os.File, marker string) error {
	id := binding.identity
	var err error
	id.admin, err = binding.linkTarget(ctx, markerFile, id.tree, "gitdir: ")
	if err != nil {
		return err
	}
	worktrees := filepath.Dir(id.admin)
	id.common = filepath.Dir(worktrees)
	if filepath.Base(worktrees) != "worktrees" || filepath.Base(id.common) != ".git" ||
		strings.HasPrefix(id.common, id.tree+"/") {
		return domain.GitScopeLost
	}
	if _, err := binding.directory(ctx, worktrees, false); err != nil {
		return err
	}
	id.adminID, err = binding.directory(ctx, id.admin, true)
	if err != nil {
		return err
	}
	for _, link := range []struct{ name, target string }{{"commondir", id.common}, {"gitdir", marker}} {
		file, err := openGitResource(ctx, id.admin+"/"+link.name, false)
		if err != nil {
			return err
		}
		target, err := binding.linkTarget(ctx, file, id.admin, "")
		_ = file.Close()
		if err != nil || target != link.target {
			return domain.GitScopeLost
		}
	}
	return nil
}

// readGitLine 读取关联文件和引用的单行记录，保留同一文件的身份供后续复核。
func (binding *gitBinding) readGitLine(ctx context.Context, file *os.File) (string, error) {
	state, err := readFileSnapshot(file)
	if err != nil {
		return "", err
	}
	content, err := localfile.ReadOpened(ctx, file, 4096, localfile.Options{Consistent: true})
	if err != nil {
		return "", err
	}
	value := strings.TrimSuffix(string(content.Bytes), "\n")
	if value == "" || !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n\x00") {
		return "", domain.GitScopeLost
	}
	binding.permissions = append(binding.permissions, state)
	return value, nil
}

func (binding *gitBinding) linkTarget(ctx context.Context, file *os.File, parent, prefix string) (string, error) {
	line, err := binding.readGitLine(ctx, file)
	value, ok := strings.CutPrefix(line, prefix)
	if err != nil || !ok || value == "" || filepath.Clean(value) != value {
		return "", domain.GitScopeLost
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(parent, value)
	}
	return localfile.SystemPath(value), nil
}

func (binding *gitBinding) directory(ctx context.Context, path string, source bool) (localfile.Identity, error) {
	file, err := openGitResource(ctx, path, true)
	if err != nil {
		return localfile.Identity{}, err
	}
	defer file.Close()
	if actual, err := darwinDirectoryPath(file); err != nil || actual != path || source && binding.check(ctx, file) != nil {
		return localfile.Identity{}, domain.GitScopeLost
	}
	var st unix.Stat_t
	if unix.Fstat(int(file.Fd()), &st) != nil {
		return localfile.Identity{}, domain.GitScopeLost
	}
	binding.permissions = append(binding.permissions, readFileState{device: uint64(st.Dev), inode: st.Ino, mode: uint32(st.Mode)})
	return localfile.FileIdentity(file)
}

func (binding *gitBinding) rule(ctx context.Context, path string) error {
	file, err := openGitResource(ctx, path, false)
	if errors.Is(err, os.ErrNotExist) {
		binding.permissions = append(binding.permissions, readFileState{})
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	state, err := readFileSnapshot(file)
	if err != nil {
		return err
	}
	binding.permissions = append(binding.permissions, state)
	return nil
}

func gitResourceAbsent(ctx context.Context, path string) bool {
	file, err := openGitResource(ctx, path, false)
	if err == nil {
		_ = file.Close()
	}
	return errors.Is(err, os.ErrNotExist)
}

func openGitResource(ctx context.Context, path string, directory bool) (*os.File, error) {
	file, err := localfile.Open(ctx, path, directory, localfile.Options{})
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if unix.Fstat(int(file.Fd()), &st) != nil || st.Uid != uint32(os.Geteuid()) ||
		st.Mode&0022 != 0 || st.Mode&0400 == 0 ||
		(st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0100 == 0) && st.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = file.Close()
		return nil, domain.GitScopeLost
	}
	return file, nil
}
