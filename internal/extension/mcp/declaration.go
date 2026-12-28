package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"easycode/internal/codec"
	"easycode/internal/extension/localfile"
	"easycode/internal/secret"
)

// Failure 只携带可以安全交付给界面的固定分类。
type Failure string

const (
	InvalidConfig     Failure = "invalid_mcp_config"
	UnsafeConfig      Failure = "unsafe_mcp_config"
	Conflict          Failure = "conflicting_mcp_declarations"
	UnsupportedLaunch Failure = "unsupported_launch_form"
	SourceChanged     Failure = "source_changed"
	PackageBlocked    Failure = "package_source_blocked"
	BadPackage        Failure = "unsupported_package"
	Integrity         Failure = "package_integrity_failed"
	PackageLimit      Failure = "package_limit"
	DeniedDownload    Failure = "download_denied"
)

func (f Failure) Error() string { return string(f) }

type Source string

const (
	User    Source = "user"
	Project Source = "project"
)

// Locations 由宿主提供。私有位置和选中配置的文件身份仅用于排除快照来源，不持有配置正文。
type Locations struct {
	Home, Workspace                      string
	SessionRoot, CatalogPath, ConfigPath string
	ConfigFile                           os.FileInfo
}

type ServerID struct {
	Source Source
	Name   string
}

// Declaration 仅表示读取事实，不能充当启动许可。
type Declaration struct {
	ID        ServerID
	Problem   Failure
	spec      declarationSpec
	entry     launchForm
	file      localfile.Identity
	root      localfile.Identity
	workspace localfile.Identity
	key       [32]byte
}

type declarationSpec struct {
	Command    string   `json:"command"`
	Args       []string `json:"args,omitempty"`
	ReadRoot   *string  `json:"readRoot,omitempty"`
	ScriptRoot *string  `json:"scriptRoot,omitempty"`
}

type Inventory struct {
	Servers  []Declaration
	Problems map[Source]Failure
}

// Load 显式读取两个来源，任何一个非法都不能遮蔽另一个来源的独立服务。
func Load(ctx context.Context, loc Locations) (Inventory, error) {
	out := Inventory{Problems: make(map[Source]Failure)}
	if err := ctx.Err(); err != nil {
		return Inventory{}, err
	}
	wd, e := localfile.Open(ctx, loc.Workspace, true, localfile.Options{})
	if e != nil {
		return Inventory{}, UnsafeConfig
	}
	workspace, e := localfile.FileIdentity(wd)
	wd.Close()
	if e != nil {
		return Inventory{}, UnsafeConfig
	}
	seen := make(map[string]int)
	for _, source := range []Source{User, Project} {
		entries, problem := readSource(ctx, loc, source)
		if err := ctx.Err(); err != nil {
			return Inventory{}, err
		}
		if problem != "" {
			out.Problems[source] = problem
			continue
		}
		for _, d := range entries {
			d.workspace = workspace
			if source == Project && d.root != workspace {
				return Inventory{}, SourceChanged
			}
			if prev, found := seen[d.ID.Name]; found {
				out.Servers[prev].Problem = Conflict
				d.Problem = Conflict
			}
			seen[d.ID.Name] = len(out.Servers)
			out.Servers = append(out.Servers, d)
		}
	}
	return out, nil
}

func readSource(ctx context.Context, loc Locations, source Source) ([]Declaration, Failure) {
	root, rel := loc.Home, ".config/easycode/mcp.json"
	if source == Project {
		root, rel = loc.Workspace, ".easycode/mcp.json"
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, UnsafeConfig
	}
	dir, err := localfile.Open(ctx, root, true, localfile.Options{})
	if err != nil {
		return nil, UnsafeConfig
	}
	defer dir.Close()
	id, err := localfile.FileIdentity(dir)
	if err != nil {
		return nil, UnsafeConfig
	}
	f, err := localfile.OpenRelative(ctx, dir, rel, false, localfile.Options{RejectWritableRelative: true})
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, UnsafeConfig
	}
	defer f.Close()
	if !validConfigFile(f, source == User) {
		return nil, UnsafeConfig
	}
	const maxConfig = 64 << 10
	data, err := localfile.ReadOpened(ctx, f, maxConfig, localfile.Options{Consistent: true})
	if err != nil || !validConfigFile(f, source == User) {
		return nil, UnsafeConfig
	}
	var config struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if codec.UnmarshalBoundedRecord(data.Bytes, &config, maxConfig, 6, 512) != nil || len(config.Servers) > 8 {
		return nil, InvalidConfig
	}
	names := make([]string, 0, len(config.Servers))
	for name := range config.Servers {
		names = append(names, name)
	}
	slices.Sort(names)
	result := make([]Declaration, 0, len(names))
	for _, name := range names {
		raw := config.Servers[name]
		d := Declaration{ID: ServerID{source, name}, root: id, file: data.Identity, key: sha256.Sum256(raw)}
		if !validName(name) || codec.UnmarshalRecord(raw, &d.spec) != nil || !d.spec.valid() {
			return nil, InvalidConfig
		}
		var ok bool
		d.entry, ok = classify(loc, source, d.spec)
		if !ok {
			d.Problem = UnsupportedLaunch
		}
		result = append(result, d)
	}
	return result, ""
}

func validName(s string) bool {
	return len(s) > 0 && len(s) <= 32 && s[0] != '-' && s[len(s)-1] != '-' && !strings.Contains(s, "--") &&
		strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && !secret.SensitiveText(s)
}

func safeLiteral(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0 &&
		!strings.Contains(s, "://") && !strings.ContainsAny(s, "\x60$|;&<>") && !secret.SensitiveText(s)
}

func (s declarationSpec) valid() bool {
	if strings.TrimSpace(s.Command) == "" || len(s.Command) > 4096 || !safeLiteral(s.Command) || len(s.Args) > 32 {
		return false
	}
	size := 0
	for _, arg := range s.Args {
		size += len(arg)
		if size > 8192 || !safeLiteral(arg) {
			return false
		}
	}
	if s.ReadRoot != nil {
		p := *s.ReadRoot
		if len(p) > 1024 || !safeLiteral(p) || !filepath.IsLocal(p) || p == "." || filepath.Clean(p) != p || strings.ContainsAny(p, "\\:") {
			return false
		}
	}
	return s.ScriptRoot == nil || len(*s.ScriptRoot) > 0 && len(*s.ScriptRoot) <= 4096 && safeLiteral(*s.ScriptRoot)
}
