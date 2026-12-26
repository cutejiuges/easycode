## MODIFIED Requirements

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
