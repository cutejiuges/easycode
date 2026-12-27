package app

import (
	"context"
	"os"

	"easycode/internal/config"
	"easycode/internal/session/artifact"
)

// commandSources 只持有目录校验和已选文件身份，不保留连接配置。
func commandSources(l *artifact.Layout, cfg *config.Config, catalog string) func(context.Context, *os.File) error {
	path, info := cfg.SourceFileIdentity()
	return func(ctx context.Context, source *os.File) error {
		if err := l.CheckSource(ctx, source); err != nil {
			return err
		}
		if path != "" {
			if err := artifact.CheckPrivateLocation(source, path, info); err != nil {
				return err
			}
		}
		if catalog != "" {
			return artifact.CheckPrivateLocation(source, catalog, nil)
		}
		return nil
	}
}
