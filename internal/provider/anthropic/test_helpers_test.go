package anthropic

import (
	"testing"

	"easycode/internal/domain"
	"easycode/internal/provider"
	"easycode/internal/provider/testsupport"
	"easycode/internal/tool"
)

func testAnthropicToolView(t *testing.T) tool.FacadeView {
	t.Helper()
	view, err := testsupport.ToolCatalog(t).View(domain.ProviderAnthropic)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func testAnthropicTurnInput(t *testing.T, conversation provider.Conversation, text string) provider.TurnInput {
	t.Helper()
	testCommitUserInput(t, conversation.(*Conversation), text)
	return testsupport.DefaultSamplingInput(t, conversation.(*Conversation).provider.config.Inference)
}

func nativeMessagePointer(message nativeMessage) *nativeMessage {
	owned := message.clone()
	return &owned
}

// testConversation 使用当前显式身份契约创建测试会话。
func testConversation(t *testing.T, instance *Provider) *Conversation {
	t.Helper()
	value, err := instance.NewConversation("01900000-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	return value.(*Conversation)
}

// testCachePolicy 防止显式策略构造失败后，被实例当作未配置并采用默认策略。
func testCachePolicy(t *testing.T, mode domain.AnthropicCacheMode) domain.CachePolicy {
	t.Helper()
	policy, err := domain.NewCachePolicy(mode, domain.OpenAICacheOmit, domain.OpenAIHTTPSSE)
	if err != nil {
		t.Fatalf("create cache policy: %v", err)
	}
	return policy
}
