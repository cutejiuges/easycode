# provider/openai-websocket Specification

## Purpose

提供保持 store=false 的可选 OpenAI Responses WebSocket 续写路径，以完整原生请求为事实依据，在严格增量资格、持久化提交和连接所有权约束下减少重复发送，并保留 HTTP/SSE 默认行为及可解释的安全回退。

## Requirements

### Requirement: WebSocket is an explicit optional Responses transport

默认 transport SHALL 为 http_sse；仅显式 websocket_auto 配置允许在实际会话生成或用户显式发起的独立文本探测中连接 WebSocket。连接 SHALL 使用同一经过校验的 base_url 路径前缀和鉴权，http/https 分别映射 ws/wss，不接受用户注入的任意 endpoint、userinfo、query 或 fragment，不跟随可泄漏鉴权的重定向。构造与预检 MUST 不连接。WebSocket response.create SHALL 从完整 canonical 请求派生 transport 专属 envelope，省略 SSE 的 stream 字段，保持 store=false；响应 SHALL 复用同一原生事件归并、strict 参数验证和 terminal 规则。

独立探测 SHALL 使用新连接，发送至多一条完整 `response.create`，遵守相同的生成前回退和资源回收限制。不得接管会话连接、写入会话回退状态或创建增量资格。升级结果 SHALL 保留已知的独立 HTTP 状态、封闭失败类别及是否允许回退，不能用默认传输值代替生成证据。握手成功只说明可升级，生成成败按 `provider/connectivity-probe` 判定。

#### Scenario: Preserve HTTP-only startup
- **WHEN** 使用默认配置创建并运行会话
- **THEN** 只建立既有 HTTP/SSE 请求，不尝试 WebSocket 或预热

#### Scenario: Preserve a custom endpoint prefix
- **WHEN** websocket_auto 的 base_url 带自定义路径前缀
- **THEN** WebSocket 和 HTTP 均在同一前缀下使用 responses，鉴权不被发送到其他 origin

#### Scenario: Stop on an ineligible upgrade failure

- **WHEN** 探测升级收到 401、403、重定向、证书失败或外层取消
- **THEN** 报告握手阶段实际取得的状态或失败类别，未发生生成，不发 HTTP 替代请求，不输出 URL、头、服务端正文或底层原因

#### Scenario: Validate an upgrade independently of its status

- **WHEN** 握手收到 200 或收到 101 但升级校验未通过，或握手本身到期
- **THEN** 前两种报告握手协议异常并保留实际状态，后者报告握手超时。均未完成升级，零 create、零 HTTP 生成，握手结果不能冒充生成状态

#### Scenario: Separate an upgrade refusal from an HTTP generation rejection

- **WHEN** 升级返回 404、405 或 426，随后 HTTP 生成请求被拒绝
- **THEN** 仅一次 HTTP 生成尝试，握手结果与 HTTP 失败同时可辨，不丢失回退原因

#### Scenario: Prevent replay after the first possible write

- **WHEN** 升级成功后写入可能已经开始，随后发生部分写、立即断开、错误帧、无效事件、超时或取消
- **THEN** 不重连、不回退，未确认完成时不宣告成功，写入失败与读取阶段可区分，诊断不包含关闭原文

#### Scenario: Preserve the exchange stage despite a failed read

- **WHEN** 升级成功后底层写入超时、读到超限消息，或仅收到对端正常关闭帧
- **THEN** 分别报告写入超时且送达不明、协议异常、缺终态的流中断。握手成功仍可见，正常对端关闭本身不产生本地清理失败。三种情况均无替代生成

#### Scenario: Retire an independent socket after one create

- **WHEN** 探测成功并得到响应身份，随后在相同配置下开启新会话
- **THEN** 探测连接已回收，新会话仍按配置独立选择传输且第一次 create 为 full

### Requirement: Incremental requests require an exact durable native prefix

连接内续写 SHALL 仅引用同一存活连接中已完成且其 native commit 成功 Sync/finalize 的普通 sample。新完整 input MUST 精确以前次完整 input 加前次有序原生 outputs 为前缀，且全部非 input 模型上下文属性不变，才能发送 previous_response_id 与新增后缀。比较 MUST 保留 reasoning、encrypted content、phase、工具调用和输出的全部模型可见字段，不得用语义文本或忽略 opaque 差异决定可复用。新输入缩短、前缀或属性不符时 SHALL 发送 full create 并给出封闭原因。

#### Scenario: Continue after durable tool outputs
- **WHEN** 前次普通 sample 已 finalized，工具 outputs 亦已 durable，完整新请求是严格原生前缀扩展
- **THEN** 发送 previous_response_id 与后缀，所有工具 calls/outputs 的原生配对保持

#### Scenario: Do not use an uncommitted completion
- **WHEN** response.completed 已收到但 sample Sync 未成功或 prepared sample 被丢弃
- **THEN** response ID 不可用于续写，失败 Session 不启动新请求

#### Scenario: Reset on a changed request
- **WHEN** tools、项目指令、model、key、其他模型上下文属性改变，或任一原生前缀字段不同
- **THEN** 请求不包含 previous_response_id，完整 input bytes 未丢失

### Requirement: Restore compaction and cancellation reset transient continuation

恢复、连接重建、活动请求取消、协议错误、结果不确定或普通/摘要窗口边界变更 SHALL 清除增量资格。恢复首个请求和摘要请求 SHALL 为 full，摘要不得成为普通续写基线；摘要启动时关闭或重置普通连接基线，摘要后下一普通请求 SHALL 为 full，即使摘要失败仍如此。上述重置不得删除 durable native history、工具结果或稳定缓存 key。

#### Scenario: Recover with a full request
- **WHEN** 重启加载包含 response ID 的原生历史
- **THEN** 不重用旧连接身份，首次实际请求是 full，无恢复阶段网络或工具执行

#### Scenario: Cancel a blocked response
- **WHEN** 读取或写入 response.create 的活动 sample 被取消
- **THEN** owner 关闭连接以解除阻塞，清除基线并输出唯一失败终态，后续显式请求重新 full

### Requirement: Fallback never blindly repeats a generation request

websocket_auto SHALL 只在 response.create 写入开始前、确认没有模型生成请求发送时执行有界 HTTP 回退：显式握手不支持状态 404/405/426，或不涉及 TLS/鉴权/重定向的明确连接不可用。该会话在这类回退后 SHALL 固定 HTTP，快照解释原因；401/403、TLS 验证、策略或重定向错误 MUST 直接失败，不能隐藏为回退。response.create 写入开始后的任何部分写、断线、超时、服务端错误或 previous_response_not_found SHALL 结束当前 sample，清除基线，不自动重发生成请求；用户后续显式输入可从 full 请求继续。外层 context 已取消时 MUST 直接取消，不得将用户取消伪装为可回退的连接超时。错误分类 MUST 使用结构化状态而非匹配英文错误字符串。

#### Scenario: Fall back before sending a generation
- **WHEN** 升级请求返回 426 且未开始 response.create 写入
- **THEN** 恰好一次 HTTP/SSE 请求，后续会话请求保持 HTTP，诊断显示安全原因

#### Scenario: Fail a lost response without replay
- **WHEN** response.create 可能已部分或全部发送后连接断开
- **THEN** 不发送 HTTP 替代请求，不再次执行工具，当前 sample 按现有失败收口

#### Scenario: Keep authentication errors visible
- **WHEN** WebSocket 握手返回 401/403 或 TLS 校验失败
- **THEN** 返回安全错误且 HTTP 请求次数为零

### Requirement: A connection has one bounded lifecycle owner

每条 Conversation SHALL 至多拥有一个活动生成请求和一个 WebSocket 连接 owner；跨会话不得共享续写状态。owner SHALL 有显式启动、幂等关闭、最终结果及完成信号。锁内不得执行 dial、读写、channel 等待或关闭；请求体上限 SHALL 为 16 MiB，单个重组事件上限为 4 MiB，握手/写入期限为 30 秒，读取空闲期限使用现有 stream idle 配置。只接受 UTF-8 JSON 文本事件，不以二进制或不受限压缩绕过上限。空闲连接不启动隐藏 reader/heartbeat goroutine。取消与 shutdown 必须关闭底层连接并等待唯一 owner；超时不得提前释放 writer/lease 或遗留后台资源。

#### Scenario: Reject an oversized fragmented message
- **WHEN** 多个 WebSocket frame 组成超限事件
- **THEN** 在无界分配前关闭连接，以一次协议失败收口且无 sample commit

#### Scenario: Retain ownership through shutdown timeout
- **WHEN** shutdown 等待期限到达而 socket 读写仍被阻塞
- **THEN** 强制关闭实际连接，保持原 owner 和完成信号直至清理完成，lease 不提前释放

### Requirement: Retired connections preserve their final cleanup outcome

每个已登记的连接 SHALL 在退役时将其最终关闭失败交给所属客户端。无论先结束请求、重置续写、放弃候选、结束摘要或关闭整个客户端，最终关闭者都 MUST 等到原持有者完成。单连接观察者得到本连接的确定结果，客户端的所有等待者得到该实例生命周期内相同的汇总结论。重复等待不得再次执行物理关闭，不得为历史失败无限保留连接或原始错误。

#### Scenario: Observe a failure after reset and retirement

- **WHEN** 请求失败、候选丢弃或外层取消清除了续写资格，连接在客户端关闭前已经退役，物理关闭失败
- **THEN** 相关连接不得再次用于生成。即使活动表已空，客户端最终关闭仍报告清理失败。不改变原请求失败、取消、用量或已持久化的业务结果

#### Scenario: Close an independent summary connection

- **WHEN** 摘要独立连接在生成前失败或摘要结束时发生关闭错误
- **THEN** 该连接只关闭一次，不能成为普通续写基线。不能因清理失败转为 HTTP 重发或推翻已确认的摘要结果。原有握手降级条件保持不变

#### Scenario: Race a reset with shutdown

- **WHEN** 建连或交换尚未完全退出，重置、超时或并发关闭同时发生
- **THEN** 已登记的资源保持唯一持有者和最终完成信号。晚到连接也必须结算。所有最终等待者取得相同结论，仅暴露安全错误，不包含请求正文、地址凭据或底层错误

#### Scenario: Keep the failed retirement across later healthy exchanges

- **WHEN** 一条连接已退役且关闭失败，同一客户端后续显式请求使用另一条健康连接并成功提交
- **THEN** 新连接自己的关闭结果仍为成功，前一次错误不会被重置或重复累计。最终关闭该客户端时仍报告安全失败。其他客户端不受影响，不触发额外生成
- **THEN** 在资源关闭与请求失败同时发生时，仍保留原请求的业务结论和独立的最终清理结论，不把关闭错误伪装成握手失败

#### Scenario: Distinguish a peer close from a failed cleanup

- **WHEN** 对端已经完成关闭，底层确认等待结束且仅提示连接已关闭
- **THEN** 不产生虚假的宿主清理失败，也不复用旧连接。原交换是否成功仍由合法原生终态决定
- **WHEN** 等待原持有者失败或发生独立的真实关闭故障
- **THEN** 即使连接已失效也必须保留实际清理失败，不能因为错误同时包含已关闭信息而消除其他故障
