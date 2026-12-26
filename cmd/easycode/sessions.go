package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"strings"

	"easycode/internal/app"
	"easycode/internal/headless"
	"easycode/internal/session/catalog"
)

const sessionsUsage = "easycode sessions list [--all] [--search TEXT] [--limit N] [--cursor TOKEN]"
const sessionsHelp = "Usage: " + sessionsUsage + `

List local session metadata without model configuration or network access.
  --all            include all directories (default: current directory)
  --search TEXT    match title, thread ID, provider, wire, model or creation directory
                   literal, case-insensitive, up to 256 characters (use --search=-text for a leading dash)
  --limit N        page size, from 1 to 200 (default: 20)
  --cursor TOKEN   next page with the same scope and search (page size may change)

Each call scans all stored journals under exclusive leases and may rebuild the index.
It never repairs journals. If matching sessions change, restart without --cursor.
Resume with a matching provider, wire, model and service: easycode --resume <thread-id>
`

func runSessions(ctx context.Context, args []string, output, errorOutput io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return writeCLIText(ctx, output, sessionsHelp, 0)
	}
	if len(args) == 0 || args[0] != "list" {
		return sessionsUsageError(ctx, errorOutput)
	}
	args = args[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return writeCLIText(ctx, output, sessionsHelp, 0)
	}
	flags := flag.NewFlagSet("sessions list", flag.ContinueOnError)
	// 解析器可能回显任意参数，外部只报告固定英文诊断。
	flags.SetOutput(io.Discard)
	all := flags.Bool("all", false, "")
	limit := flags.Int("limit", catalog.DefaultListLimit, "")
	options := app.SessionListOptions{Output: output, ErrorOutput: errorOutput}
	listTextFlag(flags, "search", &options.Search, true)
	listTextFlag(flags, "cursor", &options.Cursor, false)
	for i, arg := range args {
		if (arg == "--search" || arg == "-search") && i+1 < len(args) && strings.HasPrefix(args[i+1], "-") {
			return sessionsUsageError(ctx, errorOutput)
		}
	}
	if err := flags.Parse(args); err != nil {
		return sessionsUsageError(ctx, errorOutput)
	}
	if flags.NArg() != 0 {
		return sessionsUsageError(ctx, errorOutput)
	}
	options.All, options.Limit = *all, *limit
	outcome := app.ListSessions(ctx, options)
	if outcome.Class == app.ExitUsageFailure {
		return sessionsUsageError(ctx, errorOutput)
	}
	return renderOutcome(outcome, headless.ModeInteractive, output, errorOutput)
}

// listTextFlag 区分省略与显式空值，拒绝重复选项。
func listTextFlag(flags *flag.FlagSet, name string, dst *string, allowEmpty bool) {
	seen := false
	flags.Func(name, "", func(value string) error {
		if seen || !allowEmpty && value == "" {
			return errors.New("invalid session list option")
		}
		seen, *dst = true, value
		return nil
	})
}

func sessionsUsageError(ctx context.Context, output io.Writer) int {
	const message = "error: invalid_input: expected " + sessionsUsage + ". See easycode sessions list --help.\n"
	return writeCLIText(ctx, output, message, 2)
}
