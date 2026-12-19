package anthropic

import (
	"bytes"
	"fmt"
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestRuntimeEffortRequestPolicyGolden(t *testing.T) {
	var actual bytes.Buffer
	for _, mode := range []string{"disabled", "adaptive", "enabled"} {
		thinkingMode := domain.ThinkingMode(mode)
		thinkingBudget := uint64(0)
		thinkingDisplay := domain.ThinkingDisplay("")
		if thinkingMode == domain.ThinkingEnabled {
			thinkingBudget = 1024
		}
		if thinkingMode != domain.ThinkingDisabled {
			thinkingDisplay = domain.DisplayOmitted
		}
		thinking, err := domain.NewThinkingSettings(thinkingMode, thinkingBudget, thinkingDisplay)
		if err != nil {
			t.Fatalf("create thinking: %v", err)
		}
		startup, err := domain.NewAnthropicInference(thinking, "high", 8192)
		if err != nil {
			t.Fatalf("create startup: %v", err)
		}
		for _, cache := range []domain.AnthropicCacheMode{domain.AnthropicCacheDisabled, domain.AnthropicCache5m, domain.AnthropicCache1h} {
			policy := testCachePolicy(t, cache)
			instance, err := New(Config{Inference: startup, CachePolicy: policy, BaseURL: "https://example.invalid", Model: "fixture-model", APIKey: secret.New("fixture-key")})
			if err != nil {
				t.Fatal(err)
			}
			func() {
				defer closeAnthropicProvider(t, instance)
				c := testConversation(t, instance)
				c.history.Append(testInputEntry(t, newUserMessage("same candidate input")))
				for _, choice := range testsupport.EffortChoices(t) {
					selected, err := choice.Apply(startup)
					if err != nil {
						t.Fatal(err)
					}
					input := testsupport.DefaultSamplingInput(t, selected)
					ordinary, err := c.planSamplingRequest(c.history.Snapshot(), input)
					if err != nil {
						t.Fatal(err)
					}
					compact := testsupport.CompactionInput(t, input, "preserve failures", 4096)
					summary, err := c.planCompactionRequest(c.history.Snapshot(), compact)
					if err != nil {
						t.Fatal(err)
					}
					for _, plan := range []samplingRequestPlan{ordinary, summary} {
						body, err := plan.body(cache)
						if err != nil {
							t.Fatal(err)
						}
						evidence, err := plan.evidence()
						if err != nil {
							t.Fatal(err)
						}
						if instance.config.Inference != startup || selected.MaxOutputTokens() != startup.MaxOutputTokens() {
							t.Fatal("operation mutated startup")
						}
						name := fmt.Sprintf("%s/%s/%s/%s/%s", mode, cache, choice.Mode(), choice.Level(), plan.purpose)
						actual.Write(testsupport.EffortGoldenRecord(t, name, body, evidence, selected, plan.purpose))
					}
				}
			}()
		}
	}
	testsupport.CheckEffortGolden(t, actual.Bytes())
}
