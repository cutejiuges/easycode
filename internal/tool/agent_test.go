package tool

import (
	"strings"
	"testing"

	"easycode/internal/domain"
)

func TestAgentBoundaries(t *testing.T) {
	const args = `{"description":"检查","subagent_type":"Review","prompt":"  @路径\n\t/命令 "}`
	decode := func(s string) (ReadyCall, error) {
		return decodeFacadeInput(domain.ProviderOpenAI, CapabilityAgent, WireStructured, "call", []byte(s))
	}
	for _, raw := range []string{strings.Replace(args, "Review", "review", 1), strings.Replace(args, "检查", strings.Repeat("你", 86), 1), `{"extra":1,` + args[1:], `{"prompt":"x",` + args[1:]} {
		if _, err := decode(raw); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
	call, err := decode(args)
	if err != nil || call.agent.Prompt != "  @路径\n\t/命令 " {
		t.Fatal(err)
	}
	id, _ := GenerateInvocationID()
	inv, _ := NewInvocation(id, call)
	h, err := NewAgentHandoff(inv, 42, 8192)
	if err != nil || h.Budget().ActualBytes() != len(domain.AgentHandoffText(42)) || h.Budget().Allowance() != 8192 || h.Status() != ResultBackgrounded || h.AgentResult().Receipt != nil {
		t.Fatal("handoff", err)
	}
	if _, err = NewAgentHandoff(inv, 0, 8192); err == nil {
		t.Fatal("missing admission")
	}
	child, _ := domain.GenerateThreadID()
	usage := domain.UnknownUsageMetric()
	sample, _ := domain.NewSampleUsage(usage, usage, usage, usage, usage)
	fields := sample.Fields()
	body := strings.Repeat("文", 500)
	preview, why := AgentPreview(body, 1024)
	b, _ := NewResultBudgetMetadata(1024, len(preview), why)
	r, err := NewAgentResult(inv, "ok", preview, &AgentReceipt{child, 8, domain.ContentFingerprint([]byte("done")), domain.AgentStats{Samples: 1, Usage: &fields}, len(body)}, b)
	if err != nil || r.Budget().Reason() != BudgetShortened || len(preview) > 1024 || !strings.HasSuffix(preview, agentMarker) {
		t.Fatal("invalid result", err)
	}
}
