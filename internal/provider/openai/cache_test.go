package openai

import (
	"bytes"
	"os"
	"testing"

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
