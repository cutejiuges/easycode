package mcp

import (
	"context"
	"encoding/hex"
	"maps"
	"os"
	"slices"
	"strings"

	"easycode/internal/executor/stdio"
	"easycode/internal/extension/localfile"
	"easycode/internal/protocol"
)

func (w *wheelSolver) uv(ctx context.Context, p *preparation, image *stdio.Image, action string, args ...string) error {
	flags := []string{"pip", action, "--no-index", "--find-links", image.Path() + "/files", "--only-binary", ":all:", "--python", p.tools.executable(0), "--no-python-downloads", "--no-config", "--offline", "--cache-dir", p.work + "/" + action + "cache"}
	cmd := p.command(1, append(flags, args...))
	cmd.Environment = append(cmd.Environment, "UV_NO_CONFIG=true", "UV_NO_PYTHON_DOWNLOADS=true", "UV_HTTP_RETRIES=0", "UV_NO_PROGRESS=true")
	w.python.authorize(&cmd.Program)
	cmd.Program.Trees = append(cmd.Program.Trees, image.Path()+"/files")
	cmd.Interpreters = []string{w.python.launcher, p.tools.executable(0)}
	return p.run(ctx, cmd, nil)
}

func wheelHashes(wheels map[string]*wheel) map[string][32]byte {
	files := make(map[string][32]byte, len(wheels))
	for file, candidate := range wheels {
		b, _ := hex.DecodeString(candidate.Digest)
		files[file] = [32]byte(b)
	}
	return files
}

func (w *wheelSolver) selection(raw []byte, form launchForm) (packageLock, map[string]*wheel, error) {
	var lock packageLock
	byName := make(map[string]*wheel)
	for line := range strings.SplitSeq(strings.ReplaceAll(string(raw), "\\\n", " "), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) != 2 {
			return lock, nil, Integrity
		}
		name, version, ok := strings.Cut(fields[0], "==")
		digest, hashed := strings.CutPrefix(fields[1], "--hash=sha256:")
		if !ok || !hashed || !pythonName(name) || !pythonVersion(version) || normalizeDistribution(name) != name || byName[name] != nil {
			return lock, nil, Integrity
		}
		for _, c := range w.wheels {
			if c.Name == name && c.Version == version && c.Digest == digest {
				if byName[name] != nil {
					return lock, nil, Integrity
				}
				byName[name] = c
			}
		}
		if byName[name] == nil {
			return lock, nil, Integrity
		}
	}
	selected := make(map[string]*wheel)
	todo := []string{form.distribution}
	for len(todo) > 0 {
		c := byName[todo[0]]
		todo = todo[1:]
		if c == nil {
			return lock, nil, Integrity
		}
		if _, seen := selected[c.file]; seen {
			continue
		}
		selected[c.file] = c
		todo = append(todo, c.Requires...)
	}
	if len(byName) != len(selected) {
		return lock, nil, Integrity
	}
	top := byName[form.distribution]
	if top.entry == "" || form.version != "" && form.version != "latest" && top.Version != form.version {
		return lock, nil, BadPackage
	}
	module, _, _ := strings.Cut(top.entry, ":")
	module = strings.ReplaceAll(module, ".", "/")
	if _, ok := top.files.hashes[module+".py"]; !ok {
		if _, ok = top.files.hashes[module+"/__init__.py"]; !ok {
			return lock, nil, BadPackage
		}
	}
	lock.Entry = top.entry
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		lock.Packages = append(lock.Packages, byName[name].distribution)
	}
	return lock, selected, nil
}

func (w *wheelSolver) install(ctx context.Context, p *preparation) (packageLock, error) {
	var empty packageLock
	py, err := resolvePython(ctx, p.tools.programs[0].programRef)
	if err != nil {
		return empty, err
	}
	w.python = py
	w.wheels = make(map[string]*wheel)
	w.indexes = make(map[string]map[string]wheelFile)
	if err = w.collect(ctx, p); err != nil {
		return empty, err
	}
	in := p.form.distribution
	if p.form.version != "" && p.form.version != "latest" {
		in += "==" + p.form.version
	}
	if err = writePrivate(p.project+"/in.txt", []byte(in+"\n")); err != nil {
		return empty, err
	}
	index, err := p.seal(ctx, "downloads", wheelHashes(w.wheels))
	if err != nil {
		return empty, err
	}
	err = w.uv(ctx, p, index, "compile", "--generate-hashes", "--no-header", "--no-annotate", "-o", "lock.txt", "in.txt")
	if index.Close() != nil {
		return empty, Unavailable
	}
	if err != nil {
		return empty, err
	}
	raw, err := readPrivate(ctx, p.project+"/lock.txt", 1<<20)
	if err != nil {
		return empty, err
	}
	lock, selected, err := w.selection(raw, p.form)
	if err != nil {
		return empty, err
	}
	if os.Mkdir(p.private+"/locked", 0700) != nil {
		return empty, UnsafeTree
	}
	for file := range selected {
		if os.Rename(p.private+"/downloads/"+file, p.private+"/locked/"+file) != nil {
			return empty, UnsafeTree
		}
	}
	image, err := p.seal(ctx, "locked", wheelHashes(selected))
	if err != nil {
		return empty, err
	}
	p.review.report(protocol.MCPInstalling)
	target := p.project + "/packages"
	err = w.uv(ctx, p, image, "install", "--target", target, "--require-hashes", "--no-deps", "--link-mode", "copy", "-r", "lock.txt")
	if image.Close() != nil {
		return empty, Unavailable
	}
	if err != nil {
		return empty, err
	}
	if err = checkInstalledWheels(ctx, target, selected, &lock); err != nil {
		return empty, err
	}
	if os.Rename(target, p.private+"/code") != nil {
		return empty, UnsafeTree
	}
	return lock, nil
}

// 删除安装器生成的包装和本机路径记录。原分发的 RECORD 与每个实际文件必须重新匹配。
func checkInstalledWheels(ctx context.Context, dir string, selected map[string]*wheel, lock *packageLock) error {
	expected := make(map[string][32]byte)
	for _, c := range selected {
		for name, hash := range c.files.hashes {
			if _, exists := expected[name]; exists {
				return Integrity
			}
			expected[name] = hash
		}
		info := dir + "/" + c.Location + "/"
		for _, extra := range []string{"INSTALLER", "REQUESTED", "direct_url.json", "uv_cache.json", "RECORD"} {
			if err := os.Remove(info + extra); err != nil && !os.IsNotExist(err) {
				return UnsafeTree
			}
		}
		if err := writePrivate(info+"RECORD", c.record); err != nil {
			return err
		}
	}
	install, err := localfile.Open(ctx, dir, true, localfile.Options{})
	if err != nil {
		return UnsafeTree
	}
	defer install.Close()
	wrappers, e := localfile.OpenRelative(ctx, install, "bin", true, localfile.Options{})
	if e != nil {
		return UnsafeTree
	}
	e = removePrivateTree(install, "bin", wrappers)
	wrappers.Close()
	if e != nil {
		return e
	}
	if err := os.Remove(dir + "/.lock"); err != nil && !os.IsNotExist(err) {
		return UnsafeTree
	}
	tree, err := (snapshotInput{base: strings.TrimSuffix(dir, "/packages"), relative: "packages", scope: dependencies}).capture(ctx, nil)
	if err != nil {
		return err
	}
	lock.verified = tree.digest()
	return compareFiles(tree.items, expected)
}
