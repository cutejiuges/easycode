//go:build darwin || linux

package artifact

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// Store 持有一个线程的输出目录；生命周期由持有该线程 journal lease 的宿主拥有。
type Store struct {
	root, thread             *os.File
	threadID                 domain.ThreadID
	threadBudget, rootBudget int64
	closeFailed              atomic.Bool
}

// Open 在已校验的存储布局下打开线程目录；调用方必须已取得 journal lease。
func Open(ctx context.Context, layout *Layout, thread domain.ThreadID) (*Store, error) {
	if !thread.Valid() || layout.Check(ctx) != nil {
		return nil, errUnsafeLayout
	}
	root, err := openChildDirectory(layout.storage, "artifacts", true)
	if err != nil {
		return nil, err
	}
	dir, err := openChildDirectory(root, string(thread), true)
	if err != nil {
		if root.Close() != nil {
			return nil, errors.Join(err, errArtifactClose)
		}
		return nil, err
	}
	return &Store{root: root, thread: dir, threadID: thread, threadBudget: tool.ArtifactThreadBytes, rootBudget: tool.ArtifactRootBytes}, nil
}

// 不同调用可并行归还。只记本实例是否失败，不保留文件路径或底层错误。
func (s *Store) recordClose(err error) {
	if err != nil {
		s.closeFailed.Store(true)
	}
}

// Close 只允许在所有保存及回读操作完成后调用，重复调用返回同一结论。
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	if s.thread != nil {
		s.recordClose(s.thread.Close())
		s.thread = nil
	}
	if s.root != nil {
		s.recordClose(s.root.Close())
		s.root = nil
	}
	if s.closeFailed.Load() {
		return errArtifactClose
	}
	return nil
}

func rejectArtifactFile(f *os.File) error {
	if f.Close() != nil {
		return errors.Join(tool.ArtifactReadUnavailable, errArtifactClose)
	}
	return tool.ArtifactReadUnavailable
}

func openChildDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	if parent == nil {
		return nil, tool.ArtifactReadUnavailable
	}
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_DIRECTORY | unix.O_NOFOLLOW
	fd, err := unix.Openat(int(parent.Fd()), name, flags, 0)
	if create && errors.Is(err, unix.ENOENT) {
		if err = unix.Mkdirat(int(parent.Fd()), name, 0o700); err != nil {
			return nil, err
		}
		if err = parent.Sync(); err != nil {
			return nil, err
		}
		fd, err = unix.Openat(int(parent.Fd()), name, flags, 0)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "artifact-directory")
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Mode&0o777 != 0o700 || stat.Uid != uint32(os.Geteuid()) {
		return nil, rejectArtifactFile(f)
	}
	return f, nil
}

func openObject(parent *os.File, name string, flags int) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "artifact-object")
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Mode&0o777 != 0o600 || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
		return nil, rejectArtifactFile(f)
	}
	return f, nil
}

func names(dir *os.File) ([]string, error) {
	f, err := openChildDirectory(dir, ".", false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

func (s *Store) lockAccounting(ctx context.Context) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := openObject(s.root, "accounting", unix.O_RDWR|unix.O_CREAT)
	if err != nil {
		s.recordClose(CloseFailure(err))
		return nil, err
	}
	for {
		if ctx.Err() != nil {
			s.recordClose(f.Close())
			return nil, ctx.Err()
		}
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			s.recordClose(f.Close())
			return nil, err
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			s.recordClose(f.Close())
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// Start 原子预留整次命令的预算，返回独占保存 owner。
func (s *Store) Start(ctx context.Context, id tool.InvocationID) (*Capture, error) {
	return s.start(ctx, id, commandReservation())
}

func (s *Store) start(ctx context.Context, id tool.InvocationID, reservationKind reservationSpec) (capture *Capture, err error) {
	if ctx == nil || !id.Valid() || s == nil || s.root == nil {
		return nil, tool.ArtifactReadUnavailable
	}
	guard, err := s.lockAccounting(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		s.recordClose(CloseFailure(err))
		s.recordClose(guard.Close())
	}()
	total, thread, err := s.usage(ctx)
	if err != nil {
		s.recordClose(CloseFailure(err))
		return nil, tool.ArtifactReadUnavailable
	}
	if total+reservationKind.bytes > s.rootBudget || thread+reservationKind.bytes > s.threadBudget {
		return nil, tool.ArtifactQuotaExceeded
	}
	// 创建调用目录是预留接收点；之前取消不创建调用资源，之后返回确定 owner 或失败。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// invocation 目录只创建一次，重放不能重新获得执行存储。
	if err = unix.Mkdirat(int(s.thread.Fd()), string(id), 0o700); err != nil {
		return nil, tool.ArtifactReadUnavailable
	}
	dir, err := openChildDirectory(s.thread, string(id), false)
	if err != nil {
		return nil, err
	}
	c := &Capture{owner: s, directory: dir, thread: s.threadID, invocation: id, syncDirectory: syncArtifactDirectory, publish: publishObject}
	defer func() {
		if capture == nil {
			_ = c.Close()
		}
	}()
	if err = c.reserve(reservationKind); err != nil {
		s.recordClose(c.rollbackReservation())
		return nil, err
	}
	if err = c.openSources(reservationKind.sources); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Capture) reserve(reservationKind reservationSpec) error {
	reservation, err := openObject(c.directory, "reservation", unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	c.reservation = reservation
	if err = unix.Flock(int(reservation.Fd()), unix.LOCK_EX|unix.LOCK_NB); err == nil {
		_, err = reservation.WriteString(reservationKind.wire)
	}
	if err == nil {
		err = reservation.Sync()
	}
	if err == nil {
		err = c.directory.Sync()
	}
	if err == nil {
		err = c.owner.thread.Sync()
	}
	if err != nil {
		return tool.ArtifactReadUnavailable
	}
	return nil
}

// 仍持有对账锁，尚未打开数据流。只撤销本次创建且身份未变的对象，避免半条预留阻塞整个根目录。
func (c *Capture) rollbackReservation() error {
	if c.reservation != nil {
		if err := removeOwned(c.directory, "reservation", c.reservation, 0); err != nil {
			return err
		}
	}
	thread := c.owner.thread
	if err := removeOwned(thread, string(c.invocation), c.directory, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return thread.Sync()
}

func removeOwned(parent *os.File, name string, owned *os.File, flags int) error {
	var opened, entry unix.Stat_t
	if unix.Fstat(int(owned.Fd()), &opened) != nil ||
		unix.Fstatat(int(parent.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) != nil ||
		opened.Dev != entry.Dev || opened.Ino != entry.Ino {
		return tool.ArtifactReadUnavailable
	}
	return unix.Unlinkat(int(parent.Fd()), name, flags)
}

func syncArtifactDirectory(file *os.File) error { return file.Sync() }

func (s *Store) usage(ctx context.Context) (int64, int64, error) {
	threads, err := names(s.root)
	if err != nil {
		return 0, 0, err
	}
	var total, current int64
	for _, name := range threads {
		if name == "accounting" {
			continue
		}
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		id, err := domain.ParseThreadID(name)
		if err != nil {
			return 0, 0, err
		}
		dir, err := openChildDirectory(s.root, name, false)
		if err != nil {
			return 0, 0, err
		}
		n, err := threadUsage(dir)
		_ = dir.Close()
		if err != nil {
			return 0, 0, err
		}
		total += n
		if id == s.threadID {
			current = n
		}
	}
	return total, current, nil
}

func threadUsage(thread *os.File) (int64, error) {
	entries, err := names(thread)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if _, err = tool.ParseInvocationID(entry); err != nil {
			return 0, err
		}
		dir, err := openChildDirectory(thread, entry, false)
		if err != nil {
			return 0, err
		}
		n, err := invocationUsage(dir)
		_ = dir.Close()
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func invocationUsage(dir *os.File) (int64, error) {
	entries, err := names(dir)
	if err != nil {
		return 0, err
	}
	var actual int64
	active := false
	var reserved int64
	hasReservation := false
	for _, name := range entries {
		f, err := openObject(dir, name, unix.O_RDONLY)
		if err != nil {
			return 0, err
		}
		if name == "reservation" {
			b, readErr := io.ReadAll(io.LimitReader(f, 256))
			spec, valid := decodeReservation(string(b))
			if readErr != nil || !valid {
				_ = f.Close()
				return 0, tool.ArtifactReadCorrupt
			}
			reserved, hasReservation = spec.bytes, true
			err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
			active = errors.Is(err, unix.EWOULDBLOCK)
			if err != nil && !active {
				_ = f.Close()
				return 0, err
			}
		} else {
			info, e := f.Stat()
			if e != nil {
				_ = f.Close()
				return 0, e
			}
			actual += info.Size()
		}
		_ = f.Close()
	}
	if !hasReservation {
		return 0, tool.ArtifactReadCorrupt
	}
	if active {
		actual = max(actual, reserved)
	}
	return actual, nil
}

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
	dir, err := openChildDirectory(s.thread, string(d.InvocationID()), false)
	if err != nil {
		return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
	}
	defer func() { _ = dir.Close() }()
	f, err := openObject(dir, string(d.ID()), unix.O_RDONLY)
	if err != nil {
		return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() != d.SavedBytes() {
		return tool.ArtifactWindow{}, tool.ArtifactReadCorrupt
	}
	if input.Offset() > uint64(info.Size()) {
		return tool.ArtifactWindow{}, tool.ArtifactReadInvalidRange
	}
	start := input.Offset() - min(input.Offset(), 3)
	end := min(uint64(info.Size()), input.Offset()+input.Limit()+3)
	window := make([]byte, 0, end-start)
	hash := sha256.New()
	buffer := make([]byte, 32<<10)
	position := uint64(0)
	for {
		if ctx.Err() != nil {
			return tool.ArtifactWindow{}, ctx.Err()
		}
		n, e := f.Read(buffer)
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
		if e != nil {
			return tool.ArtifactWindow{}, tool.ArtifactReadUnavailable
		}
	}
	if position != uint64(d.SavedBytes()) || hex.EncodeToString(hash.Sum(nil)) != d.Digest() {
		return tool.ArtifactWindow{}, tool.ArtifactReadCorrupt
	}
	return tool.NewArtifactWindow(d, input, start, window)
}

func randomID() (tool.ArtifactID, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return tool.ParseArtifactID(hex.EncodeToString(b[:]))
}
