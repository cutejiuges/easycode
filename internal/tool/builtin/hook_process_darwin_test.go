//go:build darwin

package builtin

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"easycode/internal/domain"
)

func runHookFixtureForEvent(t *testing.T, root, command string, event domain.HookEvent) domain.HookRunResult {
	t.Helper()
	w := openFixtureWorkspace(t, root)
	defer w.Close()
	env := filterCommandEnvironment([]string{"PATH=/usr/bin:/bin", "API_KEY=secret-sentinel", "HTTPS_PROXY=proxy-secret"})
	env.executable, _ = os.Executable()
	parse := func(_ domain.HookRunIdentity, _ domain.HookFeedbackPolicy, exit int, b []byte, _ domain.HookRewriteContext) domain.HookParsedOutput {
		if exit == 2 && (event == domain.HookPreToolUse || event == domain.HookStop) {
			return domain.HookParsedOutput{Status: domain.HookBlock, Code: domain.HookDenied}
		}
		if exit != 0 {
			return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookExitFailed}
		}
		if !bytes.Equal(bytes.TrimSpace(b), []byte("{}")) {
			return domain.HookParsedOutput{Status: domain.HookError, Code: domain.HookOutputInvalid}
		}
		return domain.HookParsedOutput{Status: domain.HookContinue, Code: domain.HookOK}
	}
	r, err := NewHookRunner(w, env, parse)
	if err != nil {
		t.Fatal(err)
	}
	if code := r.Preflight(context.Background()); code != domain.HookOK {
		t.Fatal(code)
	}
	var d domain.HookDeclaration
	switch event {
	case domain.HookPermissionRequest:
		matcher, _ := domain.ParseHookMatcher("Write")
		d, err = domain.NewHookDeclaration(domain.HookSourceUser, event, domain.HookFeedbackNone, domain.HookDigest(nil), "delegate", matcher, command, 5)
		d.Delegatable = true
	case domain.HookStop:
		d, err = domain.NewStopHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, strings.Repeat("a", 64), "check", command, 5)
	case domain.HookPreCompact:
		scope, scopeErr := domain.ParsePreCompactHookScope("manual")
		if scopeErr != nil {
			t.Fatal(scopeErr)
		}
		d, err = domain.NewPreCompactHookDeclaration(domain.HookSourceProject, domain.HookFeedbackNone, strings.Repeat("a", 64), "check", scope, command, 5)
	default:
		d, err = domain.NewHookDeclaration(domain.HookSourceProject, event, domain.HookFeedbackNone, strings.Repeat("a", 64), "check", 7, command, 5)
	}
	if err != nil {
		t.Fatal(err)
	}
	id := "018f1d8a-7b5c-7def-8abc-456789abcdef"
	p, _ := domain.NewHookPlan(id, domain.HookExec, []domain.HookReference{d.Reference})
	run, _ := domain.NewHookRunIdentity(p, 0)
	i, _ := domain.NewHookExecInput("echo model-command", "", 1000)
	input, err := domain.NewHookInput(domain.SessionID(id), domain.ThreadID(id), domain.TurnID(id), "call", "exec_command", root, i, domain.HookExecProfile)
	if err != nil {
		t.Fatal(err)
	}
	if event == domain.HookPermissionRequest {
		p, err = domain.NewHookPlan(id, domain.HookWrite, []domain.HookReference{d.Reference})
		if err != nil {
			t.Fatal(err)
		}
		run, _ = domain.NewHookRunIdentity(p, 0)
		write, _ := domain.NewHookWriteInput("file", "content")
		base, _ := domain.NewHookInput(domain.SessionID(id), domain.ThreadID(id), domain.TurnID(id), "call", "Write", root, write, domain.HookWriteProfile)
		input, err = domain.NewPermissionHookInput(base, id, domain.HookDigest(nil), domain.PermissionCandidate{Operation: "create", Diff: "entire candidate"})
		if err != nil {
			t.Fatal(err)
		}
		input, err = input.WithDelegation()
		if err != nil {
			t.Fatal(err)
		}
	}
	if event == domain.HookPostToolUse {
		response, _ := domain.NewHookExecResponse(domain.HookExecMetadata{Workdir: "", ExitKnown: true, ExitCode: 7})
		input, err = domain.NewPostHookInput(domain.SessionID(id), domain.ThreadID(id), domain.TurnID(id), "call", "exec_command", root, i, response)
		if err != nil {
			t.Fatal(err)
		}
	}
	if event == domain.HookPostToolUseFailure {
		input, err = domain.NewFailureHookInput(domain.SessionID(id), domain.ThreadID(id), domain.TurnID(id), "call", "exec_command", root, i, "process_start_failed")
		if err != nil {
			t.Fatal(err)
		}
	}
	if event == domain.HookStop {
		ref := domain.AssistantSampleReference{TurnID: domain.TurnID(id)}
		plan, _ := domain.NewStopChecksPlan(ref, 0, []domain.HookReference{d.Reference})
		run, _ = domain.NewStopHookRunIdentity(plan, 0)
		stopInput, err := domain.NewStopInput(domain.SessionID(id), domain.ThreadID(id), ref, root, false, "  saved answer\n")
		if err != nil {
			t.Fatal(err)
		}
		input, err = domain.NewStopHookInput(stopInput)
		if err != nil {
			t.Fatal(err)
		}
	}
	if event == domain.HookPreCompact {
		scope := domain.ManualCompactionScope()
		target, targetErr := domain.NewPreCompactHookTarget(domain.CompactionID(id), scope)
		if targetErr != nil {
			t.Fatal(targetErr)
		}
		run, err = domain.NewPreCompactHookRunIdentity(target, domain.HookDigest(nil), 0)
		if err != nil {
			t.Fatal(err)
		}
		input, err = domain.NewPreCompactHookInput(domain.SessionID(id), domain.ThreadID(id), domain.CompactionID(id), scope, root, "preserve verification")
		if err != nil {
			t.Fatal(err)
		}
	}
	result := r.Run(context.Background(), run, d, input, 5*time.Second).Result
	if result.Validate() != nil {
		t.Fatal("invalid hook result")
	}
	return result
}
func TestDelegatedApprovalCanReadOnlyCandidateAndSystemResources(t *testing.T) {
	testHookProcessIsolation(t, domain.HookPermissionRequest)
}

func TestHookProcessReceivesStdinWithoutGrantingWritesOrNetwork(t *testing.T) {
	testHookProcessIsolation(t, domain.HookPreToolUse)
}

func TestPreCompactProcessReceivesScopedStdinWithoutGrantingWritesOrNetwork(t *testing.T) {
	testHookProcessIsolation(t, domain.HookPreCompact)
}

func testHookProcessIsolation(t *testing.T, event domain.HookEvent) {
	t.Helper()
	root := t.TempDir()
	private := filepath.Join(t.TempDir(), "session-secret")
	writeBuiltinFixture(t, private, []byte("private"), 0600)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	command := fmt.Sprintf(`input=$(/bin/cat); case "$input" in *'"tool_name":"exec_command"'*) ;; *) exit 9;; esac; test -z "$API_KEY$HTTPS_PROXY" || exit 8; test -r . || exit 7; (printf bad > forbidden-file) 2>/dev/null && exit 6; /bin/cat %q >/dev/null 2>&1 && exit 5; /usr/bin/nc -z 127.0.0.1 %d >/dev/null 2>&1 && exit 4; printf '{}'`, private, port)
	if event == domain.HookStop {
		command = strings.Replace(command, `"tool_name":"exec_command"`, `"hook_event_name":"Stop"`, 1)
	}
	if event == domain.HookPreCompact {
		command = strings.Replace(command, `"tool_name":"exec_command"`, `"custom_instructions":"preserve verification"`, 1)
	}
	if event == domain.HookPermissionRequest {
		script := filepath.Join(root, "mutable")
		writeBuiltinFixture(t, script, []byte("exit 0"), 0600)
		command = fmt.Sprintf(`input=$(/bin/cat); case "$input" in *'"presentation":"entire candidate"'*) ;; *) exit 9;; esac
test "$PWD" = /bin && test -z "$HOME$API_KEY$HTTPS_PROXY" || exit 8
/bin/cat %q && exit 7
/bin/sh %q && exit 6
(printf bad > %q) && exit 5
/usr/bin/nc -z 127.0.0.1 %d && exit 4
printf '{}'`, private, script, filepath.Join(root, "forbidden-file"), port)
	}
	result := runHookFixtureForEvent(t, root, command, event)
	if result.Status != domain.HookContinue || !result.ExitKnown || result.ExitCode != 0 {
		t.Fatalf("restricted hook failed: %#v", result)
	}
	if _, err := os.Stat(filepath.Join(root, "forbidden-file")); !os.IsNotExist(err) {
		t.Fatal("hook wrote workspace")
	}
}
