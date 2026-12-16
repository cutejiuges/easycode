// Package hook 实现有界本地检查配置与严格输出解析。
package hook

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/extension"
	"easycode/internal/extension/localfile"
)

// Loader 只在显式 Load 时捕获配置；不持有可变全局或 watcher。
type Loader struct {
	beforeOpen func(string)
	afterRead  func()
}

func NewLoader() *Loader { return &Loader{} }

// Load 获取用户与项目两个来源，不主动查找插件。
func (l *Loader) Load(ctx context.Context, workspace, home string) (domain.HookSnapshot, error) {
	s, _, err := l.Capture(ctx, workspace, home, nil)
	return s, err
}

// Capture 只读取已选择的插件绑定，按来源隔离错误；重载调用方必须拒绝任何失败的候选。
func (l *Loader) Capture(ctx context.Context, workspace, home string, plugins []extension.PluginHook) (domain.HookSnapshot, []string, error) {
	if l == nil || ctx == nil || !filepath.IsAbs(workspace) || !filepath.IsAbs(home) {
		return domain.HookSnapshot{}, nil, domain.HookConfigInvalid
	}
	var declarations []domain.HookDeclaration
	var diagnostics []domain.HookDiagnostic
	var user localfile.Identity
	var eligible bool
	for _, source := range []struct {
		kind       domain.HookSource
		path, root string
	}{
		{domain.HookSourceUser, filepath.Join(home, ".config", "easycode", "hooks.json"), home},
		{domain.HookSourceProject, filepath.Join(workspace, ".easycode", "hooks.json"), workspace},
	} {
		data, private, err := l.read(ctx, source.path, source.root)
		if ctx.Err() != nil {
			return domain.HookSnapshot{}, nil, ctx.Err()
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if source.kind == domain.HookSourceUser {
			user, eligible = data.Identity, private
		} else if data.Identity == user {
			eligible = false
		}
		var ds []domain.HookDeclaration
		if err == nil {
			ds, err = decodeConfig(source.kind, data.Bytes)
		}
		if err != nil {
			diagnostics = append(diagnostics, domain.HookDiagnostic{Source: source.kind, Code: domain.HookConfigInvalid})
			continue
		}
		declarations = append(declarations, ds...)
	}
	var invalid []string
	for _, plugin := range plugins {
		data, err := plugin.Read(ctx)
		if ctx.Err() != nil {
			return domain.HookSnapshot{}, nil, ctx.Err()
		}
		if data.Identity == user {
			eligible = false
		}
		var ds []domain.HookDeclaration
		if err == nil {
			ds, err = decodeSource(domain.HookSourcePlugin, plugin.ID, data.Bytes)
		}
		if err != nil || len(declarations)+len(ds) > domain.MaxHooks {
			invalid = append(invalid, plugin.ID)
			continue
		}
		declarations = append(declarations, ds...)
	}
	if eligible && len(diagnostics) == 0 {
		for i := range declarations {
			declarations[i].Delegatable = declarations[i].FileApprovalOnly()
		}
	}
	s, err := domain.NewHookSnapshot(declarations, diagnostics)
	return s, invalid, err
}

// read 的权限、归属、身份和正文全部来自同一已打开描述符。
func (l *Loader) read(ctx context.Context, path, root string) (localfile.Content, bool, error) {
	opts := localfile.Options{RejectWritableFrom: root, Consistent: true, BeforeOpen: l.beforeOpen, AfterRead: l.afterRead}
	f, err := localfile.Open(ctx, path, false, opts)
	if err != nil {
		return localfile.Content{}, false, err
	}
	defer f.Close()
	private := privateSource(f)
	c, err := localfile.ReadOpened(ctx, f, domain.MaxHookConfigBytes, opts)
	return c, private && err == nil && privateSource(f), err
}

type configFile struct {
	Hooks configEvents `json:"hooks"`
}
type configEvents struct {
	PreToolUse         []configGroup           `json:"PreToolUse,omitempty"`
	PostToolUse        []configGroup           `json:"PostToolUse,omitempty"`
	PostToolUseFailure []configGroup           `json:"PostToolUseFailure,omitempty"`
	Stop               []configUnfilteredGroup `json:"Stop,omitempty"`
	PreCompact         []configGroup           `json:"PreCompact,omitempty"`
	PostCompact        []configGroup           `json:"PostCompact,omitempty"`
	SessionStart       []configGroup           `json:"SessionStart,omitempty"`
	UserPromptSubmit   []configUnfilteredGroup `json:"UserPromptSubmit,omitempty"`
	PermissionRequest  []configGroup           `json:"PermissionRequest,omitempty"`
	SessionEnd         []configGroup           `json:"SessionEnd,omitempty"`
	Notification       []configGroup           `json:"Notification,omitempty"`
	StopFailure        []configGroup           `json:"StopFailure,omitempty"`
	Interrupt          []configGroup           `json:"Interrupt,omitempty"`
	PreModelRequest    []configGroup           `json:"PreModelRequest,omitempty"`
	PostModelRequest   []configGroup           `json:"PostModelRequest,omitempty"`
}
type configGroup struct {
	Matcher string          `json:"matcher"`
	Hooks   []configCommand `json:"hooks"`
}
type configUnfilteredGroup struct {
	Hooks []configCommand `json:"hooks"`
}

func (v *configUnfilteredGroup) UnmarshalJSON(b []byte) error {
	type fields configUnfilteredGroup
	var f fields
	if codec.DecodeObject(b, &f, "hooks") != nil || len(f.Hooks) == 0 {
		return domain.HookConfigInvalid
	}
	*v = configUnfilteredGroup(f)
	return nil
}

func unfilteredGroups(groups []configUnfilteredGroup) []configGroup {
	out := make([]configGroup, len(groups))
	for index, group := range groups {
		out[index] = configGroup{Hooks: group.Hooks}
	}
	return out
}

type configCommand struct {
	ID       string                     `json:"id"`
	Type     string                     `json:"type"`
	Command  string                     `json:"command"`
	Timeout  *int                       `json:"timeout,omitempty"`
	Async    *bool                      `json:"async,omitempty"`
	Feedback *domain.HookFeedbackPolicy `json:"feedback,omitempty"`
}

func (v *configEvents) UnmarshalJSON(b []byte) error {
	type fields configEvents
	var f fields
	if codec.DecodeObject(b, &f) != nil {
		return domain.HookConfigInvalid
	}
	*v = configEvents(f)
	return nil
}
func (v *configGroup) UnmarshalJSON(b []byte) error {
	type fields configGroup
	var f fields
	if codec.DecodeObject(b, &f, "matcher", "hooks") != nil || len(f.Hooks) == 0 {
		return domain.HookConfigInvalid
	}
	*v = configGroup(f)
	return nil
}
func (v *configCommand) UnmarshalJSON(b []byte) error {
	type fields configCommand
	var f fields
	if codec.DecodeObject(b, &f, "id", "type", "command") != nil {
		return domain.HookConfigInvalid
	}
	*v = configCommand(f)
	return nil
}

type normalizedCommand struct {
	ID       string                    `json:"id"`
	Command  string                    `json:"command"`
	Timeout  int                       `json:"timeout"`
	Feedback domain.HookFeedbackPolicy `json:"feedback"`
	Async    bool                      `json:"async,omitempty"`
}
type normalizedGroup struct {
	Event domain.HookEvent    `json:"event"`
	Scope domain.HookScope    `json:"scope"`
	Hooks []normalizedCommand `json:"hooks"`
}

func decodeConfig(source domain.HookSource, b []byte) ([]domain.HookDeclaration, error) {
	return decodeSource(source, "", b)
}

func decodeSource(source domain.HookSource, pluginID string, b []byte) ([]domain.HookDeclaration, error) {
	if codec.ValidateBoundedJSON(b, domain.MaxHookConfigBytes, 12, true) != nil {
		return nil, domain.HookConfigInvalid
	}
	var f configFile
	if codec.DecodeObject(b, &f, "hooks") != nil {
		return nil, domain.HookConfigInvalid
	}
	normalized := make([]normalizedGroup, 0, len(f.Hooks.PreToolUse))
	seen := make(map[string]bool)
	count := 0
	for _, phase := range []struct {
		event  domain.HookEvent
		groups []configGroup
	}{
		{domain.HookPreToolUse, f.Hooks.PreToolUse},
		{domain.HookPostToolUse, f.Hooks.PostToolUse},
		{domain.HookPostToolUseFailure, f.Hooks.PostToolUseFailure},
		{domain.HookStop, unfilteredGroups(f.Hooks.Stop)},
		{domain.HookPreCompact, f.Hooks.PreCompact},
		{domain.HookPostCompact, f.Hooks.PostCompact},
		{domain.HookSessionStart, f.Hooks.SessionStart},
		{domain.HookUserPromptSubmit, unfilteredGroups(f.Hooks.UserPromptSubmit)},
		{domain.HookPermissionRequest, f.Hooks.PermissionRequest},
		{domain.HookSessionEnd, f.Hooks.SessionEnd},
		{domain.HookNotification, f.Hooks.Notification},
		{domain.HookStopFailure, f.Hooks.StopFailure},
		{domain.HookInterrupt, f.Hooks.Interrupt},
		{domain.HookPreModelRequest, f.Hooks.PreModelRequest},
		{domain.HookPostModelRequest, f.Hooks.PostModelRequest},
	} {
		for _, g := range phase.groups {
			scope, err := domain.ParseHookScope(phase.event, g.Matcher)
			if err != nil {
				return nil, err
			}
			n := normalizedGroup{Event: phase.event, Scope: scope, Hooks: make([]normalizedCommand, 0, len(g.Hooks))}
			for _, h := range g.Hooks {
				count++
				timeout := 5
				if phase.event == domain.HookSessionEnd {
					if h.Async != nil {
						return nil, domain.HookConfigInvalid
					}
					timeout = 1
				}
				if h.Timeout != nil {
					timeout = *h.Timeout
				}
				feedback := domain.HookFeedbackNone
				if h.Feedback != nil {
					feedback = *h.Feedback
				}
				if h.Type != "command" || seen[h.ID] || count > domain.MaxHooksPerSource {
					return nil, domain.HookConfigInvalid
				}
				seen[h.ID] = true
				n.Hooks = append(n.Hooks, normalizedCommand{h.ID, h.Command, timeout, feedback, h.Async != nil && *h.Async})
			}
			normalized = append(normalized, n)
		}
	}
	canonical, err := codec.MarshalStable(normalized)
	if err != nil {
		return nil, domain.HookConfigInvalid
	}
	revision := domain.HookDigest(canonical)
	out := make([]domain.HookDeclaration, 0, count)
	for _, g := range normalized {
		for _, h := range g.Hooks {
			ref := domain.HookReference{Event: g.Event, Feedback: h.Feedback, Source: source, PluginID: pluginID, Revision: revision, ID: h.ID, TimeoutSeconds: h.Timeout, Async: h.Async}
			d, err := domain.NewHookCommand(ref, g.Scope, h.Command)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	return out, nil
}
