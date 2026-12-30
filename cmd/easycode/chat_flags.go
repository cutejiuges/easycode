package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"easycode/internal/config"
)

const profileHelp = `Use only a trusted file. --profile NAME selects an entire profile, before EASYCODE_PROFILE
and default_profile. Repeat --config PATH if you used an explicit file.
Non-empty EASYCODE_PROVIDER, EASYCODE_BASE_URL, EASYCODE_API_KEY and EASYCODE_MODEL
override single-target settings only. Rotating keys keeps the same API prefix compatible.
Accounts sharing an API prefix cannot be distinguished.`

const rootHelp = `Usage:
  easycode [options]                           start interactive chat
  easycode --resume ID                         resume a specific thread
  easycode --continue                          continue in this directory
  easycode --print [--] [PROMPT|-]             print final text
  easycode --json [--] [PROMPT|-]              emit JSONL events
  easycode --json --input-format stream-json   read JSONL commands from stdin
  easycode --version                           print the version

Commands:
  easycode install --user                      install for the current Linux user
  easycode sandbox check                       test this Linux installation offline
  easycode doctor [--config PATH] [--profile NAME]  check configuration offline
  easycode provider probe [--config PATH] [--profile NAME]  test text online (may incur charges)
  easycode resume [--all] [--config PATH] [--profile NAME]  select a session interactively
  ` + sessionsUsage + `
                                               search and page local sessions offline
  Use easycode provider probe --help, easycode resume --help or easycode sessions list --help for details.

` + setupGuide + `

` + profileHelp + `

Options:`

type textSelection struct {
	value    string
	blank    bool
	repeated bool
}

// flag.Bool 会在解析失败时覆盖旧值。诊断隔离只认最后一次成功选择的模式。
func modeFlag(flags *flag.FlagSet, name, usage string) *bool {
	var selected bool
	flags.BoolFunc(name, usage, func(raw string) error {
		value, err := strconv.ParseBool(raw)
		if err == nil {
			selected = value
		}
		return err
	})
	return &selected
}

func profileFlag(flags *flag.FlagSet) *textSelection {
	return selectionFlag(flags, "profile", "select one named configuration `NAME`")
}

func (s textSelection) invalidProfile() bool {
	return s.blank || s.repeated || s.value != "" && !config.ValidProfileName(s.value)
}

func configFlag(flags *flag.FlagSet) *textSelection {
	return selectionFlag(flags, "config", "configuration file `PATH` (default: "+config.DefaultPathDisplay+")")
}

// 帮助与版本优先。其余路径拒绝任一次显式空值，非空值沿用最后一次选择。
func selectionFlag(flags *flag.FlagSet, name, usage string) *textSelection {
	s := &textSelection{}
	flags.Func(name, usage, func(value string) error {
		s.repeated = s.repeated || s.value != ""
		s.blank = s.blank || strings.TrimSpace(value) == ""
		s.value = value
		return nil
	})
	return s
}

// 解析器的错误可能包含原始参数。仅在显式帮助时向终端输出选项。
func parseChatFlags(flags *flag.FlagSet, dirs *pluginDirectories, args []string) (help bool, problem string) {
	err := flags.Parse(args)
	switch {
	case dirs.err != nil:
		return false, dirs.err.Error()
	case errors.Is(err, flag.ErrHelp):
		return true, ""
	case err != nil:
		return false, "invalid command line options"
	default:
		return false, ""
	}
}

func writeChatHelp(ctx context.Context, flags *flag.FlagSet, stderr io.Writer, help string) int {
	var b strings.Builder
	fmt.Fprintln(&b, help)
	flags.SetOutput(&b)
	flags.PrintDefaults()
	return writeCLIText(ctx, stderr, b.String(), 0)
}

func chatUsageError(ctx context.Context, flags *flag.FlagSet, stderr io.Writer, message string) int {
	return writeCLIText(ctx, stderr, fmt.Sprintf("error: %s. See %s --help.\n", message, flags.Name()), 2)
}

// 本地文本也要响应管道取消。部分借入失败时同样归还所有已取得的描述符。
func writeCLIText(ctx context.Context, output io.Writer, body string, code int) int {
	var pipes singlePipes
	writer, err := pipes.output(ctx, output)
	if err == nil {
		code = writeText(writer, body, code)
	}
	if pipes.finish(io.Discard, false) != nil || err != nil {
		return 1
	}
	return code
}

func writeText(writer io.Writer, body string, code int) int {
	n, err := io.WriteString(writer, body)
	if err != nil || n != len(body) {
		return 1
	}
	return code
}

// 诊断子命令共享严格语法，不接受聊天参数、短选项或位置参数。
func diagnosticSelection(args []string) (config.Selection, bool) {
	var result config.Selection
	for len(args) > 0 {
		name, value, joined := strings.Cut(args[0], "=")
		args = args[1:]
		if !joined {
			if len(args) == 0 || strings.HasPrefix(args[0], "-") {
				return config.Selection{}, false
			}
			value, args = args[0], args[1:]
		}
		switch {
		case name == "--config" && result.Path == "" && strings.TrimSpace(value) != "":
			result.Path = value
		case name == "--profile" && result.Profile == "" && config.ValidProfileName(value):
			result.Profile = value
		default:
			return config.Selection{}, false
		}
	}
	return result, true
}
