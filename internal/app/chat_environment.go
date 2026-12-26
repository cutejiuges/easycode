package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"

	"easycode/internal/context/projectinstructions"
	"easycode/internal/domain"
	"easycode/internal/extension"
	"easycode/internal/extension/plugin"
	"easycode/internal/extension/skill"
	"easycode/internal/fault"
	chatRuntime "easycode/internal/runtime"
	"easycode/internal/session"
	"easycode/internal/session/artifact"
	"easycode/internal/tool/builtin"
)

// chatEnvironment 由终端宿主持有，直到最后一个借用它的会话完成清理。
type chatEnvironment struct {
	instructions *domain.ProjectInstructionsSnapshot
	roots        *chatRoots
	extensions   *chatExtensions
}

type chatRoots struct {
	repository *session.Repository
	layout     *artifact.Layout
	workspace  *builtin.Workspace
	reviewOnce sync.Once
	diff       *builtin.WorkspaceGitDiff
}

type chatExtensions struct {
	skills *skill.Local
	owner  *plugin.Sources
	views  []domain.PluginListEntry
	hooks  *chatRuntime.HookCatalog
}

func projectInstructionSnapshot(cwd string, environment *chatEnvironment) (domain.ProjectInstructionsSnapshot, error) {
	if environment != nil && environment.instructions != nil {
		return *environment.instructions, nil
	}
	loader, err := projectinstructions.NewLoader(projectinstructions.DefaultMaxBytes)
	if err != nil {
		return domain.ProjectInstructionsSnapshot{}, fault.New(fault.CodeProjectInstructionsRead, "project instruction loader is invalid")
	}
	snapshot, err := loader.Load(cwd)
	if err == nil && environment != nil {
		environment.instructions = &snapshot
	}
	return snapshot, err
}

func acquireChatRoots(ctx context.Context, dataRoot, cwd string, environment *chatEnvironment, cleanup *resourceCleanup) (*chatRoots, error) {
	if environment != nil && environment.roots != nil {
		if err := environment.roots.layout.Check(ctx); err != nil {
			return nil, fault.New(fault.CodeInvalidConfiguration, "unsafe_storage_layout")
		}
		return environment.roots, nil
	}
	r := &chatRoots{}
	cleanup.add(func() error {
		if environment != nil && environment.roots == r {
			return nil
		}
		return r.close()
	})
	var err error
	if r.repository, err = session.OpenOrCreateRepository(dataRoot); err != nil {
		return nil, err
	}
	if r.layout, err = openCommandArtifactBoundary(ctx, r.repository.RootPath(), cwd); err != nil {
		return nil, err
	}
	if r.workspace, err = builtin.OpenWorkspace(cwd); err != nil {
		return nil, fault.New(fault.CodeInvalidConfiguration, "workspace is unavailable")
	}
	storage, storageErr := r.repository.InspectRoot()
	workspace, workspaceErr := r.workspace.InspectRoot()
	if storageErr != nil || workspaceErr != nil || r.layout.CheckRoots(storage, workspace) != nil {
		return nil, fault.New(fault.CodeInvalidConfiguration, "unsafe_storage_layout")
	}
	if environment != nil {
		environment.roots = r
	}
	return r, nil
}

// 首次装配交互聊天时建立查询，切换会话仍与旧操作共享准入和最终清理状态。
func (r *chatRoots) review() *builtin.WorkspaceGitDiff {
	r.reviewOnce.Do(func() {
		r.diff = builtin.NewWorkspaceGitDiff(r.workspace, r.layout.CheckSource)
	})
	return r.diff
}

func (r *chatRoots) close() error {
	if r == nil {
		return nil
	}
	// 使用者均已退出。即使面板先关闭、消息已过期，也不能丢掉进程清理失败。
	var reviewErr error
	if r.diff != nil {
		reviewErr = r.diff.CleanupError()
	}
	return errors.Join(reviewErr, r.workspace.Close(), r.layout.Close(), r.repository.Close())
}

// 借用终端已发布的扩展。首次装配让工具和输入共享尚未加载的同一个技能源。
func (e *chatEnvironment) chatSources() (*chatExtensions, *skill.Local) {
	if e != nil && e.extensions != nil {
		return e.extensions, e.extensions.skills
	}
	return nil, skill.NewLocal()
}

func loadChatExtensions(ctx context.Context, source *skill.Local, layout *artifact.Layout, cwd string, options chatResourceHooks, cleanup *resourceCleanup) (*chatExtensions, error) {
	pluginOptions := options.pluginOptions
	pluginOptions.Boundary = layout.CheckSource
	pluginSources := plugin.NewSources(pluginOptions)
	cleanup.addWait(pluginSources.Close)
	pluginCWD := options.pluginCWD
	if pluginCWD == "" {
		pluginCWD = cwd
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	pluginViews, contributions, err := pluginSources.Load(ctx, pluginCWD, options.pluginDirs)
	if err != nil {
		return nil, err
	}
	files := pluginSources.HookFiles()
	load := options.loadHooks
	capture := func(ctx context.Context) (domain.HookSnapshot, []string, error) {
		return loadChatHookSnapshot(ctx, cwd, home, files, load)
	}
	initial, invalid, err := capture(ctx)
	if err != nil {
		return nil, err
	}
	// 配置错误隔离整个插件，禁止先发布其技能再仅丢弃有问题的检查。
	for i, v := range pluginViews {
		if slices.Contains(invalid, v.ID) {
			pluginViews[i].Code = "plugin_hooks_invalid"
		}
	}
	contributions = slices.DeleteFunc(contributions, func(c extension.Contribution) bool {
		return slices.Contains(invalid, c.Source.Directory)
	})
	if err := source.Load(ctx, cwd, home, contributions, pluginViews); err != nil {
		return nil, err
	}
	summaries := source.PluginSummaries()
	for _, summary := range summaries {
		if summary.RootInvalid {
			invalid = append(invalid, summary.ID)
		}
	}
	files = slices.DeleteFunc(files, func(f extension.PluginHook) bool { return slices.Contains(invalid, f.ID) })
	ds := slices.DeleteFunc(initial.Declarations(), func(d domain.HookDeclaration) bool { return slices.Contains(invalid, d.Reference.PluginID) })
	initial, err = domain.NewHookSnapshot(ds, initial.Diagnostics())
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(files))
	for _, f := range files {
		counts[f.ID] = 0
	}
	for _, d := range ds {
		if id := d.Reference.PluginID; id != "" {
			counts[id]++
		}
	}
	views, err := pluginList(pluginViews, summaries, counts)
	if err != nil {
		return nil, err
	}
	hooks := chatRuntime.NewHookCatalog(initial, capture)
	return &chatExtensions{skills: source, owner: pluginSources, views: views, hooks: hooks}, nil
}

func (e *chatEnvironment) close() error {
	var err error
	if e.extensions != nil {
		err = e.extensions.owner.Close(context.Background())
	}
	return errors.Join(err, e.roots.close())
}
