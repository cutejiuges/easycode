package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// Owner 的提交只交换已准备的内存状态。管理操作由交互宿主的独占许可串行化。
type Owner struct {
	loc                                       Locations
	cache, version, model, activation, target string
	family                                    domain.ProviderFamily
	search                                    []string
	base                                      tool.CatalogSnapshot
	state                                     atomic.Pointer[publication]
}

type publication struct {
	generation uint64
	entries    map[string]*catalogEntry
	pending    *review
}

type review struct {
	view     protocol.MCPReview
	key      reviewKey
	download *downloadReview
	index    cacheIndex
	launch   *connection
	share    *catalogEntry
	used     atomic.Bool
}

func (r *review) close() error {
	if r != nil && r.launch != nil {
		// 管理许可串行移交所有权，清理后不再让旧确认持有卷和缓存句柄。
		c := r.launch
		r.launch = nil
		return c.close()
	}
	return nil
}

func identity(value string) string { return digestHex(sha256.Sum256([]byte(value))) }

// StartOwner 创建新的激活身份，不加载配置或创建缓存。
func StartOwner(loc Locations, cache, version string, search []string, family domain.ProviderFamily, model string, endpoint domain.ServiceID, base tool.CatalogSnapshot) *Owner {
	o := &Owner{loc: loc, cache: cache, version: version, search: slices.Clone(search), family: family, model: model, target: fmt.Sprintf("%s · %s · endpoint %.12s", family, model, endpoint), base: base, activation: identity(rand.Text())[:32]}
	o.state.Store(&publication{generation: 1, entries: make(map[string]*catalogEntry)})
	return o
}

func (o *Owner) Close() error {
	state := o.state.Swap(nil)
	if state == nil {
		return nil
	}
	err := state.pending.close()
	for _, entry := range state.entries {
		err = errors.Join(err, entry.service.close())
	}
	return err
}

func (s *publication) bindings() []tool.MCPBinding {
	var out []tool.MCPBinding
	for _, entry := range s.entries {
		if entry.grant != nil && entry.grant.valid() {
			out = append(out, entry.selected...)
		}
	}
	return out
}

func (o *Owner) Shared(family domain.ProviderFamily, model string) []tool.MCPBinding {
	s := o.state.Load()
	if s == nil || family != o.family || model != o.model {
		return nil
	}
	return s.bindings()
}

func (o *Owner) usage(state *publication) (int, int, int, error) {
	items := state.bindings()
	if len(items) == 0 {
		return 0, 0, 0, nil
	}
	c, err := o.base.WithMCP(items)
	if err != nil {
		return 0, 0, 0, Failure("mcp_selection_limit_or_collision")
	}
	a, _ := c.View(domain.ProviderAnthropic)
	b, _ := c.View(domain.ProviderOpenAI)
	return len(items), a.MCPBytes(), b.MCPBytes(), nil
}

func (o *Owner) review(c protocol.MCPControl, action protocol.MCPAction) *review {
	ref := identity(rand.Text())[:32]
	return &review{key: reviewKey{activation: o.activation, request: ref, generation: c.Expected + 1, update: action == protocol.MCPUpdate}, view: protocol.MCPReview{Server: c.Server, Ref: ref, Action: action}}
}

func (o *Owner) reviewShare(ctx context.Context, c protocol.MCPControl, s *publication, entry *catalogEntry) (*review, error) {
	if entry == nil || closed(entry.changed) || entry.service.recheck(ctx) != nil {
		return nil, DefinitionChanged
	}
	r := o.review(c, protocol.MCPShare)
	r.view.Items = slices.Clone(c.Items)
	updated := *entry
	updated.grant = &selection{service: entry.service, revision: entry.revision, changed: entry.changed}
	updated.selected = nil
	parts := entry.service.candidate.trust()
	parts += fmt.Sprint(r.key, entry.revision, c.Server, c.Items)
	for _, index := range c.Items {
		if int(index) >= len(entry.tools) || entry.tools[index].view.Disabled != "" {
			return nil, DefinitionChanged
		}
		parts += string(entry.tools[index].definition.Digest())
	}
	digest := tool.NewContentDigest([]byte(parts))
	previous := make(map[string]bool)
	for _, b := range entry.selected {
		previous[b.Definition().Identity().Tool] = true
	}
	for _, index := range c.Items {
		d := entry.tools[index].definition
		binding, err := tool.NewMCPBinding(d, digest, updated.grant)
		if err != nil {
			return nil, err
		}
		updated.selected = append(updated.selected, binding)
		mark := "+ "
		if previous[d.Identity().Tool] {
			mark = "Keep "
			delete(previous, d.Identity().Tool)
		}
		r.view.Details = append(r.view.Details, mark+d.Identity().Tool+" → "+d.Identity().ModelName(), d.Description(), string(d.InputSchema()))
	}
	for _, name := range slices.Sorted(maps.Keys(previous)) {
		r.view.Details = append(r.view.Details, "Remove "+name)
	}
	candidate := publication{entries: maps.Clone(s.entries)}
	candidate.entries[c.Server] = &updated
	total, a, b, e := o.usage(&candidate)
	if e != nil {
		return nil, e
	}
	r.view.Details = append([]string{fmt.Sprintf("%s · %s · %d/64 tools · Messages %d/262144 B · Responses %d/262144 B", o.family, o.model, total, a, b)}, r.view.Details...)
	r.share = &updated
	return r, nil
}

func (o *Owner) Manage(ctx context.Context, c protocol.MCPControl, publish func(func() bool) error) error {
	err := o.manage(ctx, c, publish)
	var reason Failure
	if err == nil {
		return nil
	}
	if errors.As(err, &reason) {
		return reason
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return Unavailable
}

func (o *Owner) manage(ctx context.Context, c protocol.MCPControl, publish func(func() bool) error) error {
	s := o.state.Load()
	if c.Validate() != nil || s == nil || c.Activation != o.activation || s.generation != c.Expected || ctx.Err() != nil {
		return Expired
	}
	next := &publication{generation: s.generation + 1, entries: maps.Clone(s.entries)}
	entry := s.entries[c.Server]
	old := s.pending
	var err error
	if c.Confirmation != "" {
		if old == nil || old.view.Ref != c.Confirmation || old.view.Server != c.Server || old.key.generation != s.generation || old.view.Action != c.Action && c.Action != protocol.MCPDiscard || !old.used.CompareAndSwap(false, true) {
			return Expired
		}
	}
	if c.Confirmation == "" && old != nil && !old.used.Load() && c.Action != protocol.MCPDisconnect && c.Action != protocol.MCPRevoke {
		return Busy
	}
	switch c.Action {
	case protocol.MCPReviewDownload, protocol.MCPReviewUpdate, protocol.MCPCollect:
		if entry != nil {
			return Busy
		}
		next.pending, err = o.prepareReview(ctx, c, s)
	case protocol.MCPDownload, protocol.MCPUpdate:
		err = o.download(ctx, old)
	case protocol.MCPConnect:
		next.entries[c.Server], err = o.connect(ctx, old)
		if err != nil {
			return errors.Join(err, old.close())
		}
	case protocol.MCPRefresh:
		if entry == nil || entry.service.recheck(ctx) != nil {
			return SourceChanged
		}
		next.entries[c.Server], err = entry.service.discover(ctx, o.version, entry)
		if err == nil {
			err = entry.service.recheck(ctx)
		}
	case protocol.MCPReviewShare:
		next.pending, err = o.reviewShare(ctx, c, s, entry)
	case protocol.MCPShare:
		if entry == nil || old.share.grant.Recheck(ctx) != nil {
			return DefinitionChanged
		}
		next.entries[c.Server] = old.share
	case protocol.MCPRevoke:
		if entry == nil {
			return Expired
		}
		copy := *entry
		copy.grant = nil
		copy.selected = nil
		next.entries[c.Server] = &copy
	case protocol.MCPDisconnect:
		if entry == nil {
			return Expired
		}
		delete(next.entries, c.Server)
	case protocol.MCPDiscard:
	default:
		return Expired
	}
	if err != nil {
		return err
	}
	updated := next.entries[c.Server]
	err = publish(func() bool {
		if ctx.Err() != nil || updated != nil && c.Action != protocol.MCPRevoke && closed(updated.changed) {
			return false
		}
		if !o.state.CompareAndSwap(s, next) {
			return false
		}
		if entry != nil && entry.grant != nil && entry != updated {
			entry.grant.revoked.Store(true)
		}
		return true
	})
	if err != nil {
		// 启动和放弃都已消费同一份候选，发布失败时不能把所有权退回已失效的确认。
		if c.Action == protocol.MCPConnect || c.Action == protocol.MCPDiscard {
			return errors.Join(err, old.close())
		}
		return errors.Join(err, next.pending.close())
	}
	if c.Action != protocol.MCPConnect {
		err = old.close()
	}
	if c.Action == protocol.MCPDisconnect {
		err = errors.Join(err, entry.service.close())
	}
	return err
}
