package artifact

import (
	"context"
	"errors"

	"easycode/internal/tool"
)

var errArtifactClose = errors.New("artifact close failed")

// CloseFailure 从未移交资源的申请错误中只提取独立的关闭结论，避免向宿主传递底层路径。
func CloseFailure(err error) error {
	if errors.Is(err, errArtifactClose) {
		return errArtifactClose
	}
	return nil
}

// CleanupReport 记录孤儿回收是否改变目录，以及是否已完成同步。
type CleanupReport struct {
	Changed bool
	Durable bool
}

// Clean 沿用只需观察错误的孤儿回收入口。
func (s *Store) Clean(ctx context.Context, referenced []tool.ArtifactDescriptor) error {
	_, err := s.CleanWithReport(ctx, referenced)
	return err
}
