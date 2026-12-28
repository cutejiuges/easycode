package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"golang.org/x/text/unicode/norm"
	"io"
	"strings"
)

type expansion struct {
	count int
	size  int64
}

type archiveFiles struct {
	names  map[string]string
	hashes map[string][32]byte
}

// 安装前逐项读取，按实际展开尺寸计费。文件名比较同时覆盖目标文件系统的大小写和规范化。
func (e *expansion) add(ctx context.Context, a *archiveFiles, name string, dir bool, src io.Reader, keep bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name = strings.TrimSuffix(name, "/")
	if !safeSubtree(name, dependencies) || len(name) > 1024 || strings.Count(name, "/") > 64 {
		return nil, UnsafeTree
	}
	if a.names == nil {
		a.names = make(map[string]string)
		a.hashes = make(map[string][32]byte)
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		key := strings.ToLower(norm.NFC.String(prefix))
		isFile := i == len(parts)-1 && !dir
		if old, ok := a.names[key]; ok && (old != prefix || isFile) {
			return nil, UnsafeTree
		}
		if _, ok := a.hashes[prefix]; ok {
			return nil, UnsafeTree
		}
		if _, ok := a.names[key]; !ok {
			e.count++
		}
		if e.count > 32768 {
			return nil, PackageLimit
		}
		a.names[key] = prefix
	}
	if dir {
		return nil, nil
	}
	h := sha256.New()
	var b bytes.Buffer
	var w io.Writer = h
	limit := int64(512<<20) - e.size
	if keep {
		w = io.MultiWriter(h, &b)
		limit = min(limit, 4<<20)
	}
	n, err := io.Copy(w, io.LimitReader(src, limit+1))
	e.size += n
	if n > limit {
		return nil, PackageLimit
	}
	if err != nil {
		return nil, Integrity
	}
	a.hashes[name] = [32]byte(h.Sum(nil))
	return b.Bytes(), nil
}

func compareFiles(items []treeItem, want map[string][32]byte) error {
	count := 0
	for _, it := range items {
		if it.Directory {
			continue
		}
		expected, ok := want[it.Path]
		if !ok || expected != it.Hash {
			return Integrity
		}
		count++
	}
	if count != len(want) {
		return Integrity
	}
	return nil
}
