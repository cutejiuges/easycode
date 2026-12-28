package mcp

import (
	"errors"
	"os"
	"strings"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/provider/testsupport"
)

func TestMCPPublication(t *testing.T) {
	ctx := t.Context()
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	dir := loc.Home + "/.config/easycode"
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(dir+"/mcp.json", []byte(`{"mcpServers":{"notes":{"command":"/usr/bin/true"}}}`), 0600) != nil {
		t.Fatal("setup")
	}
	base := testsupport.ToolCatalog(t)
	owner := func(service string) *Owner {
		o := StartOwner(loc, loc.Home, "test", nil, domain.ProviderOpenAI, "test", domain.ServiceID(service), base)
		t.Cleanup(func() {
			if err := o.Close(); err != nil {
				t.Error(err)
			}
		})
		return o
	}
	o := owner("first")
	v, err := o.LoadView(ctx)
	if err != nil || len(v.Servers) != 1 || len(v.Servers[0].Programs) != 1 {
		t.Fatal("missing program", v, err)
	}
	ref := v.Servers[0].Ref
	apply := func(publish func() bool) error {
		if !publish() {
			return Expired
		}
		return nil
	}
	c := protocol.MCPControl{Activation: v.Activation, Server: ref, Expected: v.Generation, Action: protocol.MCPCollect, Program: v.Servers[0].Programs[0].Ref}
	// 换绑后旧连接仍占有资源，直到用户断开。不能按新声明的引用再开一个同名服务。
	slots := o.state.Load().entries
	for _, name := range []string{"a", "b", "c", "d"} {
		slots[name] = &catalogEntry{service: &connection{candidate: &launchCandidate{source: Declaration{ID: ServerID{User, name}}}}}
	}
	reject := func(func() bool) error { return Expired }
	full := o.Manage(ctx, c, reject)
	delete(slots, "d")
	slots["c"].service.candidate.source.ID.Name = "notes"
	rebound := o.Manage(ctx, c, reject)
	clear(slots)
	if full != Failure("mcp_connection_limit") || rebound != Busy {
		t.Fatal("unexpected launch admission", full, rebound)
	}
	if err = o.Manage(ctx, c, apply); err != nil {
		t.Fatal(err)
	}
	s := o.state.Load()
	stale := c
	if o.Manage(ctx, stale, apply) != Expired {
		t.Fatal("expired generation accepted")
	}
	c.Expected, c.Program, c.Confirmation, c.Action = s.generation, "", s.pending.view.Ref, protocol.MCPDownload
	if o.Manage(ctx, c, apply) != Expired || owner("second").Manage(ctx, c, apply) != Expired {
		t.Fatal("transferred review")
	}
	// 放弃确认已经消费了候选，即使宿主拒绝发布也不能等到下一次管理操作才回收。
	root := s.pending.launch.candidate.store.root
	c.Action = protocol.MCPDiscard
	if o.Manage(ctx, c, reject) != Expired {
		t.Fatal("discard accepted after rejection")
	}
	if _, err = root.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatal("discard retained the launch candidate", err)
	}
	stale.Expected = s.generation
	if err = o.Manage(ctx, stale, apply); err != nil {
		t.Fatal(err)
	}
	s = o.state.Load()
	c.Expected = s.generation
	// 将已采集的对象交给清单，模拟发现成功，验证并发候选发布而不启动服务。
	peer, read, send := connectTest(t)
	s.pending.launch.peer = peer
	peer.mu.Lock()
	peer.connected = true
	entry := &catalogEntry{service: s.pending.launch, revision: peer.revision, changed: peer.changed}
	peer.mu.Unlock()
	s.pending = nil
	for _, b := range testsupport.MCPTools(t).MCPBindings() {
		d := b.Definition()
		entry.tools = append(entry.tools, discovered{definition: d, view: protocol.MCPTool{Name: d.Identity().Tool}})
	}
	s.entries[ref] = entry
	c.Action, c.Confirmation, c.Items = protocol.MCPReviewShare, "", []uint16{1}
	var pending func() bool
	err = o.Manage(ctx, c, func(f func() bool) error { pending = f; return nil })
	if err != nil {
		t.Fatal(err)
	}
	c.Items = []uint16{0, 2}
	if err = o.Manage(ctx, c, apply); err != nil || pending() {
		t.Fatal("stale draft won", err)
	}
	v, err = o.LoadView(ctx)
	if err != nil || v.Shared != 0 || !strings.Contains(v.Target, "first") {
		t.Fatal("premature disclosure", err)
	}
	c.Action, c.Items, c.Confirmation, c.Expected = protocol.MCPShare, nil, v.Review.Ref, v.Generation
	if err = o.Manage(ctx, c, apply); err != nil {
		t.Fatal(err)
	}
	active := o.Shared(domain.ProviderOpenAI, "test")
	if len(active) != 2 || len(o.Shared(domain.ProviderOpenAI, "other")) != 0 || o.Manage(ctx, c, apply) != Expired {
		t.Fatal("invalid grant")
	}
	c.Action, c.Confirmation, c.Expected = protocol.MCPRevoke, "", c.Expected+1
	if err = o.Manage(ctx, c, apply); err != nil || active[0].Dispatcher().Recheck(ctx) != DefinitionChanged || len(o.Shared(domain.ProviderOpenAI, "test")) != 0 {
		t.Fatal("revoke", err)
	}
	c.Action, c.Items, c.Expected = protocol.MCPReviewShare, []uint16{0}, c.Expected+1
	if err = o.Manage(ctx, c, apply); err != nil {
		t.Fatal(err)
	}
	c.Action, c.Items, c.Confirmation, c.Expected = protocol.MCPShare, nil, o.state.Load().pending.view.Ref, c.Expected+1
	if err = o.Manage(ctx, c, apply); err != nil {
		t.Fatal(err)
	}
	// 以管道已读到请求作为屏障。面板看到来源消失后，放回原文件也不能复活共享。
	done := make(chan error, 1)
	go func() {
		_, e := peer.call(ctx, entry.revision, "empty", []byte("{}"), nil)
		done <- e
	}()
	req := read()
	path := dir + "/mcp.json"
	if err = os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	v, err = o.LoadView(ctx)
	if err != nil || os.Rename(path+".away", path) != nil {
		t.Fatal("reload", err)
	}
	send(`"id":` + string(req.ID) + `,"result":{"content":[]}`)
	if err = <-done; err != nil || v.Shared != 0 || len(o.Shared(domain.ProviderOpenAI, "test")) != 0 {
		t.Fatal("source withdrawal must preserve only the sent call", err, v.Shared)
	}
	<-peer.done
}
