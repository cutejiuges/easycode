// Package domain 定义不依赖 I/O 和框架的核心领域类型。
package domain

// SessionID 标识一棵完整会话线程树。
type SessionID string

// ServiceID 标识实际请求使用的服务前缀，不代表凭据或账户。
type ServiceID string

// Valid 只接受完整的小写 SHA-256 表示。
func (id ServiceID) Valid() bool { return ValidFingerprint(string(id)) }

// ThreadID 标识根线程或 Subagent 线程。
type ThreadID string

// TurnID 标识一次用户输入到最终结束的 turn。
type TurnID string

// TODO(P3): ItemID 与 CallID 仅为工具幂等账本及结果配对保留；由后续 OpenSpec 同时提供真实消费者、验证与测试时启用，否则删除。
// ItemID 标识模型原生 item 或共享语义 item。
type ItemID string

// CallID 标识一次工具调用，并作为副作用幂等键。
type CallID string

// ProviderFamily 标识 provider 协议家族，而不是具体厂商名称。
type ProviderFamily string

const (
	ProviderAnthropic ProviderFamily = "anthropic"
	ProviderOpenAI    ProviderFamily = "openai"

	// AnthropicMessagesWire 与 OpenAIResponsesWire 是当前持久化的协议身份。
	AnthropicMessagesWire = "messages"
	OpenAIResponsesWire   = "responses"
)

// Valid 判断 provider 家族是否受支持。
func (family ProviderFamily) Valid() bool {
	return family.Wire() != ""
}

// Wire 返回该协议家族唯一的当前 wire 标识。
func (family ProviderFamily) Wire() string {
	switch family {
	case ProviderAnthropic:
		return AnthropicMessagesWire
	case ProviderOpenAI:
		return OpenAIResponsesWire
	default:
		return ""
	}
}
