## Why

第四阶段 G09 解决 HTTP 流在交付前没有完整超时边界、关闭后无法确认传输工作已全部退出的问题。当前 Resty 会在 `Execute` 返回前同步初始化 gzip，已有 SSE 空闲计时覆盖不到这段等待，`Client.Close` 返回也没有证明活动登记归零和空闲连接已释放。

## What Changes

- 给每次实际 HTTP SSE 尝试独立的五分钟建立预算，覆盖请求发送、响应头等待、内容解码初始化直到有效响应交接。保留调用者更早的取消和期限，交接后只保留原有调用者约束与流空闲策略。
- 让交接、建立超时、取消和客户端关闭有唯一先后次序。区分本地到期与用户取消，保留采样、摘要和 Hook 的既有错误分类。
- **BREAKING** 对 HTTP SSE 请求停止自动跟随重定向。以第一个 3xx 响应作为建立失败处理，防止一次生成经 307 或 308 再次发送。使用跳转地址的网关需要配置最终 API 前缀。
- 区分单流排空、停止接纳与客户端最终关闭。客户端主动解除阻塞，等传输层拥有的工作全部退出后显式释放自有 HTTP 空闲连接，向所有关闭者交付同一结果，保留本次关闭中实际返回的响应体清理失败。OpenAI 协调 HTTP 与 WebSocket 的关闭，保持原有回退限制。
- 用真实本地 HTTP 连接、受控计时和阻塞点证明结束顺序，沿用双 Provider 采样及压缩的错误分类、终态和请求回归。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `provider/http-stream-transport` — 补充建立期限、重定向处理、交接竞争、单流排空及客户端最终关闭的可观察保证。

## Impact

- 主要涉及 `internal/provider/transport/client.go`、`sse.go` 和关闭测试。仅在 Provider 内部为 OpenAI 的双通道退出提供停止接纳入口，保留对上层的 `Close() error`。核对固定依赖 `resty.dev/v3 v3.0.0-rc.4` 的真实行为，不升级依赖。
- 保持 `provider/stream-lifecycle` 的清理顺序，保持规范正文、缓存指纹、WebSocket 协议、配置项和错误码。既有无响应请求可能更早以请求失败结束。
- 独立实施并验收，向 [G11](../2026-12-19-separate-chat-resource-lifecycles/proposal.md) 提供可等待的 Provider 关闭结果。传输层不负责等待 Runtime、输出消费者、writer 或租约。
