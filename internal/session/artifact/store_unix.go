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
	"strings"
	"sync/atomic"
	"time"

	"easycode/internal/domain"
	"easycode/internal/tool"
	"golang.org/x/sys/unix"
)

// Store 持有一个线程的输出目录；生命周期由持有该线程 journal lease 的宿主拥有。
type Store struct {
	root, thread             *os.File
	storagePath              string
	storageID                directoryIdentity
	threadID                 domain.ThreadID
	threadBudget, rootBudget int64
	closeFailed              atomic.Bool
	openQuota                func(*os.File, string) (*os.File, error)
	syncDirectory            func(*os.File) error
}

// Open 在已校验的存储布局下打开线程目录；调用方必须已取得 journal lease。
func Open(ctx context.Context, layout *Layout, thread domain.ThreadID) (*Store, error) {
	return openStore(ctx, layout, thread, createArtifactRoot, syncArtifactDirectory)
}

func createArtifactRoot(parent *os.File) error {
	return unix.Mkdirat(int(parent.Fd()), "artifacts", 0o700)
}

func openStore(ctx context.Context, layout *Layout, thread domain.ThreadID, createRoot, syncParent func(*os.File) error) (*Store, error) {
	if !thread.Valid() || layout.Check(ctx) != nil {
		return nil, errUnsafeLayout
	}
	storageID, err := identity(layout.storage)
	if err != nil {
		return nil, errUnsafeLayout
	}
	s := &Store{
		threadID: thread, storagePath: layout.storagePath, storageID: storageID,
		threadBudget: tool.ArtifactThreadBytes, rootBudget: tool.ArtifactRootBytes,
		openQuota: openQuotaObject, syncDirectory: syncArtifactDirectory,
	}
	if err := s.openDirectories(ctx, layout.storage, createRoot, syncParent); err != nil {
		if closeErr := s.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}
	return s, nil
}

// 只在共享根接受同名创建冲突。取得的句柄直接归本实例，交接前失败由打开方统一关闭。
func (s *Store) openDirectories(ctx context.Context, parent *os.File, createRoot, syncParent func(*os.File) error) error {
	var err error
	s.root, err = openChildDirectory(parent, "artifacts", false)
	if err == unix.ENOENT {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := createRoot(parent); err != nil && err != unix.EEXIST {
			return err
		}
		s.root, err = openChildDirectory(parent, "artifacts", false)
	}
	if err != nil {
		return err
	}
	if !sameEntry(parent, "artifacts", s.root) {
		return tool.ArtifactReadUnavailable
	}

	// 另一进程可能刚创建就退出。目录可见不能证明其父目录已同步。
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := syncParent(parent); err != nil {
		return err
	}
	if !s.rootAttached() {
		return tool.ArtifactReadUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.thread, err = openChildDirectory(s.root, string(s.threadID), true)
	if err != nil {
		return err
	}
	if !s.attached() {
		return tool.ArtifactReadUnavailable
	}
	return ctx.Err()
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

func privateDirectory(st unix.Stat_t) bool {
	return st.Mode&unix.S_IFMT == unix.S_IFDIR && st.Mode&0o777 == 0o700 && st.Uid == uint32(os.Geteuid())
}

func privateObject(st unix.Stat_t) bool {
	return st.Mode&unix.S_IFMT == unix.S_IFREG && st.Mode&0o777 == 0o600 && st.Uid == uint32(os.Geteuid())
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
	if unix.Fstat(fd, &stat) != nil || !privateDirectory(stat) {
		return nil, rejectArtifactFile(f)
	}
	return f, nil
}

func openObject(parent *os.File, name string, flags int) (*os.File, error) {
	return checkedObject(parent, name, flags, false)
}

func openQuotaObject(parent *os.File, name string) (*os.File, error) {
	return checkedObject(parent, name, unix.O_RDONLY, strings.HasSuffix(name, ".stage"))
}

func checkedObject(parent *os.File, name string, flags int, stage bool) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "artifact-object")
	var stat unix.Stat_t
	if unix.Fstat(fd, &stat) != nil || !privateObject(stat) {
		return nil, rejectArtifactFile(f)
	}
	// 暂存可能恰在打开后被内联丢弃。只向对账方报告已确认消失的安全暂存名。
	var entry unix.Stat_t
	if stage && stat.Nlink == 0 && unix.Fstatat(int(parent.Fd()), name, &entry, unix.AT_SYMLINK_NOFOLLOW) == unix.ENOENT {
		if f.Close() != nil {
			return nil, errors.Join(tool.ArtifactReadUnavailable, errArtifactClose)
		}
		return nil, unix.ENOENT
	}
	if stat.Nlink != 1 {
		return nil, rejectArtifactFile(f)
	}
	return f, nil
}

func (s *Store) names(dir *os.File) ([]string, error) {
	f, err := openChildDirectory(dir, ".", false)
	if err != nil {
		return nil, err
	}
	defer s.release(f)
	return f.Readdirnames(-1)
}

func (s *Store) release(f *os.File) { s.recordClose(f.Close()) }

// 已打开的目录即使被移走仍能写入。准入和维护必须始终对应同一存储根和线程。
func (s *Store) attached() bool {
	return s.rootAttached() && sameEntry(s.root, string(s.threadID), s.thread)
}

func (s *Store) rootAttached() bool {
	storage, err := openDirectoryPath(s.storagePath, false)
	if err != nil {
		return false
	}
	defer s.release(storage)
	var st unix.Stat_t
	return unix.Fstat(int(storage.Fd()), &st) == nil && privateDirectory(st) &&
		s.storageID == (directoryIdentity{uint64(st.Dev), uint64(st.Ino)}) &&
		sameEntry(storage, "artifacts", s.root)
}

func (s *Store) accountingMatches(guard *os.File) bool {
	return s.attached() && sameEntry(s.root, "accounting", guard)
}

func (s *Store) lockAccounting(ctx context.Context) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.attached() {
		return nil, tool.ArtifactReadUnavailable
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
			if !s.accountingMatches(f) {
				s.release(f)
				return nil, tool.ArtifactReadUnavailable
			}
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
	if err != nil || !s.accountingMatches(guard) {
		s.recordClose(CloseFailure(err))
		return nil, tool.ArtifactReadUnavailable
	}
	if total > s.rootBudget-reservationKind.bytes || thread > s.threadBudget-reservationKind.bytes {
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
	c := &Capture{
		owner: s, directory: dir, thread: s.threadID, invocation: id,
		syncDirectory: s.syncDirectory, publish: publishObject, unlinkStage: unix.Unlinkat,
	}
	defer func() {
		if capture == nil {
			_ = c.Close()
		}
	}()
	name, err := c.reserve(reservationKind)
	if !s.accountingMatches(guard) {
		s.recordClose(CloseFailure(err))
		return nil, tool.ArtifactReadUnavailable
	}
	if err != nil {
		s.recordClose(c.rollbackReservation(name))
		return nil, err
	}
	if err = c.openSources(reservationKind.sources); err != nil {
		return nil, err
	}
	return c, nil
}

func syncArtifactDirectory(file *os.File) error { return file.Sync() }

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
