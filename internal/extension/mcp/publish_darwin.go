package mcp

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"slices"

	"easycode/internal/codec"
	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

func syncCode(ctx context.Context, dir *os.File, tree manifest) error {
	for _, it := range slices.Backward(tree.items) {
		f, err := localfile.OpenRelative(ctx, dir, it.Path, it.Directory, localfile.Options{RejectWritableRelative: true})
		if err != nil {
			return UnsafeTree
		}
		_, err = ownedObject(f, it.Directory, false)
		mode := os.FileMode(0600)
		if it.Directory {
			mode = 0700
		}
		if err != nil || f.Chmod(mode) != nil || f.Sync() != nil {
			f.Close()
			return Integrity
		}
		f.Close()
	}
	if dir.Chmod(0700) != nil || dir.Sync() != nil {
		return Integrity
	}
	return nil
}

// 待选内容身份由锁、实际运行程序及安装清单共同确定。不可变内容落地与选择关联分别提交。
func (l *spaceLease) publish(ctx context.Context, lock packageLock, interpreter [32]byte) (*cachedPackage, error) {
	src, err := localfile.OpenRelative(ctx, l.dir, "code", true, localfile.Options{RejectWritableRelative: true})
	if err != nil {
		return nil, Integrity
	}
	tree, err := (treeWalk{scope: dependencies}).capture(ctx, src)
	if err != nil || tree.size+int64(len(tree.items))*4096 > l.reserved {
		src.Close()
		return nil, CacheFull
	}
	if tree.digest() != lock.verified {
		src.Close()
		return nil, Integrity
	}
	err = syncCode(ctx, src, tree)
	src.Close()
	if err != nil {
		return nil, err
	}
	data, err := codec.MarshalStable(cacheContent{Lock: lock, Tree: digestHex(tree.digest()), Runtime: digestHex(interpreter)})
	if err != nil || len(data) > 4<<20 {
		return nil, PackageLimit
	}
	id := digestHex(sha256.Sum256(data))
	if unix.Mkdirat(int(l.dir.Fd()), "ready", 0700) != nil {
		return nil, UnsafeTree
	}
	ready, err := privateAt(ctx, l.dir, "ready", true)
	if err != nil {
		return nil, UnsafeTree
	}
	defer ready.Close()
	if unix.Renameat(int(l.dir.Fd()), "code", int(ready.Fd()), "code") != nil ||
		persistAt(ready, "manifest", data) != nil || ready.Sync() != nil || l.dir.Sync() != nil {
		return nil, Integrity
	}
	s := l.store
	lease, err := s.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer lease.Close()
	if !sameName(s.root, l.name, l.dir) || !sameName(l.dir, "ready", ready) || ctx.Err() != nil {
		return nil, SourceChanged
	}
	err = unix.RenameatxNp(int(l.dir.Fd()), "ready", int(s.root.Fd()), "object-"+id, unix.RENAME_EXCL)
	if err != nil && !errors.Is(err, unix.EEXIST) {
		return nil, Integrity
	}
	if s.syncDir(s.root) != nil {
		return nil, CacheUnknown
	}
	return s.load(ctx, id)
}

func (r *downloadReview) download(ctx context.Context, loc Locations, key reviewKey, s *packageStore, expected cacheIndex) (cacheIndex, error) {
	// 预留覆盖 512 MiB 数据、准备工具视图、只读索引及系统映像过渡副本。
	l, err := s.reserve(ctx, 1536<<20)
	if err != nil {
		return expected, err
	}
	defer l.release()
	item, err := r.interpreter.copy(ctx, loc, nil, r.source.entry.runtime, false)
	if err != nil {
		return expected, err
	}
	lock, err := r.prepare(ctx, loc, key, l.path(), packageTransport())
	if err != nil {
		return expected, err
	}
	c, err := l.publish(ctx, lock, item.Hash)
	if err != nil {
		return expected, err
	}
	defer c.folder.Close()
	if err = r.source.recheck(ctx, loc); err != nil {
		return expected, err
	}
	if err = s.commit(ctx, expected, c, false); err != nil {
		return expected, err
	}
	expected.Generation++
	expected.Pending = c.id
	return expected, nil
}
