package mcp

import (
	"context"
	"crypto/sha256"
	"os"
	"testing"

	"easycode/internal/protocol"
)

func TestPackageSelection(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	loc := Locations{Home: base, Workspace: t.TempDir()}
	d := Declaration{ID: ServerID{User, "fixture"}, entry: launchForm{kind: npmPackage, distribution: "package"}}
	o := Owner{loc: loc, cache: base}
	var view protocol.MCPServer
	o.describePackage(ctx, d, &view)
	if _, err := os.Stat(base + "/easycode"); view.Problem != "" || !os.IsNotExist(err) {
		t.Fatal("cold cache inspection", view.Problem, err)
	}
	store := func() *packageStore {
		s, err := openStore(ctx, base, loc, d, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.root.Close() })
		return s
	}
	a, b := store(), store()
	space, err := a.reserve(ctx, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	path := space.path()
	if os.Rename(path, path+".held") != nil || os.Mkdir(path, 0700) != nil || os.WriteFile(path+"/keep", []byte("other"), 0600) != nil {
		t.Fatal("replace stage")
	}
	if space.release() != UnsafeTree {
		t.Fatal("retired replacement")
	}
	if data, e := os.ReadFile(path + "/keep"); e != nil || string(data) != "other" {
		t.Fatal("removed unrelated stage")
	}
	if os.Rename(path, base+"/other") != nil || os.Rename(path+".held", path) != nil {
		t.Fatal("restore stage")
	}
	publish := func(version string) *cachedPackage {
		l, err := a.reserve(ctx, 2<<20)
		if err != nil {
			t.Fatal(err)
		}
		defer l.release()
		if _, err = b.reserve(ctx, cacheQuota); err != CacheFull {
			t.Fatal("reserved twice", err)
		}
		if os.Mkdir(l.path()+"/code", 0700) != nil || writePrivate(l.path()+"/code/index.js", []byte(version)) != nil {
			t.Fatal("package setup")
		}
		tree, e := (snapshotInput{base: l.path(), relative: "code", scope: dependencies}).capture(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		pkg, err := l.publish(ctx, packageLock{verified: tree.digest(), Entry: "index.js", Packages: []distribution{{Name: "package", Version: version, Digest: "verified", Location: "node_modules/package", Requires: []string{}}}}, sha256.Sum256([]byte("runtime")))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pkg.folder.Close() })
		return pkg
	}
	old := publish("1.0.0")
	if err := a.commit(ctx, cacheIndex{}, old, false); err != nil {
		t.Fatal(err)
	}
	pending, err := b.index(ctx)
	if err != nil || pending.Pending != old.id || pending.Selected != "" {
		t.Fatal("unapproved selection", err)
	}
	if err = a.commit(ctx, pending, old, true); err != nil {
		t.Fatal(err)
	}
	current, err := b.index(ctx)
	if err != nil || current.Selected != old.id || current.Pending != "" {
		t.Fatal("selection", err)
	}
	next := publish("2.0.0")
	if err = b.commit(ctx, pending, next, false); err != SourceChanged {
		t.Fatal("overwrote winner", err)
	}
	if err = a.commit(ctx, current, next, false); err != nil {
		t.Fatal(err)
	}
	update, err := b.index(ctx)
	if err != nil || update.Selected != old.id || update.Pending != next.id {
		t.Fatal("lost selection", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err = a.commit(canceled, update, next, true); err == nil {
		t.Fatal("late switch")
	}
	if current, err = a.index(ctx); err != nil || current != update {
		t.Fatal("changed selection")
	}
	if os.WriteFile(a.path+"/object-"+old.id+"/code/index.js", []byte("replacement"), 0600) != nil {
		t.Fatal("tamper")
	}
	if _, err = a.load(ctx, old.id); err != Integrity {
		t.Fatal("accepted changed tree", err)
	}
	b.syncDir = func(*os.File) error { return os.ErrInvalid }
	if err = b.commit(ctx, update, next, true); err != CacheUnknown {
		t.Fatal("uncertain switch", err)
	}
	if _, err = a.index(ctx); err != CacheUnknown {
		t.Fatal("used uncertain index", err)
	}
	// 目录不再私有时，连索引都无法读取。不能把这种情况当成空缓存。
	if err := a.root.Chmod(0755); err != nil {
		t.Fatal(err)
	}
	o.describePackage(ctx, d, &view)
	if view.Problem != "invalid_package_cache" {
		t.Fatal("unsafe cache not reported", view.Problem)
	}
}
