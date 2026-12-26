package builtin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"easycode/internal/domain"
	"easycode/internal/extension/localfile"
	"golang.org/x/sys/unix"
)

// gitLink 只记录索引中的子模块根和解析指针所需的专属路径，不进入子模块工作树。
type gitLink struct {
	root, admin, ref string
	external         bool
}

// gitLinkArgs 只查询当前工作区的索引记录，不要求 Git 进入子模块。
func gitLinkArgs() []string {
	return []string{"ls-files", "--stage", "-z", "--", "."}
}

// Gitlink 可以独立于 .gitmodules 存在。仅依据本次查询固定的索引识别模块，
// 避免 Git 把不能读取的外部 HEAD 当成未初始化并报告无变更。
func (repo *gitRepository) prepareGitLinks(ctx context.Context) error {
	id := repo.identity
	if repo.index == (readFileState{}) {
		return nil
	}
	data, partial, err := repo.run(ctx, nil, gitStatusBytes, gitLinkArgs()...)
	if err != nil {
		return err
	}
	if partial {
		repo.limited = true
		return nil
	}
	binding := gitBinding{identity: &repo.identity, check: repo.check}
	const maxLinks = 32
	for rest := string(data); rest != ""; {
		if err := ctx.Err(); err != nil {
			return err
		}
		record, tail, ok := strings.Cut(rest, "\x00")
		if !ok {
			return domain.GitQueryFailed
		}
		rest = tail
		mode, _, stage, path, ok := gitIndexEntry(record)
		if !ok {
			return domain.GitQueryFailed
		}
		if mode != "160000" || stage != "0" {
			continue
		}
		if len(repo.links) == maxLinks {
			repo.limited = true
			break
		}
		if !validGitPath(path, false) {
			return domain.GitScopeLost
		}
		ref, err := domain.NewFileReference(path, domain.NewWholeFileSelection())
		if err != nil || ref.Path() != path {
			repo.limited = true
			continue
		}
		link, err := binding.gitLink(ctx, filepath.Join(id.workspace, path), true)
		if err != nil {
			return domain.GitScopeLost
		}
		repo.links = append(repo.links, link)
		repo.limited = repo.limited || link.external
	}
	repo.permissions = append(repo.permissions, binding.permissions...)
	return nil
}

func (binding *gitBinding) gitLink(ctx context.Context, root string, verifyPacked bool) (gitLink, error) {
	link := gitLink{root: root}
	marker, err := openGitResource(ctx, root+"/.git", false)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ENOTDIR) {
		// 工作树侧已删除、类型已变或尚未初始化，无需额外授权。
		return link, nil
	}
	if err != nil {
		return link, err
	}
	defer marker.Close()
	if _, err := binding.directory(ctx, root, false); err != nil {
		return link, err
	}
	info, err := marker.Stat()
	if err != nil {
		return link, err
	}
	if info.IsDir() {
		link.admin = root + "/.git"
	} else {
		link.admin, err = binding.linkTarget(ctx, marker, root, "gitdir: ")
		if err != nil {
			return link, domain.GitScopeLost
		}
		if !strings.HasPrefix(link.admin, binding.identity.admin+"/modules/") {
			return gitLink{root: root, external: true}, nil
		}
	}
	if _, err := binding.directory(ctx, link.admin, false); err != nil {
		return link, err
	}
	if !gitResourceAbsent(ctx, link.admin+"/commondir") {
		return link, domain.GitScopeLost
	}
	if err := binding.rule(ctx, link.admin+"/config"); err != nil {
		return link, err
	}
	link.ref, err = binding.gitLinkRef(ctx, link.admin, verifyPacked)
	return link, err
}

// gitLinkRef 固定 HEAD，分离状态无须其他引用。普通分支只授权一个松散引用或 packed-refs。
func (binding *gitBinding) gitLinkRef(ctx context.Context, admin string, verifyPacked bool) (string, error) {
	head, err := openGitResource(ctx, admin+"/HEAD", false)
	if err != nil {
		return "", err
	}
	defer head.Close()
	line, err := binding.readGitLine(ctx, head)
	if err != nil || gitObjectID(line, false) {
		return "", err
	}
	ref, ok := strings.CutPrefix(line, "ref: ")
	if !ok || !strings.HasPrefix(ref, "refs/heads/") || filepath.Clean(ref) != ref {
		return "", domain.GitScopeLost
	}
	path := admin + "/" + ref
	file, err := openGitResource(ctx, path, false)
	if errors.Is(err, os.ErrNotExist) {
		path = admin + "/packed-refs"
		file, err = openGitResource(ctx, path, false)
		if err != nil {
			return "", err
		}
		defer file.Close()
		state, err := readFileSnapshot(file)
		if err != nil {
			return "", err
		}
		// 首次绑定确认目标确实存在。之后由 checkScope 比较完整描述符证据，
		// 不在每个 Git 子进程前后反复读取整份压缩引用。
		if verifyPacked && !hasGitPackedRef(ctx, file, state, ref) {
			return "", domain.GitScopeLost
		}
		binding.permissions = append(binding.permissions, state)
		return path, nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	oid, err := binding.readGitLine(ctx, file)
	if err != nil || !gitObjectID(oid, false) {
		return "", domain.GitScopeLost
	}
	return path, nil
}

func hasGitPackedRef(ctx context.Context, file *os.File, before readFileState, branch string) bool {
	content, err := localfile.ReadOpened(ctx, file, gitStatusBytes, localfile.Options{Consistent: true})
	if err != nil {
		return false
	}
	after, err := readFileSnapshot(file)
	if err != nil || before != after {
		return false
	}
	for line := range strings.SplitSeq(string(content.Bytes), "\n") {
		oid, ref, ok := strings.Cut(line, " ")
		if ok && ref == branch {
			return gitObjectID(oid, false)
		}
	}
	return false
}

// writeProfile 仅开放指针解析需要的目录元数据、标记、配置和确切引用。
func (link gitLink) writeProfile(profile *strings.Builder) {
	profile.WriteString("\n(allow file-read-metadata (literal " + strconv.Quote(link.root) + ") (path-ancestors " + strconv.Quote(link.admin) + ") (literal " + strconv.Quote(link.admin) + "))")
	profile.WriteString("\n(allow file-read* (literal " + strconv.Quote(link.admin+"/config") + ") (literal " + strconv.Quote(link.admin+"/HEAD") + ")")
	if marker := link.root + "/.git"; link.admin != marker {
		profile.WriteString(" (literal " + strconv.Quote(marker) + ")")
	}
	if link.ref != "" {
		profile.WriteString(" (literal " + strconv.Quote(link.ref) + ")")
	}
	profile.WriteString(")")
}
