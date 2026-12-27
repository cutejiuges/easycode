package tool

import (
	"easycode/internal/domain"
	"fmt"
	"strings"
	"testing"
)

func TestExecRootAlias(t *testing.T) {
	shell, _ := NewShellProfile("sh", "/bin/sh")
	environment, _ := NewEnvironmentPolicy("test", nil)
	sandbox, _ := NewSandboxProfile("test", false, true)
	var fingerprint string
	for i, field := range []string{"", `,"workdir":""`, `,"workdir":"."`, `,"workdir":"\u002e"`, `,"workdir":"src"`, `,"workdir":".cache"`} {
		data := []byte(`{"command":"pwd"` + field + "}")
		input, err := DecodeExecInput(data)
		if err != nil {
			t.Errorf("case %d: %v", i, err)
			continue
		}
		if i >= 4 {
			if field != `,"workdir":"`+input.Workdir()+`"` {
				t.Error("subdirectory changed")
			}
			continue
		}
		call, _ := NewExecReadyCall(ProviderCallID(fmt.Sprintf("call-%d", i)), input)
		id := InvocationID(fmt.Sprintf("018f1d8a-7b5c-7def-8abc-456789abcde%d", i))
		inv, _ := NewExecInvocation(id, call)
		candidate, err := NewExecCandidate(inv, shell, environment, sandbox)
		if err != nil || candidate.Invocation().InvocationID() != id || input.Workdir() != "" || (i > 0 && fingerprint != candidate.Fingerprint()) {
			t.Errorf("case %d: inconsistent candidate: %v", i, err)
		}
		fingerprint = candidate.Fingerprint()
		original, _ := NewInvocation(id, call)
		if ValidateNativeCallInput(original, domain.ProviderOpenAI, "exec_command", inv.ProviderCallID(), WireStructured, []byte(`{"command":"pwd","workdir":"src"}`)) == nil {
			t.Fatal("tampered workdir accepted")
		}
	}
	if _, err := NewExecInput("pwd", ".", 0); err == nil {
		t.Error("non-wire dot accepted")
	}
}

func TestModelSearchRootOnly(t *testing.T) {
	for _, s := range []string{"", `,"path":""`, `,"path":"."`, `,"path":".cache"`, `,"path":null`, `,"path":"./"`, `,"path":"src/."`, `,"path":"../"`} {
		data := []byte(`{"pattern":"x"` + s + `}`)
		g, a := DecodeGlobInput(data)
		r, b := DecodeGrepInput(data)
		valid := s == "" || s == `,"path":""` || s == `,"path":"."` || s == `,"path":".cache"`
		if (a == nil) != valid || (b == nil) != valid || valid && (g.Path() != r.Path() || g.Path() != "" && g.Path() != ".cache" || strings.Contains(s, ".cache") && g.Path() != ".cache") {
			t.Fatal("invalid root normalization", s, a, b)
		}
	}
	if _, err := NewGlobInput("x", ".", 1); err == nil {
		t.Fatal("internal dot accepted")
	}
}

func TestExecWireLimits(t *testing.T) {
	check := func(data string, want execInputError) {
		t.Helper()
		_, err := DecodeExecInput([]byte(data))
		if want == "" && err == nil {
			return
		}
		msg, ok := ExecInputSummary(domain.ProviderOpenAI, err)
		if !ok || err != want || strings.Contains(msg, "private-marker") {
			t.Errorf("length %d: %v (%q), want %s", len(data), err, msg, want)
		}
	}
	base := `{"command":"pwd"}`
	full := base + strings.Repeat(" ", 81920-len(base))
	check(full, "")
	check(full+" ", execObjectTooLarge)
	command := `{"command":"` + strings.Repeat("x", 65536)
	check(command+`"}`, "")
	check(command+`x"}`, execInvalidCommand)
	check(`{"command":" ","workdir":"../","timeout_ms":0}`, execInvalidCommand)
	check(`{"command":"private-marker","private-marker":1}`, execInvalidObject)
	check(`{"command":"pwd","timeout_ms":0}`, execInvalidTimeout)
	check(`{"command":"pwd","workdir":"\u0000"}`, execInvalidWorkdir)
	for _, wd := range []string{"./src", "a//b", "a/../b", "/src", `a\b`, "src/."} {
		check(fmt.Sprintf(`{"command":"private-marker","workdir":%q,"timeout_ms":0}`, wd), execInvalidWorkdir)
	}
}

func TestExecReceiptHasNoProcessOutcome(t *testing.T) {
	input, _ := NewExecInput("run", "", 10000)
	ready, _ := NewExecReadyCall("exec", input)
	inv, _ := NewExecInvocation("018f1d8a-7b5c-7def-8abc-456789abcdef", ready)
	receipt, _ := NewModelPreview(BackgroundReceipt)
	meta, _ := NewExecResultMetadata("", 0, false, 0, ExecStreamStats{}, ExecStreamStats{}, false, false, false)
	result, err := NewExecInvocationResult(inv, ResultBackgrounded, "user_backgrounded", receipt, meta)
	requireNoError(t, err)
	for _, mutate := range []func(*InvocationResult){
		func(r *InvocationResult) { r.execMetadata.exitKnown = true },
		func(r *InvocationResult) { r.execMetadata.cancelled = true },
		func(r *InvocationResult) { r.code = "ok" },
		func(r *InvocationResult) { r.capability = CapabilityRead },
		func(r *InvocationResult) { r.preview.text = "moved"; r.budget.actual = len(r.preview.text) },
		func(r *InvocationResult) {
			r.execMetadata.stdoutSaving, _ = NewArtifactSaving(ArtifactUnavailable, "quota_exceeded", ArtifactDescriptor{})
		},
	} {
		bad := result
		mutate(&bad)
		if bad.Validate() == nil {
			t.Fatal("forged receipt accepted")
		}
	}
}
