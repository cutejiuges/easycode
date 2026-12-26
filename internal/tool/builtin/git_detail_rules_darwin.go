package builtin

import (
	"context"
	"path/filepath"
)

// 子目录规则的身份与权限证据仅绑定当前磁盘比较，不扩大仓库级失效范围。
func (repo *gitRepository) gitDiskRules(ctx context.Context, paths []string) ([]readFileState, error) {
	binding := gitBinding{identity: &repo.identity, check: repo.check}
	for _, path := range paths {
		rule := filepath.Join(repo.identity.workspace, path)
		if _, err := binding.directory(ctx, filepath.Dir(rule), false); err != nil {
			return nil, err
		}
		if err := binding.rule(ctx, rule); err != nil {
			return nil, err
		}
	}
	return binding.permissions, nil
}
