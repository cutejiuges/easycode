//go:build darwin || linux

package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// Read 为宿主浏览生成最大允许范围页，模型执行使用 ReadWindow 延后预算处理。
func (s *Store) Read(ctx context.Context, d tool.ArtifactDescriptor, input tool.ReadArtifactInput) (tool.ArtifactPage, error) {
	window, err := s.ReadWindow(ctx, d, input)
	if err != nil {
		return tool.ArtifactPage{}, err
	}
	return window.Render(tool.MaxModelPreviewBytes)
}

// ReadWindow 在同一 FD 上验证全部内容，只返回指定范围及 UTF-8 边界。
func (s *Store) ReadWindow(ctx context.Context, d tool.ArtifactDescriptor, input tool.ReadArtifactInput) (tool.ArtifactWindow, error) {
	if ctx == nil || d.Validate() != nil || d.ThreadID() != s.threadID || input.Validate() != nil || d.ID() != input.ID() {
		return tool.ArtifactWindow{}, tool.ArtifactReadUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return tool.ArtifactWindow{}, err
	}
	window, err := s.readOwnedWindow(ctx, d, func(file *os.File) (tool.ArtifactWindow, error) {
		return readContent(ctx, file, d, input)
	})
	if cause := ctx.Err(); cause != nil {
		return tool.ArtifactWindow{}, cause
	}
	return window, err
}

// readOwnedWindow 持有调用目录和对象，内容读取只借用文件，候选窗口必须经过交付前的复核。
func (s *Store) readOwnedWindow(ctx context.Context, d tool.ArtifactDescriptor, read func(*os.File) (tool.ArtifactWindow, error)) (tool.ArtifactWindow, error) {
	if !s.attached() {
		return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
	}
	dir, err := openChildDirectory(s.thread, string(d.InvocationID()), false)
	if err != nil {
		s.recordClose(CloseFailure(err))
		return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
	}
	defer s.release(dir)
	file, err := openObject(dir, string(d.ID()), unix.O_RDONLY)
	if err != nil {
		s.recordClose(CloseFailure(err))
		return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
	}
	defer s.release(file)

	var window tool.ArtifactWindow
	err = s.checkReadObject(d, dir, file)
	if err == nil {
		window, err = read(file)
	}
	if cause := ctx.Err(); cause != nil {
		return tool.ArtifactWindow{}, cause
	}
	if err == tool.ArtifactReadUnavailable {
		return tool.ArtifactWindow{}, err
	}
	// 内容损坏或越界也须先证明原件仍在，失去归属不能报告为原件损坏。
	if final := s.checkReadObject(d, dir, file); final != nil {
		return tool.ArtifactWindow{}, final
	}
	if err != nil {
		return tool.ArtifactWindow{}, err
	}
	return window, nil
}

// checkReadObject 同时检查持有的句柄与父目录下的当前名字，不借用发布时的预留。
func (s *Store) checkReadObject(d tool.ArtifactDescriptor, dir, file *os.File) error {
	if !s.attached() || !sameEntry(s.thread, string(d.InvocationID()), dir) {
		return tool.ArtifactReadUnavailable
	}
	var opened unix.Stat_t
	if unix.Fstat(int(file.Fd()), &opened) != nil {
		return tool.ArtifactReadUnavailable
	}
	entry, err := checkNamedEntry(dir, string(d.ID()), opened)
	if err != nil {
		return tool.ArtifactReadUnavailable
	}
	if opened.Size != d.SavedBytes() || entry.Size != d.SavedBytes() {
		return tool.ArtifactReadCorrupt
	}
	return nil
}

func readContent(ctx context.Context, f *os.File, d tool.ArtifactDescriptor, input tool.ReadArtifactInput) (tool.ArtifactWindow, error) {
	if input.Offset() > uint64(d.SavedBytes()) {
		return tool.ArtifactWindow{}, tool.ArtifactReadInvalidRange
	}
	start := input.Offset() - min(input.Offset(), 3)
	end := min(uint64(d.SavedBytes()), input.Offset()+input.Limit()+3)
	window := make([]byte, 0, end-start)
	hash := sha256.New()
	buffer := make([]byte, 32<<10)
	position := uint64(0)
	for {
		if ctx.Err() != nil {
			return tool.ArtifactWindow{}, ctx.Err()
		}
		n, e := f.Read(buffer)
		if e != nil && e != io.EOF {
			return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
		}
		if n > 0 {
			_, _ = hash.Write(buffer[:n])
			lo, hi := max(position, start), min(position+uint64(n), end)
			if lo < hi {
				window = append(window, buffer[lo-position:hi-position]...)
			}
			position += uint64(n)
			if position > uint64(d.SavedBytes()) {
				return tool.ArtifactWindow{}, tool.ArtifactReadCorrupt
			}
		}
		if e == io.EOF {
			break
		}
	}
	if position != uint64(d.SavedBytes()) || hex.EncodeToString(hash.Sum(nil)) != d.Digest() {
		return tool.ArtifactWindow{}, tool.ArtifactReadCorrupt
	}
	return tool.NewArtifactWindow(d, input, start, window)
}
