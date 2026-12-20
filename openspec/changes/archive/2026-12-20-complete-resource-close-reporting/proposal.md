## Why

[复审 R06](../../../../docs/roadmap/architecture-governance.md#复审后的治理计划) 显示，已退役的 WebSocket 会从活动表摘除，主动重置时的关闭失败可能无人取得。搜索与命令调用也在退出时丢弃捕获器关闭结果。已确认的是错误传递缺口，尚无资源泄漏实证。

## What Changes

- 在连接退役前向所属 WSClient 归并安全失败，保留单连接与客户端各自的 Close 结果。覆盖普通连接、独立摘要、取消与显式重置，保留最终关闭的等待和幂等语义。
- 对搜索和 Exec 分开处理数据保存与资源释放。发布前无法确认数据完整时按现有保存状态降级，归还目录或预留资源失败由原宿主最终报告。覆盖未 Finish、部分创建和并发退出。
- 校正搜索捕获器的所有权描述。worker 只借用写入权，批次提交者等待其退出并负责结算。分别验证装配回滚、正式宿主关闭与超时升级，沿用 G20 单次交付规则。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `provider/openai-websocket` 明确已摘除连接的关闭结果归属及其与请求结果、降级的关系。
- `session/output-artifacts` 修正共享配额条款中搜索预留的持有者，明确捕获流发布与归还的失败边界、可读授权及最终关闭结果。

## Impact

涉及 OpenAI 连接、transport、artifact.Store、现有两项 Tool 捕获契约、内建执行器、只读调度及 App 关闭路径。保留连接和捕获器的 `Close() error` 签名。与 G23 在只读批次文件有交集，与 G24 共享宿主验收，后完成者负责联合复验。无 Provider 请求、缓存或 Tool/Session 持久化结构变更。
