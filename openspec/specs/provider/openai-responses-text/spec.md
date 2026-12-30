# provider/openai-responses-text Specification

## Purpose

定义 OpenAI Responses 在首个文本对话切片中的请求、流式归并和原生历史契约，使多轮续写不依赖 UI 事件重建并保留后续扩展所需的 provider 原生数据。

## Requirements

### Requirement: Compile a text-only Responses request

本要求关于原生历史、工具、推理、缓存和模式的编译规则 SHALL 适用于会话操作。独立主动探测的固定输入与最小字段由 `provider/connectivity-probe` 单独约束，MUST NOT 用于会话、续写或摘要。

系统 SHALL向解析后的`responses` endpoint发送OpenAI Responses请求。请求 MUST包含model、可选临时项目指令context item、完整native input、`stream=true`、`store=false`以及当前操作冻结的已声明 Tool Catalog 编译出的稳定 tools 数组。所有真实用户输入 SHALL 已独立提交到 native history，编译仅按原生顺序回放，不额外追加当前正文、合成 user 或空消息。

项目指令context item SHALL位于native history和真实当前输入之前，保持独立且不进入native history。当前冻结目录中所有结构化入口 SHALL 按 tool/invocation-loop 声明 function 并发送对应的显式 strict 布尔值。已声明的 `apply_patch` SHALL 编译为唯一 custom freeform tool。名称、description、wire kind 和定义均来自该不可变 catalog snapshot。完整逻辑请求 MUST NOT 使用 previous_response_id；只有满足 provider/openai-websocket 契约的连接内 wire 派生可携带该字段及增量 input。HTTP/SSE 保持 stream=true，WebSocket create 省略 transport 专属 stream 字段，两者均保持 store=false。启用 thread 缓存策略时 SHALL 添加稳定 prompt_cache_key，omit 时完全省略。请求不得声明后台进程、write_stdin、其他未实现 custom/parallel tools，并继续请求保留 encrypted reasoning。普通请求 SHALL 按 provider/reasoning-control 编译显式 reasoning.effort、reasoning.summary 及输出上限；HTTP 与 WebSocket 派生 MUST 保留相同逻辑设置，省略可选推理与输出设置时维持同一执行指令下的默认请求 bytes。Authorization secret、项目指令正文、workspace绝对路径、candidate fingerprint、实际环境和动态调用/approval identity MUST NOT进入错误、日志或普通fixture。

Write 的稳定 schema/description SHALL 来自同一不可变 catalog；文件存在性、Read 证据、候选内容、目录清单、命令输入和批准状态不得注入稳定工具定义。

请求用途 MUST 在选择执行指令前确定，并贯穿预检、请求属性和最终编码。未知用途 MUST 在发送前拒绝。普通采样 SHALL 将冻结工作模式与执行角色选定的唯一指令原样编译为 Responses 顶层 `instructions` 文本。父线程普通模式 MUST 使用固定编程指令、完整内置目录及当前仍有效的获准动态后缀。Plan Mode 的普通采样 SHALL 使用原有规划指令和同一操作冻结的 Read、Glob、Grep、ReadArtifact、Skill、`request_user_input` 和 `update_plan` 七项定义。只读子代理 SHALL 仅使用各自角色指令与受限目录。HTTP 请求及 WebSocket 的完整和增量 create SHALL 使用相同的执行指令与目录快照。执行指令独立于项目指令，只随本次请求发送。完整逻辑 `input` 继续按原顺序回放原生历史，保留 call/output、phase 及 opaque reasoning。

手动压缩、自动压缩及分支的独立摘要 MUST 从选取请求来源时排除普通执行指令，拒绝以子代理身份或带动态后缀的目录生成摘要。摘要 SHALL 沿用专用摘要提示、完整内置工具定义和独立请求预算，保持 `tool_choice=none`，完全省略 `instructions`。连接探测亦 MUST 省略 `instructions`。服务端拒绝顶层指令时 MUST NOT 去掉该字段重发。

普通候选在提交前的请求预检 MUST 检查包含实际指令的完整逻辑 HTTP 正文。当 `websocket_auto` 仍可使用 WebSocket 时，还 MUST 检查同一计划派生的无游标完整 `response.create`。每个适用的正文均须满足 16 MiB 上限，不得依赖连接内可发送较短后缀。预检 MUST 保持纯内存，不能连接、切换回退状态、推进续写基线或改变已提交历史。只使用 HTTP 的会话与已固定回退的会话不受 WebSocket 封装大小限制。后续实际发送仍须检查实际帧。

执行指令与当前已声明工具定义 SHALL 参与完整逻辑请求的确定性内容与属性比较。当存活连接中上一已提交普通请求的属性与当前请求因进出 Plan Mode 而不同时，WebSocket SHALL 按 provider/openai-websocket 发送 full create，并记录 `request_properties_changed`。若中间模式选择未发出实际请求，选回原模式且实际属性、原生前缀及连接资格均相同，选择行为本身 MUST NOT 使已有增量资格失效。

#### Scenario: Compile the first turn
- **WHEN** 普通模式下的空会话收到用户输入且 catalog 包含当前 OpenAI facades
- **THEN** 请求的顶层 `instructions` 为固定编程指令，input 包含真实用户 item，无动态后缀时 tools 包含稳定排序的十个 function 和一个 custom apply_patch，显式 strict 与实际可省略字段相符，并启用stream、禁用store

#### Scenario: Compile the first turn without project instructions
- **WHEN** 项目指令为空
- **THEN** `instructions` 仍包含本次执行指令，input 不生成空 context item，当前 tools 仍按稳定定义声明

#### Scenario: Compile a later turn from native history
- **WHEN** native history包含function/custom calls及匹配outputs
- **THEN** 下一请求按原顺序回放这些items并直接继续sampling，不从RuntimeEvent、扁平Message或合成user item重建

#### Scenario: Deterministic request compilation
- **WHEN** model、catalog、执行指令、项目指令、native history、冻结推理/输出设置、缓存策略和绑定 ThreadID 相同
- **THEN** 完整 canonical bytes 和 fingerprint 完全相同，cwd、mtime、invocation 和 approval identity 不参与；ThreadID 仅在显式 thread key 模式影响 key 字段，不改变内容分段 fingerprint

#### Scenario: Keep Write catalog bytes stable
- **WHEN** 相同 catalog 下改变 workspace 内容、Read observation 或 Write grant
- **THEN** tools canonical bytes 与 tool catalog fingerprint 保持一致

每条追加输入 SHALL 保持独立用户消息，InputID/turn identity 不得进入 wire 或内容 fingerprint。 每条为独立 user input_text item，位于全部匹配 function/custom outputs 之后，InputID 不得冒充 Provider item ID。

#### Scenario: Compile ordered steering inputs
- **WHEN** 整组工具 outputs 后提交两条自动输入再请求下一 sample
- **THEN** 两条用户消息按 admission 顺序各出现一次，calls/outputs 配对和 opaque reasoning 保持原样；恢复与不中断请求 canonical bytes/fingerprint 相同

#### Scenario: Omit optional cache and transport fields by default
- **WHEN** 普通模式采用默认 omit/http_sse 配置且所有新增推理/输出字段省略
- **THEN** HTTP 请求包含一份固定编程指令，匹配当前默认请求 bytes，无 `prompt_cache_key` 或 `previous_response_id`

#### Scenario: Request reasoning without changing native inputs
- **WHEN** 显式 effort high 与 summary auto 配置合法
- **THEN** 顶层 reasoning 精确包含这两个字段，input、tools 和 include 不增加合成内容，store=false

#### Scenario: Compile Plan Mode for both Responses transports
- **WHEN** 同一 Plan Mode 普通采样由 HTTP 或 WebSocket 编译
- **THEN** 顶层 `instructions` 和七项已声明定义相同，完整逻辑 `input` 中原生调用、结果、phase 和 encrypted reasoning 保持
- **THEN** 规划指令没有进入项目指令 context item 或原生提交，transport 字段仍按现有契约派生

#### Scenario: Send a full create when sampled mode properties change
- **WHEN** 同一连接已提交普通模式样本，之后在 Plan Mode 发出请求并提交成功样本，随后再回到普通模式发出请求
- **THEN** 两次属性变化后的首个请求都是 full create，无 `previous_response_id`，并报告 `request_properties_changed`
- **THEN** 原生历史完整回放，thread 缓存 key 策略保持

#### Scenario: Preserve eligible continuation after an unsampled switch
- **WHEN** 已完成可续写的普通样本，用户切换进入 Plan Mode 并回到普通模式，中间未发送请求，下一请求满足原有增量资格
- **THEN** 下一请求仍使用该已提交样本的 `previous_response_id` 与正确后缀，快照不因未采样的模式选择产生重置

#### Scenario: Keep ordinary Plan instructions out of a summary
- **WHEN** Plan Mode 发出独立摘要请求，随后恢复普通采样
- **THEN** 摘要请求使用既有完整目录与摘要提示，省略 `instructions` 并禁止工具选择，摘要格式与窗口替换保持既有语义
- **THEN** 下一普通请求按摘要后的 full create 规则发送，并恢复 Plan 规划指令与七项工具定义

#### Scenario: Separate diagnostic input from a real user turn

- **WHEN** 相同配置先显式探测，再以启用 thread key 和推理摘要的会话正式发送输入
- **THEN** 探测没有 `instructions`、工具、历史、缓存 key、推理设置或续写身份。HTTP 与 WebSocket 共用探测输出限额，均遵守较低的显式普通上限。正式请求仍保有本次会话的完整声明、加密推理请求和配置策略，输入中没有探测内容，未沿用探测连接

#### Scenario: Validate explicit modes on every request that carries a tool catalog
- **WHEN** 编译带工具目录的普通、规划、续写或摘要请求，并派生 HTTP 与 WebSocket 请求
- **THEN** 递归检查数组成员和所有对象。默认模式有七个显式 false、三个显式 true 和一个无该字段的 custom，规划模式有六个显式 false 与一个显式 true。每项策略来自冻结目录，false 不被省略
- **THEN** 未声明工具的独立探测仍无工具字段，服务端拒绝时不重发、不改写工具列表或协议

#### Scenario: Retain default instructions when sending a suffix
- **WHEN** 默认主代理的工具结果已提交，连接满足增量续写条件
- **THEN** `previous_response_id` 与正确的 `input` 后缀一起发送，顶层 `instructions` 与同一完整逻辑请求逐字节相同，指令不占用输入项或增量偏移

#### Scenario: Separate default instructions from a summary
- **WHEN** 默认会话手动压缩、自动压缩或生成分支摘要
- **THEN** 摘要预检、附加关注点后的复检、属性证据及发送正文均无 `instructions` 键，保留专用提示、工具禁用和摘要上限。实际 WebSocket 摘要使用独立完整请求且没有 `previous_response_id`。启动摘要发送后，无论生成成败，下一次默认普通请求按重置后的完整输入规则发送并重新携带固定编程指令

#### Scenario: Reject a candidate that fits HTTP but exceeds the full WebSocket limit
- **WHEN** 普通输入候选的 HTTP 请求正好为 16 MiB，完整 create 超限，会话仍可用 WebSocket
- **THEN** 在该输入批次写入前按原有请求编码错误路径拒绝。无该输入的原生追加或请求发送，不推进游标，不用 HTTP 重试
- **THEN** 完整 create 恰为 16 MiB 且其他条件满足时预检通过。原 HTTP 边界候选在纯 HTTP 或已固定回退的会话中通过编码检查

#### Scenario: Keep authorized fallback distinct from changing the instructions
- **WHEN** WebSocket 握手在发送生成请求前满足已有安全回退条件，或服务端已收到 create 后拒绝请求
- **THEN** 前者按原契约以完整 HTTP 请求发送一次，保留同一指令。后者结束本次请求并按原规则清理，不删字段、不自动重发

#### Scenario: Preflight and resume a target Responses conversation
- **WHEN** 以 Responses 作为摘要分支目标预检最短首输入
- **THEN** 目标的普通编程指令参与完整请求及适用的 WS 封装预检和目标预算。首次真实请求不继承源游标，保留目标指令，不向 `input` 重复注入

### Requirement: Reduce supported Responses stream events

系统 SHALL以单个Responses sample状态机归并事件：有效`response.created`先建立唯一response ID；text delta继续投影文本；完成的output items按wire顺序保存；只有身份匹配、已知输出项完整且完成元数据一致的首个 `response.completed` 才能作为成功终态。

Responses HTTP SSE 与 WebSocket 的 `response.completed.response` 中，`status` SHALL 缺失或为字符串 `completed`，`error` 与 `incomplete_details` SHALL 各自缺失或为 JSON null。显式 `status: null`、错类型、其他状态及任一非 null 的错误或未完成详情 MUST 判为协议冲突，不能仅凭事件名确认成功。无需提供这些可选字段，未知扩展仍按原有规则处理。

普通及 Plan 采样遇到上述冲突 MUST 保留现有取消优先级。若未因取消收口，须以唯一 `stream_protocol_error` 结束。两种结果均不得交付已准备的成功样本、提交该样本的原生输出或用量、安装其缓存与连接续写基线、触发该样本的工具流程、Stop 或计划审阅。不得回显原始错误内容或重发已发送请求。探测与独立摘要须拒绝同类矛盾终态，保留各自失败分类。

function call SHALL从原生function-call item及arguments delta/done事件归并；custom apply_patch SHALL从`custom_tool_call` item及`response.custom_tool_call_input.delta/done`归并。两类调用均须保留非空call ID、名称、wire kind和完整input。只有item完成、input完整且通过匹配facade strict decoder后才能产生typed ready call；partial input或patch draft不得产生approval、executor I/O或durable ready fact。重复call ID、未知tool、wire kind与facade不匹配、冲突item identity、非法/超限input、重复terminal、terminal后事件或identity冲突 MUST作为stream protocol failure。

Write SHALL 严格归并完整 structured 参数，未知/重复字段、null、非法编码、尾随内容和超限输入按协议错误拒绝；不得根据 delta 预读文件或产生审批。

普通 HTTP SSE 在接纳成功终态之前 SHALL 核对本请求 transport 已接收的完整帧。终态之后已接收的 Responses 数据帧 MUST 被交给当前归并规则判为协议错误，不能当成可忽略的 cleanup 数据。已接收范围 SHALL 有可确定的有限边界，合法终态的收口无需等待远端 EOF。WebSocket 继续沿用 response identity 和连接生命周期契约，已发送的生成请求不因失败向 HTTP 重发。

普通 message SHALL 与其他已知输出项共同校验非空的已提供 item ID、已提供的 output index 和完成身份。已观察到的开始项必须在成功终态前唯一完成。合法的只有完成项的消息可归并，现行 wire 允许缺少相应 ID 或 index 的情形仍受支持。冲突或重复完成 MUST 使本次 sample 失败。原生样本保存与恢复 SHALL 拒绝同一成功样本中的冲突已知 item ID，保持合法输出的原生 wire 次序和 opaque 内容。

Responses HTTP 和 WebSocket SHALL 按安全解码后的 `type:"error"` 识别 Provider 失败，支持它在 created 前到达。SSE 是否附带事件名不得改变该结果。任何已收到的 Provider 错误不产生 prepared success，独立摘要沿用其失败边界，已发送生成请求不得重试到另一传输，诊断不暴露原始错误字段。

#### Scenario: Reject contradictory or unfinished known messages

- **WHEN** 普通消息身份与已有已知项冲突、同一消息再次完成，或成功终态到达时仍有未完成的普通消息
- **THEN** 样本仅以协议失败收口，未提交 usage 或原生输出
- **THEN** 合法的只完成项及其 wire 顺序保持

#### Scenario: End a Responses stream on a typed provider error

- **WHEN** HTTP data-only、带显式事件名的 SSE 或 WebSocket 收到 `type:"error"`
- **THEN** 产生稳定的失败，当前生成不落成功样本，后续未提交帧不得恢复成功

#### Scenario: Establish one response identity
- **WHEN** 服务端首先发送非空ID的`response.created`
- **THEN** reducer固定唯一sample identity并拒绝第二个created

#### Scenario: Stream assistant text
- **WHEN** 活动response发送多个output text deltas
- **THEN** 系统按接收顺序投影文本

#### Scenario: Preserve completed native items
- **WHEN** response完成message、reasoning、function-call或custom-tool-call item
- **THEN** 已知字段和受控opaque扩展按wire顺序保留在OpenAI包内

#### Scenario: Complete only on response.completed
- **WHEN** 首个身份匹配、全部已知输出项完整、其余校验通过的 `response.completed` 省略三项元数据，或提供 `status=completed` 和两个 null 值
- **THEN** Provider产生且只产生一次completed terminal

#### Scenario: Reject contradictory completion after a complete tool item
- **WHEN** 已收齐合法工具输入与输出项，响应身份匹配，但 `response.completed` 含失败状态或非 null 的 `error`，即使同时提供有效用量
- **THEN** 已显示的草稿随失败清除，不交付调用或发起工具审批、Hook、执行。原有已提交历史不变，失败的 WebSocket 连接失去续写资格，下一次显式请求使用完整输入

#### Scenario: Reject ambiguous success without a tool
- **WHEN** 已收到正文或完整计划，但 `response.completed` 单独提供非 null 的 `incomplete_details`、非法类型的状态、显式 null 状态或未完成状态
- **THEN** 不能生成成功样本、可审阅计划、Stop 候选或成功摘要。即使已投影增量也不能覆盖失败结论

#### Scenario: Reject a conflicting completion identity
- **WHEN** completed/failed/incomplete identity缺失或与created冲突
- **THEN** Provider产生stream protocol failure且不提交staging

#### Scenario: Reject illegal event order
- **WHEN** 受支持事件在created前或任一terminal后到达
- **THEN** reducer返回stream protocol failure且不产生第二terminal

#### Scenario: Surface failed and incomplete responses
- **WHEN** identity匹配的`response.failed`或`response.incomplete`到达
- **THEN** Provider产生唯一失败terminal且错误不含请求正文或敏感header

#### Scenario: Ignore unknown well-formed event
- **WHEN** 活动response发送当前切片未知但格式正确的event
- **THEN** Provider不panic、不伪造call或完成事件并继续等待terminal

#### Scenario: Complete an apply_patch custom call
- **WHEN** custom tool input跨多个delta到达并以完整合法单文件Update File patch完成
- **THEN** custom item 按 wire 顺序保留，响应合法完成后 prepared sample 产生匹配的 typed Patch ready call

#### Scenario: Complete a Read function call
- **WHEN** function call arguments跨多个delta到达并以完整合法Read输入完成
- **THEN** output item按wire顺序保留且prepared sample产生匹配typed Read ready call

#### Scenario: Reject partial tool input
- **WHEN** `response.completed`到达时function arguments或custom input仍不完整或schema非法
- **THEN** Provider以协议错误失败且不提交native sample或ready call

#### Scenario: Reject partial function arguments
- **WHEN** `response.completed`到达时function arguments仍不完整或schema非法
- **THEN** Provider以协议错误失败且不提交native sample或ready call

#### Scenario: Complete a structured Write
- **WHEN** Write 参数跨随机 chunk、半包与 UTF-8 边界到达，并以合法原生 terminal 完成
- **THEN** 保留原始调用身份/参数，产生一个匹配 fs.write 的 ready call

#### Scenario: Interrupt partial Write input
- **WHEN** content 未完成时 stream 被取消或断开
- **THEN** staging 丢弃，没有 ready、approval、文件读取或写入

Responses reasoning SHALL 按 provider/reasoning-display 的默认增量、段完成快照与完整 item 接受矩阵处理，不协商 sequential_cutoff。summary parts 在 Provider 内独立关联并仅发布有序前缀，完成快照与已知文字一致，raw reasoning 不展示。合法 item-only 路径在私有 reducer 中归并 native item，同时产生有界且有序的 Started/Completed 序列。相同重复段完成幂等，已关闭已知 item 的迟到 text.done/part.done 在 Provider 边界丢弃；未知引用、错误 index、冲突文字或关闭后新 delta 失败。这些已知语义不适用“未知且格式正确事件忽略”的分支，内部非法事件不得被忽略。

#### Scenario: Assemble nonsequential summary parts before publication
- **WHEN** 后段先有文字，前段随后结束或由完整 item 确认为空
- **THEN** 共享事件按真实段序发布确定前缀，最终展示与 native 投影一致，native items 仍保持 wire 完成顺序

#### Scenario: Distinguish completion-only and stale completion
- **WHEN** 完整 reasoning item 首次提供 summary，随后该已关闭项的迟到 done 到达
- **THEN** 前者只形成一份正文，后者不产生内部事件、不改变 native、不挂接其他活动 item

#### Scenario: Reject a terminal followed by an already received Responses frame
- **WHEN** 同一 HTTP SSE 请求的匹配 completed 后另一个 Responses 数据帧已进入 transport 接收边界
- **THEN** 唯一终态为 stream protocol failure，既有 durable 历史不被改写，当前 sample 不产生 prepared success

#### Scenario: Close a completed HTTP stream without waiting for EOF
- **WHEN** 服务端发送合法 completed 并保持连接打开，收口时没有已接收尾帧
- **THEN** 系统收口传输并发布一次合法终态，归并无需等待该连接被服务端关闭

### Requirement: Native history commits transactionally

系统 SHALL 保持原生 message/item 边界与字段。用户输入独立 prepare、Sync、finalize 为 user_inputs。sample staging 仅保存完成模型输出、metadata、raw usage 和 ready calls，合法 Provider terminal 后形成 prepared sample；失败、取消、timeout、协议错误或 EOF 丢弃本 sample staging，但不得删除先前已提交的用户输入。

Read、Glob、Grep、Write results SHALL编码为按call index排列的`function_call_output`；Patch result SHALL编码为匹配原custom call的`custom_tool_call_output`。每项必须匹配前一sample尚未闭合的call ID和wire kind并包含冻结模型preview。approval request/decision不得成为OpenAI native item；只有最终tool result进入Provider history。tool-output entry只有在Session commit durable后才能进入Conversation history。

Write 的完整调用参数与冻结结果 SHALL 无损保存和恢复；Read observation/approval 展示不是 native item，不得影响已提交 native history。

#### Scenario: Commit a successful turn
- **WHEN** response完成function calls与一个custom apply_patch call
- **THEN** 全部 output items 和 usage 按 wire 顺序进入 sample native commit，用户 item 已独立提交且不重复保存

#### Scenario: Discard a partial failed turn
- **WHEN** 已收到文本、tool input delta或output item后sample失败
- **THEN** 当前sample staging不进入history且下一请求不包含部分输出

#### Scenario: Preserve reasoning data without rendering it
- **WHEN** completed原生items包含reasoning summary或encrypted content
- **THEN** Provider无损保留opaque reasoning且TUI展示选择不改变后续请求

#### Scenario: Commit matching heterogeneous outputs
- **WHEN** Read与Patch results已durable
- **THEN** result codec按call index生成匹配call ID和wire kind的function/custom outputs并在durable finalizer后进入history

#### Scenario: Commit matching function outputs
- **WHEN** Read、Glob或Grep results已durable
- **THEN** result codec生成匹配call IDs的function outputs并在durable finalizer后进入history

#### Scenario: Commit a continuation without a synthetic user item
- **WHEN** tool-output entry已提交且下一Responses sample完成最终output items
- **THEN** sample entry只提交原生outputs和usage，不复制tool outputs或构造空user item

#### Scenario: Reject mismatched outputs
- **WHEN** output call ID缺失、重复、wire kind错误或与未闭合calls不匹配
- **THEN** tool-output entry构造或恢复失败且history不被部分修改

#### Scenario: Reject mismatched function outputs
- **WHEN** function output call ID缺失、重复或与未闭合function calls不匹配
- **THEN** tool-output entry构造或恢复失败且history不被部分修改

#### Scenario: Restore Write native history without reexecution
- **WHEN** 恢复含 Write 调用及冻结 function_call_output 的原生历史
- **THEN** 下一请求 canonical bytes、native item 顺序与 fingerprint 和不中断路径一致
- **THEN** opaque reasoning/signature/phase 保持既有无损契约，workspace I/O 次数为零

### Requirement: Advertised capabilities match implemented behavior

OpenAI Provider SHALL只声明已经完整实现并通过测试的能力。Read/Glob/Grep/Write function tools以及custom apply_patch的request编译、stream归并、native persistence/restore和result codec全部存在后，function tools和custom tools SHALL准确报告可用；其他 custom tools、parallel tool calls 和 raw reasoning 的未实现能力 MUST 保持 unsupported。显式 effort/summary 只有在 provider/reasoning-control 的完整实现及验收成立后才能启用。PromptCacheKey 只有在 key 编译、原生流归并、持久化/恢复和 golden 全部验证后且 thread 策略开启时才能声明；PreviousResponse 只有在 WebSocket 全链路及故障/恢复验证完成、websocket_auto 开启且未发生会话级 HTTP 回退时才能声明。禁用策略或未实现能力不得用空策略置为 true。

Write SHALL 只有在 request、stream、native persistence/restore、result codec 与 golden 全部存在后可用；不得借本变更声明额外 apply_patch 操作、命令或未完成能力。

#### Scenario: Inspect capabilities after initialization
- **WHEN** Runtime查询OpenAI capabilities
- **THEN** streaming、原生保留、function tools和custom apply_patch准确报告可用
- **THEN** parallel tools及其他延期能力保持false或unsupported

#### Scenario: Distinguish configured transport from a fallback
- **WHEN** websocket_auto 会话在发送生成请求前安全回退到 HTTP
- **THEN** 有效 PreviousResponse 为 false，缓存 key 的有效能力仍按独立配置判断，快照解释回退

EncryptedReasoning SHALL 只声明已实现的原生保留；ReasoningSummary 明确表示本实例主动编译 summary 请求的已完成路径，仅在显式配置 summary 且 request/stream/native persistence/restore/golden 全部实现后为 true，否则为 false；这不是任意 endpoint 的支持保证。RawReasoning 仍为 false。被动接收并展示允许 summary 不等于主动请求或服务端必支持，不新增空能力位、占位策略或按模型名称推断。

#### Scenario: Read a returned summary without advertising request support
- **WHEN** 未显式配置 summary，但服务端自行返回 summary_text 与 encrypted_content
- **THEN** 只展示允许文字，ReasoningSummary/RawReasoning 保持 false，原请求、include、缓存及 transport 字段不变

#### Scenario: Advertise an explicitly configured summary path
- **WHEN** OpenAI summary auto 已配置且完整编译、流、恢复和 golden 验收通过
- **THEN** ReasoningSummary 为 true，显示开关或正文缺失不改变它；RawReasoning 为 false

### Requirement: Responses completion preserves and normalizes usage

OpenAI reducer SHALL 只从与活动 response ID 一致的首个合法 `response.completed.response.usage` 取得最终 sample usage，并将受支持的 raw usage 字段保存在 Provider-native commit 中。缺失整个 usage 或缺失可表达字段 MUST 保持 unknown，不得以默认零补齐；明确提供的零 SHALL 保存为已知零。

已提供的 token 计数 MUST 为非负整数，cached input MUST NOT 大于总 input，details 子字段与总量之间的关系必须通过语义校验。损坏结构、负值、不可能的计数关系或溢出 MUST 将 completed event 转为 stream protocol failure，并丢弃 sample staging。合法 completed response 产生的 prepared sample SHALL 同时携带保存 raw usage 的 native commit 和对应 normalized usage。

#### Scenario: Normalize a complete Responses usage object

- **WHEN** `response.completed` 报告 input、cached input、cache write、output 和 reasoning output
- **THEN** Provider 保留 raw usage，并产生通过统一映射得到的五项 normalized usage

#### Scenario: Complete with missing Responses usage

- **WHEN** 兼容服务返回合法 `response.completed` 但省略整个 usage
- **THEN** sample 仍可完成，raw usage 和所有可表达 normalized 指标保持 unknown
- **THEN** 系统不生成全零 usage

#### Scenario: Preserve explicit Responses zeros

- **WHEN** Responses usage 明确报告任一 token 字段为零且字段关系合法
- **THEN** 对应 raw 与 normalized 指标保存为已知零

#### Scenario: Reject cached input above total input

- **WHEN** Responses usage 报告 cached input 大于总 input
- **THEN** Provider 产生 stream protocol failure，不生成成功 prepared sample

#### Scenario: Bind usage to the active response

- **WHEN** completion response ID 与 `response.created` 建立的 ID 不同
- **THEN** Provider 拒绝该 completion 及其 usage，不提交任何当前 sample 事实

### Requirement: OpenAI exec_command calls preserve native function semantics

OpenAI reducer SHALL从原生function-call item及arguments delta/done归并`exec_command`，仅在item完整、call ID唯一且完整arguments通过当前catalog绑定的Exec strict decoder后产生typed ready call。partial、重复call ID、未知field、超限command或facade/wire不匹配 MUST使sample失败且不得产生approval或进程I/O。

完成exec_command item及其与message、reasoning和encrypted content的顺序 MUST无损保存在OpenAI native history。每个durable Exec result SHALL编码为匹配原call ID的`function_call_output`，内容使用冻结模型preview并准确表达成功、非零退出、拒绝、取消、交接、timeout或`outcome_uncertain`；approval与progress不得成为native item。

已交接的命令 SHALL 在原位置仅提交一个 `function_call_output`，与原 `call_id` 配对，输出保留 `status=backgrounded`、`code=user_backgrounded` 和冻结的 `content`，保留原生 message phase、reasoning 与 encrypted content。预检、在线提交及恢复必须采用相同冻结回执。实际结算不得再提交原生输出或改写先前历史，命令定义和稳定前缀不变。

#### Scenario: Complete a streamed exec_command call
- **WHEN** function arguments跨多个delta到达并以合法command完成
- **THEN** reducer保留原生function call并产生一个匹配`process.exec`的typed ready call

#### Scenario: Restore an exec_command call and output
- **WHEN** Session恢复包含exec_command call与匹配function output的native envelope
- **THEN** 下一Responses请求逐字节等价回放原生顺序且不重新执行命令

#### Scenario: Restore the original handoff exactly once
- **WHEN** 用户接管本组最后一项，原生组输出提交前发生中断，或配对后才收到进程退出
- **THEN** 相同后续输入与配置下，恢复和不中断请求的 canonical bytes、原生顺序、配对身份及缓存指纹一致。只有一份交接回执，实际退出码和迟到输出均不进入本次调用的模型历史

### Requirement: Preserve validated user text across hosts

Provider SHALL 将 TUI、一次性 headless 和 stream-json 提供的合法非空白用户正文原样放入自身原生用户消息，不得 trim 外围空白、规范化 Unicode 或重新解释文本。空白验证、输入上限及已有 wire shape SHALL 保持不变。TUI 在编辑阶段的换行规范化不扩展到其他宿主。提交与恢复 SHALL 保留相同正文及原生 item 顺序；正文变化可以改变完整请求 fingerprint，UI 状态不得污染稳定前缀。

#### Scenario: Preserve indentation and trailing whitespace
- **WHEN** 任一宿主提供含首行缩进、Tab、尾部空格和尾换行的合法用户文本
- **THEN** 原生用户消息及模型请求包含完全相同的正文
- **THEN** 不增加宿主专属 wire、兼容 reader 或协议版本

#### Scenario: Preserve restored request equivalence
- **WHEN** 已提交上述文本后从 Session 恢复并提交下一输入
- **THEN** 后续请求 canonical bytes、原生顺序和 fingerprint 与 uninterrupted 路径一致

#### Scenario: Reject blank input before network effects
- **WHEN** 输入只有空白字符
- **THEN** 原有验证仍拒绝请求，不发起网络或生成原生提交

### Requirement: OpenAI user questions preserve native function semantics

OpenAI SHALL 从当前 catalog 稳定编译 `request_user_input` strict function，归并完整 arguments 后调用提问 strict decoder，仅在原生 item 和 response.completed 全部合法后产生 `user.question` ready call。参数半包、非法 Unicode、重复键/题目 ID、未知字段、模型提供 answers 或未声明 facade MUST 使 sample 失败，零提问事件和工具执行。

完成调用与回答 SHALL 分别保存在原始 function_call 和匹配 call ID 的 function_call_output；按原 item/call 顺序编码完整冻结 preview，保持 phase、reasoning 和 encrypted content。宿主回答不伪造 user item，不启用其他 wire 或未来能力。

#### Scenario: Complete a fragmented question call
- **WHEN** 中文问题参数跨随机 chunk、半包和 UTF-8 边界完成
- **THEN** 恰好一个 typed ready call，输入完整前没有问卷事件

#### Scenario: Continue after a question result
- **WHEN** 回答结果已 durable 且所有 sibling outputs 已提交
- **THEN** 下一 sample 使用原始有序 function call/output，回答只出现一次且 opaque reasoning 不变

### Requirement: Responses uses an explicit function declaration for each shared tool

Responses SHALL 只把 MCP 工具追加为带显式 strict 的 function，保留 `apply_patch` 为唯一 custom。仅已选 MCP 项可进入请求。只有对象均闭合、递归全必需且关键字限于类型、成员、必需列表、额外键禁用、数组单一 items、字符串枚举与描述元数据时使用 true。含可选成员、长度或数值及元素数量上下界时显式使用 false，完整保留约束，不能把可省略改为必填或可空。内置规则不变。两种模式均须本地严格验证。HTTP 与 WebSocket 使用相同逻辑目录。按原生 item 位置、身份和冻结声明收齐 `function_call`，不得把 item ID 用作 call ID。`function_call_output` 按原 `call_id` 与有序冻结输出配对，保留 phase 及 encrypted reasoning。

#### Scenario: Use both required and optional definitions
- **WHEN** 两个获准工具分别使用全必需且满足严格子集的参数和带可选成员的参数
- **THEN** 两种传输分别显式声明 true 和 false，实际调用可省略后者的可选字段，未声明键在两种情况下都失败

#### Scenario: Preserve a completed native tool response
- **WHEN** 分片参数与最终原生 item 相符且调用有已确认结果
- **THEN** 完整历史保留原生 item 与 call_id，后续请求按原序携带一份对应输出，不混入 RPC ID 或连接授权

#### Scenario: Keep bounded constraints when strict mode is not selected
- **WHEN** 全必需的动态参数中有带长度上限的字符串，另一个工具未被勾选
- **THEN** HTTP 与 WebSocket 均只声明前者且显式 strict 为 false，保留原上限。越界的最终输入或未披露工具的调用均在 ready 前失败

### Requirement: Responses delegation uses a strict function and isolated continuations

Responses SHALL 对 run_agent 声明 function 和显式 `strict:true`，三字段全必填且禁止额外键。只从完整合法的 function_call 取得参数与 call_id，唯一 function_call_output 按原位置配对。用户交接时只编码原 call_id 对应的冻结交接回执，输出保留 `status=backgrounded`、`code=subagent_backgrounded` 和固定的 `content`。已交付的 subagent_result_context SHALL 使用独立的 user message 和 input_text，不携带第二个 call_id、额外 instructions 或开发者权限。子 HTTP 和 WebSocket 均用相同固定角色 instructions、字面任务、四个 `strict:false` 读取 function 和冻结推理选择。完整请求与增量派生分别按本线程判定。

#### Scenario: Keep native identity and reasoning
- **WHEN** 父响应在 reasoning、commentary 和其他调用之间包含 run_agent
- **THEN** 父工具结果使用原 call_id，输出按序配对。原始 phase、encrypted_content 和其他原生项不变。子内部调用与进度不进入父 input

#### Scenario: Start a fresh child connection
- **WHEN** 父已有可增量续写的 WebSocket 并发起委派
- **THEN** 子首请求独立 full create，禁止继承父连接、响应 ID 和增量基线。子后续仅可续写自己的已提交前缀。父恢复时按自身资格判断，父 HTTP 仍发送完整逻辑请求

#### Scenario: Derive cache identity for the actual child
- **WHEN** 同一父线程连续发起两个角色相同的委派，分别启用 thread 和 omit 策略验证
- **THEN** thread 键按各自子线程身份派生，omit 不发送该字段。角色与目录指纹不因调用 ID 改变，父连接的增量基线不由子提交推进

#### Scenario: Send the report on the parent connection once
- **WHEN** 父已提交交接回执，子任务使用自己的连接完成，原父线程下一次可交付请求选择 WebSocket 增量，恢复时选择完整请求
- **THEN** 只有匹配位置的一份 function_call_output。按实际父连接前缀展开后与 HTTP 完整请求逻辑字节相同，保留 reasoning、encrypted content 与 phase。子连接不推进父增量基线，用户层结论只出现一次

#### Scenario: Check a full create before committing a report
- **WHEN** 当前连接可走增量，含报告的增量可编码，但完整 WebSocket create 超限，基础完整请求合法
- **THEN** 不承诺该增量，不推进连接前驱或历史，按原基础请求继续。后续满足容量要求时使用原冻结报告。交付后即使切回 HTTP 或恢复，也只能从父已确认历史展开
