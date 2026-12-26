# provider/connectivity-probe Specification

## Purpose

为自定义服务提供一次隔离且有明确输出上限的基础文本生成验证。在两种原生协议上保留足够的阶段和终态证据，支持用户判断失败发生在哪里，同时避免重复生成和污染任何会话。

## Requirements

### Requirement: An isolated operation uses only the frozen provider target

探测 SHALL 一次加载并完整校验 `config/json-file` 定义的有效配置，使用同一次选择的 family、API 前缀、鉴权、区分大小写的模型名及传输策略。提示与请求必须来自同一份已验证选择。不得归一化模型别名、按模型名缓存成功或跳过用户发起的检查。除配置及既有传输必需的系统资源外，MUST NOT 发现或读取工作区、项目指令、Skill、Plugin、Hook、工具目录、Session、Catalog 或 artifact。不得派发任何 Hook、建立会话或线程、启动工具、写入本地配置、发布 Runtime 事件、记录会话用量或修改缓存基线、续写资格及能力声明。探测结果不得作为后续会话准入、选模或自动重试的依据。

#### Scenario: Freeze the effective target once

- **WHEN** 非空环境变量覆盖文件中的模型，计费提示交付期间替换配置文件
- **THEN** 请求仍发往首次验证的 API 前缀并使用当时的有效模型及鉴权，不重新打开配置或重读覆盖值

#### Scenario: Check the selected target on every explicit invocation

- **WHEN** 用户两次显式运行，第二次为大小写相同的模型指定另一个合法 API 前缀
- **THEN** 各自独立提示、独立验证。第二次只使用新的目标，不沿用先前成功、连接、鉴权或回退状态

#### Scenario: Ignore workspace and session state

- **WHEN** 当前目录存在不可用项目指令、可执行 Hook、已有会话和工具产物
- **THEN** 探测只提交固定输入，已有文件及记录逐字节不变，零 Hook、工具、会话加载和修复，无新线程或本地数据目录

### Requirement: The diagnostic generation has a fixed minimal wire contract

两家 SHALL 复用正常鉴权和相对路径规则，使用唯一固定输入 `Reply with OK.` 及以下完整字段集合。Responses 和 Messages 的探测上限均为 64 个输出 token。配置显式指定普通 `max_output_tokens` 时，实际限额 `N` SHALL 取它与对应探测上限的较小值，否则取探测上限。上下文预留、摘要配置及模型名不参与计算。提示、HTTP 和 WS 使用同一个 `N`。请求 MUST 以确定性字节发送。不得附加工具、工具选择、系统或规划指令、推理控制、加密内容请求、缓存断点、会话 key、续写 ID 或动态元数据，空值占位也禁止。不得另发可达性、模型列表、预热或其他推理请求。

| 协议 | 最小生成请求 |
| --- | --- |
| OpenAI Responses HTTP/SSE | 使用 Bearer 鉴权向相对路径 `responses` 发 POST。仅有 `model`、含一个 user message 和一个 `input_text` 的 `input`、`max_output_tokens=N`、`store=false`、`stream=true` |
| OpenAI Responses WebSocket | 同一鉴权、前缀和逻辑输入，完整 create 以 `type=response.create` 替换 `stream`，保持 `store=false` 和同一输出上限 |
| Anthropic Messages HTTP/SSE | 使用 `x-api-key`、`anthropic-version: 2023-06-01` 向相对路径 `messages` 发 POST。仅有 `model`、含一个 user message 和一个 text block 的 `messages`、`max_tokens=N`、`stream=true` |

#### Scenario: Keep conversation settings out of diagnostic requests

- **WHEN** 分别以合法的 OpenAI thread key、effort 和 summary 配置，以及 Anthropic 手动 thinking、effort 和一小时缓存配置探测
- **THEN** 每次只发送对应最小字段，实际模型、路径前缀和鉴权正确，修改不影响目标和有效限额的普通策略不改变相同传输的探测正文，也不改写原策略

#### Scenario: Respect a smaller explicit limit without increasing it on failure

- **WHEN** 合法配置显式指定普通上限为 8，或未指定普通上限
- **THEN** 前者两个协议的限额均为 8，后者均为 64。任何安全回退保持相同限额。服务拒绝小额度也不自动上调

#### Scenario: Refuse further negotiation

- **WHEN** 网关以 400 拒绝输出上限或模型，或在生成期间发送工具调用
- **THEN** 不调整上限、不换模型、不尝试 Chat Completions。已识别的工具调用不能产生成功、审批或执行，也不发送工具结果

### Requirement: One transport decision permits at most one generation

探测 SHALL 区分配置策略、升级事实、生成路径和回退原因。默认 HTTP/SSE，只有 OpenAI 显式 `websocket_auto` 才尝试一次独立升级。仅在未开始写入 create 且外层仍有效时，允许按 `provider/openai-websocket` 的 404、405、426 或明确连接不可用判据回退一次 HTTP/SSE。鉴权拒绝、TLS 失败、重定向、未知握手失败、超时或取消均不得回退。取得回退资格后须等到 HTTP 尝试真正发起才可报告已回退。HTTP 生成尝试一经启动或 WebSocket 写入可能开始，各层 MUST NOT 跟随重定向、重连补发、重建并再发生成正文或改走其他路径。

#### Scenario: Preserve the request through fallback

- **WHEN** 配置 WebSocket 自动选择并得到允许回退的升级结果
- **THEN** 生成帧写入次数为零，仅发一次相同目标和逻辑输入的 HTTP 请求。无论后续成功或失败都能看到回退及原因

#### Scenario: Lose fallback eligibility before HTTP starts

- **WHEN** 已取得允许回退的握手状态，开始 HTTP 生成前调用方取消或总期限到达
- **THEN** 保留已知升级状态，报告取消或超时且生成未发起，HTTP 尝试数为零，不报告发生了实际回退

#### Scenario: Stop after uncertain delivery

- **WHEN** WebSocket 写入中断、create 后收到错误、HTTP 请求已被接收却没有返回响应头，或服务返回重定向
- **THEN** 不产生第二次生成尝试。不确定送达时不声称请求未发出。跳转目标收到零请求

### Requirement: Native completion and final assistant text are both necessary

两种协议 SHALL 先沿各自既有严格流规则验证完整事件、原生顺序、身份和已提供的用量，再判定探测结果。成功必须取得合法成功终态，且已完成助手输出含非空白文本，无明确截断或矛盾。不得要求回答逐字等于 `OK`。HTTP 成功、升级、增量、仅推理、空文本、未知扩展及 EOF 均不能单独证明成功。未知合法扩展遵循既有规则，不能替代已知事件。不得将助手文本、推理、签名、原生 ID 或用量带入报告。

OpenAI SHALL 核验唯一 `response.created` 与同一身份的 `response.completed`，已开始的已知输出项须全部闭合。文本只取 `response.output_item.done` 中已完成的 assistant message 的 `output_text`。只接纳无阶段标记或标记为 `final_answer` 的文本，`commentary` 和未知阶段不能单独证明成功。助手消息项若明确提供 `status`，须为 `completed`，与成功终态冲突时判协议异常。响应完成元数据中 `status` 允许缺失或为 `completed`，`incomplete_details` 和 `error` 均只允许缺失或为 null，其他组合判为协议异常。HTTP 对已接收的完整尾帧沿用现有有限接纳边界，无须等远端 EOF。合法 `response.incomplete` 与 `response.failed` 须区分，身份冲突优先判协议异常。`type=error` 可先于 created。

Anthropic SHALL 核验合法 `message_start`、全部索引块已停止及 `message_stop`。只计已闭合 text block 的 `text_delta` 累积正文，不能取 start 初值。采用最后一次明确提供的字符串终止原因，空字符串按异常结束处理。`end_turn` 或未提供原因时可凭合法终态及文本成功。明确的 `max_tokens` 等未正常结束原因不予通过，`tool_use` 不得成为文本成功证据。收到原生 `error` 时失败。

已验证的非成功终态 SHALL 只保留有限原因。Responses 的 `response.incomplete` 中 `incomplete_details.reason=max_output_tokens` 与 Messages 的 `max_tokens` 表示输出受限。前者的 `content_filter` 与后者的 `refusal` 表示服务限制。其余未完成原因或缺乏合格正文保留一般未完成结论，不推断是输出预算耗尽。合法失败事件不能被后来的成功帧覆盖。仅按协议字段识别原因，禁止解析自然语言或显示原始原因。

#### Scenario: Preserve native fields despite unknown extensions

- **WHEN** Responses 的失败状态或 Messages 的输出受限原因后面出现仅大小写不同的扩展字段，或 Responses 仅有显式空阶段的文本或开始帧含冲突的用量
- **THEN** 扩展不能覆盖原生状态或原因，空阶段不能证明最终文本存在，起始用量冲突判为协议异常，均不得报告成功或补发

#### Scenario: Explain a native stop without an extra request

- **WHEN** 匹配身份的 Responses 未完成事件给出输出上限、内容限制或未知原因，或 Messages 文本块结束后才收到带拒绝原因的消息增量和合法终态
- **THEN** 分别给出输出受限、服务限制、一般未完成或服务限制。已有文本不能覆盖停止原因，未知原值不可见，无补发

#### Scenario: Accept valid native text without an exact phrase

- **WHEN** Responses 合法的仅完成消息项返回非空白中文，或 Messages 完整文本块在合法结束时未提供 stop reason，两者均未提供 usage
- **THEN** 各自通过，正文和任何私有原生内容均不展示，不要求额外请求或特定措辞

#### Scenario: Separate incomplete Responses from success

- **WHEN** 只有文本增量及匹配的完成事件、只有 `commentary` 文本、仅有推理项，或收到合法的 `response.incomplete`
- **THEN** 报告生成未完成，不将未确认的文本视为模型可用

#### Scenario: Reject conflicting Responses evidence

- **WHEN** Responses 已知身份冲突、出现重复成员、完成时存在未关闭的已知项、完成元数据矛盾、用量不合法，或 HTTP 成功终态后还有已接纳的数据帧
- **THEN** 报告协议异常，已收到的文本不能覆盖异常

#### Scenario: Complete without waiting for remote EOF

- **WHEN** 取得合法文本和完成事件后服务保持 SSE 连接打开，没有已接纳尾帧
- **THEN** 探测及时完成并回收连接，无须等待服务器关闭

#### Scenario: Separate a truncated message from a broken stream

- **WHEN** Messages 已闭合文本块并收到 `message_stop`，但最终 `stop_reason=max_tokens`
- **THEN** 即使有部分文本也报告生成未完成。合法流在 `message_stop` 前断开则报告流不完整，活动块未闭合就收到终态则报告协议异常

### Requirement: Failure classification follows bounded evidence

结果 SHALL 按真实阶段和强类型证据分类。将可确认的 HTTP 401、403、407、404、405、429、5xx 分别归为鉴权被拒、访问受限、代理要求认证、目标未找到、方法不支持、服务限流或额度限制、服务异常。404 不能确定是模型还是路由，429 不能确定是瞬时限流还是额度不足。3xx 归为跳转被拒，其他非成功状态保留安全的拒绝类别。允许回退的握手失败单独保留，不覆盖后续 HTTP 结果。连接、TLS、超时及取消可辨时单列，证据不足时归为未分类请求失败。不得匹配错误文案或根据响应正文猜测密钥、模型、配额或服务身份。

读流在合法终态前结束或发生读取中断 SHALL 报告流不完整，并区分是否收到合法原生开始事件。仅有响应头、注释、控制帧或心跳时禁止宣称已经开始生成。无效帧、明确不匹配的 HTTP 媒体类型、协议顺序错误、已知身份冲突和越界输入按协议异常处理。合法服务错误事件归为服务报告失败，合法显式未完成或缺少最终文本归为生成未完成。已经接纳的结论不得被后续清理取消或错误覆盖。

#### Scenario: Distinguish no native start from a partial generation

- **WHEN** 响应只有注释或 Messages 心跳就结束，或在合法 `response.created` 或 `message_start` 后断开
- **THEN** 前者说明未观察到原生开始，后者说明开始后缺终态。二者都不自动转为非流式请求。可识别的原生错误、协议异常或到期仍分别按其实际原因处理

#### Scenario: Preserve the best available evidence

- **WHEN** 连接出现已确认的证书错误、HTTP 返回含任意私有正文的 429、Responses 在 created 前发送 error，或成功响应到达前连接异常且原因不明
- **THEN** 分别报告 TLS、限流或额度限制、服务报告失败或未分类请求失败。没有 HTTP 状态时不补造状态或把服务私有字符串用作错误码

### Requirement: Bounded consumption retains ownership through cleanup

首次网络尝试前 SHALL 设置单次 60 秒总期限，涵盖升级、允许的回退、发送和读流，服从更早的调用者期限或取消，心跳与回退不得续期。沿用传输自身更早的限制。除现有单帧上限外，每次探测最多向原生归并交付 1,024 个数据事件及合计 4 MiB 解码后事件数据，先到的上限生效。SSE 注释和 WebSocket 控制帧不计入，带数据的 `ping` 仍按数据事件计入。超限立即以协议异常收口。

终态接纳前已观察到的调用方取消或期限届满 SHALL 终止本次操作。每条退出路径 MUST 取消并排空已接管的流，回收独立连接，等待客户端最终关闭，并将独立清理失败与原结论一并交付。不得因到达期限放弃所有权或另发请求。

#### Scenario: Terminate a stalled or unbounded stream

- **WHEN** 服务持续发送 SSE 注释却不给终态，或发出超过累计事件或数据上限的合法分片
- **THEN** 前者在剩余总期限耗尽时超时，后者在越界事件进入归并之前失败，实际读取被释放且不发生重试

#### Scenario: Resolve cancellation and cleanup once

- **WHEN** 取消发生在回退之前、阻塞读写期间或已接纳合法终态之后
- **THEN** 前两者停止新动作并解除已有阻塞，后者保留已接纳的业务结论。各路径都等已有清理完成，真实关闭失败单独可见
