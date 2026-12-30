package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/charmbracelet/x/term"

	"easycode/internal/app"
	"easycode/internal/codec"
	"easycode/internal/fault"
	"easycode/internal/headless"
	"easycode/internal/provider"
	"easycode/internal/session"
)

const cliHeadlessHelperEnv = "EASYCODE_TEST_CLI_HEADLESS_HELPER"

// TestMain 隔离用户的启动选择，子用例通过 t.Setenv 显式提供配置。
func TestMain(m *testing.M) {
	for _, key := range []string{"EASYCODE_PROVIDER", "EASYCODE_BASE_URL", "EASYCODE_API_KEY", "EASYCODE_MODEL", "EASYCODE_PROFILE"} {
		if os.Unsetenv(key) != nil {
			os.Exit(2)
		}
	}
	os.Exit(m.Run())
}

func TestOfflineHelpAndCommandRouting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, arg := range []string{"--help", "install --help", "sandbox -h", "sandbox check --help", "resume -h", "sessions --help", "sessions list --help", "--version"} {
		var out, diag bytes.Buffer
		in := strings.NewReader("x")
		code := run(t.Context(), strings.Fields(arg), in, &out, &diag, false)
		setup := arg == "install --help" || strings.HasPrefix(arg, "sandbox")
		if code != 0 || in.Len() != 1 || (strings.HasPrefix(arg, "sessions") || setup || arg == "--version") != (out.Len() > 0 && diag.Len() == 0) {
			t.Fatalf("offline %s: %d %q %q", arg, code, &out, &diag)
		}
		if (setup || arg == "--help") && !strings.Contains(out.String()+diag.String(), `"$HOME/.local/bin/easycode" sandbox check`) {
			t.Fatal("missing full path to the installed executable", arg)
		}
		if strings.HasPrefix(arg, "sessions") && (!strings.Contains(out.String(), "--search") || !strings.Contains(out.String(), "--cursor")) {
			t.Fatal("missing session list options", &out)
		}
		if arg == "--help" || arg == "resume -h" {
			if out.Len() != 0 || !strings.Contains(diag.String(), "EASYCODE_PROFILE") || !strings.Contains(diag.String(), "restricted Hook") || (arg == "--help" && (!strings.Contains(diag.String(), "sessions list") || !strings.Contains(diag.String(), "provider probe") || !strings.Contains(diag.String(), "sandbox check") || !strings.Contains(diag.String(), "install --user"))) {
				t.Fatal(&diag)
			}
		}
	}
	t.Setenv("HOME", "")
	var diag bytes.Buffer
	if run(t.Context(), []string{"install", "--user"}, nil, io.Discard, &diag, false) != 1 || diag.Len() == 0 || diag.Len() > 1024 || strings.Contains(diag.String(), home) {
		t.Fatal("unsafe install failure", diag.String())
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

type shortCLIWriter struct{ calls int }

func (w *shortCLIWriter) Write(p []byte) (int, error) {
	w.calls++
	return len(p) - 1, nil
}

func TestCLIUsageBeforeStartup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, args := range [][]string{
		{"sesions", "private"}, {"sandbox", "check", "--config", "private"}, {"sandbox", "check", "--help", "private"}, {"sandbox", "private"},
		{"install", "--help", "--user"}, {"install", "--user", "private"},
		{"--json", "--profile", "current", "-"},
		{"--print", "--profile=", "-"},
		{"--profile", "private", "--profile=private"},
		{"resume", "--profile", "private", "--profile=private"},
		{"sessions", "list", "--profile", "private"},
		{"sessions", "list", "--search", "--all"},
		{"sessions", "list", "--search=private", "--search", "duplicate"},
		{"sessions", "list", "--cursor"},
		{"sessions", "list", "--cursor="},
		{"sessions", "list", "--cursor", "private", "--cursor=duplicate"},
		{"sessions", "list", "--cursor", "private="},
		{"sessions", "list", "--search", "private\n"},
		{"sessions", "list", "--search", strings.Repeat("界", 257)},
		{"--config", "private", "provider", "probe"},
		{"--config", "private", "resume"},
		{"--private\x1b"},
		{"--print=private"},
		{"resume", "--plugin-dir", "private\x00"},
		{"--print", "--config", "", "-"},
		{"--config=", "--config", "private"},
		{"resume", "--config", " "},
		{"--resume="},
		{"--print", "--resume", " \t", "-"},
		{"--json", "--resume=", "--continue", "-"},
		{"--resume=", "--resume", "private"},
		{"--json", "a", "b"},
	} {
		var out, diag bytes.Buffer
		in := strings.NewReader("x")
		if run(t.Context(), args, in, &out, &diag, false) != 2 || in.Len() != 1 || out.Len() != 0 || strings.Contains(diag.String(), "private") || !strings.Contains(diag.String(), "--help") {
			t.Fatal(args, &out, &diag)
		}
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".easycode")); !os.IsNotExist(err) {
		t.Fatal("usage opened storage", err)
	}
	var out, diag bytes.Buffer
	in := strings.NewReader("x")
	code := run(t.Context(), []string{"sessions", "list", "--search=-text"}, in, &out, &diag, false)
	if session.StorageSupported {
		if code != 0 || in.Len() != 1 || !strings.Contains(out.String(), "0 matching sessions") || diag.Len() != 0 {
			t.Fatal(code, &out, &diag)
		}
		short := &shortCLIWriter{}
		if code := run(t.Context(), []string{"sessions", "list", "--search="}, nil, short, io.Discard, false); code != 1 || short.calls != 1 {
			t.Fatal("list output short write", code, short.calls)
		}
	} else if code != 1 || in.Len() != 1 || out.Len() != 0 || diag.Len() == 0 {
		t.Fatal("unsupported storage", code, &out, &diag)
	}
	out.Reset()
	diag.Reset()
	if run(t.Context(), []string{"--json", "--profile=private", "hello"}, strings.NewReader(""), &out, &diag, false) != 1 || diag.Len() != 0 || strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), "invalid_configuration") || strings.Contains(out.String(), "private") {
		t.Fatal("unsafe profile failure", &out, &diag)
	}
	selected := writeCLIConfig(t, "https://private.invalid/?redact")
	args := []string{"--config", "missing", "--config", selected}
	for _, picker := range []bool{false, true} {
		var out, diag bytes.Buffer
		var code int
		if picker {
			code = runResume(t.Context(), args, strings.NewReader(""), &out, &diag, true, true)
		} else {
			code = run(t.Context(), args, nil, &out, &diag, false)
		}
		if code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "EASYCODE_BASE_URL") || strings.Contains(diag.String(), "private") {
			t.Fatal(code, &out, &diag)
		}
	}
	out.Reset()
	diag.Reset()
	if runResume(t.Context(), []string{"--profile", "private", "--config", selected}, in, &out, &diag, true, true) != 1 || !strings.Contains(diag.String(), "profile selection") || strings.Contains(diag.String(), "private") {
		t.Fatal("picker did not validate profile before starting")
	}
	for _, arg := range []string{"--version", "--help"} {
		if run(t.Context(), []string{"--profile=current", arg}, in, io.Discard, io.Discard, false) != 0 {
			t.Fatal("lost help/version precedence", arg)
		}
	}
	for _, args := range [][]string{{"sessions", "list", "--limit", "201"}, {"sessions", "list", "--cursor=private"}, {"--json", "a", "b"}} {
		short := &shortCLIWriter{}
		if run(t.Context(), args, nil, io.Discard, short, false) != 1 || short.calls != 1 {
			t.Fatal("usage short write", args)
		}
	}
}

func TestDoctorOfflineReport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	t.Setenv("EASYCODE_PROVIDER", "openai")
	t.Setenv("EASYCODE_MODEL", "private\x1b")
	t.Setenv("EASYCODE_API_KEY", "private-key")
	t.Setenv("EASYCODE_BASE_URL", server.URL)
	check := func(args []string, want int, fragments ...string) {
		t.Helper()
		var out, diag bytes.Buffer
		in := strings.NewReader("x")
		code := run(t.Context(), append([]string{"doctor"}, args...), in, &out, &diag, false)
		both := out.String() + diag.String()
		if code != want || in.Len() != 1 || (diag.Len() == 0) != (code == 0) || (out.Len() == 0) != (code == 2) ||
			strings.Contains(both, "private") || strings.Contains(both, server.URL) || strings.Contains(both, "\x1b") {
			t.Fatal(args, code, both)
		}
		for _, fragment := range fragments {
			if !strings.Contains(both, fragment) {
				t.Fatal(fragment, both)
			}
		}
	}
	for _, arg := range []string{"--json", "--profile current", "--profile=private --help", "--config=", "--config private --config other", "--config --print", "private", "--help --config private"} {
		check(strings.Fields(arg), 2, "Usage")
	}
	check([]string{"--help"}, 0, "offline")
	cmdBuild, hookBuild := "unsupported", "unsupported"
	if runtime.GOOS == "darwin" {
		cmdBuild, hookBuild = "supported", "supported"
	} else if runtime.GOOS == "linux" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64") {
		cmdBuild = "supported"
	}
	build := fmt.Sprintf("Command sandbox  %s\nHook process     %s\n", cmdBuild, hookBuild)
	if runtime.GOOS == "linux" && cmdBuild == "supported" {
		build += "Optional offline test with the same installation: easycode sandbox check\n"
	}
	check(nil, 0, build, "Build support only. Permissions and execution not tested.", "default file missing", "openai / responses", "Output limit     not sent", "window_not_configured", "easycode provider probe", "same --config")
	t.Setenv("EASYCODE_BASE_URL", "private")
	check(nil, 1, build, "openai / responses", "failed (environment)", "not checked (environment)", "invalid_configuration")
	t.Setenv("EASYCODE_BASE_URL", server.URL)
	if entries, err := os.ReadDir(home); err != nil || len(entries) > 0 || calls.Load() != 0 {
		t.Fatal(entries, err, calls.Load())
	}
	path := filepath.Join(home, "private file")
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"profiles":{"private":{"provider":"openai","base_url":"` + server.URL + `","api_key_env":"EASYCODE_KEY_PRIVATE","model":"private"}}}`)
	t.Setenv("EASYCODE_KEY_PRIVATE", "")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	var denied, problem bytes.Buffer
	if runDoctor(t.Context(), []string{"--config", path}, &denied, &problem) != 1 || !strings.Contains(denied.String(), "permissions failed") || strings.Contains(problem.String(), "EASYCODE_API_KEY") {
		t.Fatal("unsafe permission advice")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	check([]string{"--config", path, "--profile=private"}, 1, "selected (command line)", "failed (dedicated environment reference)", "Model            not checked")
	t.Setenv("EASYCODE_KEY_PRIVATE", "private")
	check([]string{"--profile", "private", "--config=" + path}, 0, "present (dedicated environment reference)", "Single-target overrides do not apply")
	check([]string{"--profile", "other", "--config=" + path}, 1, "failed (command line)", "Provider         not checked")
	write(`{"private":true}`)
	check([]string{"--config=" + path}, 1, "structure failed", "Provider         not checked")
	write(`{"anthropic_thinking":{"type":"enabled","budget_tokens":"private"}}`)
	check([]string{"--config", path}, 1, "structure failed", "value types")
	write(`{"anthropic_thinking":{"type":"enabled","budget_tokens":5}}`)
	check([]string{"--config", path}, 1, "constraints failed", "budget_tokens", "Provider         not checked")
	write(`{"auto_compact":true}`)
	check([]string{"--config", path}, 1, "constraints failed", "context window")
	write(`{"openai_transport":"websocket_auto","context_window_tokens":2000}`)
	check([]string{"--config", path}, 0, "websocket_auto", "insufficient_summary_reserve")
	t.Setenv("EASYCODE_PROVIDER", "anthropic")
	check([]string{"--config", path}, 1, "Transport/cache  failed", "4096 (default)")
	write(`{"openai_reasoning_effort":"high"}`)
	check([]string{"--config", path}, 1, "Inference/output failed", "do not match provider")
	write(`{"max_output_tokens":512,"context_window_tokens":8000}`)
	check([]string{"--config", path}, 1, "reserved_output_tokens")
	write(`{"context_window_tokens":8000,"reserved_output_tokens":500,"context_safety_margin_tokens":100,"auto_compact":false}`)
	check([]string{"--config", path}, 0, "anthropic / messages", "http_sse", "4096 (default)", "7400", "disabled")
	for _, args := range [][]string{nil, {"--help"}, {"--json"}} {
		short := &shortCLIWriter{}
		if runDoctor(t.Context(), args, short, short) != 1 || short.calls != 1 {
			t.Fatal("short write", args)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("doctor sent a request")
	}
}

func TestSingleInputRouting(t *testing.T) {
	for _, arg := range []string{"--print resume", "--json -- --help", "--print sessions", "--json doctor"} {
		var out, diag bytes.Buffer
		if run(t.Context(), strings.Fields(arg), iotest.ErrReader(errors.New("private")), &out, &diag, false) != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "read prompt") || strings.Contains(diag.String(), "private") {
			t.Fatal(arg, &out, &diag)
		}
	}
	for _, content := range []string{" ", "\xff", strings.Repeat("x", headless.MaxPromptBytes+5)} {
		var out, diag bytes.Buffer
		in := strings.NewReader(content)
		if run(t.Context(), []string{"--json", "-"}, in, &out, &diag, false) != 2 || out.Len() != 0 || in.Len() != max(0, len(content)-headless.MaxPromptBytes-1) {
			t.Fatal(in.Len(), &out, &diag)
		}
	}
}

func TestRunRejectsConflictingSessionSelectorsBeforeConfigurationAndPrompt(t *testing.T) {
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	exitCode := run(
		context.Background(), []string{"--print", "--resume", "thread", "--continue"},
		strings.NewReader("prompt-that-must-not-be-read"), &output, &errorOutput, false,
	)
	if exitCode != 2 || output.Len() != 0 || !strings.Contains(errorOutput.String(), "mutually exclusive") {
		t.Fatalf("conflict exit=%d output=%q error=%q", exitCode, output.String(), errorOutput.String())
	}
}

func TestRunValidatesStreamJSONMatrixBeforeApplicationSideEffects(t *testing.T) {
	tests := []struct {
		name      string
		arguments []string
		terminal  bool
	}{
		{name: "requires json", arguments: []string{"--input-format", "stream-json"}},
		{name: "rejects print", arguments: []string{"--print", "--input-format", "stream-json"}},
		{name: "rejects prompt", arguments: []string{"--json", "--input-format", "stream-json", "hello"}},
		{name: "rejects dash", arguments: []string{"--json", "--input-format", "stream-json", "-"}},
		{name: "rejects terminal", arguments: []string{"--json", "--input-format", "stream-json"}, terminal: true},
		{name: "rejects unknown format", arguments: []string{"--json", "--input-format", "future"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			var output bytes.Buffer
			var errorOutput bytes.Buffer
			exitCode := run(
				context.Background(), test.arguments, strings.NewReader("must-not-be-read"),
				&output, &errorOutput, test.terminal,
			)
			if exitCode != 2 || output.Len() != 0 || errorOutput.Len() == 0 {
				t.Fatalf("exit=%d output=%q error=%q", exitCode, output.String(), errorOutput.String())
			}
			if _, err := os.Stat(filepath.Join(home, ".easycode", "sessions")); !os.IsNotExist(err) {
				t.Fatalf("invalid matrix created session state: %v", err)
			}
		})
	}
}

func TestSingleCompletionCleanupDiagnostic(t *testing.T) {
	var output, diagnostic bytes.Buffer
	outcome := app.Outcome{Class: app.ExitRuntimeFailure, Report: app.ReportDiagnosticOnly,
		Failure: fault.Summary{Code: fault.CodeTurnFailed, Message: "cleanup failed"}}
	if renderOutcome(outcome, headless.ModeJSON, &output, &diagnostic) != 1 ||
		output.Len() != 0 || diagnostic.String() != "error: turn_failed: cleanup failed\n" {
		t.Fatal("cleanup error changed completed stream or lost diagnostic")
	}
	merged, err := os.CreateTemp(t.TempDir(), "result")
	if err != nil {
		t.Fatal(err)
	}
	defer merged.Close()
	code := renderOutcome(outcome, headless.ModeJSON, merged, independentDiagnostic(merged, merged))
	if info, err := merged.Stat(); err != nil || info.Size() != 0 || code != 1 {
		t.Fatal("merged file contains a diagnostic after completion", err)
	}
}

func TestHeadlessProcessExitCodesAndJSONStdout(t *testing.T) {
	successServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writeCLISuccessResponse(writer)
	}))
	defer successServer.Close()
	failureServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "private provider body", http.StatusBadGateway)
	}))
	defer failureServer.Close()

	tests := []struct {
		name       string
		mode       string
		configPath string
		wantExit   int
		wantType   string
		wantStderr string
	}{
		{name: "success", mode: "success", configPath: writeCLIConfig(t, successServer.URL), wantType: `"type":"turn.completed"`},
		{name: "runtime failure", mode: "failure", configPath: writeCLIConfig(t, failureServer.URL), wantExit: 1, wantType: `"type":"turn.failed"`},
		{name: "stream success", mode: "stream-success", configPath: writeCLIConfig(t, successServer.URL), wantType: `"type":"turn.completed"`},
		{name: "stream turn failure is reported", mode: "stream-failure", configPath: writeCLIConfig(t, failureServer.URL), wantType: `"type":"turn.failed"`},
		{name: "stream malformed input", mode: "stream-malformed", configPath: writeCLIConfig(t, successServer.URL), wantExit: 1, wantType: `"type":"error"`},
		{name: "stream explicit shutdown", mode: "stream-shutdown", configPath: writeCLIConfig(t, successServer.URL), wantType: `"type":"control.response"`},
		{name: "startup failure", mode: "configuration", configPath: writeCLIConfig(t, "https://private.example/?private"), wantExit: 1, wantType: `"type":"error"`},
		{name: "usage failure", mode: "usage", wantExit: 2, wantStderr: "mutually exclusive"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			command := headlessProcess(t.Context(), t.TempDir(), test.mode, test.configPath)
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			command.Stdout = &stdout
			command.Stderr = &stderr
			switch test.mode {
			case "stream-success", "stream-failure":
				command.Stdin = strings.NewReader(`{"version":1,"type":"input.submit","request_id":"process-input","text":"hello"}` + "\n")
			case "stream-malformed":
				command.Stdin = strings.NewReader(`{"version":1,"type":"input.submit","request_id":"process-input","text":"private","unknown":true}` + "\n")
			case "stream-shutdown":
				command.Stdin = strings.NewReader(`{"version":1,"type":"session.shutdown","request_id":"process-shutdown"}`)
			}
			err := command.Run()
			exitCode := 0
			if err != nil {
				var exitError *exec.ExitError
				if !errors.As(err, &exitError) {
					t.Fatal(err)
				}
				exitCode = exitError.ExitCode()
			}
			if exitCode != test.wantExit {
				t.Fatalf("exit=%d stdout=%q stderr=%q", exitCode, stdout.String(), stderr.String())
			}
			if test.wantType != "" {
				if !strings.Contains(stdout.String(), test.wantType) || stderr.Len() != 0 {
					t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
				}
				for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
					if !codec.Valid([]byte(line)) {
						t.Fatalf("invalid JSONL line: %q", line)
					}
				}
				if test.mode == "configuration" && (strings.Count(stdout.String(), "\n") != 1 || strings.Contains(stdout.String(), "private") || strings.Contains(stdout.String(), test.configPath) || !strings.Contains(stdout.String(), "invalid_configuration")) {
					t.Fatal("unsafe configuration error frame")
				}
				if test.mode == "success" {
					assertCLICompletionUsage(t, stdout.String())
				}
			}
			if test.wantStderr != "" && (stdout.Len() != 0 || !strings.Contains(stderr.String(), test.wantStderr)) {
				t.Fatalf("stdout=%q stderr=%q", stdout.String(), stderr.String())
			}
		})
	}
}

func assertCLICompletionUsage(t *testing.T, output string) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		var event struct {
			Type  string `json:"type"`
			Usage struct {
				InputUncached struct {
					State string  `json:"state"`
					Value *uint64 `json:"value,omitempty"`
				} `json:"input_uncached"`
				CacheWrite struct {
					State string  `json:"state"`
					Value *uint64 `json:"value,omitempty"`
				} `json:"cache_write"`
				ReasoningOutput struct {
					State string  `json:"state"`
					Value *uint64 `json:"value,omitempty"`
				} `json:"reasoning_output"`
			} `json:"usage"`
		}
		if err := codec.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type != "turn.completed" {
			continue
		}
		if event.Usage.InputUncached.State != "known" || event.Usage.InputUncached.Value == nil ||
			*event.Usage.InputUncached.Value != 8 || event.Usage.CacheWrite.State != "known" ||
			event.Usage.CacheWrite.Value == nil || *event.Usage.CacheWrite.Value != 0 ||
			event.Usage.ReasoningOutput.State != "known" || event.Usage.ReasoningOutput.Value == nil ||
			*event.Usage.ReasoningOutput.Value != 0 {
			t.Fatalf("turn.completed usage = %#v", event.Usage)
		}
		return
	}
	t.Fatal("turn.completed event is missing")
}

func headlessProcess(ctx context.Context, home, mode, config string) *exec.Cmd {
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCLIHeadlessHelperProcess$")

	command.Env = append(os.Environ(),
		"HOME="+home,
		"EASYCODE_PROVIDER=", "EASYCODE_BASE_URL=", "EASYCODE_API_KEY=", "EASYCODE_MODEL=",
		cliHeadlessHelperEnv+"=1",
		"EASYCODE_TEST_CLI_HEADLESS_MODE="+mode,
		"EASYCODE_TEST_CLI_HEADLESS_CONFIG="+config,
	)
	return command
}

func TestCLIHeadlessHelperProcess(t *testing.T) {
	if os.Getenv(cliHeadlessHelperEnv) != "1" {
		return
	}
	mode := os.Getenv("EASYCODE_TEST_CLI_HEADLESS_MODE")
	arguments := []string{"--json", "--config", os.Getenv("EASYCODE_TEST_CLI_HEADLESS_CONFIG"), "hello"}
	input := io.Reader(strings.NewReader(""))
	stdinIsTerminal := true
	if mode == "probe" || mode == "pipe-probe" {
		arguments = []string{"provider", "probe", "--config", os.Getenv("EASYCODE_TEST_CLI_HEADLESS_CONFIG")}
	}
	if strings.HasPrefix(mode, "pipe-") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		notify := os.NewFile(3, "ready-returned")
		_, _ = notify.Write([]byte{'R'})
		if mode == "pipe-print" {
			arguments[0] = "--print"
		}
		code := run(ctx, arguments, os.Stdin, os.Stdout, os.Stderr, term.IsTerminal(os.Stdin.Fd()))
		stop()
		// 进程仍存活时让父进程确认 run 已真实归还租约。
		_, _ = notify.Write([]byte{byte(code)})
		_, _ = os.NewFile(4, "exit").Read(make([]byte, 1))
		os.Exit(code)
	}
	if mode == "usage" {
		arguments = []string{"--print", "--json", "hello"}
	} else if strings.HasPrefix(mode, "stream-") {
		arguments = []string{"--json", "--input-format", "stream-json", "--config", os.Getenv("EASYCODE_TEST_CLI_HEADLESS_CONFIG")}
		input = os.Stdin
		stdinIsTerminal = false
	}
	exitCode := run(context.Background(), arguments, input, os.Stdout, os.Stderr, stdinIsTerminal)
	os.Exit(exitCode)
}

func writeCLIConfig(t *testing.T, baseURL string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{"provider":"openai","base_url":"` + baseURL + `","api_key":"process-secret","model":"gpt-test"}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeCLISuccessResponse(writer http.ResponseWriter) {
	writeCLIAnswer(writer, "answer", true)
}

func writeCLIAnswer(writer http.ResponseWriter, answer string, complete bool) {
	writer.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(writer, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-1\"}}\n\n")
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.output_text.delta\",\"delta\":%q}\n\n", answer)
	if !complete {
		writer.(http.Flusher).Flush()
		return
	}
	_, _ = fmt.Fprintf(writer, "data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"message\",\"id\":\"msg-1\",\"role\":\"assistant\",\"phase\":\"final\",\"content\":[{\"type\":\"output_text\",\"text\":%q}]}}\n\n", answer)
	_, _ = io.WriteString(writer, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-1\",\"usage\":{\"input_tokens\":10,\"input_tokens_details\":{\"cached_tokens\":2},\"cache_write_tokens\":0,\"output_tokens\":5,\"output_tokens_details\":{\"reasoning_tokens\":0}}}}\n\n")
}

func TestProbeRoutingAndDelivery(t *testing.T) {
	t.Setenv("HOME", "")
	in, hold := io.Pipe()
	defer in.Close()
	defer hold.Close()
	var out, diag bytes.Buffer
	for _, args := range [][]string{{"provider", "--help"}, {"provider", "probe", "-h"}} {
		out.Reset()
		if run(t.Context(), args, in, &out, &diag, false) != 0 || diag.Len() != 0 || !strings.Contains(out.String(), "charges") || !strings.Contains(out.String(), "64 tokens for both OpenAI Responses and Anthropic Messages") {
			t.Fatal("probe help requires startup")
		}
	}
	for _, args := range [][]string{{}, {"private"}, {"probe", "--profile=private", "--profile", "private"}, {"probe", "--profile=current"}, {"probe", "--config", "--help"}, {"probe", "--config= "}, {"probe", "--config=private", "--config", "private"}, {"probe", "--json"}, {"probe", "--help", "private"}} {
		out.Reset()
		diag.Reset()
		if run(t.Context(), append([]string{"provider"}, args...), in, &out, &diag, false) != 2 || out.Len() != 0 || diag.String() != probeUsage {
			t.Fatal("unsafe probe usage")
		}
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method == http.MethodGet && r.URL.Path != "/named/responses" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(401)
		_, _ = io.WriteString(w, "private")
	}))
	defer server.Close()
	for _, key := range []string{"PROVIDER", "BASE_URL", "API_KEY", "MODEL"} {
		t.Setenv("EASYCODE_"+key, "")
	}
	args := []string{"provider", "probe", "--config=" + writeCLIConfig(t, server.URL)}
	out.Reset()
	diag.Reset()
	if run(t.Context(), args, in, &out, &diag, false) != 1 || calls.Load() != 1 || !strings.Contains(out.String(), "401") || !strings.Contains(diag.String(), "key source") || strings.Contains(out.String()+diag.String(), "private") {
		t.Fatal("wrong channels on rejection")
	}
	short := &shortCLIWriter{}
	diag.Reset()
	if run(t.Context(), args, in, short, &diag, false) != 1 || short.calls != 1 || calls.Load() != 2 || strings.Contains(diag.String(), "key source") {
		t.Fatal("report short write was retried")
	}
	path := strings.TrimPrefix(args[2], "--config=")
	body := `{"provider":"openai","base_url":"` + server.URL + `","api_key":"test","model":"test","openai_transport":"websocket_auto"}`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	short = &shortCLIWriter{}
	if run(t.Context(), args, in, &out, short, false) != 1 || short.calls != 1 || calls.Load() != 2 {
		t.Fatal("connected before delivering notice")
	}
	out.Reset()
	diag.Reset()
	if run(t.Context(), args, in, &out, &diag, false) != 1 || calls.Load() != 3 || !strings.Contains(out.String(), "Generation not started") || !strings.Contains(diag.String(), "WebSocket") || strings.Contains(diag.String(), "model") {
		t.Fatal("upgrade rejection suggested changing an unsent model or retried")
	}
	t.Setenv("EASYCODE_PROVIDER", "anthropic")
	out.Reset()
	diag.Reset()
	if run(t.Context(), args, in, &out, &diag, false) != 1 || out.Len() != 0 || calls.Load() != 3 || !strings.Contains(diag.String(), "invalid_configuration") || !strings.Contains(diag.String(), "doctor") || strings.Contains(diag.String(), "charges") {
		t.Fatal("invalid configuration admitted")
	}
	t.Setenv("EASYCODE_KEY_PRIVATE", "private")
	named := `{"profiles":{"private":{"provider":"openai","base_url":"` + server.URL + `/named","model":"private",`
	for i, tc := range []struct{ fields, hint string }{
		{`"api_key_env":"EASYCODE_KEY_PRIVATE","openai_transport":"websocket_auto"`, "dedicated environment reference"},
		{`"api_key":"private"`, "inline API key"},
	} {
		if err := os.WriteFile(path, []byte(named+tc.fields+"}}}"), 0600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		diag.Reset()
		if run(t.Context(), append(args, "--profile=private"), in, &out, &diag, false) != 1 || calls.Load() != int32(i+4) || !strings.Contains(out.String(), "401") || !strings.Contains(diag.String(), tc.hint) || strings.Contains(diag.String(), "private") || strings.Contains(diag.String(), "EASYCODE_") {
			t.Fatal("profile probe diagnosis", calls.Load(), &out, &diag)
		}
	}
	for _, result := range []provider.ProbeOutcome{provider.ProbeOK, provider.ProbeDenied} {
		out.Reset()
		diag.Reset()
		report := app.ProbeReport{CleanupFailed: true, Result: provider.ProbeResult{Outcome: result}}
		if deliverProbe(t.Context(), report, &out, &diag) != 1 || !strings.Contains(out.String(), "cleanup failed") || strings.Contains(out.String(), "completed") != (result == provider.ProbeOK) || strings.Contains(diag.String(), "permissions") != (result == provider.ProbeDenied) {
			t.Fatal("cleanup replaced generation outcome")
		}
	}
}

func TestProbeReasoningAtOutputLimit(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"message_start","message":{"id":"a","model":"test"}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"private"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}

data: {"type":"message_stop"}

`)
	}))
	defer server.Close()
	t.Setenv("EASYCODE_PROVIDER", "")
	t.Setenv("EASYCODE_BASE_URL", server.URL)
	t.Setenv("EASYCODE_MODEL", "test")
	t.Setenv("EASYCODE_API_KEY", "test")
	path := filepath.Join(t.TempDir(), "config.json")
	for i, tc := range []struct{ config, limit, hint string }{
		{`{"provider":"anthropic"}`, "64", "capped at 64"},
		{`{"provider":"anthropic","max_output_tokens":8}`, "8", "max_output_tokens"},
	} {
		if err := os.WriteFile(path, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		code := run(t.Context(), []string{"provider", "probe", "--config", path}, nil, &out, &diag, false)
		if code != 1 || calls.Load() != int32(i+1) || !strings.Contains(out.String(), "output limit ("+tc.limit+" tokens)") ||
			!strings.Contains(diag.String(), "up to "+tc.limit+" output tokens") || !strings.Contains(diag.String(), tc.hint) || strings.Contains(out.String()+diag.String(), "private") {
			t.Fatal("incorrect limit, disclosure or replay after reasoning-only response")
		}
	}
}

func TestProbeProcessRejectsUnknownEncoding(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Encoding", "private-encoding")
		w.WriteHeader(200)
	}))
	defer server.Close()
	home := t.TempDir()
	cmd := headlessProcess(t.Context(), home, "probe", writeCLIConfig(t, server.URL))
	cmd.Dir = t.TempDir()
	var diag bytes.Buffer
	cmd.Stderr = &diag
	output, err := cmd.Output()
	if err == nil || cmd.ProcessState.ExitCode() != 1 || calls.Load() != 1 || !bytes.Contains(output, []byte("Invalid protocol")) {
		t.Fatal("encoding rejection missing")
	}
	for _, value := range []string{"private-encoding", "RESTY", "process-secret", server.URL, "gpt-test", "config.json"} {
		if strings.Contains(diag.String(), value) || bytes.Contains(output, []byte(value)) {
			t.Fatal("private probe data reached process output")
		}
	}
	if files, err := os.ReadDir(home); err != nil || len(files) != 0 {
		t.Fatal("probe created local data")
	}
}
