package builtin

import (
	"context"
	"strings"

	"easycode/internal/domain"
)

// gitComparison 只包含所选来源依赖的事实。暂存详情不依赖磁盘是否继续修改。
type gitComparison struct {
	source    domain.GitDiffSource
	path      string
	change    byte
	conflict  string
	old, next gitSide
}

type gitSide struct {
	mode, oid, head string
	disk            bool
}

func (r gitRecord) comparison(head string, source domain.GitDiffSource) gitComparison {
	c := gitComparison{source: source, path: r.path}
	index := gitSide{mode: r.indexMode, oid: r.indexOID}
	switch source {
	case domain.GitStaged:
		c.old = gitSide{mode: r.headMode, oid: r.headOID, head: head}
		c.next, c.change = index, r.x
	case domain.GitUnstaged:
		c.old, c.next, c.change = index, gitSide{mode: r.workMode, disk: r.workMode != "000000"}, r.y
	case domain.GitUntracked:
		c.old.mode = "000000"
		c.next.disk = true
	case domain.GitConflicts:
		c.conflict = r.conflict
	}
	return c
}

func (repo *gitRepository) confirmGitSelection(ctx context.Context, want gitComparison) (string, error) {
	observation, err := repo.status(ctx, want.path)
	if err != nil {
		return "", err
	}
	if observation.truncated {
		return "", domain.GitPreviewFailed
	}
	actual, ok := observation.find(want.source, want.path)
	if !ok || actual.comparison(observation.head, want.source) != want {
		return "", domain.GitFileChanged
	}
	// 已跟踪文件所在的目录也可能后来成为独立仓库。父仓库的索引只证明它跟踪过此名。
	if want.source == domain.GitUnstaged && want.next.disk {
		boundary, err := repo.nestedBoundary(ctx, gitParentPrefix(want.path))
		if err != nil {
			return "", domain.GitFileChanged
		}
		if boundary != "" {
			return gitNestedNotice, nil
		}
	}
	return want.restriction(), nil
}

const gitNestedNotice = "Nested repository contents are not previewed."

func (c gitComparison) restriction() string {
	if c.source == domain.GitConflicts {
		return "Unmerged path. Resolve the conflict to compare file contents."
	}
	if c.source == domain.GitUntracked && strings.HasSuffix(c.path, "/") {
		return gitNestedNotice
	}
	ref, err := domain.NewFileReference(c.path, domain.NewWholeFileSelection())
	if err != nil || ref.Path() != c.path {
		return "This path cannot be opened for text preview."
	}
	if c.change == 'T' {
		return "File type changed. Text preview is unavailable."
	}
	for _, side := range [...]gitSide{c.old, c.next} {
		switch side.mode {
		case "120000":
			return "Symbolic links are not previewed."
		case "160000":
			return "Submodule contents are not previewed."
		}
	}
	return ""
}

func (repo *gitRepository) detail(ctx context.Context, workspace *Workspace, head string, source domain.GitDiffSource, selected gitRecord) (domain.GitDiffDetail, error) {
	comparison := selected.comparison(head, source)
	notice, err := repo.confirmGitSelection(ctx, comparison)
	if err != nil {
		return domain.GitDiffDetail{}, err
	}
	out := domain.GitDiffDetail{OldMode: comparison.old.mode, NewMode: comparison.next.mode, Notice: notice}
	if source == domain.GitUntracked {
		out.OldMode = ""
	}
	if out.Notice != "" {
		return out, nil
	}
	attrs, notice, err := repo.gitAttributes(ctx, comparison)
	if err != nil || notice != "" {
		out.Notice = notice
		return out, err
	}
	texts, notice, err := repo.gitBlobs(ctx, comparison)
	if err != nil || notice != "" {
		out.Notice = notice
		return out, err
	}
	var disk gitDiskSample
	if comparison.next.disk {
		texts[1], notice, err = disk.read(ctx, workspace, comparison.path)
		if err != nil || notice != "" {
			out.Notice = notice
			return out, err
		}
		if source == domain.GitUntracked {
			out.OldMode, out.NewMode = "000000", "100644"
			if disk.state.mode&0o100 != 0 {
				out.NewMode = "100755"
			}
		}
	}
	if err := renderGitPreview(ctx, &out, texts[0], texts[1]); err != nil {
		return domain.GitDiffDetail{}, err
	}
	if notice, err := repo.confirmGitSelection(ctx, comparison); err != nil {
		return domain.GitDiffDetail{}, err
	} else if notice != "" {
		return domain.GitDiffDetail{}, domain.GitFileChanged
	}
	current, notice, err := repo.gitAttributes(ctx, comparison)
	if err != nil {
		return domain.GitDiffDetail{}, err
	}
	if notice != "" || !current.same(attrs) {
		return domain.GitDiffDetail{}, domain.GitFileChanged
	}
	if disk.parent != nil {
		if err := disk.confirm(ctx, workspace, comparison.path); err != nil {
			return domain.GitDiffDetail{}, err
		}
	}
	return out, nil
}
