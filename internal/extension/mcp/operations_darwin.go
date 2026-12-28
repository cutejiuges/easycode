package mcp

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"easycode/internal/protocol"
)

func (o *Owner) prepareReview(ctx context.Context, c protocol.MCPControl, s *publication) (*review, error) {
	// 采集占用唯一待审位置，连接确认必须匹配下一代。断开完成清理后才会归还管理许可。
	if c.Action == protocol.MCPCollect && len(s.entries) >= 4 {
		return nil, Failure("mcp_connection_limit")
	}
	inv, err := Load(ctx, o.loc)
	if err != nil {
		return nil, err
	}
	for _, d := range inv.Servers {
		if d.ref() != c.Server || d.Problem != "" {
			continue
		}
		for _, entry := range s.entries {
			if entry.service.candidate.source.ID.Name == d.ID.Name {
				return nil, Busy
			}
		}
		for _, p := range o.installations(ctx, d) {
			if p.ref() == c.Program {
				return o.prepareLocal(ctx, c, d, p)
			}
		}
	}
	return nil, SourceChanged
}

func (o *Owner) prepareLocal(ctx context.Context, c protocol.MCPControl, d Declaration, p installation) (*review, error) {
	s, err := openStore(ctx, o.cache, o.loc, d, true)
	if err != nil {
		return nil, err
	}
	transferred := false
	defer func() {
		if !transferred {
			s.root.Close()
		}
	}()
	var state cacheIndex
	if d.packaged() {
		state, err = s.index(ctx)
		if err != nil {
			return nil, err
		}
	}
	details := []string{string(d.ID.Source) + " · " + d.ID.Name, "Runtime " + p.runtime.path, "Command " + strconv.Quote(d.spec.Command)}
	for i, arg := range d.spec.Args {
		details = append(details, fmt.Sprintf("argv[%d] %q", i, arg))
	}
	if c.Action != protocol.MCPCollect {
		if !d.packaged() || p.installer.path == "" {
			return nil, UnsupportedLaunch
		}
		action := protocol.MCPDownload
		if c.Action == protocol.MCPReviewUpdate {
			action = protocol.MCPUpdate
		}
		if (action == protocol.MCPUpdate) != (state.Selected != "" || state.Pending != "") {
			return nil, Expired
		}
		r := o.review(c, action)
		r.index = state
		r.download = &downloadReview{consent: consent{key: r.key, source: d}, interpreter: p.runtime, installer: p.installer}
		r.download.updates = make(chan protocol.MCPPreparation, 1)
		r.view.Progress = r.download.updates
		version := d.entry.version
		if version == "" || version == "latest" {
			version = "floating · pinned after first preparation"
		}
		details = append(details, "Distribution "+d.entry.distribution+" · "+version)
		origins := "registry.npmjs.org"
		if d.entry.kind == wheelPackage {
			origins = "pypi.org · files.pythonhosted.org"
		}
		r.view.Details = append(details, "Installer "+p.installer.path, "Host HTTPS · "+origins, "Queries candidates and dependencies. Sends names, versions and platform requirements. No credentials, workspace or service arguments.", "Network disabled for preparation tools and service. No install scripts or source builds.", "Private user cache and staging only · 512 packages · 128 MiB download · 512 MiB unpacked · 2 GiB shared · 120s", "A separate approval is required to start the service.")
		return r, nil
	}
	object := state.Pending
	if object == "" || c.Previous {
		object = state.Selected
	}
	if c.Previous && (object == "" || state.Pending == "") {
		return nil, Expired
	}
	r := o.review(c, protocol.MCPConnect)
	candidate := &launchCandidate{source: d, key: r.key, loc: o.loc, store: s, state: state}
	if err = candidate.collect(ctx, p.runtime, object); err != nil {
		return nil, err
	}
	r.launch = &connection{candidate: candidate}
	transferred = true
	r.view.Details = append(details, "No network · no workspace writes · no shell or child processes", "The service can read the following snapshots as soon as it starts.", "Runtime SHA-256 "+digestHex(candidate.view.programs[0].Hash))
	for _, in := range candidate.view.inputs {
		r.view.Details = append(r.view.Details, fmt.Sprintf("Read-only snapshot %s · %d entries · %d B · %s", in.target, len(in.items), in.size, digestHex(in.manifest.digest())))
	}
	if d.spec.ReadRoot == nil {
		r.view.Details = append(r.view.Details, "No workspace access")
	}
	if d.entry.kind == pythonScript || d.entry.kind == nodeScript {
		code := d.entry.codeRoot
		if code == "" {
			code = d.entry.entry
		}
		r.view.Details = append(r.view.Details, "Entry "+d.entry.entry, "Code "+code)
	}
	if candidate.content != nil {
		r.view.Details = append(r.view.Details, "Local package "+object, fmt.Sprintf("Entry %s · Distributions %d", candidate.content.Lock.Entry, len(candidate.content.Lock.Packages)))
		if state.Selected != "" && object != state.Selected {
			r.view.Details = append(r.view.Details, "Replaces "+state.Selected+" after successful discovery")
			previous, e := s.manifest(ctx, state.Selected)
			if e == nil {
				r.view.Details = append(r.view.Details, dependencyChanges(previous.Lock, candidate.content.Lock)...)
				previous.folder.Close()
			} else {
				r.view.Details = append(r.view.Details, "Previous copy cannot be verified. Review all packages below.")
			}
		}
		for _, dist := range candidate.content.Lock.Packages {
			r.view.Details = append(r.view.Details, dist.Name+"@"+dist.Version+" · "+dist.Digest)
		}
	}
	r.view.Details = append(r.view.Details, "Reconnect to recapture files. Disconnect removes the private mount. Cached packages remain.", "Starts locally and discovers tools. Nothing is shared with the model yet.")
	return r, nil
}

func (o *Owner) download(ctx context.Context, r *review) error {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	defer close(r.download.updates)
	s, err := openStore(ctx, o.cache, o.loc, r.download.source, false)
	if err != nil {
		return err
	}
	defer s.root.Close()
	if state, e := s.index(ctx); e != nil || state != r.index {
		return Expired
	}
	_, err = r.download.download(ctx, o.loc, r.key, s, r.index)
	return err
}

func (o *Owner) connect(ctx context.Context, r *review) (*catalogEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c := r.launch
	proc, e := c.candidate.start(ctx, r.key)
	if e != nil {
		return nil, e
	}
	c.peer = startPeer(proc)
	entry, e := c.discover(ctx, o.version, nil)
	if e == nil {
		e = c.candidate.selectConnected(ctx)
	}
	if e != nil {
		return nil, e
	}
	return entry, nil
}

func dependencyChanges(before, after packageLock) []string {
	type version struct{ name, release, digest, path string }
	index := make(map[version]bool)
	key := func(d distribution) version { return version{d.Name, d.Version, d.Digest, d.Location} }
	for _, d := range before.Packages {
		index[key(d)] = true
	}
	var changes []string
	for _, d := range after.Packages {
		if !index[key(d)] {
			changes = append(changes, "+ "+d.Name+"@"+d.Version+" · "+d.Digest)
		}
		delete(index, key(d))
	}
	for d := range index {
		changes = append(changes, "- "+d.name+"@"+d.release+" · "+d.digest)
	}
	slices.Sort(changes)
	if len(changes) == 0 {
		return []string{"No distribution changes"}
	}
	return changes
}
