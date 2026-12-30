## MODIFIED Requirements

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
