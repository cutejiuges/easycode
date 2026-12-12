package hook

import (
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestOutputSubsetAndNoFreeTextFeedback(t *testing.T) {
	deny := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"secret-sentinel"}}`
	for _, test := range []struct {
		exit int
		out  string
		code domain.HookCode
	}{
		{0, "", domain.HookOK}, {0, " \n", domain.HookOK}, {0, "{ }", domain.HookOK}, {0, deny, domain.HookDenied},
		{2, "invalid", domain.HookDenied}, {1, deny, domain.HookExitFailed},
		{0, strings.Replace(deny, `"deny"`, `"allow"`, 1), domain.HookOutputInvalid},
		{0, strings.Replace(deny, `"deny"`, `"ask"`, 1), domain.HookOutputInvalid},
		{0, strings.Replace(deny, `"hookEventName":`, `"updatedInput":{},"hookEventName":`, 1), domain.HookOutputInvalid},
		{0, `{"decision":"block","reason":"secret"}`, domain.HookOutputInvalid},
		{0, `{"hookSpecificOutput":null}`, domain.HookOutputInvalid}, {0, "{} {}", domain.HookOutputInvalid},
		{0, string([]byte{0xff}), domain.HookOutputInvalid}, {0, strings.Repeat(" ", domain.MaxHookOutputBytes) + "{}", domain.HookOutputLimit},
	} {
		parsed := ParseExecution(domain.HookPreToolUse, domain.HookFeedbackNone, test.exit, []byte(test.out), domain.HookRewriteContext{})
		status, code := parsed.Status, parsed.Code
		if code != test.code || !status.ValidCode(code) {
			t.Fatalf("exit %d output %.30q got %s/%s", test.exit, test.out, status, code)
		}
		if strings.Contains(string(code), "secret") {
			t.Fatal("secret escaped")
		}
	}
}

func TestToolDecisionAndDisclosureAreAtomic(t *testing.T) {
	input, _ := domain.NewHookWriteInput("a", "old")
	rewrite, _ := domain.NewHookRewriteContext(input, domain.HookWriteProfile)
	combined := []byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","additionalContext":"review","updatedInput":{"file_path":"b","content":"new"}}}`)
	got := ParseExecution(domain.HookPreToolUse, domain.HookFeedbackModel, 0, combined, rewrite)
	if got.Permission != domain.HookPermissionAsk || got.Feedback.Content() != "review" || got.Replacement.Empty() {
		t.Fatalf("incomplete pre decision: %+v", got)
	}
	got = ParseExecution(domain.HookPreToolUse, domain.HookFeedbackNone, 0, combined, rewrite)
	if got.Code != domain.HookFeedbackNotAllowed || got.Permission != "" || !got.Replacement.Empty() || !got.Feedback.Empty() {
		t.Fatal("rejected disclosure partially applied")
	}
	for _, test := range []struct {
		decision string
		code     domain.HookCode
	}{
		{`"behavior":"allow"`, domain.HookOK},
		{`"behavior":"deny"`, domain.HookDenied},
		{`"behavior":"allow","updatedInput":{}`, domain.HookOutputInvalid},
		{`"behavior":"deny","behavior":"allow"`, domain.HookOutputInvalid},
	} {
		out := []byte(`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{` + test.decision + `}}}`)
		got = ParseExecution(domain.HookPermissionRequest, domain.HookFeedbackNone, 0, out, domain.HookRewriteContext{})
		if got.Code != test.code || (got.Permission == domain.HookPermissionAllow) != (test.code == domain.HookOK) {
			t.Fatalf("wrong permission decision: %+v", got)
		}
		async := domain.HookRunIdentity{Event: domain.HookPermissionRequest, Async: true}
		got = ParseCommand(async, domain.HookFeedbackNone, 0, out, domain.HookRewriteContext{})
		if got.Status != domain.HookError || got.Code != domain.HookOutputInvalid || got.Permission != "" || !got.Feedback.Empty() {
			t.Fatal("background approval control did not produce a safe diagnostic")
		}
	}
}
