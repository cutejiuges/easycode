# provider/http-stream-transport Specification

## Purpose

定义 Provider 可复用的 HTTP 流式传输行为，确保自定义 API 前缀、稳定请求字节、SSE 分帧、取消和超时在不同服务地址下具有一致且可测试的语义。

## Requirements

### Requirement: Base URL is an API prefix

系统 SHALL 将 `base_url` 解释为 API 路径前缀，并将 provider endpoint 作为相对路径追加；系统 MUST 保留 `base_url` 已有路径，且不得因 endpoint 以斜杠表示而回退到主机根路径。

系统 SHALL 仅接受带有 `http` 或 `https` scheme 和有效 host 的绝对 URL。本阶段的 `base_url` MUST NOT 包含 userinfo、query 或 fragment；校验错误不得回显密钥或敏感 header。

#### Scenario: Resolve endpoint from host-only prefix

- **WHEN** `base_url` 为 `https://gateway.example` 且 endpoint 为 `responses`
- **THEN** 请求 URL 为 `https://gateway.example/responses`

#### Scenario: Preserve an existing path prefix

- **WHEN** `base_url` 为 `https://gateway.example/openai/v1/` 且 endpoint 为 `responses`
- **THEN** 请求 URL 为 `https://gateway.example/openai/v1/responses`

#### Scenario: Reject ambiguous base URL components

- **WHEN** `base_url` 包含 userinfo、query、fragment、不受支持的 scheme 或缺少 host
- **THEN** 系统在发起网络请求前返回 `invalid_configuration` 类错误
- **THEN** 错误文本不包含 API key、Authorization 或 URL userinfo 内容

### Requirement: Request bytes are stable and bounded

Provider RequestCompiler SHALL 使用确定性 JSON 编码生成完整且有大小边界的 canonical request bytes；transport SHALL 将调用方提供的 method、headers 和已经编译的正文 bytes 作为同一次 HTTP 请求发送，不得接收无约束结构化值或再次执行 JSON 序列化。transport 在产生网络副作用前 SHALL 验证正文非空、是合法 JSON、未超过上限，并取得不受调用方后续修改影响的独立快照。

相同 Provider 输入重复编译 MUST 产生相同正文 bytes；请求错误和诊断信息 MUST NOT 包含 Authorization、API key 或完整请求正文。该职责调整不得改变现有 Anthropic Messages 或 OpenAI Responses 的 golden request bytes。

#### Scenario: Equivalent input produces identical request bytes

- **WHEN** 使用相同的强类型 Provider 请求输入重复编译流式请求
- **THEN** 每次 RequestCompiler 产生的 canonical JSON 正文字节完全一致
- **THEN** transport 逐字节发送该正文而不重新编码

#### Scenario: Snapshot request bytes before sending

- **WHEN** 调用方在请求被接受后修改其原始 byte slice
- **THEN** transport 发送的正文仍等于接受时的独立快照

#### Scenario: Reject invalid or oversized compiled bytes

- **WHEN** 调用方提供空正文、malformed JSON 或超过请求上限的 canonical bytes
- **THEN** transport 在建立网络请求前返回安全 provider 错误

#### Scenario: Request failure is safely reported

- **WHEN** 服务端在流建立前返回非成功 HTTP 状态
- **THEN** 系统返回包含安全状态摘要的 provider 错误
- **THEN** 错误、日志和测试 snapshot 均不包含敏感 header 或请求正文

### Requirement: SSE frames survive arbitrary byte boundaries

系统 SHALL 按 SSE 语义解析 LF 和 CRLF 行结束符、空行事件边界、注释行、`event`、`id` 和多行 `data` 字段。解析结果 MUST 与底层读取 chunk 的大小和边界无关，并 MUST 在受控的最大事件大小内工作。

HTTP 响应使用受支持的内容编码时，系统 MUST 将解码后的响应流交给同一分帧器。gzip MUST 在响应仍进行时增量交付已收到的完整事件，事件字节上限适用于解码后的数据。

#### Scenario: Parse randomly chunked UTF-8 stream

- **WHEN** 同一组 SSE bytes 在任意字节位置切块，包括 UTF-8 编码单元中间
- **THEN** 系统产生与一次性读取相同且顺序一致的事件

#### Scenario: Parse LF and CRLF event streams

- **WHEN** 服务端分别使用 `\n\n` 和 `\r\n\r\n` 分隔事件
- **THEN** 系统对两种流产生相同的事件序列

#### Scenario: Join multiline data and ignore comments

- **WHEN** 一个事件包含多行 `data` 且流中穿插 SSE comment heartbeat
- **THEN** 系统用换行连接该事件的 data 行
- **THEN** comment heartbeat 不产生 provider 事件但计为流活动

#### Scenario: Reject oversized event

- **WHEN** 单个 SSE 事件超过配置的最大事件大小
- **THEN** 系统终止该流并返回明确的 stream protocol 错误

#### Scenario: Decode and deliver gzip frames as they arrive

- **WHEN** 服务端通过 gzip 响应发送一条包含 UTF-8 的完整 SSE 事件，刷新输出并等待稍后发送后续事件
- **THEN** 系统在响应结束前交付首条事件，并按原顺序交付后续事件
- **THEN** gzip 和无压缩响应中同一段 SSE 产生相同的事件名称、ID 和数据

### Requirement: Stream termination is explicit and cancellable

系统 SHALL 支持 context 取消和 idle timeout，并在终止时关闭响应 body、停止所有相关 goroutine 并关闭由其拥有的输出 channel。已建立的流断开后系统 MUST NOT 在 transport 层自动重连或重放请求。

取消或已建立流的空闲超时 SHALL 解除实际 HTTP 读取与内容解码阻塞。读到 Provider 所需终态之前发生解码失败时，系统 MUST 走既有流失败路径。错误与诊断遵循既有安全输出规则。

#### Scenario: Cancel an active stream

- **WHEN** 调用方取消正在等待 SSE 数据的 context
- **THEN** 读取在有限时间内退出并返回 cancellation
- **THEN** 不遗留继续读取或发送事件的后台 goroutine

#### Scenario: Idle stream times out

- **WHEN** 已建立连接在配置的 idle timeout 内没有任何 SSE 数据或 heartbeat 活动
- **THEN** 系统关闭流并返回 idle timeout 错误

#### Scenario: EOF is distinct from successful provider completion

- **WHEN** HTTP body 到达 EOF
- **THEN** transport 报告流已结束
- **THEN** transport 不自行判断 provider turn 是否成功，也不自动重新发起请求

#### Scenario: Release a stalled compressed stream

- **WHEN** 服务端已刷新一条 gzip SSE 事件，随后停止输出直到客户端取消请求，且已建立流达到空闲超时
- **THEN** 实际 HTTP 请求结束，内容解码和 reader 退出，响应体与输出 channel 完成关闭
- **THEN** 调用方收到 idle timeout，服务端只观察到一次请求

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

### Requirement: Probe diagnostics retain safe HTTP evidence

HTTP 传输 SHALL 向主动探测提供实际取得的非成功响应状态和可确认的建立失败类别。未取得可验证的状态时 MUST 保留未知，不得由错误字符串猜测。禁止将原始 URL、响应头、重定向地址、底层错误及正文带入探测报告。既有调用者的可识别错误、超时、无重放以及资源交接契约 SHALL 保持。

探测 SHALL 在响应体解压或读取前判定非成功状态，其次判定响应类型。收到 2xx 时，若提供 `Content-Type`，须是唯一合法的 `text/event-stream` 媒体类型，允许合法参数。缺失时继续用原生事件判定。显式空值、相互冲突的字段、不匹配的类型、无法处理的内容编码或可确认的损坏编码均归为协议异常。无正文语义的 204 和 205 无法提供事件流，按协议异常处理。拒绝的响应不等待正文，不以正文猜测身份或原因。探测检查 MUST NOT 改变普通请求或摘要的接纳规则。

从发起 POST 到流结束，底层依赖 MUST NOT 将地址、Header、请求、响应、底层错误或其片段写入任一输出通道和日志。已交给网络的探测正文 MUST NOT 因连接复用、重定向或 HTTP/2 流错误而被自动重建并再发。保留原生字节、长度及既有协议协商。

#### Scenario: Keep status evidence without copying a response

- **WHEN** 目标直接返回 401、403、429 或 5xx，并在响应头和正文中包含私有数据
- **THEN** 探测能按数字状态归类，响应体由原持有者释放，私有数据不进入报告，没有第二次请求

#### Scenario: Preserve a rejection before decoding a stalled body

- **WHEN** 网关返回 401 或 407，另有 gzip 头却迟迟不发正文
- **THEN** 保留真实拒绝状态，释放响应，不读取正文或等到总期限。代理认证与服务鉴权提示不同

#### Scenario: Keep dependency diagnostics within the output contract

- **WHEN** 2xx 响应同时带有合法 SSE 类型和含合成私有标记的未知内容编码，或存在彼此冲突的媒体类型
- **THEN** 以协议异常收口。进程实际 stderr、stdout 与诊断日志均无标记和依赖警告，未将此响应交给原生归并

#### Scenario: Do not follow redirects or infer a status

- **WHEN** 返回带目标的 307，或在取得任何响应前连接失败
- **THEN** 前者不跟随且按已取得的跳转证据报告，后者无 HTTP 状态。两者均不重放生成

#### Scenario: Prevent automatic transport replay

- **WHEN** HTTP/2 传输已读取探测正文后遇到可触发底层重试的流拒绝
- **THEN** 远端只观察到原请求，传输无法取得第二份正文。失败不切换协议，也不改变普通调用的发送行为

#### Scenario: Distinguish incompatible media from premature EOF

- **WHEN** 探测收到 200 和显式 HTML 或 JSON 媒体类型，或正确 SSE 媒体类型带 charset 但合法终态前断开
- **THEN** 前者按协议异常收口，后者按流不完整收口，两者均不再次发送

#### Scenario: Validate the event stream when the media type is absent

- **WHEN** 网关省略媒体类型但发来完整合法的原生 SSE
- **THEN** 交由对应协议验证，不以缺失头直接拒绝或判定成功

### Requirement: Probe cleanup failures survive stream retirement

独立探测的原始响应体在建立失败、读流结束或取消时只能关闭一次。即使流经过解压包装，若原始关闭失败，客户端 SHALL 在最终清理结果中保留这一事实，即使该请求在客户端开始关闭前已经退出。该结论 MUST 独立于请求或生成结果，不包含原始关闭错误，不改变既有会话的关闭语义。

#### Scenario: Retain a close failure before client shutdown

- **WHEN** 建立阶段拒绝非 SSE 响应，或已交接的 gzip 流取得合法终态。两种情况下响应体均在客户端关闭前释放且关闭失败
- **THEN** 分别保留原协议异常或生成成功，并单独报告清理失败。重复关闭观察同一结果，不再读取或发送请求
