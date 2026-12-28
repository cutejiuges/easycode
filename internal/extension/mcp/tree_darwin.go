package mcp

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"easycode/internal/codec"
	"easycode/internal/extension/localfile"
	"easycode/internal/secret"

	"golang.org/x/sys/unix"
	"golang.org/x/text/unicode/norm"
)

const (
	UnsafeTree    Failure = "unsafe_snapshot"
	TooLarge      Failure = "snapshot_limit"
	UnsafeProgram Failure = "unsafe_executable"
	NoProgram     Failure = "runtime_not_found"
	Unavailable   Failure = "sandbox_unavailable"
)

type contentScope uint8

const (
	documents contentScope = iota
	scripts
	toolFiles
	sealedTools
	dependencies
)

type treeItem struct {
	Path      string
	Directory bool
	Bytes     int64
	Hash      [32]byte
}

type manifest struct {
	root    localfile.Identity
	items   []treeItem
	objects []localfile.Identity
	size    int64
}

func (m manifest) digest() [32]byte {
	b, _ := codec.MarshalStable(m.items)
	return sha256.Sum256(b)
}

func privateComponent(name string) bool {
	name = strings.ToLower(norm.NFC.String(name))
	switch name {
	case ".git", ".hg", ".svn", ".ssh", ".gnupg", ".aws", ".config", ".netrc", ".npmrc", ".pypirc", ".npm", ".cache", ".docker", ".kube", ".easycode", ".claude", ".codex", "keychains", "credentials", "credentials.json", "secrets", "secrets.json", "id_rsa", "id_ed25519", "id_ecdsa", "session.jsonl":
		return true
	}
	return name == ".env" || strings.HasPrefix(name, ".env.") || strings.HasSuffix(name, ".key") || strings.HasSuffix(name, ".pem") || strings.HasSuffix(name, ".p12")
}

func safeSegment(name string, scope contentScope) bool {
	if !utf8.ValidString(name) || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") ||
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
		return false
	}
	if scope == toolFiles || scope == sealedTools {
		return true
	}
	if privateComponent(name) {
		return false
	}
	switch strings.ToLower(name) {
	case ".venv", "pyvenv.cfg", "usercustomize.py", "sitecustomize.py", ".pythonrc", "__pycache__":
		return false
	}
	return !strings.HasSuffix(strings.ToLower(name), ".pth")
}

func safeSubtree(path string, scope contentScope) bool {
	for _, part := range strings.Split(path, "/") {
		if !safeSegment(part, scope) {
			return false
		}
	}
	return true
}

func ownedObject(f *os.File, dir bool, system bool) (unix.Stat_t, error) {
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil || st.Mode&0022 != 0 ||
		(int(st.Uid) != os.Geteuid() && !(system && st.Uid == 0)) {
		return st, UnsafeTree
	}
	if dir {
		if st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return st, UnsafeTree
		}
	} else if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return st, UnsafeTree
	}
	return st, nil
}

// 必须从已打开目录获得每个子对象。枚举结果不能替代打开后的类型、设备和属主校验。
type treeWalk struct {
	scope    contentScope
	output   *os.Root
	config   os.FileInfo
	limit    int64
	count    int
	manifest manifest
}

func (w treeWalk) capture(ctx context.Context, source *os.File) (manifest, error) {
	w.limit, w.count = 64<<20, 4096
	if w.scope == toolFiles || w.scope == sealedTools || w.scope == dependencies {
		w.limit = 512 << 20
		w.count = 32768
	}
	id, err := localfile.FileIdentity(source)
	if err != nil {
		return manifest{}, UnsafeTree
	}
	w.manifest.root = id
	if err = w.visit(ctx, source, "", true, 0); err != nil {
		return manifest{}, err
	}
	return w.manifest, nil
}

func (w *treeWalk) visit(ctx context.Context, f *os.File, rel string, dir bool, dev int32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	before, err := ownedObject(f, dir, w.scope == toolFiles)
	if err != nil || rel != "" && before.Dev != dev {
		return UnsafeTree
	}
	if rel != "" {
		if len(w.manifest.items) >= w.count {
			return TooLarge
		}
		item := treeItem{Path: rel, Directory: dir}
		if dir {
			if w.output != nil && w.output.Mkdir(rel, 0700) != nil {
				return UnsafeTree
			}
		} else {
			// 配置即使改名移入资料或脚本目录，也不得跟随本次采集交给服务。
			if w.config != nil {
				info, err := f.Stat()
				if err != nil || os.SameFile(w.config, info) {
					return UnsafeTree
				}
			}
			item.Bytes = before.Size
			if item.Bytes < 0 || item.Bytes > w.limit-w.manifest.size {
				return TooLarge
			}
			hash, err := copyData(ctx, f, w.output, rel, item.Bytes, w.scope, 0400)
			if err != nil {
				return err
			}
			item.Hash = hash
			w.manifest.size += item.Bytes
		}
		identity, err := localfile.FileIdentity(f)
		if err != nil {
			return UnsafeTree
		}
		w.manifest.objects = append(w.manifest.objects, identity)
		w.manifest.items = append(w.manifest.items, item)
	}
	if dir {
		if err := w.children(ctx, f, rel, before.Dev); err != nil {
			return err
		}
	}
	after, err := ownedObject(f, dir, w.scope == toolFiles)
	if err != nil || before.Ctim != after.Ctim || before.Mtim != after.Mtim || before.Size != after.Size {
		return SourceChanged
	}
	return nil
}

func (w *treeWalk) children(ctx context.Context, f *os.File, rel string, dev int32) error {
	names, err := f.Readdirnames(w.count - len(w.manifest.items) + 1)
	if err != nil && err != io.EOF {
		return UnsafeTree
	}
	if len(names) > w.count-len(w.manifest.items) {
		return TooLarge
	}
	slices.Sort(names)
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		key := strings.ToLower(norm.NFC.String(name))
		if seen[key] || !safeSegment(name, w.scope) {
			return UnsafeTree
		}
		seen[key] = true
		if w.scope == sealedTools && name == ".bin" {
			return UnsafeTree
		}
		if w.scope == toolFiles && name == ".bin" {
			continue
		}
		entry := localfile.InspectEntry(f, name)
		if entry.Unsafe {
			return UnsafeTree
		}
		child, err := localfile.OpenRelative(ctx, f, name, entry.Directory, localfile.Options{RejectWritableRelative: true})
		if err != nil {
			return UnsafeTree
		}
		err = w.visit(ctx, child, filepath.Join(rel, name), entry.Directory, dev)
		child.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// 不复制扩展属性、权限及资源叉。每次读取受打开时的实际大小限制，文件增长也拒绝。
func copyData(ctx context.Context, in *os.File, root *os.Root, rel string, size int64, scope contentScope, mode os.FileMode) ([32]byte, error) {
	var digest [32]byte
	var file *os.File
	var err error
	if root != nil {
		file, err = root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return digest, UnsafeTree
		}
		defer file.Close()
	}
	h := sha256.New()
	var n int64
	var tail []byte
	buf := make([]byte, min(64<<10, size+1))
	for {
		if err = ctx.Err(); err != nil {
			return digest, err
		}
		read, err := in.Read(buf)
		n += int64(read)
		if n > size {
			return digest, SourceChanged
		}
		if read > 0 {
			chunk := buf[:read]
			if scope == scripts || scope == documents {
				part := append(tail, chunk...)
				if secret.ContainsCredential(string(part)) {
					return digest, UnsafeTree
				}
				tail = append(tail[:0], part[max(0, len(part)-128):]...)
			}
			h.Write(chunk)
			if file != nil {
				if _, err := file.Write(chunk); err != nil {
					return digest, UnsafeTree
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return digest, UnsafeTree
		}
	}
	if n != size {
		return digest, SourceChanged
	}
	h.Sum(digest[:0])
	return digest, nil
}

// 回收已取得所有权的临时树。始终相对原目录操作，既不跟随链接，也不跨挂载点。
func removePrivateTree(parent *os.File, name string, dir *os.File) error {
	var root, st unix.Stat_t
	if unix.Fstat(int(parent.Fd()), &root) != nil || unix.Fstat(int(dir.Fd()), &st) != nil || root.Dev != st.Dev || int(st.Uid) != os.Geteuid() || !sameName(parent, name, dir) {
		return UnsafeTree
	}
	for {
		names, err := dir.Readdirnames(128)
		if err == io.EOF {
			break
		}
		if err != nil {
			return UnsafeTree
		}
		for _, child := range names {
			// unlinkat 不会解引用非目录项。目录必须先取得拒绝跟随链接的独立句柄。
			err = unix.Unlinkat(int(dir.Fd()), child, 0)
			if err == nil {
				continue
			}
			sub, e := localfile.OpenRelative(context.Background(), dir, child, true, localfile.Options{})
			if e != nil {
				return UnsafeTree
			}
			e = removePrivateTree(dir, child, sub)
			sub.Close()
			if e != nil {
				return e
			}
		}
	}
	if !sameName(parent, name, dir) || unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR) != nil {
		return UnsafeTree
	}
	return nil
}
