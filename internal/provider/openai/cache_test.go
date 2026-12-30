package openai

import (
	"bytes"
	"os"
	"testing"

	"easycode/internal/codec"
	contextplan "easycode/internal/context"
	"easycode/internal/domain"
	"easycode/internal/provider/testsupport"
	"easycode/internal/secret"
)

func TestOpenAICacheRequestGolden(t *testing.T) {
	policy := testCachePolicy(t, domain.OpenAICacheThread, domain.OpenAIHTTPSSE)
	instance, err := New(Config{Model: "gpt-test", BaseURL: "https://example.invalid", APIKey: secret.New("fixture-key"), CachePolicy: policy})
	if err != nil {
		t.Fatal(err)
	}
	defer instance.Close()
	conversation := testConversation(t, instance)
	testCommitUserInput(t, conversation, "hello")
	input := testsupport.DefaultSamplingInput(t, instance.config.Inference)
	got, err := conversation.TestRequest(input)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/cache_thread_request.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), bytes.TrimSpace(want)) {
		t.Fatal("thread cache golden differs")
	}
}

func TestMCPResponsesDefinitions(t *testing.T) {
	plan := testSamplingPlan(t, "fixture", nil, nil, testsupport.MCPTools(t))
	http, err := plan.body()
	if err != nil {
		t.Fatal(err)
	}
	ws, err := plan.websocketBody("", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []codec.CanonicalJSON{http, ws} {
		var body struct {
			Instructions string         `json:"instructions"`
			Tools        []responseTool `json:"tools"`
		}
		if codec.Unmarshal(request.Bytes(), &body) != nil || body.Instructions != contextplan.WorkModeInstructions(domain.WorkModeDefault) || len(body.Tools) != 14 {
			t.Fatal("dynamic request")
		}
		for i, d := range body.Tools {
			if (d.Type == "custom") != (d.Name == "apply_patch") {
				t.Fatal("custom tool")
			}
			if i >= 11 && (d.Strict == nil || *d.Strict != (d.Name == "mcp__notes__empty") || d.Type != "function") {
				t.Fatal("dynamic strictness")
			}
		}
		if !bytes.Contains(body.Tools[12].Parameters, []byte(`"maxLength":1`)) || !bytes.Contains(body.Tools[13].Parameters, []byte(`"required":[]`)) {
			t.Fatal("constraints changed")
		}
	}
}
