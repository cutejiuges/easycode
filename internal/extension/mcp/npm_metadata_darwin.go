package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"path"
	"runtime"
	"slices"
	"strings"

	"easycode/internal/codec"
)

type npmArtifact struct {
	URL       string `json:"tarball"`
	Integrity string `json:"integrity"`
}

type npmEdges struct {
	Dependencies map[string]string `json:"dependencies,omitempty"`
	Optional     map[string]string `json:"optionalDependencies,omitempty"`
	Peer         map[string]string `json:"peerDependencies,omitempty"`
	PeerOptions  map[string]struct {
		Optional bool `json:"optional"`
	} `json:"peerDependenciesMeta,omitempty"`
}

type npmVersion struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	npmEdges
	OS      []string        `json:"os,omitempty"`
	CPU     []string        `json:"cpu,omitempty"`
	Bin     json.RawMessage `json:"bin,omitempty"`
	Dist    npmArtifact     `json:"dist"`
	Install bool            `json:"hasInstallScript,omitempty"`
	Bundled []string        `json:"bundleDependencies,omitempty"`
}

type npmMetadata struct {
	Name     string                `json:"name"`
	Tags     map[string]string     `json:"dist-tags"`
	Versions map[string]npmVersion `json:"versions"`
}

type npmSolver struct {
	metadata map[string]npmMetadata
}

func (v npmVersion) entry() (string, error) {
	var bin string
	if codec.Unmarshal(v.Bin, &bin) != nil {
		var options map[string]string
		if codec.Unmarshal(v.Bin, &options) != nil || len(options) == 0 {
			return "", BadPackage
		}
		for k, value := range options {
			if !npmPart(k) {
				return "", BadPackage
			}
			if len(options) == 1 || k == path.Base(v.Name) {
				bin = value
			}
		}
	}
	bin = strings.TrimPrefix(bin, "./")
	if !safeSubtree(bin, dependencies) {
		return "", BadPackage
	}
	switch path.Ext(bin) {
	case ".js", ".mjs", ".cjs":
		return bin, nil
	}
	return "", BadPackage
}

func supportedPlatform(list []string, actual string) bool {
	required, matched := false, false
	for _, v := range list {
		if v == "!"+actual {
			return false
		}
		if !strings.HasPrefix(v, "!") {
			required = true
			matched = matched || v == actual || v == "any"
		}
	}
	return !required || matched
}

func (e npmEdges) names() ([]string, error) {
	deps := make(map[string]bool)
	for _, group := range []map[string]string{e.Dependencies, e.Optional, e.Peer} {
		for name, constraint := range group {
			if !npmName(name) || len(constraint) > 512 || strings.Trim(constraint, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789 *+^<>=~._-|") != "" || strings.Contains(constraint, "..") {
				return nil, BadPackage
			}
			deps[name] = true
		}
	}
	return slices.Sorted(maps.Keys(deps)), nil
}

func (n *npmSolver) query(ctx context.Context, r *registry, name string) ([]byte, error) {
	// 不同版本约束可能重复请求同一分发，始终回放本次求解已审查的元数据。
	if cached, ok := n.metadata[name]; ok {
		return virtualMetadata(cached)
	}
	if !npmName(name) {
		return nil, BadPackage
	}
	raw, err := r.metadata(ctx, name)
	if err != nil {
		return nil, err
	}
	var data npmMetadata
	if codec.ValidateBoundedJSON(raw, 16<<20, 32, false) != nil || codec.UnmarshalExactFields(raw, &data) != nil || data.Name != name || len(data.Versions) == 0 {
		return nil, BadPackage
	}
	cpu := runtime.GOARCH
	if cpu == "amd64" {
		cpu = "x64"
	}
	for version, v := range data.Versions {
		deps, e := v.names()
		integrity, ok := strings.CutPrefix(v.Dist.Integrity, "sha512-")
		digest, decode := base64.StdEncoding.Strict().DecodeString(integrity)
		if e != nil || v.Name != name || !exactNPMVersion(version) || v.Version != version || v.Install || len(v.Bundled) > 0 ||
			!supportedPlatform(v.OS, "darwin") || !supportedPlatform(v.CPU, cpu) ||
			!allowedArtifact(npmPackage, name, v.Dist.URL) || !ok || decode != nil || len(digest) != sha512.Size {
			delete(data.Versions, version)
			continue
		}
		for _, dep := range deps {
			if err = r.register(dep); err != nil {
				return nil, err
			}
		}
	}
	if len(data.Versions) == 0 {
		return nil, BadPackage
	}
	for tag, ver := range data.Tags {
		if !npmPart(tag) || data.Versions[ver].Version == "" {
			delete(data.Tags, tag)
		}
	}
	n.metadata[name] = data
	return virtualMetadata(data)
}

func virtualMetadata(data npmMetadata) ([]byte, error) {
	virtual := data
	virtual.Versions = maps.Clone(data.Versions)
	for version, v := range virtual.Versions {
		v.Dist.URL = virtualURL(v.Dist.URL)
		virtual.Versions[version] = v
	}
	encoded, err := codec.MarshalStable(virtual)
	if err != nil || len(encoded) > 16<<20 {
		return nil, PackageLimit
	}
	return encoded, nil
}

func virtualURL(raw string) string {
	return "http://registry.invalid" + strings.TrimPrefix(raw, "https://"+npmHost)
}

func (n *npmSolver) exchange(r *registry, top string, first []byte) pipeHandler {
	return func(ctx context.Context, input io.Reader, output io.Writer) error {
		reader := bufio.NewReaderSize(input, 256)
		remaining := maxDownloads
		for requests := 0; ; requests++ {
			frame, err := reader.ReadSlice('\n')
			if err == io.EOF && len(frame) == 0 {
				return nil
			}
			if err != nil || len(frame) > 215 || reader.Buffered() != 0 || bytes.ContainsAny(frame, "\r\x00") {
				return BadPackage
			}
			if requests >= 4096 {
				return PackageLimit
			}
			name := string(frame[:len(frame)-1])
			var data []byte
			if first != nil {
				if name != top {
					return BadPackage
				}
				data, first = first, nil
			} else {
				data, err = n.query(ctx, r, name)
			}
			if err != nil {
				return err
			}
			remaining -= len(data)
			if remaining < 0 {
				return PackageLimit
			}
			reply := base64.StdEncoding.AppendEncode(nil, data)
			if _, err = output.Write(append(reply, '\n')); err != nil {
				return BadPackage
			}
		}
	}
}
