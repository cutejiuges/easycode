package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"

	"easycode/internal/app"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/tool/builtin"
)

func main() {
	if handled, err := builtin.RunCommandChild(os.Args[1:]); handled {
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "command sandbox initialization failed")
			os.Exit(125)
		}
		return
	}
	// 信号上下文统一负责交互界面和后台任务的优雅退出。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, term.IsTerminal(os.Stdin.Fd())))
}

func run(
	ctx context.Context,
	arguments []string,
	input io.Reader,
	output io.Writer,
	errorOutput io.Writer,
	stdinIsTerminal bool,
) int {
	if len(arguments) > 0 {
		switch arguments[0] {
		case "resume":
			return runResume(ctx, arguments[1:], input, output, errorOutput, stdinIsTerminal, outputIsTerminal(output))
		case "sessions":
			return runSessions(ctx, arguments[1:], output, errorOutput)
		case "provider":
			return runProvider(ctx, arguments[1:], output, errorOutput)
		case "install":
			return runInstall(ctx, arguments[1:], output, errorOutput)
		case "sandbox":
			return runSandbox(ctx, arguments[1:], output, errorOutput)
		case "doctor":
			return runDoctor(ctx, arguments[1:], output, errorOutput)
		}
	}
	flags := flag.NewFlagSet("easycode", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	pluginDirs := pluginDirectoryFlags(flags)
	showVersion := flags.Bool("version", false, "print version and exit")
	printMode := modeFlag(flags, "print", "print only the final assistant text")
	jsonMode := modeFlag(flags, "json", "stream versioned JSONL events")
	inputFormat := flags.String("input-format", "text", "input format: text or stream-json")
	resume := selectionFlag(flags, "resume", "resume an existing root thread or branch by UUIDv7 `ID`")
	continueSession := flags.Bool("continue", false, "continue the latest compatible root thread or branch in the current directory")
	path := configFlag(flags)
	profile := profileFlag(flags)
	help, problem := parseChatFlags(flags, pluginDirs, arguments)
	if help {
		return writeChatHelp(ctx, flags, errorOutput, rootHelp)
	}
	usage := func(message string) int {
		diagnostic := errorOutput
		if *printMode || *jsonMode {
			diagnostic = independentDiagnostic(output, errorOutput)
		}
		return chatUsageError(ctx, flags, diagnostic, message)
	}
	if problem != "" {
		return usage(problem)
	}

	mode := headless.ModeInteractive
	if *showVersion {
		return renderOutcome(
			app.Run(ctx, app.Options{ShowVersion: true, Output: output}),
			headless.ModeInteractive, output, errorOutput,
		)
	}
	if profile.invalidProfile() {
		return usage("--profile requires one valid profile name")
	}
	if path.blank {
		return usage("--config requires a non-empty path")
	}
	if resume.blank {
		return usage("--resume requires a non-empty thread ID")
	}
	if *printMode && *jsonMode {
		return usage("--print and --json are mutually exclusive")
	}
	if *continueSession && resume.value != "" {
		return usage("--resume and --continue are mutually exclusive")
	}
	if *inputFormat != "text" && *inputFormat != "stream-json" {
		return usage("--input-format must be text or stream-json")
	}
	if *inputFormat == "stream-json" {
		if !*jsonMode || *printMode {
			return usage("stream-json input requires --json and cannot use --print")
		}
		if len(flags.Args()) != 0 {
			return usage("stream-json mode does not accept a prompt or -")
		}
		if stdinIsTerminal {
			return usage("stream-json mode requires non-terminal stdin")
		}
		mode = headless.ModeStreamJSON
	}
	if *printMode {
		mode = headless.ModeText
	} else if *jsonMode && *inputFormat == "text" {
		mode = headless.ModeJSON
	}

	if mode == headless.ModeInteractive && flags.NArg() != 0 {
		return usage("unexpected argument in interactive mode")
	}
	options := app.Options{
		ShowVersion:     *showVersion,
		Mode:            mode,
		ConfigPath:      path.value,
		Profile:         profile.value,
		PluginDirs:      pluginDirs.Values(),
		ResumeThreadID:  resume.value,
		ContinueSession: *continueSession,
		Input:           input,
		Output:          output,
	}
	if mode == headless.ModeText || mode == headless.ModeJSON {
		return runSingleCommand(ctx, options, flags.Args(), stdinIsTerminal, errorOutput)
	}
	if mode == headless.ModeStreamJSON {
		return runStreamCommand(ctx, options, errorOutput)
	}
	return renderOutcome(app.Run(ctx, options), mode, output, errorOutput)
}

func renderOutcome(outcome app.Outcome, mode headless.Mode, output io.Writer, errorOutput io.Writer) int {
	if notice := outcome.CreationNotice.Message(); notice != "" {
		defer func() { _, _ = fmt.Fprintln(errorOutput, notice) }()
	}
	if outcome.Class == app.ExitSuccess {
		return 0
	}
	if outcome.Report == app.ReportPending && (mode == headless.ModeJSON || mode == headless.ModeStreamJSON) {
		if err := headless.WriteError(output, outcome.Failure); err == nil {
			return outcome.ExitCode()
		}
		outcome.Report = app.ReportOutputUnavailable
		outcome.Failure = fault.Summary{Code: fault.CodeOutput, Message: "write headless output failed"}
	}
	if outcome.Report == app.ReportPending || outcome.Report == app.ReportOutputUnavailable || outcome.Report == app.ReportDiagnosticOnly {
		_, _ = fmt.Fprintf(
			errorOutput, "error: %s: %s\n", outcome.Failure.Code, outcome.Failure.Message,
		)
	}
	return outcome.ExitCode()
}
