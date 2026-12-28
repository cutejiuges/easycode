package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"easycode/internal/protocol"
)

func (d Declaration) ref() string {
	return identity(fmt.Sprint(d.ID, d.key, d.root, d.workspace, d.file))
}
func (d Declaration) packaged() bool {
	return d.entry.kind == npmPackage || d.entry.kind == wheelPackage
}

type installation struct {
	runtime, installer programRef
}

func (p installation) ref() string { return identity(fmt.Sprint(p)) }

func (o *Owner) installations(ctx context.Context, d Declaration) []installation {
	if d.entry.kind == native {
		p, e := nativeProgram(ctx, o.loc, d.entry.entry)
		if e != nil {
			return nil
		}
		return []installation{{runtime: p}}
	}
	var out []installation
	var installers []programRef
	if d.packaged() {
		name := "npm"
		if d.entry.kind == wheelPackage {
			name = "uv"
		}
		installers = programs(ctx, o.loc, o.search, name)
	}
	for _, p := range programs(ctx, o.loc, o.search, d.entry.runtime) {
		if d.entry.kind == pythonScript || d.entry.kind == wheelPackage {
			if _, e := resolvePython(ctx, p); e != nil {
				continue
			}
		}
		if len(installers) == 0 {
			out = append(out, installation{runtime: p})
		}
		for _, installer := range installers {
			out = append(out, installation{p, installer})
		}
	}
	return out
}

func (o *Owner) describe(ctx context.Context, d Declaration) protocol.MCPServer {
	v := protocol.MCPServer{Ref: d.ref(), Source: string(d.ID.Source), Name: d.ID.Name, Problem: string(d.Problem), Command: d.spec.Command, Arguments: slices.Clone(d.spec.Args), Package: d.packaged()}
	if d.spec.ReadRoot != nil {
		v.ReadRoot = *d.spec.ReadRoot
	}
	if d.spec.ScriptRoot != nil {
		v.ScriptRoot = *d.spec.ScriptRoot
	}
	if d.Problem != "" {
		return v
	}
	for _, p := range o.installations(ctx, d) {
		v.Programs = append(v.Programs, protocol.MCPProgram{Ref: p.ref(), Path: p.runtime.path, Installer: p.installer.path})
	}
	if len(v.Programs) == 0 {
		v.Problem = "missing_or_unsafe_" + d.entry.runtime
	}
	if d.packaged() {
		o.describePackage(ctx, d, &v)
	}
	return v
}

func (o *Owner) describePackage(ctx context.Context, d Declaration, v *protocol.MCPServer) {
	store, err := openStore(ctx, o.cache, o.loc, d, false)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			v.Problem = "invalid_package_cache"
		}
		return
	}
	defer store.root.Close()
	state, err := store.index(ctx)
	if err != nil {
		v.Problem = "invalid_package_cache"
		return
	}
	v.Selected, v.Pending = state.Selected, state.Pending
	inspect := func(id string) protocol.MCPPackage {
		if id == "" {
			return protocol.MCPPackage{}
		}
		obj, err := store.manifest(ctx, id)
		if err != nil {
			return protocol.MCPPackage{Invalid: true}
		}
		defer obj.folder.Close()
		for _, dist := range obj.Lock.Packages {
			if dist.Name == d.entry.distribution && (d.entry.kind == wheelPackage || dist.Location == "node_modules/"+dist.Name) {
				return protocol.MCPPackage{Release: dist.Name + "@" + dist.Version, Entry: obj.Lock.Entry, Count: len(obj.Lock.Packages)}
			}
		}
		return protocol.MCPPackage{Invalid: true}
	}
	v.CurrentCopy = inspect(state.Selected)
	v.PreparedCopy = inspect(state.Pending)
}

func (e *catalogEntry) project(v *protocol.MCPServer) {
	v.Connected = true
	v.Disconnected = v.Problem != "" || closed(e.service.peer.stop)
	v.Stale = v.Disconnected || closed(e.changed)
	v.Changed = e.changed
	v.Changes = slices.Clone(e.changes)
	for _, it := range e.tools {
		row := it.view
		if !v.Stale && e.grant != nil && e.grant.valid() {
			for _, b := range e.selected {
				if b.Definition().Identity().Tool == row.Name {
					row.Shared = true
					v.Shared++
					break
				}
			}
		}
		v.Tools = append(v.Tools, row)
	}
}

// LoadView 仅在显式浏览时读取声明与工具链，不启动服务或创建缓存。
func (o *Owner) LoadView(ctx context.Context) (protocol.MCPView, error) {
	var v protocol.MCPView
	s := o.state.Load()
	if s == nil {
		return v, Expired
	}
	inv, err := Load(ctx, o.loc)
	if err != nil {
		return v, err
	}
	// 浏览发现原来源失效时立即撤销旧资格，不能在原文件放回后自动恢复共享。
	for _, entry := range s.entries {
		if !inv.contains(entry.service.candidate.source) {
			entry.service.peer.retire()
		}
	}
	v = protocol.MCPView{Generation: s.generation, Activation: o.activation, Supported: true, Target: o.target}
	for _, source := range []Source{User, Project} {
		if issue := inv.Problems[source]; issue != "" {
			v.Problems = append(v.Problems, string(source)+" · "+string(issue))
		}
	}
	seen := make(map[string]bool)
	for _, d := range inv.Servers {
		item := o.describe(ctx, d)
		if entry := s.entries[item.Ref]; entry != nil {
			entry.project(&item)
		}
		seen[item.Ref] = true
		v.Servers = append(v.Servers, item)
	}
	for ref, entry := range s.entries {
		if !seen[ref] {
			d := entry.service.candidate.source
			item := protocol.MCPServer{Ref: ref, Source: string(d.ID.Source), Name: d.ID.Name, Problem: string(SourceChanged)}
			entry.project(&item)
			v.Servers = append(v.Servers, item)
		}
	}
	if p := s.pending; p != nil && !p.used.Load() {
		v.Review = p.view
		v.Review.Items = slices.Clone(p.view.Items)
		v.Review.Details = slices.Clone(p.view.Details)
	}
	v.Shared, v.MessagesBytes, v.ResponsesBytes, err = o.usage(s)
	if ctx.Err() != nil {
		return protocol.MCPView{}, ctx.Err()
	}
	return v, err
}

func (c *launchCandidate) trust() string {
	p := c.view.programs[0]
	parts := []string{c.source.ref(), p.path, digestHex(p.Hash)}
	if c.content != nil {
		parts = append(parts, c.content.id)
	}
	for _, in := range c.view.inputs {
		parts = append(parts, in.target, digestHex(in.manifest.digest()))
	}
	return identity(strings.Join(parts, "\x00"))
}
