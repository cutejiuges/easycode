package mcp

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"easycode/internal/executor/stdio"
)

const Expired Failure = "launch_expired"

type launchCandidate struct {
	key      reviewKey
	source   Declaration
	loc      Locations
	store    *packageStore
	state    cacheIndex
	content  *cachedPackage
	space    *spaceLease
	view     *localView
	program  stdio.Program
	consumed atomic.Bool
}

func (c *launchCandidate) close() error {
	if c.view != nil && c.view.image != nil && c.view.image.Close() != nil {
		return Unavailable
	}
	if c.content != nil {
		c.content.folder.Close()
	}
	if c.space != nil {
		return c.space.release()
	}
	return nil
}

func (c *launchCandidate) collect(ctx context.Context, ref programRef, object string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	d := c.source
	if err = d.recheck(ctx, c.loc); err != nil {
		return err
	}
	inputs, err := serviceInputs(c.loc, d)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			c.close()
		}
	}()
	if d.entry.kind == wheelPackage || d.entry.kind == npmPackage {
		if object == "" || object != c.state.Pending && object != c.state.Selected {
			return Integrity
		}
		c.content, err = c.store.load(ctx, object)
		if err != nil {
			return err
		}
		inputs = append(inputs, snapshotInput{base: c.store.path, relative: "object-" + object + "/code", target: "code", scope: dependencies})
	}
	nativeEntry := d.entry.kind == native
	if nativeEntry && len(inputs) == 0 {
		item, e := ref.copy(ctx, c.loc, nil, "program", true)
		if e != nil || !ref.ownedBySystem || stdio.VerifySignature(ctx, ref.path) != nil || !stdio.Protected(ctx, "/private/var/empty", true) {
			return UnsafeProgram
		}
		c.view = &localView{programs: []frozenProgram{{programRef: ref, treeItem: item, nativeEntry: true}}}
	} else {
		plan := snapshotPlan{inputs: inputs, programs: []programInput{{program: ref, target: "program", nativeEntry: nativeEntry}}}
		// 暂存和只读卷在挂载交接时同时占用空间，另计映像与文件系统开销。
		bytes := int64(64 << 20)
		for _, in := range inputs {
			m, e := in.capture(ctx, nil)
			if e != nil {
				return e
			}
			bytes += 2 * (m.size + int64(len(m.items))*4096)
		}
		if !ref.ownedBySystem {
			item, e := ref.copy(ctx, c.loc, nil, "program", nativeEntry)
			if e != nil {
				return e
			}
			bytes += 2 * item.Bytes
		}
		c.space, err = c.store.reserve(ctx, bytes)
		if err != nil {
			return err
		}
		c.view, err = plan.mount(ctx, c.loc, c.space.path())
		if err != nil {
			return err
		}
		if c.content != nil {
			tree := c.view.inputs[len(inputs)-1].manifest
			if digestHex(tree.digest()) != c.content.Tree || digestHex(c.view.programs[0].Hash) != c.content.Runtime {
				return Integrity
			}
		}
	}
	c.program, err = c.command(ctx)
	if err != nil {
		return err
	}
	return c.check(ctx, true)
}

const pythonScriptAdapter = `import runpy,sys
root,script=sys.argv[1:3]
sys.path.insert(0,root)
sys.argv=sys.argv[2:]
runpy.run_path(script,run_name="__main__")`

const pythonPackageAdapter = `import importlib,sys
root,entry=sys.argv[1:3]
sys.path.insert(0,root)
sys.argv=sys.argv[3:]
module,attr=entry.split(":")
fn=importlib.import_module(module)
for part in attr.split("."):
    fn=getattr(fn,part)
sys.exit(fn())`

func (c *launchCandidate) command(ctx context.Context) (stdio.Program, error) {
	form := c.source.entry
	cmd := stdio.Program{Path: c.view.executable(0), Directory: "/private/var/empty"}
	if c.view.image != nil {
		cmd.Directory = c.view.image.Path() + "/view"
	}
	if c.source.spec.ReadRoot != nil {
		cmd.Documents = filepath.Join(cmd.Directory, *c.source.spec.ReadRoot)
	}
	if form.kind == native {
		cmd.Args = form.args
		return cmd, nil
	}
	root := c.view.image.Path() + "/code"
	cmd.Trees = []string{root}
	entry := filepath.Base(form.entry)
	if form.codeRoot != "" {
		entry = strings.TrimPrefix(form.entry, form.codeRoot+"/")
	}
	if c.content != nil {
		entry = c.content.Lock.Entry
	}
	switch form.kind {
	case nodeScript, npmPackage:
		if !safeSubtree(entry, dependencies) {
			return cmd, Integrity
		}
		cmd.Args = []string{"--no-global-search-paths", "--", root + "/" + entry}
	case pythonScript, wheelPackage:
		py, e := resolvePython(ctx, c.view.programs[0].programRef)
		if e != nil {
			return cmd, e
		}
		py.authorize(&cmd)
		cmd.Args = []string{"-I", "-S", "-B", "-c"}
		if form.kind == pythonScript {
			cmd.Args = append(cmd.Args, pythonScriptAdapter, root, root+"/"+entry)
		} else {
			cmd.Args = append(cmd.Args, pythonPackageAdapter, root, entry, form.entry)
		}
	default:
		return cmd, UnsupportedLaunch
	}
	cmd.Args = append(cmd.Args, form.args...)
	return cmd, nil
}

func (c *launchCandidate) check(ctx context.Context, before bool) error {
	if err := c.source.recheck(ctx, c.loc); err != nil {
		return err
	}
	if c.content != nil && !sameName(c.store.root, "object-"+c.content.id, c.content.folder) {
		return SourceChanged
	}
	if c.space != nil && !sameName(c.store.root, c.space.name, c.space.dir) {
		return SourceChanged
	}
	if c.view == nil {
		return Expired
	}
	return c.view.check(ctx, c.loc, before)
}

func (c *launchCandidate) start(ctx context.Context, key reviewKey) (*stdio.Process, error) {
	if key != c.key || key.activation == "" || key.request == "" || !c.consumed.CompareAndSwap(false, true) {
		return nil, Expired
	}
	if err := c.check(ctx, true); err != nil {
		return nil, err
	}
	proc, err := stdio.Start(ctx, c.program)
	if err != nil {
		return nil, Unavailable
	}
	return proc, nil
}

func (c *launchCandidate) selectConnected(ctx context.Context) error {
	if err := c.check(ctx, false); err != nil {
		return err
	}
	if c.content == nil || c.content.id != c.state.Pending {
		return nil
	}
	return c.store.commit(ctx, c.state, c.content, true)
}

func nativeProgram(ctx context.Context, loc Locations, path string) (programRef, error) {
	ref, f, e := openProgram(ctx, loc, path, false)
	if e != nil {
		return ref, e
	}
	defer f.Close()
	if !machExecutable(f) {
		return ref, UnsafeProgram
	}
	return ref, nil
}
