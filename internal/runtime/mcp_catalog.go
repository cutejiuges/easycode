package runtime

import (
	"context"

	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/protocol"
	"easycode/internal/tool"
)

// MCPSource 只提供当前聊天激活下已共享的执行绑定。不存在该端口时完全沿用内置目录。
type MCPSource interface {
	Shared(domain.ProviderFamily, string) []tool.MCPBinding
	LoadView(context.Context) (protocol.MCPView, error)
	Manage(context.Context, protocol.MCPControl, func(func() bool) error) error
}

func (r *Runtime) captureCatalog(profile contextplan.ProviderProfile) (tool.CatalogSnapshot, error) {
	base := r.toolCatalogFor(profile.WorkMode())
	if r.mcp == nil || profile.WorkMode() != domain.WorkModeDefault {
		return base, nil
	}
	return base.WithMCP(r.mcp.Shared(profile.Family(), profile.Model()))
}

func (op *operation) sampleCatalog() tool.CatalogSnapshot {
	if op.catalog.Validate() == nil {
		return op.catalog
	}
	return op.session.toolCatalogFor(op.profile.WorkMode())
}

// 接纳之后仅能收缩。每个实例在同一复核点只检查一次，重做纯内存预检不重复触发外部动作。
func (op *operation) narrowCatalog(ctx context.Context, recheck bool) (bool, error) {
	catalog := op.sampleCatalog()
	tools := catalog.MCPBindings()
	if len(tools) == 0 {
		return false, nil
	}
	checked := make(map[tool.ContentDigest]bool)
	retained := tools[:0]
	for _, b := range tools {
		d := b.Dispatcher()
		if recheck {
			valid, ok := checked[b.Digest()]
			if !ok {
				valid = d.Recheck(ctx) == nil
				checked[b.Digest()] = valid
			}
			if !valid {
				continue
			}
		}
		select {
		case <-d.Invalidated():
			continue
		default:
		}
		retained = append(retained, b)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(retained) == len(tools) {
		return false, nil
	}
	next, err := catalog.WithMCP(retained)
	if err != nil {
		return false, err
	}
	op.catalog = next
	return true, nil
}
