package anthropic

import (
	"easycode/internal/domain"
	"easycode/internal/provider"
)

// PrepareAsyncContext 准备工具结果之后无用户追加的异步上下文。
func (conversation *Conversation) PrepareAsyncContext(value domain.AsyncHookContext) (*provider.PreparedModelContext, error) {
	return conversation.inputPreparation().PrepareAsyncContext(value)
}

// asyncHookEntry 保持独立的用户层消息及每个检查的有序原生文本块。
func asyncHookEntry(value domain.AsyncHookContext) nativeHistoryEntry {
	content := make([]NativeItem, len(value.Blocks))
	for i, text := range value.Blocks {
		content[i] = NativeItem{Type: blockTypeText, Text: text}
	}
	input := nativeMessage{Role: roleUser, Content: content}
	delivery := value.Delivery.Clone()
	return nativeHistoryEntry{Kind: nativeHistoryAsyncContext, TurnID: delivery.TurnID, AsyncInput: &input, AsyncDelivery: &delivery}
}

// NativeAsyncContext 按实际模型文本还原已验证的异步增量。
func (entry nativeHistoryEntry) NativeAsyncContext() domain.AsyncHookContext {
	value := domain.AsyncHookContext{Delivery: entry.AsyncDelivery.Clone(), Blocks: make([]string, len(entry.AsyncInput.Content))}
	for i, block := range entry.AsyncInput.Content {
		value.Blocks[i] = block.Text
	}
	return value
}

func (c *Conversation) PrepareAgentContext(value domain.AgentContext) (*provider.PreparedModelContext, error) {
	return c.inputPreparation().PrepareAgentContext(value)
}

func agentReportEntry(value domain.AgentContext) nativeHistoryEntry {
	input := nativeMessage{Role: roleUser, Content: []NativeItem{{Type: blockTypeText, Text: value.Text}}}
	return nativeHistoryEntry{Kind: domain.NativeCommitAgentReport, TurnID: value.Delivery.TurnID, AgentInput: &input, AgentDelivery: &value.Delivery}
}

func (e nativeHistoryEntry) NativeAgentContext() domain.AgentContext {
	return domain.AgentContext{Delivery: *e.AgentDelivery, Text: e.AgentInput.Content[0].Text}
}

// CheckAgentBase 在相同窗口上验证不带报告的完整请求，不建立流。
func (c *Conversation) CheckAgentBase(input provider.TurnInput) error {
	_, err := c.compileSamplingWindow(c.history.ActiveSnapshot().RequestEntries(), input)
	return err
}
