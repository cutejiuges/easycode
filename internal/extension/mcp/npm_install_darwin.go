package mcp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"

	"easycode/internal/codec"
	"easycode/internal/executor/stdio"
	"easycode/internal/protocol"
)

type npmRecord struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
	Link      bool   `json:"link"`
	npmEdges
}

func npmLocation(location string) string {
	parts := strings.Split(location, "/node_modules/")
	for i, v := range parts {
		if i == 0 {
			var ok bool
			v, ok = strings.CutPrefix(v, "node_modules/")
			if !ok {
				return ""
			}
		}
		if !npmName(v) {
			return ""
		}
		if i == len(parts)-1 {
			return v
		}
	}
	return ""
}

func (n *npmSolver) locked(location string, raw []byte) (npmVersion, error) {
	name := npmLocation(location)
	var rec npmRecord
	if name == "" || codec.UnmarshalExactFields(raw, &rec) != nil || rec.Link || rec.Name != "" && rec.Name != name {
		return npmVersion{}, Integrity
	}
	v, ok := n.metadata[name].Versions[rec.Version]
	if !ok || v.Dist.Integrity != rec.Integrity || virtualURL(v.Dist.URL) != rec.Resolved ||
		!maps.Equal(v.Dependencies, rec.Dependencies) || !maps.Equal(v.Optional, rec.Optional) || !maps.Equal(v.Peer, rec.Peer) || !maps.Equal(v.PeerOptions, rec.PeerOptions) {
		return npmVersion{}, Integrity
	}
	return v, nil
}

func (p *preparation) unpackNPM(ctx context.Context, v npmVersion, data []byte) (map[string][32]byte, error) {
	sum := sha512.Sum512(data)
	if "sha512-"+base64.StdEncoding.EncodeToString(sum[:]) != v.Dist.Integrity {
		return nil, Integrity
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, Integrity
	}
	defer gz.Close()
	stream := &io.LimitedReader{R: gz, N: (512 << 20) - p.budget.size + 32<<20}
	tr := tar.NewReader(stream)
	var files archiveFiles
	for {
		header, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil || header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir || header.Mode&06000 != 0 {
			return nil, Integrity
		}
		name, ok := strings.CutPrefix(header.Name, "package/")
		if !ok || strings.Contains("/"+name+"/", "/node_modules/") {
			return nil, Integrity
		}
		manifest := name == "package.json"
		raw, err := p.budget.add(ctx, &files, name, header.Typeflag == tar.TypeDir, tr, manifest)
		if err != nil {
			return nil, err
		}
		if manifest {
			var actual struct {
				npmVersion
				Scripts map[string]string `json:"scripts"`
			}
			if codec.ValidateBoundedJSON(raw, 4<<20, 48, false) != nil || codec.UnmarshalExactFields(raw, &actual) != nil ||
				actual.Name != v.Name || actual.Version != v.Version || !maps.Equal(actual.Dependencies, v.Dependencies) ||
				!maps.Equal(actual.Optional, v.Optional) || !maps.Equal(actual.Peer, v.Peer) || len(actual.Bundled) > 0 {
				return nil, Integrity
			}
			for _, hook := range []string{"preinstall", "install", "postinstall"} {
				if _, ok := actual.Scripts[hook]; ok {
					return nil, BadPackage
				}
			}
			if v.Name == p.form.distribution {
				bin, e := actual.entry()
				expected, err := v.entry()
				if e != nil || err != nil || bin != expected {
					return nil, BadPackage
				}
			}
		}
	}
	if _, err = io.Copy(io.Discard, stream); err != nil || stream.N == 0 {
		return nil, Integrity
	}
	if _, ok := files.hashes["package.json"]; !ok {
		return nil, Integrity
	}
	if _, ok := files.hashes["binding.gyp"]; ok {
		return nil, BadPackage
	}
	return files.hashes, nil
}

func npmCommand(p *preparation, cache string, args ...string) stdio.Preparation {
	cmd := p.command(0, args)
	cmd.Program.Trees = []string{p.tools.image.Path() + "/npm"}
	cmd.Environment = append(cmd.Environment, "NPM_CONFIG_USERCONFIG="+p.work+"/cfg", "NPM_CONFIG_GLOBALCONFIG="+p.work+"/global", "NPM_CONFIG_CACHE="+p.work+"/"+cache, "NPM_CONFIG_UPDATE_NOTIFIER=false")
	return cmd
}

func (n *npmSolver) install(ctx context.Context, p *preparation) (packageLock, error) {
	var lock packageLock
	n.metadata = make(map[string]npmMetadata)
	version := p.form.version
	if version == "" {
		version = "latest"
	}
	name := p.form.distribution
	// 浮动声明在建空项目时即固定。离线 ci 遇到标签仍会请求元数据。
	first, err := n.query(ctx, p.registry, name)
	if err != nil {
		return lock, err
	}
	meta := n.metadata[name]
	if version == "latest" {
		version = meta.Tags["latest"]
	}
	if _, ok := meta.Versions[version]; !ok {
		return lock, BadPackage
	}
	project := npmRecord{Name: "easycode-preparation", Version: "1.0.0", npmEdges: npmEdges{Dependencies: map[string]string{name: version}}}
	raw, err := codec.MarshalStable(project)
	if err != nil || writePrivate(p.project+"/package.json", raw) != nil {
		return lock, UnsafeTree
	}
	cli := p.tools.image.Path() + "/npm/bin/npm-cli.js"
	solve := npmCommand(p, "solve", "--no-global-search-paths", "-e", arboristAdapter, cli)
	if err = p.run(ctx, solve, n.exchange(p.registry, name, first)); err != nil {
		return lock, err
	}
	file := p.project + "/package-lock.json"
	raw, err = readPrivate(ctx, file, 8<<20)
	if err != nil {
		return lock, err
	}
	doc, err := codec.ObjectMembers(raw)
	if err != nil || string(doc["lockfileVersion"]) != "3" {
		return lock, Integrity
	}
	records, err := codec.ObjectMembers(doc["packages"])
	if err != nil || len(records) < 2 || len(records) > maxDistributions+1 {
		return lock, Integrity
	}
	var root npmRecord
	if codec.UnmarshalExactFields(records[""], &root) != nil || len(root.Dependencies) != 1 || root.Dependencies[name] != version {
		return lock, Integrity
	}
	top := "node_modules/" + name
	expected := make(map[string][32]byte)
	downloads := make(map[string][32]byte)
	locations := make(map[string]string)
	for _, location := range slices.Sorted(maps.Keys(records)) {
		if location == "" {
			continue
		}
		v, e := n.locked(location, records[location])
		if e != nil {
			return lock, e
		}
		if location == top {
			if v.Version != version {
				return lock, Integrity
			}
			entry, e := v.entry()
			if e != nil {
				return lock, e
			}
			lock.Entry = path.Join(location, entry)
		}
		data, e := p.registry.artifact(ctx, v.Name, v.Dist.URL)
		if e != nil {
			return lock, e
		}
		hashes, e := p.unpackNPM(ctx, v, data)
		if e != nil {
			return lock, e
		}
		for member, sum := range hashes {
			expected[location+"/"+member] = sum
		}
		local := fmt.Sprintf("%d.tgz", len(downloads))
		if err = writePrivate(p.private+"/downloads/"+local, data); err != nil {
			return lock, err
		}
		locations[location] = local
		downloads[local] = sha256.Sum256(data)
		requires, _ := v.names()
		lock.Packages = append(lock.Packages, distribution{Name: v.Name, Version: v.Version, Location: location, Digest: v.Dist.Integrity, Requires: requires})
	}
	if _, ok := expected[lock.Entry]; !ok {
		return lock, Integrity
	}
	image, err := p.seal(ctx, "downloads", downloads)
	if err != nil {
		return lock, err
	}
	defer image.Close()
	folder := image.Path() + "/files"
	for location, local := range locations {
		m, e := codec.ObjectMembers(records[location])
		if e != nil {
			return lock, Integrity
		}
		uri := url.URL{Scheme: "file", Path: folder + "/" + local}
		m["resolved"], _ = codec.MarshalStable(uri.String())
		records[location], err = codec.MarshalStable(m)
		if err != nil {
			return lock, Integrity
		}
	}
	doc["packages"], err = codec.MarshalStable(records)
	if err != nil {
		return lock, Integrity
	}
	raw, err = codec.MarshalStable(doc)
	if err != nil || os.Remove(file) != nil || writePrivate(file, raw) != nil {
		return lock, UnsafeTree
	}
	install := npmCommand(p, "ci", cli, "ci", "--offline", "--ignore-scripts", "--no-audit", "--no-fund", "--no-bin-links", "--fetch-retries=0")
	install.Program.Trees = append(install.Program.Trees, folder)
	p.review.report(protocol.MCPInstalling)
	if err = p.run(ctx, install, nil); err != nil {
		return lock, err
	}
	if image.Close() != nil {
		return lock, Unavailable
	}
	if os.Mkdir(p.private+"/code", 0700) != nil || os.Remove(p.project+"/node_modules/.package-lock.json") != nil || os.Rename(p.project+"/node_modules", p.private+"/code/node_modules") != nil {
		return lock, UnsafeTree
	}
	tree, err := (snapshotInput{base: p.private, relative: "code", scope: dependencies}).capture(ctx, nil)
	if err != nil {
		return lock, err
	}
	lock.verified = tree.digest()
	return lock, compareFiles(tree.items, expected)
}
