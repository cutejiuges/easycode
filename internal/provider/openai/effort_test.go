package openai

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
	startup, err := domain.NewOpenAIInference("high", "auto", 8192)
	if err != nil {
		t.Fatalf("create startup: %v", err)
	}
	policy := testCachePolicy(t, domain.OpenAICacheOmit, domain.OpenAIHTTPSSE)
	instance, err := New(Config{Inference: startup, CachePolicy: policy, BaseURL: "https://example.invalid", Model: "fixture-model", APIKey: secret.New("fixture-key")})
	if err != nil {
		t.Fatal(err)
	}
	defer closeProvider(t, instance)
	c := testConversation(t, instance)
	c.history.Append(testInputEntry(t, NewUserItem("same candidate input")))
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
			body, err := plan.body()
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
			name := fmt.Sprintf("responses/%s/%s/%s/%s", policy.Anthropic(), choice.Mode(), choice.Level(), plan.purpose)
			actual.Write(testsupport.EffortGoldenRecord(t, name, body, evidence, selected, plan.purpose))
		}
	}
	testsupport.CheckEffortGolden(t, actual.Bytes())
}
