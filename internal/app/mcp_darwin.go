package app

import (
	"os"
	"path/filepath"

	"easycode/internal/config"
	"easycode/internal/domain"
	"easycode/internal/extension/mcp"
	"easycode/internal/runtime"
	"easycode/internal/tool"
)

func attachMCP(cwd string, plan chatPlan, endpoint domain.ServiceID, base tool.CatalogSnapshot, paths dataPaths, cfg *config.Config) (runtime.MCPSource, func() error) {
	if !plan.interactive {
		return nil, nil
	}
	home, e := os.UserHomeDir()
	cache, err := os.UserCacheDir()
	if e != nil || err != nil {
		return nil, nil
	}
	loc := mcp.Locations{Home: home, Workspace: cwd, SessionRoot: paths.sessionRoot, CatalogPath: paths.catalogPath}
	loc.ConfigPath, loc.ConfigFile = cfg.SourceFileIdentity()
	source := mcp.StartOwner(loc, cache, Version, filepath.SplitList(os.Getenv("PATH")), plan.profile.Family(), plan.profile.Model(), endpoint, base)
	return source, source.Close
}
