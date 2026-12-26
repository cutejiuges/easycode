## ADDED Requirements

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
