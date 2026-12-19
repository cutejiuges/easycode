## ADDED Requirements

### Requirement: HTTP stream opening has an independent deadline

每次 HTTP SSE 尝试 SHALL 在开始网络操作前取得一次连续的五分钟建立预算。发送请求、等待响应头和初始化响应内容解码均消耗同一预算。预算只限制取得可用流的时间，MUST NOT 因收到部分数据而重置，或随已建立流的空闲设置变化。采样和摘要请求适用同一规则。系统 MUST NOT 自动跟随 HTTP 重定向或因建立失败重放生成请求。

#### Scenario: Server receives a request and never sends headers

- **WHEN** 调用者仍有效，服务端已收到请求但未在建立期限内返回响应头
- **THEN** 实际 HTTP 请求被取消，建立操作以请求失败结束，不交付流，不生成已建立流的空闲超时或用户取消结果
- **THEN** 不重发请求，错误不暴露地址中的敏感信息、认证头或请求及响应正文

#### Scenario: Response starts but the compression header stalls

- **WHEN** 服务端在期限前返回成功状态并开始发送 gzip 头，直到原建立期限仍无法完成解码初始化
- **THEN** 系统解除实际读取阻塞，关闭已取得的响应体并报告建立失败，不另给一段初始化期限

#### Scenario: A redirect cannot initiate a second generation request

- **WHEN** HTTP SSE 请求收到带跳转目标的 3xx 响应
- **THEN** 当前尝试按非成功响应结束，收回当前响应体，跳转目标收到零个请求，错误不包含跳转地址

#### Scenario: The caller ends the attempt first

- **WHEN** 调用者在建立预算耗尽前取消或先到达自身期限
- **THEN** 操作遵循该调用原有的取消或期限错误语义，收回已取得的资源，不等待剩余建立预算

### Requirement: Opening and active stream ownership have one handoff

系统 SHALL 仅在成功响应及可读响应体就绪、调用仍有效、建立预算未耗尽且客户端仍接纳时交付流。交接与建立失败、超时和停止接纳 MUST 有唯一顺序。已交接的流仍受原调用者和活动流空闲约束，MUST NOT 继承建立期限。

#### Scenario: A late successful response loses to expiry or shutdown

- **WHEN** 成功响应与建立期限或客户端停止接纳竞争，交接时预算已耗尽或关闭已生效
- **THEN** 即使超时通知调度延迟也不交付流，已取得的响应体只由建立方关闭一次

#### Scenario: A healthy long stream outlives its opening deadline

- **WHEN** 流按时交接并持续收到有效事件或心跳，运行时间超过原建立期限
- **THEN** 迟到的建立超时通知不影响后续读取、原生终态或正常结束
- **THEN** 交接后的调用者取消、调用者期限和真正的流空闲仍可各自终止流

#### Scenario: Closing arrives after handoff but before the reader starts

- **WHEN** 交接已经成立，读取尚未启动，客户端开始关闭
- **THEN** 由已接管方处理取消并完整收尾，建立方不再关闭同一响应体，关闭者不能漏等该流

### Requirement: Closing an HTTP stream client waits for transport cleanup

单流向上层宣告消息已排空时，系统 SHALL 已结束其建立计时、实际响应读取与响应体清理，且此流已退出活动登记。客户端开始关闭后 SHALL 拒绝新的 HTTP 流尝试并主动取消所有已接纳的建立和读取操作。客户端 MUST 等到所有已接纳操作的本地清理及消息输出关闭后，才显式释放自有空闲连接并发布唯一最终结果。并发或重复关闭 SHALL 观察同一结果，关闭 MUST NOT 依赖上层继续消费事件或完成业务终态。

#### Scenario: A stream finishes independently of the client

- **WHEN** 调用方自然排空一条流，另一条流仍在工作
- **THEN** 第一条流已解除登记并完成本地清理，另一条流仍可使用
- **THEN** 随后客户端关闭时，即使活动登记已为空，也必须等最后一条输出关闭才发布客户端结果

#### Scenario: Opening and active requests coexist at shutdown

- **WHEN** 一个请求仍在等待响应，另一个流的读取或输出投递受阻，多个调用者请求关闭
- **THEN** 两个请求均收到停止信号，关闭期间的新请求和迟到的 HTTP 回退均无网络副作用
- **THEN** 释放最后一个清理阻塞点前任何关闭者都不能报告完成，实际清理后所有关闭者取得一致的结果
- **THEN** 若本次关闭中某个响应体明确报告关闭失败，所有关闭者均能观察到安全的失败结果，其他资源仍完成释放，原有业务终态不改变

#### Scenario: The last response returns a connection to the idle pool

- **WHEN** 一次正常结束的请求留下可复用的空闲连接，随后客户端关闭
- **THEN** 自有连接池收到释放请求，可观察到服务端的对应空闲连接关闭，无需等待连接自然过期
- **THEN** 重复关闭不再执行一次资源释放，也不覆盖首次关闭失败
