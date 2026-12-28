package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// connection 是唯一的服务资源持有者。刷新仅更换清单，绝不换掉已启动的视图。
type connection struct {
	candidate *launchCandidate
	peer      *rpcPeer
}

func (c *connection) close() error {
	if c.peer != nil {
		c.peer.close()
		<-c.peer.done
	}
	return errors.Join(c.candidate.close(), c.candidate.store.root.Close())
}

func (c *connection) recheck(ctx context.Context) error {
	err := c.candidate.check(ctx, false)
	if err != nil && ctx.Err() == nil {
		c.peer.retire()
	}
	return err
}

// 来源失效与发送接纳使用同一把锁。只给已发出的调用保留一次答复机会，仍沿用原超时和取消。
func (r *rpcPeer) retire() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if q := r.active; q != nil && q.sent && q.method == "tools/call" {
		if !q.retireAfterReply {
			q.retireAfterReply = true
			r.invalidateLocked()
		}
		return
	}
	r.stopLocked()
}

type discovered struct {
	view       protocol.MCPTool
	definition tool.MCPDefinition
}

type catalogEntry struct {
	service  *connection
	revision uint64
	changed  <-chan struct{}
	tools    []discovered
	changes  []string
	selected []tool.MCPBinding
	grant    *selection
}

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func (c *connection) discover(ctx context.Context, version string, previous *catalogEntry) (*catalogEntry, error) {
	list, err := c.peer.discover(ctx, version, previous == nil)
	if err != nil {
		return nil, err
	}
	id := c.candidate.source.ID
	entry := &catalogEntry{service: c, revision: list.revision, changed: list.changed}
	before := make(map[string]discovered)
	if previous != nil {
		for _, it := range previous.tools {
			before[it.view.Name] = it
		}
	}
	for i, raw := range list.items {
		d, e := tool.ParseMCPDefinition(string(id.Source), id.Name, raw)
		var v protocol.MCPTool
		if e != nil {
			v = protocol.MCPTool{Name: fmt.Sprintf("Item %d", i+1), Disabled: "unsupported definition"}
			if d.Identity().Valid() {
				v.Name = d.Identity().Tool
				v.ModelName = d.Identity().ModelName()
			}
		} else {
			v = protocol.MCPTool{Name: d.Identity().Tool, ModelName: d.Identity().ModelName(), Description: d.Description(), Input: string(d.InputSchema()), Output: string(d.OutputSchema()), Narrowed: d.Narrowed(), MessagesBytes: d.DeclarationBytes(domain.ProviderAnthropic), ResponsesBytes: d.DeclarationBytes(domain.ProviderOpenAI)}
		}
		entry.tools = append(entry.tools, discovered{v, d})
		if previous != nil {
			if old, ok := before[v.Name]; !ok {
				entry.changes = append(entry.changes, "+ "+v.Name)
			} else {
				if old.view.Disabled != v.Disabled {
					state := "available"
					if v.Disabled != "" {
						state = v.Disabled
					}
					entry.changes = append(entry.changes, "~ "+v.Name+" · "+state)
				} else if old.view.Disabled == "" && old.definition.Digest() != d.Digest() {
					if old.view.Description != v.Description {
						entry.changes = append(entry.changes, "~ "+v.Name+" · description changed")
					}
					if old.view.Input != v.Input || old.view.Output != v.Output {
						entry.changes = append(entry.changes, "~ "+v.Name+" · schema changed")
					}
				}
			}
			delete(before, v.Name)
		}
	}
	for name := range before {
		entry.changes = append(entry.changes, "- "+name)
	}
	slices.Sort(entry.changes)
	slices.SortFunc(entry.tools, func(a, b discovered) int { return strings.Compare(a.view.Name, b.view.Name) })
	return entry, nil
}

type selection struct {
	service  *connection
	revision uint64
	changed  <-chan struct{}
	revoked  atomic.Bool
}

func (g *selection) valid() bool { return !g.revoked.Load() && !closed(g.changed) }

func (g *selection) Invalidated() <-chan struct{} { return g.changed }

func (g *selection) Recheck(ctx context.Context) error {
	if !g.valid() {
		return DefinitionChanged
	}
	if err := g.service.recheck(ctx); err != nil {
		return DefinitionChanged
	}
	if !g.valid() {
		return DefinitionChanged
	}
	return nil
}

func (g *selection) Call(ctx context.Context, input tool.MCPInput, progress func(tool.MCPProgress)) tool.MCPReply {
	if g.Recheck(ctx) != nil {
		if ctx.Err() != nil {
			return tool.MCPReply{Failure: tool.MCPBeforeSend}
		}
		return tool.MCPReply{Failure: tool.MCPChanged}
	}
	var notify func(Progress)
	if progress != nil {
		notify = func(v Progress) { progress(tool.MCPProgress{Value: v.Value, Total: v.Total}) }
	}
	data, err := g.service.peer.call(ctx, g.revision, input.Definition().Identity().Tool, input.Arguments(), notify)
	switch err {
	case nil:
		r := tool.DecodeMCPReply(data)
		if r.Failure == tool.MCPUncertain {
			g.service.peer.close()
		}
		return r
	case RemoteError:
		return tool.MCPReply{Failure: tool.MCPRPCError}
	case BeforeSend, context.Canceled, context.DeadlineExceeded:
		return tool.MCPReply{Failure: tool.MCPBeforeSend}
	case DefinitionChanged:
		return tool.MCPReply{Failure: tool.MCPChanged}
	case Disconnected, Busy:
		return tool.MCPReply{Failure: tool.MCPUnavailable}
	default:
		return tool.MCPReply{Failure: tool.MCPUncertain}
	}
}
