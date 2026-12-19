## Why

压缩缩短了请求，却没有缩短两家 Provider 在普通采样、候选准备和工具结果预检时复制、重验的原生历史。固定摘要和有效后缀后，这些路径仍受归档长度影响，直接截断还会丢失跨 checkpoint 的采样资格与去重事实。

## What Changes

- 分开测量普通请求、候选、工具预检与准备、窗口投影和规划。另计压缩预检、实际压缩、恢复与常驻内存。现有应用测试的调用次数只能定位路径，采纳前还需验证增长趋势和净收益。
- 让每次日常读取只复制当前活动条目及所需摘要。沿用一套序列规则，区分历史覆盖范围、可采样前驱、可再次压缩的新增内容与待配对调用。
- 从实际压缩来源派生校验状态，确认持久化后与 checkpoint 一起安装。自动压缩只纳入已提交内容，原候选丢弃后在新窗口按冻结输入重建。恢复与离线预览继续按原顺序验证所有记录。
- 双协议按相同历史核对请求字节、原生顺序、用量、规划、缓存和恢复结果。若收益不足或等价性不成立，停止采纳并据实修订提案。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `provider/native-history-persistence` — 约束已压缩历史的日常读取成本、跨边界验证、发布隔离与恢复等价性。

## Impact

- 主要涉及 [NativeHistory](../../../../internal/provider/native_history.go)、[序列校验](../../../../internal/provider/native_sequence.go)、[恢复](../../../../internal/provider/native_replay.go)、[压缩流程](../../../../internal/provider/compaction_workflow.go) 及 OpenAI、Anthropic 适配器。内部辅助签名可随调用方一起调整，无新增依赖。
- [自动压缩](../../../../internal/runtime/auto_compaction.go)、[规划](../../../../internal/context/planning.go)、Session 和缓存是回归边界。保持原有接纳与终结职责、记录格式、opaque 内容、来源、请求与缓存规则。不将派生状态写入 Session，不用语义投影编译请求。
- 对应[第六阶段 G12](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)。G17 负责正文事件。这里固定事件实现和分包，依照同一历史分别验收和回退。
