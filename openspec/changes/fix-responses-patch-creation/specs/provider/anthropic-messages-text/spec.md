## MODIFIED Requirements

### Requirement: Reduce Anthropic content blocks with an indexed state machine

系统 SHALL独立处理既有Messages事件并按block index与wire顺序归并content blocks。text/thinking/signature/redacted-thinking行为保持既有契约；`tool_use` block MUST包含非空id与已暴露名称，`input_json_delta.partial_json`只可追加到对应活动tool block。只有 block stop 后完整 JSON 通过匹配 facade 的严格执行或封闭纠错校验，且`message_stop`在全部blocks停止后到达，tool call才可进入completed prepared sample。

重复index、未开始block的delta/stop、delta类型不匹配、重复call ID、未知tool、损坏/超限JSON、Edit 未知字段或不属于执行与封闭纠错范围的操作、未完成block上的`message_stop` MUST终止为stream protocol error。参数delta与展示draft不得产生approval、executor I/O或durable ready fact。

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
- **WHEN** `tool_use` block收到多个partial JSON deltas并以非空旧串的合法 Edit 更新参数停止
- **THEN** 原生block无损保存call ID/name/input，prepared sample产生一个typed Patch ready call

#### Scenario: Complete a Read tool_use block
- **WHEN** `tool_use` block收到多个partial JSON deltas并以合法Read参数停止
- **THEN** 原生block无损保存call ID/name/input，prepared sample产生一个typed Read ready call

#### Scenario: Reject incomplete tool input
- **WHEN** tool block在JSON 不完整、结构非法或名称未暴露时停止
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

系统 SHALL 保持原生 message/item 边界与字段。用户输入独立 prepare、Sync、finalize 为 user_inputs。sample staging 仅保存完成模型输出、metadata、raw usage 与互斥的可执行调用组或整批未执行证据（无工具时两者均无），合法 Provider terminal 后形成 prepared sample；失败、取消、timeout、协议错误或 EOF 丢弃本 sample staging，但不得删除先前已提交的用户输入。

工具结果或整批未执行反馈 SHALL 编码为一个 user message 中按调用顺序配对的 `tool_result` blocks，未执行时每个 block 必须具有 `is_error=true` 且仅包含对应的冻结原因及安全指引；每个block必须匹配前一assistant message中尚未闭合的`tool_use.id`，并保存冻结模型preview与error状态。approval request/decision不得伪装成Anthropic message；只有最终工具结果或与原调用配对的整批未执行反馈进入 Provider history。tool-output entry只有在Session commit durable后才能进入Conversation history。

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

#### Scenario: Keep the original Edit identity
- **WHEN** 空旧串 Edit 得到独占创建结果，或其所属整批因另一成员存在可纠正问题而未执行
- **THEN** 保留原 Edit 的 tool_use 和 id，反馈匹配同一 tool_use_id，未执行时一项一条错误反馈，不产生假的 Write block

### Requirement: Completion and capabilities match implemented Anthropic behavior

Anthropic Provider MUST仅在合法`message_stop`后产生一次completed terminal；失败、取消、timeout、oversized frame、非法序列或EOF继续遵守唯一terminal和不自动重放契约。Provider只有在Read/Glob/Grep/Edit/Write request编译、tool reducer、native codec/restore、result codec和golden全部通过后才声明function tools可用；parallel tools、custom/freeform tools、prompt cache key、previous response、主动 summary 和 raw reasoning 的未实现能力 MUST 保持 unsupported。显式 thinking/effort 编译 SHALL 以 provider/reasoning-control 的完整实现及验收为前提，不用新增空 capability 位表示它。PromptCacheControl 只有在两种 TTL 的 request 编译、stream usage 归并、native persistence/restore 及 golden 全部验证后，且当前显式策略开启时才能声明；disabled 必须为 false，不推断任意 base_url 服务端支持。

Write SHALL 只有在 request、stream、native persistence/restore、result codec 与 golden 全部存在后可用；Edit 的创建语义须同样完成全链路才可声明。不得声明额外操作或未完成能力。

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

## ADDED Requirements

### Requirement: Messages distinguishes explicit Edit creation from replacement

Messages SHALL 将完整、单义的 `Edit` 输入按字段值解释。`file_path`、`old_string`、`new_string` 必需。旧串明确为 `""`、新串非空且 `replace_all` 缺失或为 false，才提出保留原生来源的只创建请求。新串按解码后的 UTF-8 文本精确写入，不补换行。非空旧串继续按原匹配规则更新，允许替换成空串。工具描述与 schema、声明指纹须与实际能力一致。

字段缺失、null、重复、类型错误、额外字段或编码有损 MUST 直接失败。空旧串伴随全局替换、无变化等仅在 tool/invocation-loop 约定条件下提供整批未执行反馈。不得在块未闭合、终态未确认或同组有硬错误时提交。

#### Scenario: Distinguish omitted and empty values
- **WHEN** 先收到含换行转义和多字节文本的新串，后收到明确空旧串，正常闭合且无全局替换
- **THEN** 新串成为精确创建内容。相同请求缺失旧串或旧串为 null 时直接失败，未执行且不进入纠错

#### Scenario: Reject conflicting intent without sending a partial result
- **WHEN** 其余输入均合法，空旧串配合 true 的 replace_all 或空新串
- **THEN** 全组得到按序错误反馈，未查询目标存在性，也未执行其他调用
