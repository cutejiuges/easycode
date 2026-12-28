package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

const (
	cacheQuota   int64   = 2 << 30
	CacheFull    Failure = "package_cache_full"
	CacheBusy    Failure = "package_cache_busy"
	CacheUnknown Failure = "package_commit_uncertain"
)

type cacheIndex struct {
	Generation uint64 `json:"generation"`
	Selected   string `json:"selected"`
	Pending    string `json:"pending"`
}

type cacheContent struct {
	Lock    packageLock `json:"lock"`
	Tree    string      `json:"tree"`
	Runtime string      `json:"runtime"`
}

type packageStore struct {
	path    string
	key     string
	root    *os.File
	syncDir func(*os.File) error
}

func digestHex(h [32]byte) string { return hex.EncodeToString(h[:]) }

func cacheID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == id
}

func privateAt(ctx context.Context, parent *os.File, name string, dir bool) (*os.File, error) {
	f, e := localfile.OpenRelative(ctx, parent, name, dir, localfile.Options{RejectWritableRelative: true})
	if e != nil {
		return nil, e
	}
	st, e := ownedObject(f, dir, false)
	if e != nil || st.Mode&0077 != 0 || !sameName(parent, name, f) {
		f.Close()
		return nil, Integrity
	}
	return f, nil
}

func sameName(parent *os.File, name string, f *os.File) bool {
	var a, b unix.Stat_t
	return unix.Fstat(int(f.Fd()), &a) == nil && unix.Fstatat(int(parent.Fd()), name, &b, unix.AT_SYMLINK_NOFOLLOW) == nil && a.Dev == b.Dev && a.Ino == b.Ino && a.Mode == b.Mode
}

func openStore(ctx context.Context, base string, loc Locations, d Declaration, create bool) (*packageStore, error) {
	base = localfile.SystemPath(base)
	// 本机缓存及临时卷不能通过项目文件工具触达，也不能作为资料根再次采集。
	root := filepath.Join(base, "easycode", "mcp")
	workspacePath := localfile.SystemPath(loc.Workspace)
	if within(workspacePath, root) || within(root, workspacePath) {
		return nil, UnsafeTree
	}
	workspace, err := localfile.Open(ctx, loc.Workspace, true, localfile.Options{})
	if err != nil {
		return nil, SourceChanged
	}
	var st unix.Stat_t
	err = unix.Fstat(int(workspace.Fd()), &st)
	workspace.Close()
	if err != nil {
		return nil, SourceChanged
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%d/%d/%s/%s/%d/%s/%s/%s/%s", st.Dev, st.Ino, d.ID.Source, d.ID.Name, d.entry.kind, d.entry.distribution, d.entry.version, d.entry.entry, runtime.GOARCH))
	dir, e := localfile.Open(ctx, base, true, localfile.Options{})
	if e != nil {
		return nil, e
	}
	if _, e = ownedObject(dir, true, false); e != nil {
		dir.Close()
		return nil, UnsafeTree
	}
	for _, name := range []string{"easycode", "mcp"} {
		if create {
			if e = unix.Mkdirat(int(dir.Fd()), name, 0700); e != nil && !errors.Is(e, unix.EEXIST) {
				dir.Close()
				return nil, UnsafeTree
			}
		}
		child, e := privateAt(ctx, dir, name, true)
		dir.Close()
		if e != nil {
			return nil, e
		}
		dir = child
	}
	return &packageStore{path: filepath.Join(base, "easycode/mcp"), key: digestHex(key), root: dir, syncDir: (*os.File).Sync}, nil
}

// 同一进程的不同操作也各自打开目录描述符，跨进程申请同一短期提交租约。
func (s *packageStore) acquire(ctx context.Context) (*os.File, error) {
	f, err := localfile.Open(ctx, s.path, true, localfile.Options{})
	if err != nil {
		return nil, UnsafeTree
	}
	st, e := ownedObject(f, true, false)
	a, _ := localfile.FileIdentity(s.root)
	b, err := localfile.FileIdentity(f)
	if e != nil || st.Mode&0077 != 0 || err != nil || a != b {
		f.Close()
		return nil, UnsafeTree
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, CacheBusy
	}
	return f, nil
}

func readAt(ctx context.Context, dir *os.File, name string, limit int) ([]byte, error) {
	f, e := privateAt(ctx, dir, name, false)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	data, e := localfile.ReadOpened(ctx, f, limit, localfile.Options{Consistent: true})
	if e != nil || !sameName(dir, name, f) {
		return nil, Integrity
	}
	return data.Bytes, nil
}

func persistAt(dir *os.File, name string, data []byte) error {
	fd, e := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if e != nil {
		return UnsafeTree
	}
	f := os.NewFile(uintptr(fd), "mcp-cache")
	defer f.Close()
	if _, e = f.Write(data); e != nil || f.Sync() != nil || !sameName(dir, name, f) || !validConfigFile(f, true) {
		return Integrity
	}
	return nil
}

func (s *packageStore) index(ctx context.Context) (cacheIndex, error) {
	var current cacheIndex
	if _, e := readAt(ctx, s.root, "uncertain-"+s.key, 128); !errors.Is(e, os.ErrNotExist) {
		return current, CacheUnknown
	}
	b, e := readAt(ctx, s.root, "index-"+s.key, 512)
	if errors.Is(e, os.ErrNotExist) {
		return current, nil
	}
	if e != nil || codec.UnmarshalBoundedRecord(b, &current, 512, 2, 6) != nil || current.Generation == 0 ||
		current.Selected != "" && !cacheID(current.Selected) || current.Pending != "" && !cacheID(current.Pending) ||
		current.Selected == "" && current.Pending == "" {
		return cacheIndex{}, Integrity
	}
	return current, nil
}

type cachedPackage struct {
	folder *os.File
	id     string
	cacheContent
}

func (s *packageStore) manifest(ctx context.Context, id string) (*cachedPackage, error) {
	if !cacheID(id) {
		return nil, Integrity
	}
	dir, err := privateAt(ctx, s.root, "object-"+id, true)
	if err != nil {
		return nil, Integrity
	}
	c := &cachedPackage{folder: dir, id: id}
	if unix.Flock(int(dir.Fd()), unix.LOCK_SH|unix.LOCK_NB) != nil {
		dir.Close()
		return nil, CacheBusy
	}
	raw, err := readAt(ctx, dir, "manifest", 4<<20)
	if err != nil || digestHex(sha256.Sum256(raw)) != id || codec.UnmarshalRecord(raw, &c.cacheContent) != nil ||
		!cacheID(c.Tree) || !cacheID(c.Runtime) || len(c.Lock.Packages) == 0 || len(c.Lock.Packages) > maxDistributions {
		dir.Close()
		return nil, Integrity
	}
	return c, nil
}

// 浏览只核对清单，只有显式采集与复用才遍历安装树。
func (s *packageStore) load(ctx context.Context, id string) (*cachedPackage, error) {
	c, err := s.manifest(ctx, id)
	if err != nil {
		return nil, err
	}
	dir := c.folder
	code, e := privateAt(ctx, dir, "code", true)
	if e != nil {
		dir.Close()
		return nil, Integrity
	}
	tree, e := (treeWalk{scope: dependencies}).capture(ctx, code)
	code.Close()
	if e != nil || digestHex(tree.digest()) != c.Tree || !sameName(s.root, "object-"+id, dir) {
		dir.Close()
		return nil, Integrity
	}
	return c, nil
}

// 写入标记覆盖可能无法确认的替换窗口。接纳后必须完成本地提交并返回确定结果。
func (s *packageStore) replaceIndex(next cacheIndex) error {
	next.Generation++
	data, err := codec.MarshalStable(next)
	if err != nil || next.Generation == 0 {
		return Integrity
	}
	tmp := "indexing-" + rand.Text()
	if err = persistAt(s.root, tmp, data); err != nil {
		return err
	}
	fd := int(s.root.Fd())
	defer unix.Unlinkat(fd, tmp, 0)
	marker := "uncertain-" + s.key
	if persistAt(s.root, marker, []byte(digestHex(sha256.Sum256(data)))) != nil || s.syncDir(s.root) != nil {
		return CacheUnknown
	}
	if err = unix.Renameat(fd, tmp, fd, "index-"+s.key); err != nil {
		return CacheUnknown
	}
	if s.syncDir(s.root) != nil || unix.Unlinkat(fd, marker, 0) != nil || s.syncDir(s.root) != nil {
		return CacheUnknown
	}
	return nil
}

func (s *packageStore) commit(ctx context.Context, expected cacheIndex, c *cachedPackage, selecting bool) error {
	lease, err := s.acquire(ctx)
	if err != nil {
		return err
	}
	defer lease.Close()
	current, err := s.index(ctx)
	if err != nil {
		return err
	}
	if current != expected || !sameName(s.root, "object-"+c.id, c.folder) {
		return SourceChanged
	}
	if selecting {
		if current.Pending != c.id {
			return SourceChanged
		}
		current.Selected, current.Pending = c.id, ""
	} else {
		current.Pending = c.id
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return s.replaceIndex(current)
}

type spaceLease struct {
	store    *packageStore
	dir      *os.File
	name     string
	reserved int64
}

func (l *spaceLease) path() string { return filepath.Join(l.store.path, l.name) }

func (l *spaceLease) release() error {
	defer l.dir.Close()
	var st unix.Stat_t
	if !errors.Is(unix.Fstatat(int(l.dir.Fd()), "unresolved", &st, unix.AT_SYMLINK_NOFOLLOW), unix.ENOENT) {
		return Unavailable
	}
	return removePrivateTree(l.store.root, l.name, l.dir)
}

func (s *packageStore) reserve(ctx context.Context, amount int64) (*spaceLease, error) {
	dir, e := s.acquire(ctx)
	if e != nil {
		return nil, e
	}
	defer dir.Close()
	if amount <= 0 || amount > cacheQuota {
		return nil, CacheFull
	}
	names, e := dir.Readdirnames(32769)
	if e != nil && e != io.EOF || len(names) > 32768 {
		return nil, CacheFull
	}
	pinned := make(map[string]bool)
	uncertain := false
	for _, name := range names {
		if strings.HasPrefix(name, "uncertain-") {
			uncertain = true
		}
		if strings.HasPrefix(name, "index-") {
			data, err := readAt(ctx, dir, name, 512)
			var ix cacheIndex
			if err != nil || codec.UnmarshalBoundedRecord(data, &ix, 512, 2, 6) != nil {
				uncertain = true
				continue
			}
			pinned[ix.Selected] = true
			pinned[ix.Pending] = true
		}
	}
	used := int64(0)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(name, "stage-") {
			data, e := readAt(ctx, dir, name+"/reservation", 32)
			var n int64
			if e != nil || codec.UnmarshalRecord(data, &n) != nil || n <= 0 || n > cacheQuota {
				return nil, CacheFull
			}
			used += n
		} else if strings.HasPrefix(name, "object-") {
			id := strings.TrimPrefix(name, "object-")
			if !cacheID(id) {
				return nil, Integrity
			}
			if !uncertain && !pinned[id] && s.collectUnused(ctx, dir, name) {
				continue
			}
			tree, e := (snapshotInput{base: s.path, relative: name, scope: dependencies}).capture(ctx, nil)
			if e != nil {
				return nil, CacheFull
			}
			used += tree.size + int64(len(tree.items))*4096
		} else {
			f, e := privateAt(ctx, dir, name, false)
			if e != nil {
				return nil, Integrity
			}
			st, e := f.Stat()
			f.Close()
			if e != nil || st.Size() > 512 {
				return nil, CacheFull
			}
			used += 4096
		}
		if used+amount > cacheQuota {
			return nil, CacheFull
		}
	}
	name := "stage-" + rand.Text()
	if unix.Mkdirat(int(dir.Fd()), name, 0700) != nil {
		return nil, UnsafeTree
	}
	folder, e := privateAt(ctx, dir, name, true)
	if e != nil {
		return nil, UnsafeTree
	}
	l := &spaceLease{store: s, dir: folder, name: name, reserved: amount}
	if unix.Flock(int(folder.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil || persistAt(folder, "reservation", fmt.Appendf(nil, "%d", amount)) != nil || folder.Sync() != nil || dir.Sync() != nil {
		l.release()
		return nil, UnsafeTree
	}
	return l, nil
}

// 只回收没有关联、没有启动或更新者使用的完整对象。任何归属不明的目录继续计费。
func (s *packageStore) collectUnused(ctx context.Context, dir *os.File, name string) bool {
	f, err := privateAt(ctx, dir, name, true)
	if err != nil {
		return false
	}
	defer f.Close()
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return false
	}
	raw, err := readAt(ctx, f, "manifest", 4<<20)
	if err != nil || "object-"+digestHex(sha256.Sum256(raw)) != name || !sameName(dir, name, f) {
		return false
	}
	return removePrivateTree(dir, name, f) == nil
}
