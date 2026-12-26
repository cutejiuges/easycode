package builtin

import (
	"context"
	"errors"
	"os"

	"easycode/internal/domain"
)

// gitDiskSample 只保留当前详情读取期间用于重新绑定的事实。
type gitDiskSample struct {
	parent os.FileInfo
	state  readFileState
}

func (s *gitDiskSample) read(ctx context.Context, workspace *Workspace, path string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	file, err := workspace.handle.openFile(path, workspace.hooks, &s.parent)
	if errors.Is(err, errTargetTooLarge) {
		return "", gitLargeFile, nil
	}
	if err != nil {
		return "", "Only readable regular files can be previewed.", nil
	}
	text, _, err := workspace.readStableContent(ctx, file, file.Close, gitSideBytes, &s.state)
	var failure *domain.FileFailure
	if errors.As(err, &failure) {
		switch failure.Kind() {
		case domain.FileLimit:
			return "", gitLargeFile, nil
		case domain.FileEncoding:
			return "", gitBinaryFile, nil
		case domain.FileChanged:
			return "", "", domain.GitFileChanged
		default:
			return "", "", domain.GitPreviewFailed
		}
	}
	return text, "", err
}

// confirm 从工作区描述符重新逐级打开，不能仅凭最初的文件仍可读就交付正文。
func (s gitDiskSample) confirm(ctx context.Context, workspace *Workspace, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var parent os.FileInfo
	file, err := workspace.handle.openFile(path, workspace.hooks, &parent)
	if err != nil {
		return domain.GitFileChanged
	}
	defer file.Close()
	state, err := readFileSnapshot(file)
	if err != nil || !os.SameFile(parent, s.parent) || parent.Mode() != s.parent.Mode() || state != s.state {
		return domain.GitFileChanged
	}
	return ctx.Err()
}
