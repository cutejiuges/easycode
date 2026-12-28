package mcp

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"easycode/internal/executor/stdio"
	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

// 采集与复核使用同一组输入。根身份与各级实际对象身份只在本次操作内比较。
type snapshotInput struct {
	base, relative, target string
	scope                  contentScope
	single                 bool
	config                 os.FileInfo
}

func (in snapshotInput) open(ctx context.Context) (*os.File, error) {
	if !safeSubtree(in.relative, in.scope) {
		return nil, UnsafeTree
	}
	base, err := localfile.Open(ctx, in.base, true, localfile.Options{})
	if err != nil {
		return nil, UnsafeTree
	}
	var anchor unix.Stat_t
	if unix.Fstat(int(base.Fd()), &anchor) != nil {
		base.Close()
		return nil, UnsafeTree
	}
	parts := strings.Split(in.relative, "/")
	for i, part := range parts {
		dir := !in.single || i < len(parts)-1
		child, err := localfile.OpenRelative(ctx, base, part, dir, localfile.Options{RejectWritableRelative: true})
		base.Close()
		if err != nil {
			return nil, UnsafeTree
		}
		st, err := ownedObject(child, dir, in.scope == toolFiles)
		if err != nil || st.Dev != anchor.Dev {
			child.Close()
			return nil, UnsafeTree
		}
		base = child
	}
	return base, nil
}

func (in snapshotInput) capture(ctx context.Context, stage *os.Root) (manifest, error) {
	source, err := in.open(ctx)
	if err != nil {
		return manifest{}, err
	}
	defer source.Close()
	var out *os.Root
	if stage != nil {
		out, err = makeSubdir(stage, in.target)
		if err != nil {
			return manifest{}, err
		}
		defer out.Close()
	}
	w := treeWalk{scope: in.scope, output: out, config: in.config}
	if !in.single {
		return w.capture(ctx, source)
	}
	w.count, w.limit = 1, 64<<20
	st, err := ownedObject(source, false, false)
	if err != nil {
		return manifest{}, err
	}
	if err = w.visit(ctx, source, filepath.Base(in.relative), false, st.Dev); err != nil {
		return manifest{}, err
	}
	w.manifest.root = w.manifest.objects[0]
	return w.manifest, nil
}

func makeSubdir(root *os.Root, rel string) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, UnsafeTree
	}
	for _, name := range strings.Split(rel, "/") {
		if !safeSegment(name, toolFiles) {
			current.Close()
			return nil, UnsafeTree
		}
		if err := current.Mkdir(name, 0700); err != nil && !os.IsExist(err) {
			current.Close()
			return nil, UnsafeTree
		}
		info, err := current.Lstat(name)
		if err != nil || !info.IsDir() {
			current.Close()
			return nil, UnsafeTree
		}
		next, err := current.OpenRoot(name)
		current.Close()
		if err != nil {
			return nil, UnsafeTree
		}
		current = next
	}
	return current, nil
}

type capturedInput struct {
	snapshotInput
	manifest
}

func (c capturedInput) check(ctx context.Context, beforeStart bool) error {
	if c.scope == documents && !beforeStart {
		f, err := c.open(ctx)
		if err != nil {
			return SourceChanged
		}
		defer f.Close()
		id, err := localfile.FileIdentity(f)
		if err != nil || id != c.root {
			return SourceChanged
		}
		return nil
	}
	current, err := c.capture(ctx, nil)
	if err != nil || current.root != c.root || !slices.Equal(current.items, c.items) || !slices.Equal(current.objects, c.objects) {
		return SourceChanged
	}
	return nil
}

type frozenProgram struct {
	programRef
	treeItem
	nativeEntry bool
}

type localView struct {
	image    *stdio.Image
	inputs   []capturedInput
	programs []frozenProgram
}

func (v *localView) verify(ctx context.Context) error {
	if v.image.Check(ctx) != nil {
		return Unavailable
	}
	for _, c := range v.inputs {
		f, err := localfile.Open(ctx, filepath.Join(v.image.Path(), c.target), true, localfile.Options{})
		if err != nil {
			return UnsafeTree
		}
		scope := c.scope
		if scope == toolFiles {
			scope = sealedTools
		}
		got, err := (treeWalk{scope: scope}).capture(ctx, f)
		f.Close()
		if err != nil || !slices.Equal(c.items, got.items) {
			return SourceChanged
		}
	}
	for _, p := range v.programs {
		path := p.path
		if !p.ownedBySystem {
			path = filepath.Join(v.image.Path(), p.Path)
			f, err := localfile.Open(ctx, path, false, localfile.Options{})
			if err != nil {
				return UnsafeProgram
			}
			st, err := ownedObject(f, false, false)
			if err != nil || st.Mode&0111 == 0 || st.Size != p.Bytes {
				f.Close()
				return UnsafeProgram
			}
			h, err := copyData(ctx, f, nil, p.Path, p.Bytes, toolFiles, 0500)
			f.Close()
			if err != nil || h != p.Hash {
				return SourceChanged
			}
		}
		if stdio.VerifySignature(ctx, path) != nil {
			return UnsafeProgram
		}
	}
	return nil
}

func (v *localView) check(ctx context.Context, loc Locations, beforeStart bool) error {
	if v.image != nil && v.image.Check(ctx) != nil {
		return SourceChanged
	}
	for _, c := range v.inputs {
		if c.scope == dependencies && !beforeStart {
			continue
		}
		if err := c.check(ctx, beforeStart); err != nil {
			return err
		}
	}
	for _, p := range v.programs {
		it, err := p.copy(ctx, loc, nil, p.Path, p.nativeEntry)
		if err != nil || it != p.treeItem {
			return SourceChanged
		}
	}
	return nil
}

type programInput struct {
	program     programRef
	target      string
	nativeEntry bool
}

type snapshotPlan struct {
	inputs   []snapshotInput
	programs []programInput
}

func (p snapshotPlan) populate(ctx context.Context, loc Locations, stage *os.Root) (localView, error) {
	var v localView
	view, err := makeSubdir(stage, "view")
	if err != nil {
		return v, err
	}
	view.Close()
	for _, in := range p.inputs {
		tree, err := in.capture(ctx, stage)
		if err != nil {
			return v, err
		}
		v.inputs = append(v.inputs, capturedInput{in, tree})
	}
	for _, in := range p.programs {
		out := stage
		if in.program.ownedBySystem {
			out = nil
		}
		item, err := in.program.copy(ctx, loc, out, in.target, in.nativeEntry)
		if err != nil {
			return v, err
		}
		v.programs = append(v.programs, frozenProgram{in.program, item, in.nativeEntry})
	}
	return v, nil
}

// 只有调用者接纳采集授权后才建立视图。任何未交付的卷仍归这里清理。
func (p snapshotPlan) mount(ctx context.Context, loc Locations, private string) (*localView, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	parent, err := localfile.Open(ctx, private, true, localfile.Options{})
	if err != nil {
		return nil, UnsafeTree
	}
	defer parent.Close()
	name := "snapshot-" + rand.Text()
	if unix.Mkdirat(int(parent.Fd()), name, 0700) != nil {
		return nil, UnsafeTree
	}
	tmp := filepath.Join(private, name)
	folder, err := privateAt(context.WithoutCancel(ctx), parent, name, true)
	if err != nil {
		return nil, UnsafeTree
	}
	defer folder.Close()
	released := false
	defer func() {
		if released {
			return
		}
		var marker unix.Stat_t
		if unix.Fstatat(int(folder.Fd()), "attaching", &marker, unix.AT_SYMLINK_NOFOLLOW) != unix.ENOENT {
			// 设备归属尚不明确时保留配额和采集目录。
			persistAt(parent, "unresolved", nil)
			return
		}
		removePrivateTree(parent, name, folder)
	}()
	dir := filepath.Join(tmp, "content")
	if os.Mkdir(dir, 0700) != nil {
		return nil, UnsafeTree
	}
	stage, err := os.OpenRoot(dir)
	if err != nil {
		return nil, UnsafeTree
	}
	v, err := p.populate(ctx, loc, stage)
	stage.Close()
	if err != nil {
		return nil, err
	}
	v.image, err = stdio.Attach(ctx, tmp)
	if err != nil {
		return nil, Unavailable
	}
	if err = v.verify(ctx); err != nil {
		if v.image.Close() != nil {
			writePrivate(filepath.Join(private, "unresolved"), nil)
		}
		return nil, err
	}
	released = removePrivateTree(parent, name, folder) == nil
	if !released || ctx.Err() != nil {
		if v.image.Close() != nil {
			writePrivate(filepath.Join(private, "unresolved"), nil)
		}
		return nil, UnsafeTree
	}
	return &v, nil
}

func serviceInputs(loc Locations, d Declaration) ([]snapshotInput, error) {
	var inputs []snapshotInput
	if d.spec.ReadRoot != nil {
		root := *d.spec.ReadRoot
		if !safeSubtree(root, documents) {
			return nil, UnsafeTree
		}
		inputs = append(inputs, snapshotInput{base: loc.Workspace, relative: root, target: "view/" + root, scope: documents})
	}
	if d.entry.kind == nodeScript || d.entry.kind == pythonScript {
		root := d.entry.codeRoot
		single := root == ""
		if single {
			root = d.entry.entry
		}
		rel, err := filepath.Rel(loc.Home, root)
		if err != nil || !safeSubtree(rel, scripts) || !filepath.IsLocal(rel) || within(loc.Workspace, root) || within(root, loc.Workspace) {
			return nil, UnsafeTree
		}
		inputs = append(inputs, snapshotInput{base: loc.Home, relative: rel, target: "code", scope: scripts, single: single})
	}
	for i, in := range inputs {
		root := localfile.SystemPath(filepath.Join(in.base, in.relative))
		for _, path := range []string{loc.SessionRoot, loc.CatalogPath, loc.ConfigPath, filepath.Join(loc.Home, "Library", "Caches")} {
			if path == "" {
				continue
			}
			path = localfile.SystemPath(path)
			if within(root, path) || within(path, root) {
				return nil, UnsafeTree
			}
		}
		inputs[i].config = loc.ConfigFile
	}
	return inputs, nil
}
