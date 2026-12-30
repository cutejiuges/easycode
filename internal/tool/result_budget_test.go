package tool

import (
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestResultBudgetOrderedReservationAndActualCharge(t *testing.T) {
	for _, left := range []int{65535, 65536} {
		for _, sample := range []bool{false, true} {
			ledger := ResultBudget{sampleRemaining: 3, processed: 10}
			if sample {
				ledger.sampleUsed = SamplePreviewBytes - left - SafetyResultBytes
			} else {
				ledger.turnUsed = TurnPreviewBytes - left - (MaxBudgetCalls-12)*SafetyResultBytes
			}
			before := ledger
			if ledger.CanPairAgents() != (left == 65536) || ledger != before {
				t.Fatal("invalid pair preview", left, sample)
			}
			ticket, err := ledger.Reserve(CapabilityAgent, false)
			if err != nil || ledger.CanPairAgents() || ticket.Allowance() != domain.MaxAgentPreviewBytes {
				t.Fatal("overlapping preview reservation")
			}
		}
	}
	b := NewResultBudget()
	requireNoError(t, b.BeginSample(4))
	if _, err := b.Allowance("unknown"); err == nil {
		t.Fatal("unknown capability received a budget")
	}
	for _, capability := range []CapabilityID{CapabilityQuestion, CapabilitySkill} {
		if a, err := b.Allowance(capability); err != nil || a != 128<<10 {
			t.Fatal("invalid preview cap", capability, a, err)
		}
	}
	// 前两项实际共用 488 KiB。剩余 24 KiB 要为最后一次读取留下安全终态。
	for _, used := range []int{256 << 10, 232 << 10} {
		a, err := b.Allowance(CapabilityRead)
		requireNoError(t, err)
		m, err := NewResultBudgetMetadata(a, used, BudgetPreserved)
		if err != nil || b.Commit(CapabilityRead, m) != nil {
			t.Fatal("invalid read charge")
		}
	}
	if a, err := b.Allowance(CapabilityMCP); err != nil || a != 23<<10 {
		t.Fatal("MCP used the last reservation", a, err)
	}
	ticket, err := b.Reserve(CapabilityExec, true)
	if err != nil || ticket.Allowance() != 23<<10 || ticket.BaseAllowance() != 7<<10 {
		t.Fatal("wrong base after reservation", err)
	}
	base, err := NewResultBudgetMetadata(7<<10, 4<<10, BudgetPreserved)
	if err != nil || ticket.CommitBase(base) != nil || ticket.CommitFeedback(9, 1024) != nil || ticket.CommitFeedback(9, 1) == nil || ticket.Close() != nil {
		t.Fatal("invalid feedback accounting")
	}
	if next, err := b.Allowance(CapabilityRead); err != nil || next != 19<<10 {
		t.Fatal("unused reservation charged", next, err)
	}
	b = NewResultBudget()
	requireNoError(t, b.BeginSample(8))
	for i := 0; i < 8; i++ {
		allowance, err := b.Allowance(CapabilityRead)
		requireNoError(t, err)
		want := min(256<<10, (512<<10)-b.SampleUsed()-(7-i)*1024)
		if allowance != want {
			t.Fatalf("call %d allowance=%d want=%d", i, allowance, want)
		}
		metadata, err := NewResultBudgetMetadata(allowance, allowance, BudgetPreserved)
		requireNoError(t, err)
		requireNoError(t, b.Commit(CapabilityRead, metadata))
	}
	if b.SampleUsed() != SamplePreviewBytes {
		t.Fatal("sample budget not bounded exactly")
	}
	used := b.TurnUsed()
	requireNoError(t, b.BeginSample(1))
	allowance, err := b.Allowance(CapabilityGrep)
	if err != nil || allowance != 64<<10 {
		t.Fatalf("search allowance %d %v", allowance, err)
	}
	metadata, _ := NewResultBudgetMetadata(allowance, 80, BudgetPreserved)
	requireNoError(t, b.Commit(CapabilityGrep, metadata))
	if b.TurnUsed() != used+80 {
		t.Fatal("steering replenished turn or reservation was charged")
	}
}

func TestSkillPreviewUsesUTF8BytesAndRejectsPartialAttachments(t *testing.T) {
	input, _ := NewSkillLoadInput("review", "")
	ready, _ := NewSkillReadyCall("skill", input)
	inv, _ := NewSkillInvocation("018f1d8a-7b5c-7def-8123-456789abcdef", ready)
	source, _ := domain.NewSkillSource("project", ".", "easycode")
	text := strings.Repeat("读", 341) + "ab"
	attachment, err := domain.NewSkillAttachment(source, "review", domain.HookDigest(nil), "", text)
	requireNoError(t, err)
	preview, _ := NewModelPreview(text)
	result, err := NewSkillInvocationResult(inv, ResultSuccess, "ok", preview, attachment)
	if err != nil || result.Budget().Allowance() != 128<<10 || result.Budget().ActualBytes() != 1025 {
		t.Fatal("invalid skill budget", err)
	}
	over, _ := NewResultBudgetMetadata((128<<10)+1, 1025, BudgetPreserved)
	if _, err := result.WithBudget(over); err == nil {
		t.Fatal("excess allowance accepted")
	}
	frozen, err := FinalizeResult(result, 1024, BudgetPreserved)
	if _, ok := frozen.SkillAttachment(); err != nil || ok || frozen.Status() != ResultError || frozen.Budget().Reason() != BudgetRejected {
		t.Fatal("partial skill escaped", err)
	}
}

func requireNoError(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
