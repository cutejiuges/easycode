package main

import (
	"context"
	"flag"
	"io"
	"os"

	"easycode/internal/app"
	"easycode/internal/headless"
	"github.com/charmbracelet/x/term"
)

func outputIsTerminal(output io.Writer) bool {
	file, ok := output.(*os.File)
	return ok && term.IsTerminal(file.Fd())
}
func runResume(ctx context.Context, args []string, input io.Reader, output, errorOutput io.Writer, stdinTerminal, stdoutTerminal bool) int {
	flags := flag.NewFlagSet("easycode resume", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	pluginDirs := pluginDirectoryFlags(flags)
	all := flags.Bool("all", false, "show sessions from all creation directories")
	path := configFlag(flags)
	profile := profileFlag(flags)
	const help = "Usage: easycode resume [--all] [--config PATH] [--profile NAME] [--plugin-dir PATH]...\n\nSelect a session interactively. Ctrl+V opens a read-only text preview.\n" + profileHelp
	showHelp, problem := parseChatFlags(flags, pluginDirs, args)
	if showHelp {
		return writeChatHelp(ctx, flags, errorOutput, help)
	}
	if problem != "" {
		return chatUsageError(ctx, flags, errorOutput, problem)
	}
	if profile.invalidProfile() {
		return chatUsageError(ctx, flags, errorOutput, "--profile requires one valid profile name")
	}
	if path.blank {
		return chatUsageError(ctx, flags, errorOutput, "--config requires a non-empty path")
	}
	if len(flags.Args()) != 0 {
		return chatUsageError(ctx, flags, errorOutput, "resume does not accept positional arguments")
	}
	if !stdinTerminal || !stdoutTerminal {
		return chatUsageError(ctx, flags, errorOutput, "resume requires terminal stdin and stdout")
	}
	return renderOutcome(app.RunSessionPicker(ctx, app.Options{ConfigPath: path.value, Profile: profile.value, PluginDirs: pluginDirs.Values(), Input: input, Output: output}, *all), headless.ModeInteractive, output, errorOutput)
}
