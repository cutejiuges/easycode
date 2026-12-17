package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/charmbracelet/x/term"

	"easycode/internal/app"
	"easycode/internal/config"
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
	if len(arguments) > 0 && arguments[0] == "resume" {
		return runResume(ctx, arguments[1:], input, output, errorOutput, stdinIsTerminal, outputIsTerminal(output))
	}
	if len(arguments) > 0 && arguments[0] == "sessions" {
		return runSessions(ctx, arguments[1:], output, errorOutput)
	}
	flags := flag.NewFlagSet("easycode", flag.ContinueOnError)
	flags.SetOutput(errorOutput)
	pluginDirs := pluginDirectoryFlags(flags)
	showVersion := flags.Bool("version", false, "print version and exit")
	printMode := flags.Bool("print", false, "print only the final assistant text")
	jsonMode := flags.Bool("json", false, "stream versioned JSONL events")
	inputFormat := flags.String("input-format", "text", "input format: text or stream-json")
	resumeThreadID := flags.String("resume", "", "resume an existing root thread or branch by UUIDv7")
	continueSession := flags.Bool("continue", false, "continue the latest compatible root thread or branch in the current directory")
	configPath := flags.String(
		"config",
		"",
		"configuration file selected by --config (default: "+config.DefaultPathDisplay+")",
	)
	parseErr := flags.Parse(arguments)
	if pluginDirs.err != nil {
		_, _ = fmt.Fprintln(errorOutput, "error: "+pluginDirs.err.Error())
		return 2
	}
	if parseErr != nil {
		if errors.Is(parseErr, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	mode := headless.ModeInteractive
	if *showVersion {
		return renderOutcome(
			app.Run(ctx, app.Options{ShowVersion: true, Output: output}),
			headless.ModeInteractive, output, errorOutput,
		)
	}
	if *printMode && *jsonMode {
		_, _ = fmt.Fprintln(errorOutput, "error: --print and --json are mutually exclusive")
		return 2
	}
	if *continueSession && *resumeThreadID != "" {
		_, _ = fmt.Fprintln(errorOutput, "error: --resume and --continue are mutually exclusive")
		return 2
	}
	if *inputFormat != "text" && *inputFormat != "stream-json" {
		_, _ = fmt.Fprintln(errorOutput, "error: --input-format must be text or stream-json")
		return 2
	}
	if *inputFormat == "stream-json" {
		if !*jsonMode || *printMode {
			_, _ = fmt.Fprintln(errorOutput, "error: stream-json input requires --json and cannot use --print")
			return 2
		}
		if len(flags.Args()) != 0 {
			_, _ = fmt.Fprintln(errorOutput, "error: stream-json mode does not accept a prompt or -")
			return 2
		}
		if stdinIsTerminal {
			_, _ = fmt.Fprintln(errorOutput, "error: stream-json mode requires non-terminal stdin")
			return 2
		}
		mode = headless.ModeStreamJSON
	}
	if *printMode {
		mode = headless.ModeText
	} else if *jsonMode && *inputFormat == "text" {
		mode = headless.ModeJSON
	}

	prompt := ""
	if mode == headless.ModeText || mode == headless.ModeJSON {
		resolved, err := headless.ResolvePrompt(flags.Args(), input, stdinIsTerminal)
		if err != nil {
			var inputError *headless.InputError
			if errors.As(err, &inputError) && inputError.Kind == headless.InputErrorUsage {
				_, _ = fmt.Fprintf(errorOutput, "error: %s: %s\n", fault.CodeInvalidInput, err)
				return 2
			}
			_, _ = fmt.Fprintf(errorOutput, "error: %s: %s\n", fault.CodeInputRead, err)
			return 1
		}
		prompt = resolved
	}

	options := app.Options{
		ShowVersion:     *showVersion,
		Mode:            mode,
		Prompt:          prompt,
		ConfigPath:      *configPath,
		PluginDirs:      pluginDirs.Values(),
		ResumeThreadID:  *resumeThreadID,
		ContinueSession: *continueSession,
		Input:           input,
		Output:          output,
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
	if outcome.Report == app.ReportPending || outcome.Report == app.ReportOutputUnavailable {
		_, _ = fmt.Fprintf(
			errorOutput, "error: %s: %s\n", outcome.Failure.Code, outcome.Failure.Message,
		)
	}
	return outcome.ExitCode()
}
