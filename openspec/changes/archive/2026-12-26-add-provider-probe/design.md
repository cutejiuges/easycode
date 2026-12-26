## Context

[提案](proposal.md) 对应[近期计划第二迭代 F02](../../../../docs/roadmap/feature-development-plan.md)。基线为 `404b1687`。本设计纳入了 DeepSeek 端到端验证后的限额调整。评审入口为 [CLI 行为](specs/cli/provider-probe/spec.md) 与 [生成判据](specs/provider/connectivity-probe/spec.md)。

[离线检查](../../../../internal/app/doctor.go) 只接收脱敏的 `Inspection`。[聊天启动](../../../../internal/app/app.go) 解析数据目录和工作区，[会话装配](../../../../internal/app/chat_binding.go) 会读取项目指令。[StartSample](../../../../internal/provider/sample_stream.go) 需要已提交历史和工具快照，成功后还要交付待提交的原生样本。即使提示词只有一个词，这条路径也会引入项目发现、工具声明和存储职责。独立摘要同样依赖窗口、目录和 checkpoint。

### 参考工程与取舍

本轮只读核对 Claude Code 2.1.88（`a8a678cb62`，下表相对 `restored-src/src/`）和 Codex（`f8cc658d46`，相对 `codex-rs/`）。下表区分配置或路由检查、模型请求被接受、原生文本生成完成三个结论。F02 只在最后一个结论成立时成功。

| 参考点 | 实际行为 | F02 的取舍 |
| --- | --- | --- |
| Claude Code，`screens/REPL.tsx` 的 `onInit`、`hooks/useApiKeyVerification.ts`、`services/api/claude.ts` 的 `verifyApiKey` | 启动时触发复核，区分缺失、无效和执行错误。使用小模型、1 token，含客户端和外层重试，特定鉴权错误依赖消息匹配 | 保留分层提示。明确执行后才联网，使用配置模型，不做启动检查、换模型、正文匹配或双层重试 |
| Claude Code，`commands/model/model.tsx` → `utils/model/validateModel.ts` → `utils/sideQuery.ts` | 自定义模型保留大小写，用 1 token、零重试的独立请求验证。有别名、豁免和成功缓存。包装器会加入系统前缀、归因和元数据 | 这是最接近 F02 的操作。复用独立调用与零重试思路。每次都对当前目标验证，不沿用同名缓存，不添加元数据或缓存标记，仍要求流式终态与正文 |
| Claude Code，`utils/preflightChecks.tsx`、`services/api/errorUtils.ts` | 网络预检请求两个固定的 hello 地址，慢请求才展示进度，证书和超时给出不同建议 | 直接用计费提示说明正在检查的协议和配置来源，一次输出即可兼容管道。只访问配置目标，不加后台动画或固定地址 |
| Claude Code，`services/api/claude.ts` 的流循环与 `services/api/errors.ts` 的 `getErrorMessageIfRefusal` | 忽略可能重复的 text 初值，块结束后继续处理 message_delta。区分拒绝、截断、无开始事件与部分流，部分失败会转非流模式 | 延后文本成功判定。对没有原生开始和开始后断流给不同提示，不把正常聊天中的空响应特例或补发策略带进探测 |
| Codex，`cli/src/doctor.rs` 的 `provider_reachability_check`、`websocket_reachability_check` 和 `cli/src/doctor/network{,_tests}.rs` | HEAD 检查可达性，部分目标另查模型路由，GET 的 401/403 可作路由存在证据。407 单列代理认证，有独立回归 | 分层解释真实生成请求的状态。401/403 不算成功，407 不建议换模型密钥。省去 HEAD、GET、网络环境普查和路由枚举 |
| Codex，`codex-api/src/endpoint/responses_websocket{,_probe}.rs` 与 `core/src/client.rs` | 握手复用正式连接器，短暂观察立即关闭，保留升级状态与后续失败。正式发送前再检查预算和连接资格 | 同一条连接完成握手与一次 full create，在实际发起时复查取消和期限。保留写入与读取阶段，省去预热、额外 reader、授权恢复与会话回退状态 |
| Codex，`codex-api/src/sse/responses.rs` 的 `process_responses_event` 及读循环 | 原生未完成事件保留原因，内容过滤、显式中断与无终态 EOF 含义不同 | 仅保留封闭原因，不搬运部分输出、标识或响应头。明确中断也不能证明完成，继续服从 EasyCode 的严格帧与身份约束 |

## Goals / Non-Goals

**设计目标**

- 让凭据止于配置、装配及原生鉴权边界，让原生帧止于各自适配器。上层仅接触安全、可解释的状态。
- 同一处决定协议身份，同一处决定握手回退资格，同一份最小输入派生实际请求。流结束后可以证明请求次数、清理完成和会话状态不变。
- 用一次显式操作同时覆盖自定义前缀、鉴权、模型路由和原生流成功路径。用户能区分服务返回了明确拒绝、网络中断和生成没有完成。

**排除范围**

- 不修改 `provider.Factory`、`Conversation`、`Capabilities`、`RuntimeCommand/Event`、`RequestPurpose`、`RequestReceipt`、Session 或配置文件格式。不制造 ThreadID、假会话、空工具目录、假提交或版本分支。
- 不实现网络环境普查、动态模型选择、费用估算、自动修复、结果持久化或后台轮询。验证通过不能免除聊天启动、工具审批、恢复和缓存校验。

## Decisions

### 1. 入口和费用提示由命令行控制

[首参数分发](../../../../cmd/easycode/main.go) 增加 `provider` 组。复用 [doctor 的单路径解析](../../../../cmd/easycode/doctor.go)，将 `doctorPath` 提为两个诊断命令共用的包内纯函数，各自先检查独立帮助。保留根和 resume 对重复非空选项的原规则。组帮助与子命令帮助都注明费用、范围、默认文件、环境优先级、两种协议的最高输出额度和较小显式限额优先。只有实际运行才读取来源。`doctor` 成功时只增加静态说明，提醒再次指定同一路径，避免用户误测默认目标。

交互顺序如下。命令本身构成显式请求，无需再次读取键盘。示意文本使用固定英文，不输出配置原文或模型答案。

```text
$ easycode provider probe --config ./config.json
Checking OpenAI / Responses using the explicit config.
Model overridden by environment.
One minimal generation may incur charges (up to 64 output tokens).

Provider        OpenAI / Responses
Configured      websocket_auto
WebSocket       Upgrade rejected (HTTP 405)
Transport       HTTP/SSE
Warning         HTTP/SSE fallback after upgrade rejection
HTTP response   200
Result          Basic text generation completed
Not tested      Tools, reasoning, prompt caching
```

```text
Checking Anthropic / Messages using the default config.
One minimal generation may incur charges (up to 64 output tokens).

Provider        Anthropic / Messages
Configured      http_sse
Transport       HTTP/SSE
HTTP response   200
Stage           stream
Native start    Observed
Result          Generation hit the output limit (64 tokens)
The probe is capped at 64 tokens. Check whether default reasoning leaves room for a text answer.
```

计费提示只写 stderr，报告一次写 stdout。失败时只向 stderr 补一条建议。示例合并了两条通道，程序按同一顺序交付，重定向到同一目标也不并发写入。纯文本不依赖颜色、光标、TTY、stdin 或刷新循环。帮助与生成成功（含有警告的安全回退）返回 0，用法错误返回 2。其余失败返回 1。

[writeCLIText](../../../../cmd/easycode/chat_flags.go) 成功时返回传入的退出码。为区别交付失败与业务失败，提示和报告都以 0 调用，写完再决定业务退出码。检测短写、准备和归还失败，提示失败则零网络，报告失败则停止后续建议。生成与清理都失败时只给生成建议，两个结果都在报告中。网络期限届满用仍有效的命令上下文输出，用户已取消时禁止换用不可取消的上下文补打。

### 2. 一次读取，一次装配，一次显式运行

```text
cmd/easycode  -->  app.RunProviderProbe
                       |--> config (validated target + inspection)
                       |--> bindProvider --> fresh provider instance
                       |--> announce(ctx, safe notice) --> stderr
                       |--> Probe(ctx)
                       |      |--> native request + transport
                       |      |--> shared bounded consumer <--> native reducer
                       |      +--> stop, drain, retire
                       +--> Close --> safe report --> CLI
```

下表列出各层的进程内接口与职责。

| 位置 | 最小改动和原因 |
| --- | --- |
| [config](../../../../internal/config/config.go) | 基于 `loadConfig` 提供 `LoadProvider(path) (Provider, Inspection, error)`。从同一次加载取 `Config.Provider` 和已有的 [Inspection](../../../../internal/config/inspection.go)，装配直接使用 `Inspection.Settings`。失败不交付可用目标，仅向用户投影既有首错与 doctor 引导。`Load`、`Inspect` 保留用途，不再调用 `ResolveProvider` 重算策略，不向 `Inspection` 添加凭据 |
| [App 绑定](../../../../internal/app/provider_binding.go) | 保持唯一的 `bindProvider` 分支。仅在 App 装配点让 `open` 和两个已有打开函数返回可静态证明的组合接口，包含原 `providerResource` 和 `Probe(context.Context) provider.ProbeResult`。聊天资源继续只持有原接口，离线读取器不创建在线实例。不在运行中做类型断言，不新增第二张分派表 |
| App 探测入口 | `RunProviderProbe(ctx, path, announce)` 持有本次专用实例。配置、绑定和纯内存构造通过后，锁外同步调用一次 `announce(ctx, notice)`。仅传递经投影的短生命周期值。提示失败或取消时直接清理。通过后才给探测分配网络期限。取得实例的各分支都等待一次最终 Close，将其独立结论合入报告 |
| Provider 共享层 | 在 `internal/provider` 独立文件内组合固定输入、共享限额、受限消费、封闭结果及通用传输失败映射。仅接收原生适配器已绑定的归并函数和传输流。不按 family 选协议，不依赖 App、配置、Runtime 或具体适配器 |
| 两家适配器 | 在各自的 `Provider` 实例上实现操作。持有本协议的输出字段、原生输入和判据，完成编译、开启及证据组合。提示和 wire 读取同一个限额。无 `Conversation`，无需复位或模拟会话状态 |

`notice` 只包含已验证的 family、文件选择（默认已加载、默认缺失、显式指定）、四个基础字段的来源枚举和有效输出限额。CLI 用 `probeTarget` 根据已验证的 family 显示固定的协议名称。只在有环境来源时按 Provider、地址、密钥、模型顺序列出，区分 `SourceEnvironment` 与 `SourceOverride`，其余字段默认为文件。计费警告与来源合为一次有界写入。未加载配置时不推测来源，CLI 不接触完整配置或真实模型。

直接复用 [loadChatPlan](../../../../internal/app/chat_binding.go) 会访问项目。另造探测客户端会复制构造、凭据和关闭逻辑。将提示作为短生命周期同步回调，能够在发送前确认用户已得到费用提示，同时避免向 CLI 交付带密钥的半成品资源或两次加载配置。App 不读取 stdout/stderr，不把 `context.Context` 保存到长期对象。

### 3. 只复用相同语义的编码和传输

[Responses 请求](../../../../internal/provider/openai/request.go) 的 `tools`、`include` 和 [Messages 请求](../../../../internal/provider/anthropic/request.go) 的 `tools` 都没有 `omitempty`。清空字段可能产生 null 或空数组，修改标签会影响原有 golden。两家各用私有、白名单字段的最小请求结构，复用已存在的用户项构造、原生内容类型、`codec.MarshalCanonical` 及原请求大小限制。不从普通 JSON 删除字段，不生成两套可切换的历史格式。

| 差异 | Responses | Messages |
| --- | --- | --- |
| 原生输入 | [NewUserItem](../../../../internal/provider/openai/native.go)，user message 中一个 input_text | [newUserMessage](../../../../internal/provider/anthropic/native.go)，user message 中一个 text block |
| 输出预算 | `max_output_tokens=N`，最高 64 | `max_tokens=N`，最高 64 |
| 鉴权与前缀 | Bearer，追加 `responses`，HTTP 和 WS 同源 | `x-api-key` 和现有 `apiVersion`，追加 `messages` |
| 传输 | 默认 SSE。HTTP 与 WS 从同一组 model、input、上限、store=false 派生，各自仅增加 stream=true 或 type=response.create | 仅 SSE，stream=true。没有 WS 分支 |
| 正文证据 | 已完成助手 message 的 output_text | 已闭合文本块累计的 text_delta |

固定输入为 `Reply with OK.`。两家共用 `provider.MaxProbeOutputTokens` 和纯函数 `provider.ProbeLimit(settings)`，通过 [ExplicitOutput](../../../../internal/domain/inference_settings.go) 读取用户显式限额。若指定则取其与 64 的较小值，否则取 64。App 将同一份首次配置算出的有效限额用于提示与 `ProbeReport.Limit`，适配器从相同设置计算请求限额。使用同一纯计算得到的 `N`，避免将 OpenAI 未设置时的零值发上网，也避免把 Messages 缺省的 4096 当作探测额度。显式上限为 8 时两家都用 8，即使服务拒绝也不扩大后重发。

仍先校验完整配置。探测不发送 thinking、effort、摘要、缓存或工具策略，不从模型名、预留预算或会话状态推导限额。保留配置加载后的模型大小写和 API 前缀。DeepSeek 首次 Messages 实测在 16 个输出 token 内仅返回推理，随后以 `max_tokens` 结束。经用户确认，将 Messages 上限调整到 64，为默认推理后的正文留出空间。仍不能保证特定模型一定返回完整文本，也不能据此推算金额。

- 让 [Anthropic.startRequest](../../../../internal/provider/anthropic/provider.go) 中的请求组装下沉到实例方法，接受已编译正文和必要传输选项，采样、摘要和探测共用一份 headers、版本和路径逻辑。
- 从 [OpenAI.startRequest](../../../../internal/provider/openai/websocket.go) 抽取实例级鉴权、首次升级及 HTTP 打开动作，保留唯一 `transport.WebSocketFallback` 判据、`classifyWebsocketFrame` 和 HTTP `SealAfter` 判断。只有会话层持有 `previous_response_id`、后缀比较、连接复用和回退粘性。探测在首次网络动作前编译 HTTP 正文，选择 `websocket_auto` 时从同一份字段预编译完整 create，避免升级成功后才发现本地编码错误。
- 不向普通请求计划增加探测用途。摘要虽无工具执行，依然携带完整工具目录及历史，还会重置普通连接，不能借道摘要。会话内的 HTTP 默认值、摘要清理、回退记忆和 fingerprint 保持现状。

HTTP 与 WebSocket 在同一个经过校验的 URL 上按已转义的前缀追加固定路径，只裁掉字面分隔符。不能把租户名中的 `%2F` 解码成另一层路径。

### 4. 传输产生证据，协议解释结果

#### 4.1 HTTP 的检查必须早于解压

[现有建立流程](../../../../internal/provider/transport/stream_lifetime.go) 在 Resty 的 `Execute` 返回后才调用 `openingError`。对照 [依赖版本](../../../../go.mod)、[既有故障记录](../../../../docs/roadmap/pitfall-log.md) 和本地源码，有三项约束不能只靠修改错误文案或调整 CLI 来满足。

| 源码证据 | 对方案的影响 |
| --- | --- |
| Resty v3.0.0-rc.4 的 `client.go` 和 `response.go` | `SetResponseDoNotParse(true)` 仍会调用 `wrapContentDecompresser`。残缺的 gzip 头可能让已返回的拒绝状态长时间不可见。未知编码可通过默认 logger 把头值写到进程 stderr |
| Resty 的 `stream.go` | gzip 和 deflate 包装释放底层流时可丢弃原始 Close 错误，仅在注销时检查外层 Close 不足以验证清理 |
| [现有请求构造](../../../../internal/provider/transport/client.go)、Resty 的 `middleware.go` 和 Go 1.24.13 的 `net/http` | `bytes.Reader` 经 `NewRequestWithContext` 可获得 `GetBody`。HTTP/2 的 `http2shouldRetryRequest` 在特定流错误下可以据此重建请求。禁用 Resty 重试与跳转还需配合底层的一次性正文 |

在现有 [StreamOptions](../../../../internal/provider/transport/client.go) 上只加一个可选的单次探测观测对象，零值保持普通路径。适配器为这次调用创建对象，仅在 `StreamSSE` 返回后读取已冻结的建立事实（是否进入委托、是否取得状态及其数字值）。协议拒绝与连接错误由现有返回的 error 用安全类型传递，原始 Close 的失败标志留在传输层。在私有 Resty 客户端构造时用一层包内 `http.RoundTripper` 装饰原传输，透传 `CloseIdleConnections`，不替换全局传输。用私有类型键把本次请求的观测值绑定到派生请求上下文，不把上下文放入客户端。无观测值时直接委托。故障注入将现有替身置于装饰器内侧，确保走过真实的响应检查与关闭逻辑。不克隆带共享状态的 Resty 客户端，不在请求中动态改写客户端设置。

1. 探测请求单独使用丢弃原始日志的 `Request.SetLogger`。在传给内层的请求浅副本上清空 `GetBody`，保留非空正文、ContentLength、取消、鉴权和协议协商。继续禁止跳转、重试和幂等重放。只委托一次，不把重建连接等同于第二次生成。
2. 取得真实响应时记录数字状态，依次判定非 2xx、无正文语义的 204/205、显式媒体类型和内容编码。用 `mime.ParseMediaType` 验证唯一的 `text/event-stream`，允许合法参数。区分缺失和空值。编码允许未提供、identity 或既有的单个 gzip、deflate，重复、未知或组合编码按协议异常。无有效状态时保留未知，禁止由错误字符串猜测。
3. 对拒绝的响应，只在交还上层的局部响应副本上克隆 Header 并移除 `Content-Encoding` 和 `Location`，保留原始状态和响应体所有权。由原 `open` 裁决读取封闭的拒绝结论，走既有取消实际请求、关闭响应体、注销和完成计数路径。无额外读者。被接纳的压缩 SSE 继续通过 Resty 增量解压。可明确识别的压缩头或校验错误归为协议异常，无法确定是损坏还是截断的短读保留中断事实。
4. 用透传的响应体包装只记录原始 Close 是否失败，关闭仍由原建立方或读流方触发。按第 7 节在唯一注销点汇总。状态、协议拒绝与关闭结果仅在传输层组合，既有建立期限、交接裁决、普通请求错误和读取逻辑不变。

#### 4.2 WebSocket 保留升级和交换两个阶段

[WSClient.Open](../../../../internal/provider/transport/websocket.go) 目前只保留回退原因和取消。扩展私有握手错误，保留数字状态和经类型确认的网络或 TLS 类别。握手返回 200 或校验失败的 101 属于升级协议异常。401、403、407、3xx 等按实际握手状态解释。仅连接器成功返回连接才算完成升级。`coder/websocket` v1.8.14 的 `dial.go` 在某些失败时会自行读取至多 1 KiB 诊断正文并关闭原响应体，这段等待计入总期限。EasyCode 不读取、保存或展示这些字节，不重复关闭库接管的响应体。HTTP 生成的解压前检查不套用到握手。

`WSConnection.Stream` 返回通道时，实际写入尚可能没有发生。启动失败与交换中的写入失败分开处理，后者必须标注送达未知。由原 `exchange` 在 `stopWrite` 前取写入期限证据，握手也在取消其子上下文前取证。读错误先检查调用方取消及期限，再识别 `websocket.ErrMessageTooBig`、非法文本或 JSON、分类失败及普通读中断。超限和无效帧归为协议异常。对端正常关闭也不能代替生成终态，继续遵守现有本地关闭错误判据。不保留关闭原因，不新建 reader。

在握手的私有委托中移除 3xx 的 Location，防止标准库在禁止跳转的回调之前因解析地址失败而丢掉状态。连接交接和写入前复查期限，迟到的连接原地退役。写失败占用唯一空闲的首条消息缓冲位，即使取消先唤醒消费者，仍可在排空时确认写入阶段。HTTP 解压和 WebSocket 取消都可能由依赖内部关闭原始流。两者共享一次性关闭观测，升级流保留双向能力，不替代库的读写或发起第二次关闭。

#### 4.3 结果只携带已观察的事实

`provider.ProbeResult` 为受控构造的进程内值，零值不能判成功。构造时区分本地失败、升级失败与生成尝试。禁止把普通采样的 `requestSelection` 初值当成网络事实。App 另记录提示交付状态、family、传输配置、有效输出限额和客户端最终清理结论。CLI 不接收传输对象、响应头、错误链、模型名或原生输出。

| 维度 | 可确认的事实 | 使用约束 |
| --- | --- | --- |
| 升级 | 未尝试、成功、失败，失败时独立的已知 HTTP 状态或安全原因 | 配置 `websocket_auto` 不等于尝试成功。升级失败且未回退时生成未发起 |
| 生成路径 | 未发起、尝试 HTTP/SSE、尝试 WebSocket | 进入实际 POST 委托或 WS 交换后保守视作可能送达。HTTP 响应或 WS 数据帧能确认对端响应，单纯升级、拿到通道或写成功均不能确认生成 |
| 回退 | 复用 [CacheFallbackReason](../../../../internal/domain/cache_receipt.go) 的 none、handshake_unsupported 和 connect_unavailable | 仅在升级失败后实际发起 HTTP 尝试时登记。保留升级与 HTTP 的各自结果，不创建缓存收据 |
| 原生进度 | 尚无有效开始、已通过原生开始校验、已有终态结论 | 开始证据取自归并器，状态随接纳单向前进。握手、响应头、心跳和未知事件不能推进原生进度 |
| 结论 | 失败阶段、已知 HTTP 状态、封闭结论及可选的未完成原因 | 不能将升级状态用作 HTTP 生成状态。无终态时不承诺计费结果 |
| 清理 | 正常或失败 | 不覆盖已接纳的生成结论。单独决定退出码，不触发第二次操作 |

```text
notice delivered --> one deadline
                       |
                       +--> HTTP selected --------------------> POST once
                       |
                       +--> WS upgrade
                              |--> safe fallback before write -> POST once
                              |--> other failure --------------> stop
                              +--> accepted -------------------> create once

each opened stream --> native reduction --> cancel and drain --> close
```

仅在原 `WebSocketFallback` 已允许、没有取消或超时且尚未开始写入时可选择 HTTP。探测在准备升级、移交 create 和 HTTP 实际委托前分别再次检查总期限与取消。握手返回 426 后若取消先发生，保留握手状态，回退次数为零。若实际发起一个 POST，则保留回退原因和该 POST 的独立结论，服务端不应观察到 create。无论升级后是否已确认写入，均不能新开连接补发。正式会话的回退策略保持不变。

### 5. 沿用原生归并，共享一次同步消费

[共享采样](../../../../internal/provider/sample_stream.go) 负责语义事件背压和样本准备，[独立摘要](../../../../internal/provider/compaction_workflow.go) 负责检查点。探测只需要从有序帧获得最终判定。共享层以一个同步循环组合已绑定的归并操作，接收消息通道、取消函数与帧处理函数。原生 reducer 和正文由适配器私有持有。共享层沿用 `receiveSampleMessage` 和 `stopAndDrain`，不添加队列、协程、提交步骤或伪造的 `StreamEvent`。

归并操作通过类型化结果表达继续、候选完成或失败，并从现有 `created` 或 `messageStarted` 给出是否已通过原生开始校验。无须为诊断重新判断事件顺序。未开始便收到合法服务错误时，保留服务错误。只有当传输缺少终态结束时才用这一位区分“没有观察到原生开始”和“生成中断”。

两家对有扩展字段的原生事件共用 `internal/codec.UnmarshalExactFields`。在固定的 Sonic 配置上精确匹配 JSON 字段名，允许未知扩展，避免 `Status`、`Stop_Reason` 等改写有效字段。封帧分类与原生归并遵循同一规则，保留原始 item。通用解码、封闭对象校验、请求编码和缓存口径不变。

**Responses。** [现有 reducer](../../../../internal/provider/openai/reducer.go) 已校验完整 JSON、created 身份、输出项冲突、未完成项和用量。`response.failed` 或合法 `type=error` 归为服务报告失败。现有 `response.incomplete` 与失败共用请求错误码。在原解码点通过 `acceptTerminal` 核验身份后，仅向探测返回所需的未完成标记与有限原因。复用同一次元数据解码，探测在开始与失败终态都校验所提供的用量，未知原因一律丢弃原文，普通采样保留原错误码与文案。

将 `responseCompletedWire.isPlanReviewComplete` 中已有的 status 与 incomplete_details 判断提为表达这两个事实的纯函数。计划审阅沿用原语义。探测额外排除成功终态夹带非空 `error`，不把这一条件加给普通采样和审阅。已知身份、状态、计量或顺序冲突均在文本判定前失败。

复用 [projectItemText](../../../../internal/provider/openai/history.go) 检查已完成的 `message/assistant/output_text`。同一次读取消息项状态时识别可选的 `phase`，只计入无标记或 `final_answer` 的文本。显式空字符串、`commentary` 和未知阶段不算最终文本。每个已结束的助手消息项都要检查状态。消息项的 `status` 未在 `NativeItem` 单列，仅在探测消费该项时从已校验的 `Raw` 按字段读取，缺失或 `completed` 可以继续，其他值与成功终态冲突。无需修改持久化结构或重复解码整条事件。仅保留是否存在合格文本和状态冲突的判断，合法的仅含 done 事件的消息可以通过。只有 delta、reasoning、拒绝内容或未知项均不能替代文本。已知工具调用通过无声明的原生校验拒绝，绝不实例化工具目录。

HTTP 使用现有封帧与尾帧检查，在终态后只验证已接纳的完整帧，额外数据帧即协议失败，不能等远端 EOF。将 `SampleStream.acceptTerminal` 中仅处理有界尾部的部分提取为包内共享函数，保留原调用方的取消、错误和事件优先级。WebSocket 沿用单次交换的终止边界，不追加等待窗口。

**Messages。** [现有 reducer](../../../../internal/provider/anthropic/reducer.go) 在 `message_start` 取得身份，用 block index 关联 start、delta 和 stop。复用块结束时的 `reducerResult.native` 判断累计的 text 是否含非空白字符，不拼接 start 初值，不取 thinking 或签名。块结束只提供候选文本。后续 `message_delta` 仍可能更新停止原因和计量。收到 `message_stop` 并确认存在块、全部闭合且计量合法后，才判断最后一次明确给出的停止原因。

遵循 [Messages 审阅](../../../../internal/provider/anthropic/history.go) 对缺省原因的处理，未提供或 `end_turn` 且有正文可以成功。显式异常结束或缺正文判生成未完成。已知工具调用、非法块顺序或用量判协议异常。`error` 判服务报告失败。合法 stop 处收口，不套用 Responses 的尾帧规则，也不改变普通 Messages 的截断处理。

两家使用已有无目录的原生 reducer，工具调用无法通过未声明工具的就绪校验。未知事件和未知内容块沿用本协议的原有接纳规则，不绕过严格校验。两个适配器将已核验的未完成原因各自映射到同一个小枚举。Responses 的 `max_output_tokens` 与 Messages 的 `max_tokens` 对应输出上限。`content_filter` 与 `refusal` 对应服务限制。其余原因（包括 `interrupted`）、只有推理或缺少合格文本归为一般未完成。拒绝内容本身不能代替正文。只比较协议定义的字段，不解析错误消息，不保存未知原值。

### 6. 明确失败的解释和优先级

取消或到期在接纳前优先。进入生成前的升级失败按该阶段事实解释，实际回退后以生成结论为主。HTTP 拒绝优先于响应类型，已确认协议错误和原生失败优先于一般断流。候选成功还需完成该协议的尾帧检查。清理与用户输出只影响交付和退出码。下表是报告内部的封闭分类，CLI 选择固定英文文案，不新增 headless 错误码。

| 证据 | 报告类别 | 修复建议要点 |
| --- | --- | --- |
| 文件、字段或策略失败 | `invalid_configuration` | 沿用首个安全原因和 doctor 提示 |
| 已确认 DNS 或连接失败、TLS 校验失败 | `connection_failed`、`tls_failed` | 分别核查地址与网络、代理和证书信任 |
| HTTP 401、403、407 | `authentication_rejected`、`access_denied`、`proxy_authentication_required` | 分别检查凭据来源、服务权限、代理认证。代理隧道未暴露状态时不得从错误文字猜测 407 |
| HTTP 404、405、3xx | `target_not_found`、`method_rejected`、`redirect_rejected` | 404 同时提示前缀及模型选择，405 提示接口方法，跳转提示配置最终服务地址 |
| HTTP 429、5xx、其他非成功响应 | `request_limited`、`service_error`、`request_rejected` | 分别检查服务限流与额度、服务可用性或所选模型与请求参数，不推断余额 |
| 已验证的原生失败事件 | `provider_error` | 检查服务对该模型的支持及服务侧记录 |
| 媒体类型、编码、帧、顺序、已知身份、计量或事件限额异常 | `protocol_error` | 核对原生协议与流式转发 |
| 流已建立，缺终态便 EOF 或读取中断 | `stream_incomplete` | 没有原生开始时检查目标协议及 SSE 转发，已开始则检查网关断流和超时 |
| 合法显式未完成或成功终态缺少合格文本 | `generation_incomplete` | 只在有明确原因时指出达到输出限额或服务限制，其他情况说明未收到完整最终文本，不加额重发 |
| 期限或主动取消 | `timeout`、`cancelled` | 保留所在阶段，不混同为鉴权或服务拒绝 |
| 编译失败、写失败或无法进一步分类 | `request_failed` | 区分本地未发起与远端可能收到，提示核查配置或服务 |
| 独立清理失败 | `ProbeReport.CleanupFailed` | 说明本地收尾失败，不推翻生成结论 |

握手被拒时，若原因指向升级协议、访问限制或一般请求拒绝，提示检查服务和代理的升级支持或权限。握手没有发送模型和生成参数。达到输出上限时，报告有效限额。较低的显式配置可检查 `max_output_tokens`，已达到探测上限时只提示核对默认推理开销，不推断实际消耗原因或引导加额重发。

例如升级 426 后 HTTP 403，主结论是 HTTP 访问受限，升级 426 只解释为何用了 HTTP。升级 401 时没有 HTTP 生成结论。200 响应流中出现错误事件时，只能报告原生失败，不能从服务端 message 猜测鉴权。写后超时必须保留可能已送达的提示。成功不证明模型身份、Key 的其他权限或网关支持工具调用。

### 7. 期限、取消与最终清理

- App 在提示完成后检查父上下文，使用 `context.WithTimeout` 给一次网络操作 60 秒总预算。总期限涵盖握手、回退、发送及整个流，保留现有更早的调用方期限和 WebSocket 30 秒握手及写入期限。HTTP 的五分钟建立预算和流空闲规则保持原样，由更早的外层期限截断。传输内层超时需在主动取消子上下文之前取证，避免把到期误报成退出时的取消。
- 共享消费者在接纳前检查取消，按解压、分帧后的 `SSEEvent.Data` 字节数累计，WebSocket 按同一消息中的 JSON 数据计数。1,024 个数据事件和 4 MiB 均为含上限，越界事件不交给 reducer。单帧上限仍由传输层负责。SSE 注释和 WebSocket 控制帧不进入消息通道。带数据的 `ping` 与其他数据事件同样计数，任何心跳都不能延长总期限。无需保存整个事件序列。
- 终态在原生规则、必要的尾帧检查及最后一次取消检查完成后接纳。随后清理产生的取消或晚到的父取消不能改写已接纳结果。外层输出仍按实际交付情况决定退出码。主动取消与网络超时绝不触发 HTTP 补发。
- 已移交的流由同步消费者取消并排空，底层仍由 [SSE owner](../../../../internal/provider/transport/sse.go) 或 WS exchange 关消息通道。未移交的响应仍在建立方释放。WS 适配器在消费结束或打开后启动失败时退役独立连接，客户端最终 Close 收回已登记及已退役资源。不能在消费方等待一个尚未被取消的阻塞 reader。
- [HTTP 流注销](../../../../internal/provider/transport/stream_lifetime.go) 目前只在客户端关闭期间汇总响应体关闭失败。探测可能先排空再 Close。第 4 节的原始响应体包装只在真实 Close 返回后记一个失败位，与外层关闭结果在唯一注销点合并。沿用原有建立方或读流方的独占责任，先取消真实 HTTP 请求再关闭，禁止二次关闭原始流。在客户端锁内只合并失败标志，等待与物理关闭均在锁外。客户端最终 Close 仍只发布一次安全结论。普通调用保留原语义。
- 复用 [OpenAI.Close](../../../../internal/provider/openai/provider.go) 先停止 HTTP 接纳、再收回 WS 与 HTTP 的顺序，以及 [Anthropic.Close](../../../../internal/provider/anthropic/provider.go) 的现有生命周期。单次实例由 App 唯一负责关闭，没有每次等待新建的协程、第二个 reader 或后台重试。达到网络期限只终止工作，仍须等清理完成。

### 8. 验证以可观察的差异为准

| 风险 | 首选复用位置 | 新增或强化的关键断言 |
| --- | --- | --- |
| 隐式联网或提前读取 | [CLI 路由与 doctor](../../../../cmd/easycode/main_test.go)、[管道取消](../../../../cmd/easycode/single_pipes_unix_test.go) | 空 HOME 帮助、错误参数与 doctor 零请求，计费提示短写零握手，stdin 未消费，合并通道仍有序，断管或取消不改道、不重发 |
| 项目泄漏或测试目标漂移 | 真实 CLI 分发配合本机模拟服务、隔离 HOME 和工作区 | 给配置覆盖值、指令、Hook 和服务正文放不同合成哨兵。在提示写入点替换配置验证首次快照，核对提示中来源与覆盖顺序、较低显式限额、捕获字节、路径、鉴权类型、零 Hook、工作区和数据目录不变。断言失败也不打印敏感原文 |
| 原生字段或判据混用 | [Responses 集成](../../../../internal/provider/openai/integration_test.go)、[Messages 集成](../../../../internal/provider/anthropic/integration_test.go) | 两种 HTTP 和一种 WS 正文以固定期望字节验收。合法非 OK 文本通过，只有进度、后到的拒绝、额度耗尽、未知原因、错误身份、未闭合块和终态前 EOF 各自分类。复用已有分包及原生校验测试 |
| 重复生成、证据错误 | [HTTP 状态](../../../../internal/provider/transport/client_test.go)、[WS 交换](../../../../internal/provider/openai/websocket_test.go) | 独立计数升级、create、POST 和跳转目标。核对 401、426 后取消或实际回退、升级校验未过、写入后断开、200 HTML、无媒体类型的有效 SSE。HTTP/2 用本地拒绝流检验底层未重放 |
| 解压与进程输出 | HTTP 关闭替身和现有 CLI 子进程辅助 | 407 配合阻塞压缩头仍及时返回。正常 gzip 结束后底层 Close 失败可见。未知内容编码带合成标记时直接检查子进程 stderr，覆盖绕过注入 writer 的日志 |
| 泄漏和清理误报 | [关闭屏障](../../../../internal/provider/transport/close_test.go)、[WS 阻塞故障](../../../../internal/provider/transport/websocket_test.go) | 注入阻塞、短期限、心跳、超限和退役失败，使用服务端取消信号与完成通道。核对正常关闭、业务和清理双失败、晚到取消，以及有界尾帧，不依赖 sleep |
| 破坏原有生产路径 | [Responses 恢复](../../../../internal/provider/openai/restore_test.go)、[Messages 恢复](../../../../internal/provider/anthropic/restore_test.go)、两家现有缓存、推理、摘要及增量回归 | 固定同一输入核对不中断和恢复请求的 canonical bytes、原生顺序与 fingerprint。既有普通请求 golden 无变化，成功探测不安装任何基线 |

HTTP/2 重发验证拆成同一风险的两层证据。默认回归在底层替身实际读取时核对原始字节和长度，确认无法再取一份正文。联合验收使用本地 HTTP/2 端接收生成正文后返回 `REFUSED_STREAM`，按收到的请求流计数，避免把外层只调用了一次 `RoundTrip` 当作充分证据。无需在默认质量门长期维护一套协议模拟器。

优先扩充能独立检出风险的已有 Go 场景，跨入口共用固定预期与现有辅助设施。模拟服务只监听本机回环地址，使用合成凭据。无需新增常驻 Python/Shell 脚本、第三方依赖或整套平台矩阵。用已有 runner 记录代表用例耗时、测试净成本和门禁结果。禁止通过放宽断言、更新原有 golden 或调整预算掩盖差异。

## Risks / Trade-offs

- **低限额可能被拒绝或提前耗尽** → 明示请求的实际限额。保留网关拒绝、服务限制和缺少正文的区别。限额只约束请求参数，费用由所选服务决定。
- **部分网关只给文本增量或错误标注媒体类型** → 缺失类型允许继续验证，显式错误类型或缺少可靠最终文本不能得到成功。报告只描述本次协议验证的边界，保留原会话行为。
- **底层失败未提供充分证据** → 使用可证实的阶段和保守分类。原始错误、响应、身份、服务选择和凭据不得进入报告、日志、fixture 或验收归档。
- **传输层改动可能影响普通对话** → 限制为作用于单次请求的检查，普通路径直接委托。复查解压、空闲连接释放、会话级回退、合法尾帧和关闭结果。底层重放和日志判断来自当前依赖的源码，实施时必须用故障注入验证，更新依赖时复查。
- **本地模拟无法证明任意自定义服务的兼容性** → 基础验收可完全离线完成。真实服务只在明确授权的目标上逐协议单次验证。此次用户另行授权调整上限后单独验证一次 Messages。独立记录客户端写入次数及响应证据，不保存密钥、请求或响应，不推断服务端计费次数。没有授权时明确列为未验证。

## Migration Plan

本提案只交付评审材料。确认后按 [任务清单](tasks.md) 实施，先打通传输证据及两家原生操作，再接入命令并做联合验收。新入口、帮助和 doctor 引导随同一变更交付，不先暴露占位命令。配置、会话记录和缓存无迁移步骤。

验收后同步主规格、使用指南、架构、近期计划和能力清单，核对关联文档、踩坑记录及归档链接。回退时整体撤销入口、引导、探测操作和仅由其消费的公共改动，同步撤销相关文档变化。已有日志无需重写，也不保留兼容开关。回退无法撤销已送达服务的生成或费用。
