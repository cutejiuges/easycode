package app

import (
	"strings"
	"testing"

	"easycode/internal/tool/builtin"
)

// 原生成功不能被缺失的规则覆盖。退出成功也不能掩盖回收或交接异常。
func TestSandboxCheckConclusions(t *testing.T) {
	e := builtin.SandboxEvidence{Isolation: builtin.NativeIsolation, Rule: builtin.Missing, Stage: builtin.CheckPreparation}
	check := func(want SandboxAvailability, phrase string) {
		t.Helper()
		r := sandboxReport(e)
		body := r.Text()
		if r.Result != want || len(body) > 1024 || !strings.Contains(body, phrase) || strings.Count(body, "Next ") > 1 {
			t.Fatal(body)
		}
	}
	check(SandboxUnavailable, "System tool     Not checked")
	e.Rule, e.Tool = builtin.Observed, builtin.Missing
	check(SandboxUnavailable, "System tool     Missing")
	e.Stage, e.Shell = builtin.CheckLaunch, builtin.StartUnknown
	check(SandboxUnknown, "Inspect the local state")
	e.Stage, e.Shell, e.ExitKnown = builtin.CheckExit, builtin.Started, true
	check(SandboxAvailable, "Exit 0")
	e.ExitCode = 1
	check(SandboxUnavailable, "Exit 1")
	e.ExitCode, e.Isolation = 0, builtin.NoIsolationSelected
	check(SandboxUnknown, "Not selected")
	e.Isolation = builtin.NativeIsolation
	e.CleanupUnknown = true
	check(SandboxUnknown, "Exit 0")
	e = builtin.SandboxEvidence{Stage: builtin.CheckProgram}
	check(SandboxUnavailable, "trusted executable")
}
