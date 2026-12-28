//go:build !darwin

package app

import (
	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/runtime"
	"easycode/internal/tool"
)

// 未验证操作系统隔离时，聊天实例只保留历史读取能力。
func attachMCP(string, chatPlan, domain.ServiceID, tool.CatalogSnapshot, dataPaths, *config.Config) (runtime.MCPSource, func() error) {
	return nil, nil
}
