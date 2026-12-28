//go:build darwin || linux

package mcp

import (
	"context"
	"sync/atomic"
)

// 复核只比对原有条目，不能让重新读取到的配置替换已批准对象。
func (d Declaration) recheck(ctx context.Context, loc Locations) error {
	if d.Problem != "" || d.entry.kind == 0 {
		return SourceChanged
	}
	inv, err := Load(ctx, loc)
	if err != nil {
		return err
	}
	if !inv.contains(d) {
		return SourceChanged
	}
	return nil
}

func (inv Inventory) contains(d Declaration) bool {
	for _, other := range inv.Servers {
		if other.ID == d.ID && other.Problem == "" && other.workspace == d.workspace && other.root == d.root && other.file == d.file && other.key == d.key {
			return true
		}
	}
	return false
}

// reviewKey 仅用于本次激活的确认接纳。展示文本和原始命令不能用于查找候选。
type reviewKey struct {
	activation string
	request    string
	generation uint64
	update     bool
}

type consent struct {
	key    reviewKey
	source Declaration
	used   atomic.Bool
}

func (c *consent) accept(ctx context.Context, loc Locations, key reviewKey) error {
	if c == nil || key != c.key || key.request == "" || key.activation == "" || !c.used.CompareAndSwap(false, true) {
		return DeniedDownload
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.source.recheck(ctx, loc)
}
