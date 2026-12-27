// Package app 负责装配应用依赖和管理顶层生命周期。
package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/charmbracelet/x/term"

	"easycode/internal/config"
	"easycode/internal/extension/plugin"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/session"
	"easycode/internal/tui"
)

const Version = "0.0.0-dev"

const shutdownTimeout = 5 * time.Second

// Options 描述应用入口参数，避免入口层直接依赖具体实现细节。
type Options struct {
	ShowVersion        bool
	Mode               headless.Mode
	Prompt             string
	ConfigPath         string
	Profile            string
	ResumeThreadID     string
	ContinueSession    bool
	SessionDataRoot    string
	SessionCatalogPath string
	PluginDirs         []string
	Input              io.Reader
	Output             io.Writer
}

type dataPaths struct {
	sessionRoot string
	catalogPath string
}

// Run 根据入口参数运行交互或 headless 宿主并返回稳定结果。
func Run(ctx context.Context, options Options) Outcome {
	if options.Output == nil {
		return runtimeFailure(fault.New(fault.CodeTurnFailed, "output is required"))
	}
	if err := plugin.ValidateDirectories(options.PluginDirs); err != nil {
		return usageFailure(err.Error())
	}
	options.PluginDirs = append([]string(nil), options.PluginDirs...)
	if options.ShowVersion {
		_, err := fmt.Fprintf(options.Output, "easycode %s\n", Version)
		if err != nil {
			return runtimeFailure(fault.New(fault.CodeTurnFailed, "write version output failed"))
		}
		return Outcome{Class: ExitSuccess}
	}
	if options.ContinueSession && options.ResumeThreadID != "" {
		return usageFailure("--resume and --continue are mutually exclusive")
	}
	if options.Mode != headless.ModeInteractive && options.Mode != headless.ModeText &&
		options.Mode != headless.ModeJSON && options.Mode != headless.ModeStreamJSON {
		return runtimeFailure(fault.New(fault.CodeTurnFailed, "application mode is invalid"))
	}
	if options.Mode == headless.ModeText || options.Mode == headless.ModeJSON {
		if err := headless.ValidateResolvedPrompt(options.Prompt); err != nil {
			return usageFailure(err.Error())
		}
	}
	if options.Mode == headless.ModeStreamJSON {
		if options.Prompt != "" {
			return usageFailure("stream-json mode does not accept a prompt")
		}
		if _, ok := options.Input.(io.ReadCloser); !ok {
			return usageFailure("stream-json input must be closable")
		}
		if _, ok := options.Output.(io.Closer); !ok {
			return usageFailure("stream-json output must be closable")
		}
	}
	selection := config.Selection{Path: options.ConfigPath, Profile: options.Profile}
	var applicationConfig config.Config
	var profiles config.Profiles
	var err error
	if options.Mode == headless.ModeInteractive {
		applicationConfig, profiles, err = config.LoadInteractive(selection)
	} else {
		applicationConfig, err = config.Load(selection)
	}
	if err != nil {
		return runtimeFailure(err)
	}
	paths, err := resolveDataPaths(options.SessionDataRoot, options.SessionCatalogPath)
	if err != nil {
		return runtimeFailure(err)
	}
	creationCWD, err := os.Getwd()
	if err != nil {
		return runtimeFailure(fault.New(fault.CodeSessionWrite, "current working directory is unavailable"))
	}
	if options.Mode == headless.ModeInteractive {
		cwd, err := session.NormalizeCreationCWD(creationCWD)
		if err != nil {
			return runtimeFailure(fault.New(fault.CodeSessionWrite, "current working directory is invalid"))
		}
		return runInteractiveProgram(ctx, options, applicationConfig, profiles, paths, cwd, false, false)
	}
	resources, err := openChatResourcesWithHooks(
		ctx, ctx, options.Mode, &applicationConfig, paths, options.ResumeThreadID, options.ContinueSession, creationCWD,
		chatResourceHooks{pluginDirs: options.PluginDirs, pluginCWD: creationCWD},
	)
	if err != nil {
		return runtimeFailure(err)
	}

	if options.Mode == headless.ModeStreamJSON {
		return runStreamJSON(ctx, options, resources, shutdownTimeout)
	}
	return runSingle(ctx, options, resources, shutdownTimeout)
}

func resolveDataPaths(sessionRoot string, catalogPath string) (dataPaths, error) {
	if sessionRoot != "" {
		absolute, err := filepath.Abs(sessionRoot)
		if err != nil {
			return dataPaths{}, fault.New(fault.CodeSessionWrite, "session data root is invalid")
		}
		sessionRoot = filepath.Clean(absolute)
	}
	if catalogPath != "" {
		absolute, err := filepath.Abs(catalogPath)
		if err != nil {
			return dataPaths{}, fault.New(fault.CodeSessionCatalog, "session catalog path is invalid")
		}
		catalogPath = filepath.Clean(absolute)
	}
	if sessionRoot != "" && catalogPath != "" {
		return dataPaths{sessionRoot: sessionRoot, catalogPath: catalogPath}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if sessionRoot == "" {
			return dataPaths{}, fault.New(fault.CodeSessionWrite, "user home directory is unavailable")
		}
		return dataPaths{}, fault.New(fault.CodeSessionCatalog, "user home directory is unavailable")
	}
	dataHome := filepath.Join(home, ".easycode")
	if sessionRoot == "" {
		sessionRoot = filepath.Join(dataHome, "sessions")
	}
	if catalogPath == "" {
		catalogPath = filepath.Join(dataHome, "catalog.json")
	}
	return dataPaths{sessionRoot: sessionRoot, catalogPath: catalogPath}, nil
}

// assembleChatModel 复用活动聊天的控制会话和全部投影装配。
func assembleChatModel(ctx context.Context, resources *chatResources) (tui.Model, error) {
	if ctx == nil || ctx.Err() != nil {
		return tui.Model{}, fmt.Errorf("interactive session lifetime unavailable")
	}
	control := resources.session
	if err := control.StartInteractive(ctx); err != nil {
		return tui.Model{}, err
	}
	color := markdownColorEnabled(os.Getenv("NO_COLOR"), os.Getenv("TERM"), term.IsTerminal(os.Stdout.Fd()))
	return tui.NewModel(resources.startOperations(ctx), Version, control).
		WithSessionTitle(resources.title).
		WithTaskProgressScope(resources.identity.SessionID, resources.identity.ThreadID).
		WithInferenceSettings(resources.inference).
		WithSkills(resources.skills).
		WithPlugins(resources.plugins).
		WithHooks(control.HookEntries()).
		WithMarkdownColor(color).
		WithInputHistory(resources.history).
		WithTranscriptQueries(resources.identity.ThreadID, resources.transcriptQueries).
		WithTurnReview(resources.latestLocalTurn).
		WithCommandControl(os.Getenv("TMUX") != "").
		WithWorkspaceDiffQueries(resources.roots.review()).
		WithFileQueries(resources.fileSource), nil
}

// markdownColorEnabled 由启动边界的显式环境和终端事实选择样式。
func markdownColorEnabled(noColor, terminal string, isTerminal bool) bool {
	return noColor == "" && terminal != "dumb" && isTerminal
}
