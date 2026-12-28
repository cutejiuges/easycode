package mcp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"

	"easycode/internal/codec"
)

const negotiatedVersion = "2025-11-25"

type applicationInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type initializeParams struct {
	Protocol     string          `json:"protocolVersion"`
	Capabilities struct{}        `json:"capabilities"`
	Client       applicationInfo `json:"clientInfo"`
}

type listing struct {
	revision uint64
	changed  <-chan struct{}
	items    []json.RawMessage
}

func (r *rpcPeer) initialize(ctx context.Context, version string, revision uint64) error {
	if version == "" {
		return ProtocolFailure
	}
	p := initializeParams{Protocol: negotiatedVersion, Client: applicationInfo{Name: "easycode", Version: version}}
	params, err := codec.MarshalStable(p)
	if err != nil {
		return ProtocolFailure
	}
	m, err := r.exchange(ctx, "initialize", params, revision, "", nil)
	if err != nil {
		return err
	}
	var result struct {
		Protocol     string          `json:"protocolVersion"`
		Server       applicationInfo `json:"serverInfo"`
		Capabilities struct {
			Tools *struct {
				Changed json.RawMessage `json:"listChanged"`
			} `json:"tools"`
		} `json:"capabilities"`
	}
	if codec.UnmarshalExactFields(m.Result, &result) != nil || result.Protocol != negotiatedVersion || strings.TrimSpace(result.Server.Name) == "" || strings.TrimSpace(result.Server.Version) == "" || result.Capabilities.Tools == nil {
		return ProtocolFailure
	}
	if flag := string(result.Capabilities.Tools.Changed); flag != "" && flag != "true" && flag != "false" {
		return ProtocolFailure
	}
	return r.initialized(ctx)
}

// 发现与刷新复用相同的分页预算，每轮单独计费。旧目录在刷新开始时即失效。
func (r *rpcPeer) discover(ctx context.Context, version string, initial bool) (list listing, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return listing{}, Disconnected
	}
	if initial == r.connected || r.discovering || r.active != nil {
		r.mu.Unlock()
		return listing{}, Busy
	}
	r.discovering = true
	r.invalidateLocked()
	revision, changed := r.revision, r.changed
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.discovering = false
		if err == nil && (r.stopped || revision != r.revision) {
			err = DefinitionChanged
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			r.stopLocked()
		}
		if err != nil {
			list = listing{}
			if initial {
				r.stopLocked()
			}
		} else {
			r.connected = true
		}
	}()
	if initial {
		if err = r.initialize(ctx, version, revision); err != nil {
			return listing{}, err
		}
	}
	items, err := r.pages(ctx, revision)
	if err != nil {
		return listing{}, err
	}
	return listing{revision: revision, changed: changed, items: items}, nil
}

func (r *rpcPeer) pages(ctx context.Context, revision uint64) ([]json.RawMessage, error) {
	var items []json.RawMessage
	seen := make(map[string]bool)
	names := make(map[string]bool)
	params := []byte("{}")
	size := 0
	for range 16 {
		m, err := r.exchange(ctx, "tools/list", params, revision, "", nil)
		if err != nil {
			return nil, err
		}
		size += m.size
		var page struct {
			Tools []json.RawMessage `json:"tools"`
			Next  json.RawMessage   `json:"nextCursor"`
		}
		if size > 4<<20 || codec.UnmarshalExactFields(m.Result, &page) != nil || page.Tools == nil || len(items)+len(page.Tools) > 256 {
			return nil, ProtocolFailure
		}
		for _, item := range page.Tools {
			var tool struct {
				Name string `json:"name"`
			}
			if codec.UnmarshalExactFields(item, &tool) != nil || tool.Name == "" || names[tool.Name] {
				return nil, ProtocolFailure
			}
			names[tool.Name] = true
			items = append(items, item)
		}
		if page.Next == nil {
			return items, nil
		}
		var cursor string
		if page.Next[0] != '"' || codec.Unmarshal(page.Next, &cursor) != nil || len(cursor) > 4096 || seen[cursor] {
			return nil, ProtocolFailure
		}
		seen[cursor] = true
		params, err = codec.MarshalStable(struct {
			Cursor string `json:"cursor"`
		}{cursor})
		if err != nil {
			return nil, ProtocolFailure
		}
	}
	return nil, ProtocolFailure
}

type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Meta      struct {
		Token string `json:"progressToken"`
	} `json:"_meta"`
}

func (r *rpcPeer) call(ctx context.Context, revision uint64, name string, args []byte, progress func(Progress)) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	params := callParams{Name: name, Arguments: args}
	params.Meta.Token = rand.Text()
	raw, e := codec.MarshalStable(params)
	if e != nil {
		return nil, BeforeSend
	}
	m, e := r.exchange(ctx, "tools/call", raw, revision, params.Meta.Token, progress)
	if e != nil {
		return nil, e
	}
	return m.Result, nil
}
