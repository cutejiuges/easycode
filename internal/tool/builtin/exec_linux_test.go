//go:build linux && (amd64 || arm64)

package builtin

import (
	"testing"

	"easycode/internal/executor/process"
	"easycode/internal/tool"
)

func TestLinuxRejectsUnboundEntryAndInvalidReceipt(t *testing.T) {
	for _, args := range [][]string{{"--internal-command-child"}, {"--internal-command-child", "extra"}, {"--internal-git-child"}} {
		if handled, err := RunCommandChild(args); !handled || err == nil {
			t.Fatal("unbound child accepted")
		}
	}
	p := linuxProcess{}
	advance := func(kind byte) error {
		return p.advance(t.Context(), kind, 0, func() bool { t.Fatal("duplicate release"); return false })
	}
	if advance(commandStopped) != process.CleanupUnknown {
		t.Fatal("stop confirmed before preparation")
	}
	p.phase = releaseCommand
	if advance(commandExited) != process.CleanupUnknown || advance(commandStarted) != nil || advance(commandStarted) != process.CleanupUnknown || advance(commandExited) != nil || advance(commandExited) != process.CleanupUnknown {
		t.Fatal("invalid receipt sequence")
	}
}

func TestLinuxApprovalBindsActualSandbox(t *testing.T) {
	inv := processTestCandidate(t).Invocation()
	candidate, err := NewExecPlanner().Prepare(inv)
	if err != nil || candidate.Sandbox().Revision() != "linux-workspace-offline" || candidate.Environment().Revision() != "linux-minimal-command-environment" {
		t.Fatal("wrong Linux approval profile", err)
	}
	env, _ := tool.NewEnvironmentPolicy("minimal-command-environment", nil)
	profile, _ := tool.NewSandboxProfile("darwin-workspace-offline", false, true)
	foreign, err := tool.NewExecCandidate(inv, candidate.Shell(), env, profile)
	if err != nil || candidate.Fingerprint() == foreign.Fingerprint() {
		t.Fatal("platform missing from approval")
	}
	planner := NewSandboxPlanner()
	if _, err := planner.Plan(foreign, "/src"); err == nil {
		t.Fatal("another platform's approval accepted")
	}
	first, err := planner.Plan(candidate, "/src")
	other, e := planner.Plan(candidate, "/elsewhere")
	if err != nil || e != nil || first.CandidateFingerprint() != other.CandidateFingerprint() {
		t.Fatal("workspace affected candidate")
	}
}
