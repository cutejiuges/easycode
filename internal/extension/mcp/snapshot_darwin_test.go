package mcp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"easycode/internal/executor/stdio"
)

func TestSnapshotReview(t *testing.T) {
	ctx := t.Context()
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	doc := filepath.Join(loc.Workspace, "docs/target")
	script := filepath.Join(loc.Home, "tools/notes.cjs")
	module := filepath.Join(loc.Home, "tools/module.cjs")
	for _, file := range []string{script, module, doc} {
		if os.MkdirAll(filepath.Dir(file), 0700) != nil || os.WriteFile(file, []byte("reviewed"), 0600) != nil {
			t.Fatal("source")
		}
	}
	read, code := "docs", "~/tools"
	spec := declarationSpec{Command: "node", Args: []string{"~/tools/notes.cjs"}, ReadRoot: &read, ScriptRoot: &code}
	form, ok := classify(loc, User, spec)
	if !ok {
		t.Fatal("declaration")
	}
	inputs, err := serviceInputs(loc, Declaration{spec: spec, entry: form})
	if err != nil {
		t.Fatal(err)
	}
	plan := snapshotPlan{inputs: inputs}
	dst, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	v, err := plan.populate(ctx, loc, dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.inputs) != 2 || v.inputs[0].check(ctx, true) != nil || v.inputs[1].check(ctx, true) != nil {
		t.Fatal("unstable candidate")
	}
	if os.WriteFile(doc, []byte("new"), 0600) != nil || v.inputs[0].check(ctx, true) != SourceChanged || v.inputs[0].check(ctx, false) != nil {
		t.Fatal("live data instead of snapshot")
	}
	loc.ConfigFile, err = os.Stat(doc)
	if err != nil || os.Rename(doc, doc+".old") != nil {
		t.Fatal("replace config", err)
	}
	guarded, err := serviceInputs(loc, Declaration{spec: spec, entry: form})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := guarded[0].capture(ctx, nil); err != UnsafeTree {
		t.Fatal("renamed config admitted")
	}
	if os.Remove(doc+".old") != nil {
		t.Fatal("remove config")
	}
	for _, body := range []string{`{"api_key" : "fixture"}`, "EXAMPLE_API_KEY=fixture"} {
		if err := os.WriteFile(doc, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := inputs[0].capture(ctx, nil); err != UnsafeTree {
			t.Fatal("private configuration in document snapshot")
		}
	}
	if os.Rename(module, module+".old") != nil || os.WriteFile(module, []byte("reviewed"), 0600) != nil || os.Remove(module+".old") != nil || v.inputs[1].check(ctx, false) != SourceChanged {
		t.Fatal("same-name module replacement")
	}
	hook := filepath.Join(loc.Home, "tools/startup.pth")
	if os.WriteFile(hook, []byte("import unreviewed"), 0600) != nil {
		t.Fatal("hook")
	}
	if _, err := inputs[1].capture(ctx, nil); err != UnsafeTree {
		t.Fatal("startup hook accepted")
	}
	if os.Remove(hook) != nil {
		t.Fatal("hook removal")
	}
	if err := os.Symlink(doc, filepath.Join(loc.Home, "tools/other")); err != nil {
		t.Fatal(err)
	}
	if _, err := inputs[1].capture(ctx, nil); !errors.Is(err, UnsafeTree) {
		t.Fatal("script tree followed a link")
	}
	if os.Remove(doc) != nil || os.Link(script, doc) != nil {
		t.Fatal("hard link")
	}
	if _, err := inputs[0].capture(ctx, nil); !errors.Is(err, UnsafeTree) {
		t.Fatal("document alias")
	}
}

func TestInstalledProgramView(t *testing.T) {
	if os.Getenv("EASYCODE_TEST_MCP_IMAGE") != "1" {
		t.Skip("requires local toolchains and native image acceptance")
	}
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	ctx := t.Context()
	var p snapshotPlan
	if os.Mkdir(filepath.Join(loc.Workspace, "docs"), 0700) != nil || os.WriteFile(filepath.Join(loc.Workspace, "docs/target"), []byte("reviewed"), 0600) != nil {
		t.Fatal("review setup")
	}
	script := []byte(`const fs=require('node:fs'); if (fs.readFileSync('docs/target','utf8')!=='reviewed')process.exit(8);for(const name of process.argv.slice(2)){try {fs.readFileSync(name);process.exit(9)} catch(e){if(e.code!=='EPERM')process.exit(10)}}console.log('bound')`)
	if os.WriteFile(filepath.Join(loc.Home, "test.cjs"), script, 0600) != nil {
		t.Fatal("script")
	}
	p.inputs = []snapshotInput{{base: loc.Home, relative: "test.cjs", scope: scripts, target: "code", single: true}, {base: loc.Workspace, relative: "docs", scope: documents, target: "view/docs"}}
	for _, name := range []string{"node", "uv", "npm", "python3"} {
		found := programs(ctx, loc, filepath.SplitList(os.Getenv("PATH")), name)
		if len(found) == 0 {
			t.Fatalf("missing program %s", name)
		}
		if name == "npm" {
			p.inputs = append(p.inputs, snapshotInput{base: filepath.Dir(filepath.Dir(filepath.Dir(found[0].path))), relative: "npm", target: "npm", scope: toolFiles})
			continue
		}
		p.programs = append(p.programs, programInput{program: found[0], target: name})
	}
	v, err := p.mount(ctx, loc, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer v.image.Close()
	if err = v.check(ctx, loc, true); err != nil {
		t.Fatal(err)
	}
	root := v.image.Path()
	program := stdio.Program{Path: filepath.Join(root, "node"), Directory: filepath.Join(root, "view"), Trees: []string{filepath.Join(root, "code")}, Documents: filepath.Join(root, "view/docs"), Args: []string{filepath.Join(root, "code/test.cjs"), filepath.Join(loc.Workspace, "docs/target"), filepath.Join(loc.Home, "test.cjs"), filepath.Join(root, "npm/package.json")}}
	proc, err := stdio.Start(ctx, program)
	if err != nil {
		t.Fatal(err)
	}
	defer proc.Stop()
	defer proc.Output().Close()
	out, err := io.ReadAll(io.LimitReader(proc.Output(), 32))
	if err != nil || string(out) != "bound\n" || proc.Wait(ctx) != nil {
		t.Fatal("unexpected running view", err)
	}
	if err = v.image.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalReplacement(t *testing.T) {
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	dir := loc.Home + "/.config/easycode"
	raw := []byte(`{"mcpServers":{"example":{"command":"node","args":["~/file.js"]}}}`)
	file := loc.Home + "/file.js"
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(dir+"/mcp.json", raw, 0600) != nil || os.WriteFile(file, []byte("before"), 0600) != nil {
		t.Fatal("setup")
	}
	ctx := t.Context()
	inv, err := Load(ctx, loc)
	if err != nil || len(inv.Servers) != 1 {
		t.Fatal(err)
	}
	d := inv.Servers[0]
	in, err := serviceInputs(loc, d)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := in[0].capture(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	key := reviewKey{activation: "first", request: "review", generation: 1}
	candidate := func() *launchCandidate {
		return &launchCandidate{key: key, source: d, loc: loc, view: &localView{inputs: []capturedInput{{in[0], tree}}}}
	}
	c := candidate()
	canceled, stop := context.WithCancel(ctx)
	stop()
	if proc, err := c.start(canceled, key); proc != nil || err != context.Canceled {
		t.Fatal("canceled approval", err)
	}
	if _, err = c.start(ctx, key); err != Expired {
		t.Fatal("replayed approval")
	}
	c = candidate()
	if os.WriteFile(file, []byte("changed"), 0600) != nil {
		t.Fatal("replace")
	}
	if proc, err := c.start(ctx, key); err != SourceChanged || proc != nil {
		t.Fatal("changed script", err)
	}
	if os.Mkdir(loc.Workspace+"/.easycode", 0700) != nil || os.WriteFile(loc.Workspace+"/.easycode/mcp.json", raw, 0600) != nil || d.recheck(ctx, loc) != SourceChanged {
		t.Fatal("new conflict")
	}
}
