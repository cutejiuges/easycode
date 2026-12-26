## Why

本地复现中，OpenAI 兼容服务把失败状态和错误对象放进 `response.completed` 后，普通会话仍为 `apply_patch` 发起了审批。同一矛盾帧在连通探测中会被拒绝，正式会话也应在提交任何成功事实前识别冲突。

## What Changes

- **BREAKING** 收紧 Responses 成功终态。`response.status` 可省略，提供时只能是字符串 `completed`。`response.error` 与 `response.incomplete_details` 只允许缺失或 JSON null。
- 普通与 Plan 采样遇到矛盾完成帧以流协议错误结束。即使工具项已完整或已显示草稿，也不能形成成功样本、触发工具审批或执行、生成可供 Stop 或计划审阅的已提交文本。
- HTTP SSE 和 WebSocket 共用判定。独立摘要与探测复用同一判定，保留各自的失败类型和额外规则。合法 `response.failed`、`response.incomplete` 和 `type=error` 保持现有分类。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `provider/openai-responses-text` 在现有流归并要求中明确完成元数据的成功条件和冲突后的处理。

## Impact

涉及 `internal/provider/openai` 的归并器、普通采样、摘要、探测与相关回归。沿用原有取消、连接退役和提交边界。请求格式、缓存指纹、原生历史结构、Session、RuntimeEvent、工具与 Anthropic 行为不变。该修复独立于 F07，既有会话不追溯重写。
