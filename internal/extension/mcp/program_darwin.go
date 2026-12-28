package mcp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

const applePythonLauncher = "/Library/Developer/CommandLineTools/usr/bin/python3"

// programRef 保留查找链与实际打开对象，不能靠程序名或展示文本找替代者。
type programRef struct {
	requested, path string
	identity        localfile.Identity
	links           []string
	ownedBySystem   bool
}

func (p programRef) same(other programRef) bool {
	return p.path == other.path && p.identity == other.identity && p.ownedBySystem == other.ownedBySystem && slices.Equal(p.links, other.links)
}

// 只有安装工具链允许链接。每次从已核验的父目录读取链接，重走其实际目标的完整保护链。
func openProgram(ctx context.Context, loc Locations, path string, toolchain bool) (programRef, *os.File, error) {
	ref := programRef{requested: path}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !safeLiteral(path) {
		return ref, nil, UnsafeProgram
	}
	for hop := 0; hop <= 16; hop++ {
		if path == "/" || within(loc.Workspace, path) || within("/private/tmp", path) || within("/private/var/folders", path) || within("/tmp", path) || within("/Volumes", path) {
			return ref, nil, UnsafeProgram
		}
		parts := strings.Split(path[1:], "/")
		ref.ownedBySystem = true
		dir, err := localfile.Open(ctx, "/", true, localfile.Options{})
		if err != nil {
			return ref, nil, UnsafeProgram
		}
		parent := "/"
		for i, name := range parts {
			if err := ctx.Err(); err != nil {
				dir.Close()
				return ref, nil, err
			}
			if privateComponent(name) {
				dir.Close()
				return ref, nil, UnsafeProgram
			}
			if toolchain {
				var buf [4096]byte
				n, e := unix.Readlinkat(int(dir.Fd()), name, buf[:])
				if e == nil {
					dir.Close()
					if n <= 0 || n == len(buf) {
						return ref, nil, UnsafeProgram
					}
					target := string(buf[:n])
					if !filepath.IsAbs(target) {
						target = filepath.Join(parent, target)
					}
					ref.links = append(ref.links, filepath.Join(parent, name), target)
					path = filepath.Join(append([]string{target}, parts[i+1:]...)...)
					break
				}
				if e != unix.EINVAL {
					dir.Close()
					return ref, nil, UnsafeProgram
				}
			}
			isDir := i+1 < len(parts)
			child, err := localfile.OpenRelative(ctx, dir, name, isDir, localfile.Options{RejectWritableRelative: true})
			dir.Close()
			if err != nil {
				return ref, nil, UnsafeProgram
			}
			st, err := ownedObject(child, isDir, true)
			if err != nil || st.Mode&0111 == 0 || st.Mode&06000 != 0 {
				child.Close()
				return ref, nil, UnsafeProgram
			}
			ref.ownedBySystem = ref.ownedBySystem && st.Uid == 0
			if !isDir {
				ref.path = path
				ref.identity, err = localfile.FileIdentity(child)
				if err != nil || !toolchain && !ref.ownedBySystem {
					child.Close()
					return ref, nil, UnsafeProgram
				}
				return ref, child, nil
			}
			dir = child
			parent = filepath.Join(parent, name)
		}
	}
	return ref, nil, UnsafeProgram
}

func machExecutable(f *os.File) bool {
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil {
		return false
	}
	switch string(magic[:]) {
	case "\xcf\xfa\xed\xfe", "\xfe\xed\xfa\xcf", "\xca\xfe\xba\xbe", "\xca\xfe\xba\xbf":
		return true
	}
	return false
}

// 工具查找仅检查文件，不执行版本探针，也不从空 PATH 项或工作区取得程序。
func programs(ctx context.Context, loc Locations, search []string, name string) []programRef {
	var found []programRef
	seen := make(map[localfile.Identity]bool)
	check := func(path string) {
		p, f, err := openProgram(ctx, loc, path, true)
		if err != nil {
			return
		}
		defer f.Close()
		if seen[p.identity] {
			return
		}
		if name == "npm" {
			if !strings.HasSuffix(p.path, "/npm/bin/npm-cli.js") {
				return
			}
		} else if !machExecutable(f) {
			return
		}
		seen[p.identity] = true
		found = append(found, p)
	}
	for _, dir := range search {
		if !filepath.IsAbs(dir) || dir != filepath.Clean(dir) || dir == "/usr/bin" || dir == "/bin" {
			continue
		}
		check(filepath.Join(dir, name))
	}
	if name == "python3" || name == "python" {
		// 系统 /usr/bin/python3 是工具安装代理，直接检查开发工具中的解释器。
		launcher, f, err := openProgram(ctx, loc, applePythonLauncher, true)
		if err == nil {
			f.Close()
			if launcher.ownedBySystem {
				check(filepath.Join(filepath.Dir(filepath.Dir(launcher.path)), "Resources/Python.app/Contents/MacOS/Python"))
			}
		}
	}
	return found
}

func (p programRef) copy(ctx context.Context, loc Locations, out *os.Root, dest string, nativeEntry bool) (treeItem, error) {
	current, f, err := openProgram(ctx, loc, p.requested, !nativeEntry)
	if err != nil {
		return treeItem{}, UnsafeProgram
	}
	defer f.Close()
	if !p.same(current) || !machExecutable(f) {
		return treeItem{}, SourceChanged
	}
	st, err := ownedObject(f, false, true)
	if err != nil || st.Size <= 0 || st.Size > 512<<20 {
		return treeItem{}, UnsafeProgram
	}
	digest, err := copyData(ctx, f, out, dest, st.Size, toolFiles, 0500)
	if err != nil {
		return treeItem{}, err
	}
	after, err := ownedObject(f, false, true)
	if err != nil || after.Ctim != st.Ctim || after.Mtim != st.Mtim || after.Size != st.Size {
		return treeItem{}, SourceChanged
	}
	return treeItem{Path: dest, Bytes: st.Size, Hash: digest}, nil
}
