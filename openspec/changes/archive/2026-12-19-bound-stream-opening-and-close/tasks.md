## 1. 固定失败窗口和验收基线

- [x] 1.1 核对 [设计](design.md) 的五阶段时序与 [增量规格](specs/provider/http-stream-transport/spec.md)。用 `go list -m resty.dev/v3` 和本地 HTTP 服务对照无响应头、残缺 gzip 头及正常响应。在受控取消后收回请求，记录现状、观察点和请求次数，不以等待超时推断永久泄漏。
- [x] 1.2 核对 `transport/close_test.go`、`client_test.go`、`websocket_test.go` 与 `scripts/race_policy.json` 的现有覆盖，执行 `make test-ratio`。列明需扩展的独立风险与可合并用例，确保测试和脚本预算不放宽。

## 2. 建立和交接

- [x] 2.1 在 `internal/provider/transport/client.go` 保留接纳前校验、正文快照和零重试。为单次 HTTP 尝试增加独立的五分钟建立计时和受控测试触发点。用 `TestStreamSSEUsesStableJSONAndHeaders` 与 `TestStreamSSESendsCanonicalSnapshotAfterInputMutation` 验证请求不变，已取消或停止接纳时不发送。
- [x] 2.2 将登记、到期、停止接纳与有效响应交接按同一决策排序。用可控时间与返回屏障验证截止点已到但回调迟到时拒绝交接，交接先成功时迟到回调无法切断长流，失败与成功都等计时回调退出。控制交接成功但监督者尚未启动的窗口，证明取消登记连续，只有接管方关闭 body。
- [x] 2.3 在建立失败路径先取消实际请求，再关闭所有已取得的 body 并注销。用已读完请求正文的真实服务端和客户端读取屏障分别确认无响应头和压缩头初始化停滞均可解除，部分 gzip 头不会续期。复用 `TestStreamSSEClosesBodyOnGzipDecoderError` 验证响应与错误并存时只关闭一次并保留原始分类。将仅观察通道关闭的断言补为可检出重复关闭的计数。
- [x] 2.4 区分本地建立超时、父取消、父期限和交接后的空闲超时。对照 `TestStreamSSECanBeCancelled`、`TestStreamSSEIdleTimeout`、`TestStreamSSEDecodesGzipIncrementally` 与 `TestStreamSSEHTTPErrorDoesNotLeakSecret`，验证长流、心跳、正常解码和错误脱敏。
- [x] 2.5 在私有客户端禁止自动跟随 HTTP 重定向。以本地 307 或 308 对照修订前后行为，确认原端一次、目标端零次、原响应收回且错误不含 `Location`。核对最终 API 前缀的配置说明。

## 3. 收回传输工作和连接

- [x] 3.1 保持 `sse.go` 中实际请求取消、body 关闭、reader 退出、可取消的末次发送、注销、关闭输出和最终完成计数的顺序。扩充 `TestCloseCancelsActualBlockedBody`，验证输出塞满仍可退出，单流排空后已无该登记。以 `TestSSESealDeliversBufferedFramesAndClosesBody` 核对封闭后无额外读取。
- [x] 3.2 实现客户端停止接纳与最终等待的分工。在最后注销后、输出关闭前阻塞，证明客户端不会提前完成。核对所有 Add 早于 Wait，空表、同时建立与读取、先开始再关闭和并发关闭均有唯一完成结果，最后一个阻塞点解除前无人提前返回。用受控 body 的关闭错误验证所有等待者收到相同的安全失败，其他资源继续释放，锁内无取消回调、I/O 或等待。
- [x] 3.3 在全部工作完成后显式释放自有 HTTP 空闲连接并关闭 Resty。以 HTTP/1.1 服务端同一连接的 `StateIdle` 到 `StateClosed` 及释放调用次数验证正常路径，确认服务端未提前主动断开，重复关闭不重复释放。
- [x] 3.4 在 OpenAI 组合关闭中先调用 `BeginClose`，等待 WebSocket 时不得再接纳 HTTP 回退，最终汇总两侧结果。核对 Anthropic 直接关闭仍完成全部步骤。复用 `TestWSClientCloseUnblocksOriginalWriteOwner`、`TestWebSocketPostCreateErrorDoesNotRetry` 和 `TestWebSocketSummaryUsesSeparateFullConnectionAndResets`，检查未重发生成请求。

## 4. Provider 回归与交付

- [x] 4.1 沿两家采样和摘要入口验证建立失败没有流终态、操作占用归还、父取消分类保留。结合 `TestObserverFailureClassAndCancellation` 补足真实建立到期的对照，确认 `errors.Is` 不命中内部取消，应用投影为 `provider_request_failed`，采样 Hook 为 `provider_error`。复用 `TestConversationCancelCompletedRaceHasOneTerminal`、`TestCompactionStreamCancellation` 与 `TestCompactionStreamFailuresAndUTF8` 核对交接后只有一个业务结论。
- [x] 4.2 对照双 Provider 的 `TestPreInputRewriteNativeGoldenRestoreAndCache`、既有请求 golden 及 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests`，核对原生顺序、规范字节、指纹和请求次数。确认未扩展 wire、配置或重试策略，Provider 关闭不依赖 Runtime 和宿主排空。
- [x] 4.3 优先利用重点 race 已选的 `TestCloseCancelsActualBlockedBody` 与 `TestStreamSSEIdleTimeout` 检查新并发边界，核对清单不重复。执行 `make branch-check`、`make verify`、`make smoke` 和 `openspec validate --all --strict`，记录实际测试集合、时长、原生终端恢复与预算差异，未执行项如实说明。
- [x] 4.4 复核架构、路线图与踩坑记录，按实际结果回写状态和简短验收证据。逐项核对 G11 依赖的停止接纳、实际读退出、消息输出关闭、空闲池释放及重复关闭结果。确认 G09 独立成立后再进入 G11，不提前同步主规格或归档。

## 5. 实现复核

- [x] 5.1 验证调用者取消已经可见而子请求尚未收到通知时，发送与响应交接直接核对调用者，既有裁决原因不被后到取消改写。收回无生产消费者的 Resty 访问入口。
- [x] 5.2 复查到期和关闭顺序、两家采样及压缩、Hook 分类和池释放。联合 G11 回归并更新结论。
