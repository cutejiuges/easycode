package mcp

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"easycode/internal/codec"
	"easycode/internal/executor/stdio"
	"easycode/internal/extension/localfile"
)

type controlledPackages map[string][]byte

func (files controlledPackages) npm(t *testing.T, name string, main bool) {
	v := npmVersion{Name: name, Version: "1.0.0"}
	js := "module.exports='ready'"
	if main {
		v.Dependencies = map[string]string{"helper": "^1.0.0"}
		v.Bin = []byte(`{"serve":"main.js"}`)
		js = `console.log(require('helper'),process.argv[2])`
	}
	raw, err := codec.MarshalStable(v)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	ar := tar.NewWriter(gz)
	for file, data := range map[string][]byte{"package.json": raw, "main.js": []byte(js), "index.js": []byte(js)} {
		if err := ar.WriteHeader(&tar.Header{Name: "package/" + file, Mode: 0644, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := ar.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if ar.Close() != nil || gz.Close() != nil {
		t.Fatal("tar close")
	}
	hash := sha512.Sum512(buf.Bytes())
	uri := "/" + name + "/-/package.tgz"
	v.Dist = npmArtifact{URL: "https://" + npmHost + uri, Integrity: "sha512-" + base64.StdEncoding.EncodeToString(hash[:])}
	files[uri] = buf.Bytes()
	files["/"+name], err = codec.MarshalStable(npmMetadata{Name: name, Versions: map[string]npmVersion{v.Version: v}, Tags: map[string]string{"latest": v.Version}})
	if err != nil {
		t.Fatal(err)
	}
}

func (files controlledPackages) wheels(t *testing.T, name string, versions ...string) {
	var rows []wheelFile
	for _, version := range versions {
		mod := strings.ReplaceAll(name, "-", "_")
		prefix := mod + "-" + version + ".dist-info/"
		meta := "Metadata-Version: 2.1\nName: " + name + "\nVersion: " + version + "\n"
		payload := map[string]string{prefix + "WHEEL": "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n\n", mod + ".py": "value='ready'\n"}
		if name == "f11-app" {
			meta += "Requires-Dist: f11-dep>=1,<3\nRequires-Dist: f11-dep<2\n"
			payload[prefix+"entry_points.txt"] = "[console_scripts]\nserve = f11_app:main\n"
			payload[mod+".py"] = "import sys,f11_dep\ndef main(): print(f11_dep.value,sys.argv[1])\n"
		}
		payload[prefix+"METADATA"] = meta + "\n"
		record := ""
		for file, data := range payload {
			hash := sha256.Sum256([]byte(data))
			record += fmt.Sprintf("%s,sha256=%s,%d\n", file, base64.RawURLEncoding.EncodeToString(hash[:]), len(data))
		}
		payload[prefix+"RECORD"] = record + prefix + "RECORD,,\n"
		var buf bytes.Buffer
		ar := zip.NewWriter(&buf)
		for file, data := range payload {
			out, err := ar.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = out.Write([]byte(data)); err != nil {
				t.Fatal(err)
			}
		}
		if ar.Close() != nil {
			t.Fatal("zip close")
		}
		file := wheelFile{Filename: mod + "-" + version + "-py3-none-any.whl"}
		uri := "/packages/" + file.Filename
		file.URL = "https://" + wheelHost + uri
		file.Hashes.SHA256 = fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
		files[uri] = buf.Bytes()
		rows = append(rows, file)
	}
	raw, err := codec.MarshalStable(rows)
	if err != nil {
		t.Fatal(err)
	}
	files["/simple/"+name+"/"] = fmt.Appendf(nil, `{"name":%q,"files":%s}`, name, raw)
}

func TestPackagePreparation(t *testing.T) {
	if os.Getenv("EASYCODE_TEST_MCP_IMAGE") != "1" {
		t.Skip("requires local toolchains and native image acceptance")
	}
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	dir := filepath.Join(loc.Home, ".config/easycode")
	settings := `{"mcpServers":{"npm":{"command":"npx","args":["-y","@scope/example","--","two words"]},"uv":{"command":"uvx","args":["--from","f11-app==1.0.0","serve","two words"]}}}`
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(dir+"/mcp.json", []byte(settings), 0600) != nil {
		t.Fatal("configuration")
	}
	inv, err := Load(t.Context(), loc)
	if err != nil || len(inv.Servers) != 2 {
		t.Fatal(err)
	}
	files := controlledPackages{}
	files.npm(t, "@scope/example", true)
	files.npm(t, "helper", false)
	files.wheels(t, "f11-app", "1.0.0")
	files.wheels(t, "f11-dep", "1.0.0", "2.0.0")
	for _, d := range inv.Servers {
		t.Run(d.ID.Name, func(t *testing.T) {
			rt := func(name string) programRef {
				found := programs(t.Context(), loc, filepath.SplitList(os.Getenv("PATH")), name)
				if len(found) == 0 {
					t.Fatalf("missing program %q", name)
				}
				return found[0]
			}
			if d.Problem != "" {
				t.Fatal(d.Problem)
			}
			requests := 0
			transport := packageFixture(func(req *http.Request) (*http.Response, error) {
				requests++
				uri := req.URL.Path
				data, ok := files[uri]
				if !ok {
					t.Fatal("unregistered package")
				}
				mime := "application/json"
				if strings.HasSuffix(uri, ".tgz") || strings.HasSuffix(uri, ".whl") {
					mime = "application/octet-stream"
				}
				return fixtureResponse(req, mime, bytes.NewReader(data)), nil
			})
			key := reviewKey{activation: "a", request: "r", generation: 1}
			r := downloadReview{consent: consent{key: key, source: d}, interpreter: rt(d.entry.runtime), installer: rt(d.ID.Name)}
			store, err := openStore(t.Context(), loc.Home, loc, d, true)
			if err != nil {
				t.Fatal(err)
			}
			defer store.root.Close()
			lease, err := store.reserve(t.Context(), 1536<<20)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := lease.release(); err != nil {
					t.Error("cleanup", err)
				}
			}()
			private := lease.path()
			if _, err := r.prepare(t.Context(), loc, reviewKey{}, private, transport); err != DeniedDownload || requests != 0 {
				t.Fatal("authorization")
			}
			lock, err := r.prepare(t.Context(), loc, key, private, transport)
			if err != nil || len(lock.Packages) != 2 || lock.Entry == "" {
				t.Fatalf("preparation after %d requests: %v", requests, err)
			}
			for _, pkg := range lock.Packages {
				if pkg.Version != "1.0.0" {
					t.Fatal("wrong version")
				}
			}
			if _, err := r.prepare(t.Context(), loc, key, private, transport); err != DeniedDownload {
				t.Fatal("reused consent")
			}
			item, err := r.interpreter.copy(t.Context(), loc, nil, d.entry.runtime, false)
			if err != nil {
				t.Fatal(err)
			}
			obj, err := lease.publish(t.Context(), lock, item.Hash)
			if err != nil {
				t.Fatal("publish", err)
			}
			defer obj.folder.Close()
			if err = store.commit(t.Context(), cacheIndex{}, obj, false); err != nil {
				t.Fatal("commit", err)
			}
			cached, err := store.index(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			target := launchCandidate{key: reviewKey{activation: "a", request: "start"}, source: d, loc: loc, store: store, state: cached}
			if err = target.collect(t.Context(), r.interpreter, cached.Pending); err != nil {
				t.Fatal("collect", err)
			}
			defer func() {
				if err := target.close(); err != nil {
					t.Error("retire", err)
				}
			}()
			if _, err = target.start(t.Context(), key); err != Expired {
				t.Fatal("download authorized launch")
			}
			p, err := target.start(t.Context(), target.key)
			if err != nil {
				t.Fatal("start", err)
			}
			defer p.Stop()
			defer p.Output().Close()
			output, err := io.ReadAll(io.LimitReader(p.Output(), 64))
			if err != nil || string(output) != "ready two words\n" || p.Wait(t.Context()) != nil {
				t.Fatal("offline entry failed", err)
			}
			if _, err = target.start(t.Context(), target.key); err != Expired {
				t.Fatal("launch replay")
			}

		})
	}
}

func TestResolutionBoundaries(t *testing.T) {
	ctx := t.Context()
	v := npmVersion{Name: "@scope/notes", Bin: []byte(`{"notes":"index.cjs","admin":"other.js"}`)}
	if name, err := v.entry(); err != nil || name != "index.cjs" {
		t.Fatal("unique bin", err)
	}
	v.Name = "none"
	if _, err := v.entry(); err != BadPackage {
		t.Fatal("ambiguous bin")
	}
	p := preparation{}
	if _, err := p.unpackNPM(ctx, v, []byte("wrong")); err != Integrity {
		t.Fatal("tar hash")
	}
	r := openRegistry(npmPackage, "@scope/notes", packageFixture(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected fetch"); return nil, nil }))
	defer r.close()
	n := npmSolver{metadata: map[string]npmMetadata{"@scope/notes": {Name: "@scope/notes", Versions: map[string]npmVersion{"1.0.0": {Dist: npmArtifact{URL: "https://" + npmHost + "/@scope/notes/-/pack.tgz"}}}}}}
	if replay, err := n.query(ctx, r, "@scope/notes"); err != nil || !bytes.Contains(replay, []byte("registry.invalid")) || bytes.Contains(replay, []byte(npmHost)) {
		t.Fatal("repeated constraint fetched metadata or exposed origin")
	}
	for _, frame := range []string{"package", "@scope%2fnotes\n", "@scope/notes\nother\n", "other\n"} {
		if err := n.exchange(r, "@scope/notes", []byte("{}"))(ctx, strings.NewReader(frame), io.Discard); err == nil {
			t.Fatal("unexpected frame")
		}
	}
	w := wheelSolver{wheels: map[string]*wheel{"a": {file: "a", distribution: distribution{Name: "app", Version: "1.0", Digest: "expected", Requires: []string{"dep"}}}}}
	for _, line := range []string{"app==1.0 --hash=sha256:wrong", "app==1.0 --hash=sha256:expected", "--index-url https://example.invalid"} {
		if _, _, err := w.selection([]byte(line), launchForm{distribution: "app"}); err == nil {
			t.Fatal("unchecked wheel lock")
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.budget.add(stopped, &archiveFiles{}, "index.js", false, strings.NewReader(""), false); err != context.Canceled {
		t.Fatal("late artifact")
	}
}

func TestPreparationCancellation(t *testing.T) {
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	if os.MkdirAll(loc.Home+"/.config/easycode", 0700) != nil || os.WriteFile(loc.Home+"/.config/easycode/mcp.json", []byte(`{"mcpServers":{"serve":{"command":"npx","args":["notes"]}}}`), 0600) != nil {
		t.Fatal("setup")
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	inv, err := Load(ctx, loc)
	if err != nil || len(inv.Servers) != 1 {
		t.Fatal(err)
	}
	p := preparation{source: inv.Servers[0], loc: loc}
	tmp := localfile.SystemPath(t.TempDir())
	if os.Mkdir(tmp+"/work", 0700) != nil {
		t.Fatal("temporary directory")
	}
	cmd := stdio.Preparation{Temporary: tmp, Program: stdio.Program{Path: "/bin/cat", Directory: tmp + "/work"}}
	err = p.run(ctx, cmd, func(ctx context.Context, in io.Reader, out io.Writer) error {
		if _, err := out.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		var b [1]byte
		if _, err := io.ReadFull(in, b[:]); err != nil || b[0] != 'x' {
			t.Fatal("did not reach query")
		}
		stop()
		_, err := in.Read(b[:])
		return err
	})
	if err != context.Canceled {
		t.Fatal("canceled solver", err)
	}
}
