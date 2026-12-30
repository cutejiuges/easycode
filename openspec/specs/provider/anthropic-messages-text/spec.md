# provider/anthropic-messages-text Specification

## Purpose

定义 Anthropic Messages 在文本对话切片中的确定性请求、content-block 流式状态机和原生历史契约，使自定义 API 前缀能够完成多轮对话，同时无损保留 thinking signature 与 redacted thinking 等 Anthropic 原生数据。

## Requirements

### Requirement: Compile a deterministic text-only Messages request

本要求关于原生历史、工具、推理、缓存和模式的编译规则 SHALL 适用于会话操作。独立主动探测的固定输入与最小字段由 `provider/connectivity-probe` 单独约束，MUST NOT 用于会话、续写或摘要。

系统 SHALL向解析后的相对`messages` endpoint发送Anthropic Messages请求并保留`base_url`路径前缀。请求 SHALL使用既有鉴权/version/JSON/SSE headers；正文 MUST包含model、正整数`max_tokens`、可选临时项目指令、按原顺序排列的Anthropic native history、`stream=true`和当前操作冻结的已声明 Tool Catalog 编译出的稳定 tools 数组。所有真实用户输入 SHALL 已独立提交到 native history，编译仅按原生顺序回放，不额外追加当前正文、合成 user 或空消息。

存在项目指令时，其user context message SHALL位于已提交history和真实当前输入之前，并保持独立且不进入native history。当前冻结目录中已声明的 Read、Glob、Grep、Write、ReadArtifact、Skill、AskUserQuestion 与 structured `Edit`、`Bash`、`TodoWrite`、`Agent` facade SHALL 编译为稳定名称、description 和 strict JSON input schema。tools 顺序与 schema bytes MUST 来自本次不可变 catalog snapshot。请求不得声明 custom/freeform tool、后台进程或 write_stdin。普通请求 SHALL 按 provider/reasoning-control 编译显式冻结的 thinking（含合法 display）、output_config.effort 及输出上限；省略可选推理与输出设置时维持同一执行指令下的默认请求 bytes。启用缓存的请求副本 MUST 保留这些字段，不能因 cache marker 编译丢失。禁用缓存时 MUST 省略 cache_control；启用时 SHALL 按 provider/prompt-caching 在最终请求副本上添加合法、确定性断点及冻结 TTL，不修改原生历史。secret、项目指令正文、workspace绝对路径、candidate fingerprint、实际环境和动态调用/approval identity MUST NOT进入错误、日志或普通fixture。

Write 的稳定 schema/description SHALL 来自同一不可变 catalog；文件存在性、Read 证据、候选内容、目录清单、命令输入和批准状态不得注入稳定工具定义。

请求用途 MUST 在选择执行指令前确定，并贯穿预检、请求属性和最终编码。未知用途 MUST 在发送前拒绝。普通采样 SHALL 将冻结工作模式与执行角色选定的唯一指令原样编译为 Messages 顶层 `system` 文本。父线程普通模式 MUST 使用固定编程指令、完整内置目录及当前仍有效的获准动态后缀。Plan Mode 的普通采样 SHALL 使用原有规划指令和同一操作冻结的 Read、Glob、Grep、ReadArtifact、Skill、AskUserQuestion 和 TodoWrite 七项定义。只读子代理 SHALL 仅使用各自角色指令与受限目录。缓存关闭及两种 TTL 的请求副本 SHALL 保留相同的执行指令与定义顺序，不给 `system` 文本增设断点。执行指令独立于项目指令，只随本次请求发送。既有原生用户消息、助手消息及工具配对继续按原顺序回放。

手动压缩、自动压缩及分支的独立摘要 MUST 从选取请求来源时排除普通执行指令，拒绝以子代理身份或带动态后缀的目录生成摘要。摘要 SHALL 沿用专用摘要提示、完整内置工具定义和独立请求预算，保持 `tool_choice.type=none`，完全省略 `system`。连接探测亦 MUST 省略 `system`。服务端拒绝顶层指令时 MUST NOT 去掉该字段重发。

#### Scenario: Compile the first Anthropic turn
- **WHEN** 普通模式下的空会话收到用户文本且 catalog 包含当前十一个内置 Anthropic facades 且无动态后缀
- **THEN** 请求的顶层 `system` 为固定编程指令。`messages` 包含用户文本，`tools` 包含稳定排序的 Read、Glob、Grep、Write、ReadArtifact、Edit、Bash、Skill、AskUserQuestion、TodoWrite 和 Agent 定义，model、max_tokens 和 stream 字段确定

#### Scenario: Compile the first Anthropic turn without project instructions
- **WHEN** 无项目指令快照但启用相同catalog
- **THEN** `system` 仍包含本次执行指令，messages 不生成空 context message，tools 保持存在且顺序稳定

#### Scenario: Preserve an Anthropic API path prefix
- **WHEN** `base_url`包含路径前缀
- **THEN** 系统在该前缀后追加`messages`而不回退host根路径

#### Scenario: Send Anthropic authentication and version headers
- **WHEN** 系统建立Messages SSE请求
- **THEN** 使用配置secret和`anthropic-version: 2023-06-01`，且secret不进入错误或snapshot

#### Scenario: Compile a later Anthropic turn from native history
- **WHEN** 已完成文本或工具回合后使用相同外部snapshots提交下一输入
- **THEN** messages 按项目指令、包含当前已提交用户输入的原生 messages 顺序排列，且不从共享事件重建

#### Scenario: Produce stable request bytes
- **WHEN** model、catalog、执行指令、项目指令、native history、当前输入、冻结推理/输出设置与缓存策略相同
- **THEN** canonical request bytes和fingerprint完全相同，cwd、Session identity、invocation ID和approval状态不参与

#### Scenario: Compile a continuation after tool results
- **WHEN** 原生 history 已提交 assistant tool_use 及匹配的 user tool_result 且没有新增 user_inputs
- **THEN** 下一请求按原顺序回放call/output并直接继续sampling，不再追加新的user message

#### Scenario: Keep Write catalog bytes stable
- **WHEN** 相同 catalog 下改变 workspace 内容、Read observation 或 Write grant
- **THEN** tools canonical bytes 与 tool catalog fingerprint 保持一致

每条追加输入 SHALL 保持独立用户消息，InputID/turn identity 不得进入 wire 或内容 fingerprint。 tool_result user message 与后续用户文本 message 保持独立，不改写已提交 outputs 或自动合并消息。

#### Scenario: Compile ordered steering inputs
- **WHEN** 整组工具 outputs 后提交两条自动输入再请求下一 sample
- **THEN** 两条用户消息按 admission 顺序各出现一次，calls/outputs 配对和 opaque reasoning 保持原样；恢复与不中断请求 canonical bytes/fingerprint 相同

#### Scenario: Keep markers outside native persistence
- **WHEN** 使用同一原生历史启用 ephemeral_1h 并重复编译
- **THEN** 请求断点及 TTL 字节确定，原生 commit bytes 不变，thinking/opaque 内容和工具配对保持

#### Scenario: Preserve adaptive controls with cache markers
- **WHEN** 显式 adaptive/high 与任一已支持 TTL 一同启用
- **THEN** 普通 Messages 同时包含合法推理字段和确定性 marker；工具配对、原生 signature/redacted 内容不变

TodoWrite SHALL 使用 tool/task-progress 定义的唯一 structured 输入 schema。当前清单、任务来源、完成数、说明、折叠状态与查询 identity MUST NOT 写入稳定工具 schema/description 或 provider profile；改变任务只影响已提交原生历史及获批的 checkpoint 动态摘要包装。

#### Scenario: Keep the catalog stable across task updates
- **WHEN** 两次请求之间只成功更新、回退或清除任务，或改变任务面板折叠状态
- **THEN** tools canonical bytes 与稳定 catalog fingerprint 不变；请求历史只按真实已提交调用/结果或 checkpoint 变化

#### Scenario: Compile a Plan Mode request under each cache policy
- **WHEN** 同一 Plan Mode 普通采样分别按关闭缓存、5m 或 1h 的策略编译
- **THEN** 三份请求各自得到确定的 canonical bytes，顶层 `system` 与七项工具定义一致，缓存断点和 TTL 按既有规则应用
- **THEN** `messages` 保持包括原生命令调用及结果在内的已提交顺序，规划指令没有进入项目指令消息或原生提交

#### Scenario: Separate summary generation and the next ordinary sample
- **WHEN** Plan Mode 在同一会话触发摘要生成，之后继续普通采样
- **THEN** 摘要请求使用既有完整目录与摘要提示，完全省略 `system` 并禁止工具选择，摘要生成与 checkpoint 采用既有格式
- **THEN** 后续普通请求仍使用对应操作冻结的规划指令与七项工具定义

#### Scenario: Preserve the default request encoding
- **WHEN** 固定同一原生历史、模型、缓存策略和其他实际输入，编译普通模式请求
- **THEN** 顶层 `system` 恰有一份固定编程指令，保留完整目录，与相同请求的当前固定 canonical bytes 一致

#### Scenario: Keep diagnostic Messages independent of conversation policies

- **WHEN** 在启用显式缓存断点和 thinking 的合法配置下先探测再开始对话
- **THEN** 探测省略 `system`，使用固定用户输入，`max_tokens` 默认取探测上限，存在更低的显式普通限额时从低，沿用 Messages 版本及鉴权。正式请求仍应用完整目录、thinking 和缓存策略，与不经探测时的请求字节一致且不含探测输入

#### Scenario: Continue a default turn under each cache policy
- **WHEN** 默认主代理在工具回执后继续采样，缓存关闭或使用 5m、1h 策略
- **THEN** `system` 始终为同一编程指令文本，属性证据包含该原文。工具与消息断点遵守原有策略，不增加指令断点。项目指令、Skill 和原生历史中均无额外注入

#### Scenario: Separate default instructions from a summary
- **WHEN** 默认会话手动压缩、自动压缩或生成分支摘要
- **THEN** 摘要预检、附加关注点后的复检、属性证据及发送正文均无 `system` 键，保留专用提示、工具禁用和摘要上限。下一次默认普通请求重新携带固定编程指令

#### Scenario: Preflight and resume a target Messages conversation
- **WHEN** 源会话生成独立摘要并由用户审阅，以 Messages 作为目标协议预检导入并继续对话
- **THEN** 目标预检使用默认编程指令和目标自身普通请求策略，包含最短首输入的完整候选可编码且符合预算才允许继续交接。首次真实输入独立预检，不复用源会话权限或工具结果

### Requirement: Reduce Anthropic content blocks with an indexed state machine

系统 SHALL独立处理既有Messages事件并按block index与wire顺序归并content blocks。text/thinking/signature/redacted-thinking行为保持既有契约；`tool_use` block MUST包含非空id与已暴露名称，`input_json_delta.partial_json`只可追加到对应活动tool block。只有block stop后完整JSON通过匹配facade的strict decoder，且`message_stop`在全部blocks停止后到达，tool call才可进入completed prepared sample。

重复index、未开始block的delta/stop、delta类型不匹配、重复call ID、未知tool、损坏/超限JSON、Edit未知字段或不支持操作、未完成block上的`message_stop` MUST终止为stream protocol error。参数delta与展示draft不得产生approval、executor I/O或durable ready fact。

Write SHALL 严格归并完整 structured 参数，未知/重复字段、null、非法编码、尾随内容和超限输入按协议错误拒绝；不得根据 delta 预读文件或产生审批。

#### Scenario: Stream ordered assistant text
- **WHEN** text block依次收到text deltas并停止
- **THEN** 系统按顺序投影文本且原生block只保存最终文本一次

#### Scenario: Preserve thinking and its signature
- **WHEN** thinking/signature或redacted block合法完成
- **THEN** thinking 与 signature 按既有规则保存在 native history；只有 thinking 白名单文字可作为独立推理展示，signature 不可见，两者均不混入普通 assistant 文本

#### Scenario: Preserve redacted thinking
- **WHEN** redacted thinking block合法完成
- **THEN** opaque data不被解释或改写并保留在Anthropic原生item中

#### Scenario: Reject a mismatched delta
- **WHEN** text block收到thinking delta或tool block收到不匹配的delta类型
- **THEN** Provider产生stream protocol failure且不提交sample staging

#### Scenario: Ignore an unknown well-formed event
- **WHEN** 服务端发送当前切片未知但格式正确的event type
- **THEN** Provider不panic、不伪造call或输出并继续等待受支持事件或终态

#### Scenario: Complete a structured Edit tool_use block
- **WHEN** `tool_use` block收到多个partial JSON deltas并以合法Edit参数停止
- **THEN** 原生block无损保存call ID/name/input，prepared sample产生一个typed Patch ready call

#### Scenario: Complete a Read tool_use block
- **WHEN** `tool_use` block收到多个partial JSON deltas并以合法Read参数停止
- **THEN** 原生block无损保存call ID/name/input，prepared sample产生一个typed Read ready call

#### Scenario: Reject incomplete tool input
- **WHEN** tool block在JSON不完整、schema非法或名称未暴露时停止
- **THEN** Provider产生stream protocol failure且不提交sample或ready call

#### Scenario: Complete a structured Write
- **WHEN** Write 参数跨随机 chunk、半包与 UTF-8 边界到达，并以合法原生 terminal 完成
- **THEN** 保留原始调用身份/参数，产生一个匹配 fs.write 的 ready call

#### Scenario: Interrupt partial Write input
- **WHEN** content 未完成时 stream 被取消或断开
- **THEN** staging 丢弃，没有 ready、approval、文件读取或写入

Anthropic 推理展示 SHALL 遵守 provider/reasoning-display 的 start/delta/stop 口径：start 的 thinking/signature 初值仍忽略，delta 累计，stop 产生有界完成展示与原生 item。不得为完成快照读取 start 初值或创建新的服务端 completion-only 分支；redacted 仅有无正文状态，完整历史恢复直接使用已保存 native 值。

#### Scenario: Ignore repeated start thinking content
- **WHEN** thinking start 含初值，后续 thinking_delta 重复该文字
- **THEN** 原生与展示只累计 delta 一次；没有 delta 时不得从 start 补出可阅读正文

### Requirement: Native Messages history commits transactionally

系统 SHALL 保持原生 message/item 边界与字段。用户输入独立 prepare、Sync、finalize 为 user_inputs。sample staging 仅保存完成模型输出、metadata、raw usage 和 ready calls，合法 Provider terminal 后形成 prepared sample；失败、取消、timeout、协议错误或 EOF 丢弃本 sample staging，但不得删除先前已提交的用户输入。

Read、Glob、Grep、Patch与Write results SHALL由Anthropic result codec编码为一个user message中的有序`tool_result` blocks；每个block必须匹配前一assistant message中尚未闭合的`tool_use.id`，并保存冻结模型preview与error状态。approval request/decision不得伪装成Anthropic message；只有最终tool result进入Provider history。tool-output entry只有在Session commit durable后才能进入Conversation history。

Write 的完整调用参数与冻结结果 SHALL 无损保存和恢复；Read observation/approval 展示不是 native item，不得影响已提交 native history。

#### Scenario: Commit a successful Anthropic turn
- **WHEN** assistant message包含文本以及合法Read和Edit `tool_use`
- **THEN** 完整 assistant blocks、metadata 和 usage 进入 sample native commit；用户输入已在独立 user_inputs commit 中保存

#### Scenario: Compile a later turn from native history
- **WHEN** 已提交文本或tool call/result原生entries后开始下一sample
- **THEN** Provider直接按原生顺序编译history并保留thinking及call/output pairing

#### Scenario: Discard a partial failed turn
- **WHEN** 已产生文本或tool delta后sample失败
- **THEN** 本 sample 的 assistant blocks 和 calls 不进入已提交 history，已保存用户输入保持不变

#### Scenario: Preserve final message metadata without inventing usage
- **WHEN** message start/delta提供部分stop metadata或usage
- **THEN** Provider保存最终原始值并将缺失字段保持unknown而不是伪装为零

#### Scenario: Commit matching heterogeneous tool results
- **WHEN** Read与Patch results已durable
- **THEN** result codec按call index生成匹配call IDs的`tool_result` blocks并在durable finalizer后进入history

#### Scenario: Commit matching tool results
- **WHEN** Read、Glob、Grep或Patch results已durable
- **THEN** result codec生成匹配call IDs的有序`tool_result` blocks并在durable finalizer后进入history

#### Scenario: Commit a continuation without a synthetic user message
- **WHEN** tool-output entry已提交且下一Anthropic sample完成最终assistant message
- **THEN** sample entry只提交assistant message、metadata和usage，不复制tool results或构造空user message

#### Scenario: Reject mismatched tool results
- **WHEN** result缺少call ID、重复ID、capability错误或与未闭合calls数量/顺序不匹配
- **THEN** tool-output entry构造或恢复失败且不修改history

#### Scenario: Restore Write native history without reexecution
- **WHEN** 恢复含 Write 调用及冻结 tool_result 的原生历史
- **THEN** 下一请求 canonical bytes、native item 顺序与 fingerprint 和不中断路径一致
- **THEN** opaque reasoning/signature/phase 保持既有无损契约，workspace I/O 次数为零

### Requirement: Completion and capabilities match implemented Anthropic behavior

Anthropic Provider MUST仅在合法`message_stop`后产生一次completed terminal；失败、取消、timeout、oversized frame、非法序列或EOF继续遵守唯一terminal和不自动重放契约。Provider只有在Read/Glob/Grep/Edit/Write request编译、tool reducer、native codec/restore、result codec和golden全部通过后才声明function tools可用；parallel tools、custom/freeform tools、prompt cache key、previous response、主动 summary 和 raw reasoning 的未实现能力 MUST 保持 unsupported。显式 thinking/effort 编译 SHALL 以 provider/reasoning-control 的完整实现及验收为前提，不用新增空 capability 位表示它。PromptCacheControl 只有在两种 TTL 的 request 编译、stream usage 归并、native persistence/restore 及 golden 全部验证后，且当前显式策略开启时才能声明；disabled 必须为 false，不推断任意 base_url 服务端支持。

Write SHALL 只有在 request、stream、native persistence/restore、result codec 与 golden 全部存在后可用；不得借本变更声明额外 apply_patch 操作、命令或未完成能力。

#### Scenario: Complete only on message_stop
- **WHEN** 全部blocks停止且收到合法`message_stop`
- **THEN** Provider产生一次携带native commit、usage和ready calls的completed terminal并关闭channel

#### Scenario: Reject EOF before message_stop
- **WHEN** SSE在`message_stop`前结束
- **THEN** Provider失败且不提交staging或自动重放

#### Scenario: Cancel or time out an Anthropic stream
- **WHEN** sample context取消或流超过idle timeout
- **THEN** Provider关闭资源、等待清理并产生一次可识别失败或取消terminal

#### Scenario: Inspect Anthropic capabilities
- **WHEN** Runtime查询capabilities
- **THEN** streaming、thinking-signature和包含Edit的function tools准确为可用
- **THEN** parallel/custom tools、key/previous-response 能力未被声明；PromptCacheControl 与已完成实现和当前显式策略一致

#### Scenario: Keep a disabled cache capability false
- **WHEN** Anthropic 缓存策略为 disabled
- **THEN** PromptCacheControl 为 false，请求无 cache_control，已实现工具能力保持原样

ThinkingSignature SHALL 只表示已实现的原生 thinking/signature 保存；ReasoningSummary 表示主动编译 summary 请求，RawReasoning 表示 raw reasoning 能力，两者在本切片保持 false。被动白名单展示由已实现事件与投影契约表达，不从显示正文推断服务端能力，也不新增空能力位。

#### Scenario: Display returned thinking without enabling request reasoning
- **WHEN** 合法响应已经返回 thinking，用户阅读其白名单文字
- **THEN** 原请求 thinking 配置、max_tokens、缓存策略和能力声明不因阅读改变，signature/redacted 不可见

### Requirement: Anthropic usage reduces to a validated sample fact

Anthropic reducer SHALL 分别消费 `message_start.message.usage` 与 `message_delta.usage`，并在合法 `message_stop` 前形成最终 raw usage。start 中明确提供的零 SHALL 保存为已知零；delta 中 input、cache creation 和 cache read 的零 MUST NOT 覆盖 start 中已观察到的正值，也不得在没有 start 值时把占位零解释为已知零；delta 中明确提供的 output 零 SHALL 保存为已知零。后续正值 SHALL 按字段更新最终值，缺失字段保持 unknown。

message_delta usage 的可选 output_tokens_details.thinking_tokens SHALL 单独保留观测值；显式零是 known，缺失不覆盖已观测值，从未观测则 unknown。thinking 计数不得套用 input/cache 占位零规则；实际显示正文、display omitted 或 disabled 配置均不能替代计量。

所有已提供 token 值 MUST 为非负整数。负值、超出公共计数范围的值或无法按统一规则归一化的 usage MUST 使当前 stream 以协议错误失败，不提交 native history、`sample_usage` 或成功终态。最终 output 与 thinking 同时已知时 MUST 校验 thinking 不大于 output；output 缺失时保留独立 thinking 观测且不推导总量。合法 `message_stop` 产生的 prepared sample SHALL 同时携带包含必需 thinking_tokens 状态字段的当前 native commit 和对应 normalized usage，遵守 provider/usage-accounting。未知或损坏的当前持久化形状不得用旧 reader 兜底。

#### Scenario: Preserve start usage across zero delta

- **WHEN** `message_start` 报告 input `12`、cache creation `3`、cache read `7`，随后 `message_delta` 对这些字段报告零并报告 output `9`
- **THEN** 最终 raw usage 保持 `12`、`3`、`7`、`9`
- **THEN** normalized usage 以相同数值产生对应公共指标

#### Scenario: Keep absent Anthropic usage unknown

- **WHEN** 合法 Anthropic sample 没有提供某个可表达 usage 字段
- **THEN** raw usage 与 normalized usage 中对应字段均保持 unknown，而不是已知零

#### Scenario: Preserve an explicit output zero

- **WHEN** `message_delta.usage.output_tokens` 明确为零
- **THEN** output usage 为 `known: 0`

#### Scenario: Reject negative Anthropic usage

- **WHEN** start 或 delta usage 包含负 token 值
- **THEN** Provider 产生 stream protocol failure 并丢弃当前 sample staging

#### Scenario: Preserve the final thinking breakdown
- **WHEN** 起始四项 usage 与最终 message_delta 的 output 40/thinking_tokens 30 合法
- **THEN** 两个输出指标分别为 known:40/known:30，raw/native 与 normalized 进入同一 durable sample

#### Scenario: Distinguish omitted text from zero usage
- **WHEN** thinking 文本为空但显式 thinking_tokens 为 30，或没有报告该计数字段
- **THEN** reasoning_output 分别为 known:30 或 unknown，不由 signature/正文/请求策略推断计量

#### Scenario: Reject a thinking count above the final output
- **WHEN** 最终 output 为 20、thinking_tokens 为 30
- **THEN** 合法 message_stop 也不能形成成功 sample，丢弃本次 staging 并保留先前已提交事实

#### Scenario: Update thinking observations across distinct delta events
- **WHEN** 不同合法 message_delta 依次报告 thinking_tokens 30、0，再省略该字段，或先报告 0 再报告 30
- **THEN** 最终观测分别为 known:0 和 known:30，缺失不擦除已知值，明确零不套用 input/cache 占位规则

### Requirement: Anthropic Bash calls preserve native tool semantics

Anthropic reducer SHALL按既有indexed content-block状态机归并`Bash`的`tool_use`与`input_json_delta`，仅在block完整、call ID唯一且完整输入通过当前catalog绑定的Exec strict decoder后产生typed ready call。partial、重复index/call ID、未知field、超限command或facade不匹配 MUST使sample失败且不得产生approval或进程I/O。

完成Bash原生block及其与text/thinking/signature/redacted-thinking的顺序 MUST无损保存在Anthropic native history。每个durable Exec result SHALL编码为匹配原tool-use ID的user `tool_result`，内容使用冻结模型preview并准确表达成功、非零退出、拒绝、取消、交接、timeout或`outcome_uncertain`；approval与progress不得成为native block。

已交接的命令 SHALL 在原位置仅提交一个 `tool_result`，与原 `tool_use` ID 配对，省略 `is_error`，保留 text、thinking、signature 和 redacted thinking 的原生顺序。预检、在线提交及恢复必须采用相同冻结回执。实际结算不得再提交原生输出或改写先前历史，命令定义和稳定前缀不变。

#### Scenario: Complete a streamed Bash call
- **WHEN** Bash参数跨多个input JSON delta到达并以合法command完成
- **THEN** reducer保留原生tool_use并产生一个匹配`process.exec`的typed ready call

#### Scenario: Restore a Bash call and result
- **WHEN** Session恢复包含Bash tool_use与匹配tool_result的native envelope
- **THEN** 下一Messages请求逐字节等价回放原生顺序且不重新执行命令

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

### Requirement: Anthropic user questions preserve native tool semantics

Anthropic SHALL 从当前 catalog 稳定编译 `AskUserQuestion` structured tool，按 indexed block 状态归并 input_json_delta，仅在 block stop、完整参数 strict decode 和 message_stop 全部合法后产生 `user.question` ready call。参数半包、非法 Unicode、重复键/题目 ID、未知字段或模型提供 answers MUST 使 sample 失败，零问卷和执行；schema 不接受预填宿主答案或权限字段。

原始 tool_use 与完整冻结回答 SHALL 以匹配 tool_use.id 的 tool_result 保持原 block/call 顺序；保留 thinking/signature、redacted thinking 和其他原生语义。回答不成为新用户输入身份，问卷状态不进入 Messages history。

#### Scenario: Complete a fragmented question block
- **WHEN** 中文问题参数跨随机 chunk、半包和 UTF-8 边界完成
- **THEN** message_stop 后恰好一个 typed ready call，输入完整前没有问卷事件

#### Scenario: Pair a declined question
- **WHEN** 用户显式跳过整组问题或无交互宿主返回不可用结果
- **THEN** 以准确语义生成同 call ID 的 tool_result，后续模型仍可在既有循环限额内完成回复

### Requirement: TodoWrite preserves strict native task tool semantics

Anthropic SHALL 按既有 indexed content-block 状态机归并 `TodoWrite` tool_use 和 input_json_delta，仅在完整参数通过匹配 facade 的 strict decoder、全部 blocks 结束且合法 message_stop 后产生 task.progress ready call。分片参数、正文展示和完成前 sample staging 不得更新清单、触发 approval/Tool Hook 或产生外部 I/O。未知/重复字段、null、跨 facade 字段、非法状态、超限输入、重复 call ID 或截断输入必须沿既有协议错误路径丢弃本 sample staging。

合法 TodoWrite 调用 SHALL 与 text/thinking/signature/redacted-thinking 保持原生顺序，durable 任务结果编码为匹配原 tool_use ID 的 user tool_result；成功正文仅使用冻结英文计数确认，错误准确保留预算、取消或其他真实终态，不将完整任务 metadata 或活动状态重复添加到 output 正文。ready/result/native evidence SHALL 交叉验证原始 TodoWrite 参数与共享语义来源；只有 request、stream、result codec、native persistence/restore 和 golden 完整通过后才能暴露该 facade，不增加空 capability 占位。

#### Scenario: Complete a fragmented TodoWrite call
- **WHEN** 合法 TodoWrite 参数跨随机 chunk、JSON token 和 UTF-8 边界到达并在完整 message_stop 后完成
- **THEN** 原生 tool_use 字段语义和合法任务文字完整保留，产生一个 task.progress ready call，原生 reasoning/signature/redacted 顺序不变

#### Scenario: Reject an unfinished task call
- **WHEN** TodoWrite 输入尚未完整时取消、断线或遇到非法字段
- **THEN** staging 丢弃，无 ready、任务状态变化、approval、Tool Hook 或成功 native commit

#### Scenario: Restore a task tool call and result
- **WHEN** 当前 Session 含已验证 TodoWrite 与冻结成功或失败 tool_result
- **THEN** 不重新执行工具，下一 Messages 请求 canonical bytes、原生顺序及 fingerprint 等于不中断路径；成功结果才提供当前任务状态

#### Scenario: Keep task metadata out of the model confirmation
- **WHEN** 成功 TodoWrite 含完整 20 项任务和较长 activeForm
- **THEN** tool_result 只包含最多 1 KiB 的固定英文计数确认，完整语义任务从 typed ledger 保留，不重复回显在结果正文

### Requirement: Messages preserves the declared MCP tool and its original block pairing

Messages SHALL 在内置定义之后只编译本次已选工具的结构化 `name`、`description` 和 `input_schema`。完成工具块及整个 sample 前不接受调用。按同一冻结目录与 block 位置合并输入，保留原 `tool_use.id`、名称、参数、thinking、signature、redacted thinking 和原生顺序。对应 `tool_result.tool_use_id` 与原 ID 一致，使用冻结预览并按原错误语义标记 `is_error`。未经声明的入口不得进入执行历史。

#### Scenario: Pair interleaved content with a denied call
- **WHEN** 含推理、文字、分片 MCP 输入和内置工具的合法响应完成，用户拒绝 MCP
- **THEN** 两项结果按原调用顺序回放，拒绝仅对相应 ID 标记错误，推理与文字块不发生移动或重写

#### Scenario: Decode a previously advertised selection after a change
- **WHEN** 请求只选 search，服务变化通知先于该次 tool_use 完成，回复引用 search 或未选 lookup
- **THEN** 前者按原块及定义完成核验，失效后无 RPC，按原 ID 配对失败结果。后者仍属未声明，不能从新目录补入。工具进度与令牌均不进入原生块

### Requirement: Messages delegation preserves native ordering and child boundaries

Messages SHALL 将 Agent 编译为带完整严格对象参数的 structured tool。完成的 tool_use 按原 ID 产生一个位置及一个 tool_result。用户交接时该位置只编码冻结交接回执，不标注工具错误。已确认交付的 subagent_result_context SHALL 在自己的原生位置使用独立 user 消息的 text 块，保持原工具配对及实际文本顺序，不增设 system 内容或缓存断点。子请求须以固定角色 system 和独立项目指令、字面任务及四个真实读取定义开始，只续写子原生内容。不得透传父历史或改变原生 thinking、signature、redacted thinking 的内容与顺序。

#### Scenario: Assemble a fragmented call
- **WHEN** 含签名的助手消息把 Agent 参数拆在多个事件中，前后还有读取工具
- **THEN** 完整消息和整批参数合法前无启动。按原 ID 和位置返回匹配的成功正文或错误 tool_result，父续写不包含子内部工具消息

#### Scenario: Compile a private prefix
- **WHEN** 子请求分别启用关闭、5m 或 1h 缓存策略
- **THEN** 固定 system 与四项工具在各副本一致，marker 只按真实目录和既有策略放置。项目指令只出现在独立上下文中。父普通、Plan、探测与摘要各自规则保持

#### Scenario: Apply the same child settings to preview and send
- **WHEN** 父启用显式 thinking，子最大输出受限
- **THEN** 子预检与实际 Messages 的有效输出、thinking、角色和四工具完全相同。设置不合法则不发请求，禁止通过删除 thinking 或切换模型放行

#### Scenario: Deliver a later report without another tool result
- **WHEN** 父响应含 thinking、signature、redacted thinking 及 Agent 的 tool_use，用户转后台后子任务超时
- **THEN** 仅一个匹配 tool_use_id 的 tool_result 携带交接回执。超时在后续低权限文本中表达。缓存关闭及两种 TTL 下原生顺序一致，子状态不改变工具定义或稳定前缀

#### Scenario: Keep a report distinct from adjacent user content
- **WHEN** 交接后的同轮普通采样前，父已有包含交接回执的工具结果、异步反馈或真实追加输入，结论也已能交付
- **THEN** 原工具结果仍与其工具调用匹配。报告使用后置独立 user 文本消息，保留原简述、引用和完整规范正文。不合并进真实用户输入、不改变既有断点策略或让报告取得额外权限
