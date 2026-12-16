## MODIFIED Requirements

### Requirement: Each Provider owns its native commit codec

每个受支持Provider SHALL将已校验的native history增量编码为受控opaque envelope，至少标识Provider family、wire、payload，不包含 payload_version 或同义格式标记。只有对应Provider的唯一当前codec可以解释其payload；Session、Runtime、Tool executor、TUI和其他共享消费者 MUST NOT依赖具体Provider wire类型。

每个 Provider SHALL 只维护一种当前 sealed native history entry 与一套 encoder/decoder。强类型 kind 为 user_inputs、sample、tool_outputs、hook_feedback、session_start_context、async_hook_context。user_inputs 保存有序原生用户消息及输入身份关联，不携带 usage；sample 只保存按 wire 顺序排列的完整模型输出及 raw usage，不含 input 字段；tool_outputs 保存按原 call index 排列的原生结果且不携带 usage。Anthropic Patch 使用 tool_result，OpenAI Patch 使用匹配 custom call 的 custom_tool_call_output，不得转成 function call。初始与中途输入都必须在 sample 前提交，真实用户输入保持独立的 user_inputs 原生条目。

Anthropic entry SHALL保留原生message/content block与metadata；OpenAI entry SHALL保留原生input/output items，包括custom tool call/output。两家可以共享提交生命周期接口，但 MUST NOT共享或互转wire DTO。业务类型、构造器与decoder名称 MUST NOT使用版本后缀；MUST NOT 添加 payload canary、固定版本门禁或历史 reader。codec MUST对payload大小、commit shape、call/output wire kind与pairing、capability结果数量和原生item顺序执行显式验证。

#### Scenario: Round-trip a heterogeneous output entry
- **WHEN** 一个sample按顺序包含Glob、Patch、Read calls，且Runtime提供匹配的冻结results
- **THEN** 对应Provider当前codec往返后保留相同call IDs、wire kinds、结果顺序、preview bytes和原生output shape

#### Scenario: Encode an OpenAI sample commit
- **WHEN** OpenAI Responses完成一个包含消息、reasoning、function call与custom apply_patch call的sample
- **THEN** OpenAI当前codec按原生item顺序编码并可逐字段恢复该sample

#### Scenario: Encode an Anthropic sample commit
- **WHEN** Anthropic Messages完成一个包含text、thinking与Edit tool_use的message
- **THEN** Anthropic当前codec按原生content block顺序编码并可逐字段恢复该sample

#### Scenario: Keep shared layers opaque
- **WHEN** Session、Runtime或Tool层接收一个已校验native envelope
- **THEN** 共享层只保存和传递envelope，不解析、转换或重建Provider payload

#### Scenario: Reserve an input-only native commit
- **WHEN** 当前 Provider history 需要保存首轮或中途真实用户输入
- **THEN** 当前模型使用 user_inputs entry；sample 不复制或伪造输入

#### Scenario: Encode tool outputs in the current history schema
- **WHEN** Runtime提交按call index冻结的function、custom与Anthropic tool results
- **THEN** 当前codec以`tool_outputs` entry编码结果，不引入另一个payload schema

#### Scenario: Keep one current payload codec
- **WHEN** 当前 codec 编解码 user_inputs、sample、tool_outputs、hook_feedback、session_start_context 和 async_hook_context 六种 entry kind
- **THEN** 这些种类共享一套无格式版本字段的当前 codec，生产代码不存在历史reader或版本分派

#### Scenario: Preserve Provider separation
- **WHEN** Anthropic Edit与OpenAI apply_patch表达语义相同的patch
- **THEN** 两家分别使用自身native DTO与codec，不互转opaque payload

#### Scenario: Reject an unexpected payload version field
- **WHEN** native envelope 或封闭 payload 包含非法附加 payload_version 字段
- **THEN** restore在返回部分Conversation或发起网络请求前失败，且不尝试旧decoder

#### Scenario: Keep one codec for both entry kinds
- **WHEN** Conversation先提交含calls的sample再提交tool outputs
- **THEN** Provider使用同一当前encoder/decoder和不同entry kind表达两次提交，不新增payload revision或业务DTO

native/checkpoint envelope 和封闭 payload MUST 不携带格式版本字段；未知字段、缺失必需字段和旧 sample input 字段失败关闭。恢复 SHALL 按增量种类接收已经验证的真实作用域、期望提交角色与关联证据。真实用户输入使用 turn identity 和有序 InputIDs，SessionStart 使用闭合事件的来源证据。async_hook_context 使用交付批次的目标、经 Session 验证的同一激活实例已结束的异步运行证据及有序来源关联。对应证据必须与 opaque entry 的 kind、身份及顺序交叉校验；任一错配必须事务性拒绝全部恢复，不允许共享层解析 wire。

#### Scenario: Reject mismatched input associations
- **WHEN** 外部输入事实与 native entry 的 ID、顺序或角色不一致
- **THEN** 恢复整体失败且没有部分 Conversation、repair 或网络副作用

user_inputs、sample、tool_outputs、hook_feedback、session_start_context 和 async_hook_context 使用同一当前原生增量 codec。压缩 SHALL 使用独立 Provider-owned checkpoint envelope，由 compaction_completed 保存，不作为普通 sample 或 provider_native_commit。checkpoint 以及失败计量 provenance 同样采用唯一当前无格式版本字段的封闭 typed codec 和严格校验；共享层只验证 metadata，不解析 Provider wire。

#### Scenario: Keep checkpoint separate from ordinary commits
- **WHEN** 一个 thread 完成手动压缩
- **THEN** checkpoint 不占用普通 native commit ordinal，不伪造 user_inputs/sample/tool_outputs 或 InputID

hook_feedback SHALL 只保存已授权 Stop 反馈的独立 native user-level 文本及强类型来源，禁止 sample usage、真实用户 InputID、tool call/output 或 system/developer 权限。当前 restore role 另含 hook_feedback，并与此前唯一 continued 冻结决定的来源/最终字节交叉验证；不得依赖正文标签猜测角色。

#### Scenario: Encode a separate hook feedback entry
- **WHEN** 一个合法 Stop 阻断产生已授权冻结模型文本
- **THEN** 两家各自编码 hook_feedback，保持单一当前 codec，无假调用/InputID/usage 或共享 wire DTO

session_start_context SHALL 编码按事件声明授权的有界规范正文、封闭来源和可校验关联。Anthropic Messages 使用角色为 user 的原生文本消息，OpenAI Responses 使用角色为 user 的原生 input_text item。两家都 SHALL 保留实际送给模型的规范数据包装、正文及顺序。关联所需的私有 metadata 随 native payload 持久化。该 kind MUST NOT 携带 InputID、助手 sample、usage、Stop 反馈、工具调用或输出，也不得成为 system/developer 指令、项目指令或工具授权。

session_start_context 的作用域 SHALL 封闭区分初始输入关联与已安装 checkpoint 关联。startup/resume 绑定当次真实 TurnID，紧邻其 initial user_inputs 之前。compact 绑定成功 CompactionID、scope、checkpoint sequence 和已验证的 checkpoint 来源，手动压缩没有 TurnID，自动压缩只使用 scope 中的真实所属 turn 和目标 sample。上下文的 native envelope 由已应用的 session_start_hook_closed 保存，该 closure 的 seq 是该增量的真实持久化位置。初始真实输入仍由独立 native user_inputs 保存。压缩摘要的 checkpoint envelope 与 usage 事实保持独立。

#### Scenario: Encode authorized initial context for both Providers
- **WHEN** 同一 turn 的首个真实输入与通过信任和披露校验的 startup 或 resume 上下文准备提交
- **THEN** 各 Provider 用自己的当前 codec 编码上下文和真实输入两个原生条目，原生请求保留上下文在真实输入之前的顺序。真实 InputID 只关联原输入

#### Scenario: Encode checkpoint context without inventing a turn
- **WHEN** 手动压缩安装合法新窗口且已应用 compact 上下文
- **THEN** 两家各自编码独立 native 增量，使用实际 CompactionID 和 checkpoint 关联。新窗口按原生摘要、上下文、之后增量的顺序编译

### Requirement: Restore validates all native commits transactionally

恢复会话前，对应Provider SHALL只接收 Session 语义回放计划中已通过 lifecycle 校验的原生增量和压缩 checkpoint，并按seq校验其family、wire、commit shape、结构、角色/边界和原生不变量。只有所有待恢复提交均有效时才能创建可用Conversation；任一损坏、不匹配或不受支持的提交 MUST使恢复整体失败，不得加载前缀后继续网络请求。

同一 thread 中的 user-input、sample、tool-output、hook-feedback、session-start-context 和 async-hook-context entries SHALL按持久化顺序恢复。Provider MUST验证每组原生outputs与前一未闭合tool calls的wire kind、call ID、capability、数量和顺序匹配，并验证首个 sample 前存在 initial user_inputs、工具 continuation sample 位于已闭合 tool outputs、可选的异步上下文及适用 steering user_inputs 之后，Stop continuation sample 则位于合法无 calls sample 及已闭合 continued/hook_feedback 之后，异步额外采样只承接无 calls sample 与同批已验证的异步上下文；全部 sample 不含 input 字段；孤立output、function/custom错配、重复output、跨Provider output、遗漏call或非法sample边界 MUST使恢复整体失败。Provider不得从`SemanticHistoryView`、RuntimeEvent、TUI transcript、approval fact或错误摘要补全缺失原生数据，也不得仅根据原生call/output推断共享工具副作用；执行、批准与重放决策只来自独立Session ledger。

#### Scenario: Restore ordered commits
- **WHEN** Session包含function/custom sample call entry、对应tool-output entry和后续continuation sample entry
- **THEN** 恢复后的native history与原提交顺序和wire kinds一致，并可供下一次请求直接使用

#### Scenario: Reject a mixed Provider history
- **WHEN** Anthropic thread中出现OpenAI envelope，或family正确但wire 不受支持或字段结构不合法
- **THEN** 恢复在创建可调用Conversation前失败且不发起网络请求

#### Scenario: Reject one corrupt commit atomically
- **WHEN** 多个提交中的任意一个缺少必需边界、角色或opaque数据结构损坏
- **THEN** Provider不返回包含部分历史的Conversation，且错误不包含原生payload正文

#### Scenario: Do not infer future tool execution from native history
- **WHEN** Provider恢复一个原生patch tool call sample
- **THEN** Provider codec只恢复原生item，不据此判定工具已获批准、已执行或生成合成结果
- **THEN** Runtime依据Session required ledger决定补偿、复用或标记不确定

#### Scenario: Reject a mismatched tool output
- **WHEN** tool-output entry的call ID、wire kind、capability、数量或顺序与前一sample未闭合calls不匹配
- **THEN** Provider恢复整体失败且不调用executor或网络

#### Scenario: Reject an invalid continuation sample
- **WHEN** 首个 sample 缺少 initial user_inputs，或后续 sample 前工具组未闭合，或 steering 关联非法
- **THEN** Provider恢复整体失败且不构造下一请求

恢复 SHALL 按 Session seq 交错验证普通增量和 checkpoint；checkpoint 必须匹配此前 committed/context revision、前驱或 root、有效原生内容 digest、family/wire/model。完整旧原生历史仍验证工具配对和 opaque 结构；checkpoint 不得掩盖被覆盖区域损坏。最新 checkpoint 非法时 MUST 整体拒绝，不回退旧 checkpoint，不调用网络。

#### Scenario: Reject a stale checkpoint source
- **WHEN** checksum 合法但 checkpoint 引用了不匹配的前驱、窗口 digest 或提交位置
- **THEN** 整体恢复失败，无部分 Conversation、补偿写入或 Provider 请求

#### Scenario: Validate archived opaque records
- **WHEN** 最新 checkpoint 完整但较早已覆盖的原生 tool pair 或 opaque entry 非法
- **THEN** 恢复失败，不因该内容已不在模型窗口而跳过验证

hook_feedback 的 native 角色、真实 turn/source sample、plan/run/声明关联及模型正文 SHALL 与 Session 已验证 Stop 决定逐字节一致。错来源、未经 model 授权、超过两次、存在未闭合 calls 或无匹配决定必须事务性拒绝；checkpoint 仍需验证被覆盖的完整历史，包括该反馈。

#### Scenario: Reject a forged hook input
- **WHEN** native hook_feedback 的来源、角色或正文与 Stop 决定不一致，即使 checksum 正确
- **THEN** 完整恢复失败，零 repair/部分 Conversation/网络或重新编码猜测

线上恢复和离线投影 SHALL 以 Session 验证的已应用关闭事实为 session_start_context 提供强类型来源证据。解码 SHALL 对账真实作用域、声明引用及 ordinal、输出披露资格、总量、完整规范包装字节及有序内容 digest，并拒绝角色与证据缺失、错配或重复。恢复 MUST 逐字节保留已接纳的模型正文，不根据展示文字重新编码，也不读取脚本或新配置。新的显式会话激活在独立的操作边界决定当前 resume Hook。checkpoint 覆盖范围内的旧上下文仍须通过完整校验。

startup/resume 的上下文与同批真实 initial user_inputs 构成完整边界，原生位置严格相邻且同属真实 turn。上下文 SHALL 由连续的 [session_start_hook_closed(applied), turn_inputs_committed(initial), provider_native_commit(user_inputs)] 中第一个事实提供。若同批交付异步上下文，其独立原生增量只能在这三条之前。compact 上下文 SHALL 由成功 checkpoint 和适用 PostCompact 收口之后的 singleton session_start_hook_closed(applied) 提供，且为该 checkpoint 后首个原生增量。Provider MUST 验证它对应刚安装的已验证 checkpoint、保留真实作用域且不掩盖未闭合工具调用。compact 增量仅追加原生文本，保持采样资格、工具配对、steering 资格与 Stop 反馈的真实前驱不变。两家普通采样 MUST 使用同一已验证逻辑前驱确定可采样状态、真实 TurnID 及样本下标，并将它们用于实际流与样本持久化。拥有原生正文的物理尾项不得覆盖这些值。手动压缩后的上下文自身不产生下一次采样资格。

#### Scenario: Reject forged SessionStart evidence before repair
- **WHEN** 已应用关闭事实带有合法外层 checksum，而原生角色、来源、作用域、顺序、内容或 digest 与授权证据不一致
- **THEN** 恢复和离线预览拒绝整个 journal，零 repair、网络或 Hook 重跑

#### Scenario: Validate applied context placement
- **WHEN** startup 或 resume 上下文缺少同批 initial 输入，或者 compact 上下文引用旧 checkpoint、错误作用域、重复交付或出现在另一个原生增量之后
- **THEN** 拒绝整个 history，既不打开部分 Conversation，也不生成缺失条目

#### Scenario: Keep the real predecessor after automatic compaction
- **WHEN** 已闭合工具结果或合法待交付 Stop 反馈的 turn 安装新窗口并保存 compact 上下文
- **THEN** 已验证的 compact 原生条目位于窗口摘要之后。工具续写即使没有 steering 仍按原工具结果进入下一真实样本，且保持真实 TurnID 和样本下标。Stop 续写仍依据真实 sample 及其独立验证的反馈交付

### Requirement: Tool result preparation is pure and finalized after durability

每个Provider SHALL从按call index排列、capability、Provider call ID与原call wire kind匹配的强类型模型输出值（冻结原结果及独立冻结反馈）纯内存构造一个prepared tool-output entry。构造 MUST重新验证result status、preview bytes、数量、capability及function/custom/tool_use pairing，不得读取文件、网络、Session、approval registry或UI状态，也不得按result codec revision选择实现。

prepared tool-output entry SHALL提供可复制、自验证的当前envelope和恰好一次finalizer，但 MUST NOT携带sample usage。Runtime只有在对应`provider_native_commit`成功`Sync`后才能finalize；append/Sync失败时原生Conversation不得把output当作已提交history。


同步 PostToolUse 与 PostToolUseFailure 反馈 SHALL 只在同调用已完整收口且通过披露/预算/身份校验后组合到对应 output 正文，保留原 status/code、is_error、call ID、function/custom/tool_result kind 和顺序。无同步模型反馈声明时 MUST 保持既有 output bytes 完全相同；model 模式空反馈只省略反馈段，原 preview 可因预留而缩短，编译只复用已经冻结的预览，不重新扩展。非空反馈为工具来源数据，不创建额外 call、InputID 或 system/developer 消息。tool-output restore 证据 SHALL 包含同组已验证结果、执行准入、Pre 及适用的后置收口与反馈，使用同一编码规则核验存储正文，禁止根据正文标签猜测或从展示投影反建请求。

同步 PreToolUse 上下文 SHALL 只在实际准入并已保存确定 success、error 或 conflict 时，以原 tool_call_result 中已冻结的完整独立段排在包含适用有效参数说明的原结果之后、同步 Post 段之前。即使没有 Post，仍须对账声明、调用、执行证据、长度、摘要与同一预算票据。异步结果不得修改已保存的原生工具配对。

#### Scenario: Verify a pre check without a post plan
- **WHEN** 已准入的 Write 确定失败，只有同步 Pre 反馈，原生输出尚未保存
- **THEN** 两家均用原错误及已保存的 Pre 段补齐一次配对，不新增调用、假 Post 证据或独立用户消息

#### Scenario: Prepare heterogeneous outputs without I/O
- **WHEN** Runtime提供一组已durable的Glob、Patch与Read results
- **THEN** Provider在纯内存中产生按原call index和wire kind匹配的tool-output envelope，且不重新执行或访问文件系统

#### Scenario: Prepare outputs without I/O
- **WHEN** Runtime提供一组已durable的当前typed results
- **THEN** Provider只执行纯内存验证与编码，不读取文件、网络、Session或UI状态

#### Scenario: Reject reordered results
- **WHEN** Runtime提供的result顺序、capability、Provider call ID或wire kind与前一sample不匹配
- **THEN** preparation失败且不产生可持久化envelope或finalizer

#### Scenario: Finalize outputs after Sync
- **WHEN** tool-output native commit成功durable
- **THEN** finalizer恰好一次把outputs加入Conversation history
- **THEN** durable失败或重复finalize不会修改history

#### Scenario: Encode feedback for native tool facades
- **WHEN** Anthropic Edit/Write/Bash 或 OpenAI custom apply_patch/function Write/exec_command 具有合法冻结反馈
- **THEN** 只有对应 output 正文增加规范反馈段，原成功、wire kind、配对和 item 顺序不变

#### Scenario: Keep empty feedback byte identical
- **WHEN** 无同步 Pre 或 Post 模型反馈声明且没有模型反馈
- **THEN** 原生 output 与旧路径逐字节相同，不附加空数组或标签

#### Scenario: Reject forged stored feedback
- **WHEN** native 正文含有与 result/post terminal/冻结反馈证据冲突的内容、顺序或身份
- **THEN** 整体恢复在 repair 或任何外部副作用前失败

#### Scenario: Preserve request and cache behavior
- **WHEN** 相同结果及反馈分别通过不中断、恢复与可选 WebSocket 路径继续
- **THEN** 完整逻辑 canonical request、原生顺序、opaque bytes 和内容 fingerprint 等价；未调用时 Hook 配置变化不污染稳定前缀

#### Scenario: Preserve reserved output when an enabled hook returns nothing
- **WHEN** model 计划使真实结果预览缩短，而 Hook 返回空对象
- **THEN** output 保持该次已冻结预览且没有空反馈包装，恢复 bytes 等于该次相同事实的不中断路径，不与无 Hook 的较大预览错误比较

### Requirement: Prepared commits require an explicit complete lifecycle

user-input、sample、tool-output、hook-feedback、session-start-context 与 async-hook-context prepared commit SHALL 各有唯一当前构造契约，调用方必须显式提供成功提交与未提交丢弃行为。生产接口 MUST NOT 通过旧构造入口自动补入空清理行为；测试也必须使用相同当前契约。构造保持纯内存，无效 envelope、usage 或缺失生命周期行为在 durable 写入前失败。

每个 prepared commit SHALL 恰好选择 finalize 或 discard 之一，二者互斥且各自最多执行一次。成功 Sync 后才 finalize；未 durable 的失败路径 discard 并释放 staging。重复或竞争 resolution 不得再次执行回调；回调完成前 owner 不得报告清理完成。sample 保留 normalized usage，user inputs、tool outputs、hook feedback、SessionStart 和异步上下文不携带 sample usage。

#### Scenario: Reject an incomplete lifecycle
- **WHEN** 构造 prepared commit 缺少 finalize 或 discard 行为
- **THEN** 构造失败，生产代码没有自动补空行为的旧入口

#### Scenario: Discard an uncommitted sample
- **WHEN** sample 无法完成 durable 提交
- **THEN** staging 丢弃恰好一次，committed history、revision 和下一请求不包含该 sample

#### Scenario: Resolve competing lifecycle operations
- **WHEN** finalize、discard 或重复 resolution 竞争同一个 prepared commit
- **THEN** 只有一个合法状态转换执行一次对应回调，其他操作返回明确错误
- **THEN** 不重复提交 history，也不在回调未完成时释放其 owner 的资源

#### Scenario: Keep restored requests equivalent
- **WHEN** 两家 Provider 分别完成合法 user-input/sample/tool-output 提交，并从相同 journal 恢复
- **THEN** restored 与 uninterrupted 路径的原生 item 顺序、opaque bytes、下一请求 canonical bytes 和 fingerprint 一致

用户输入准备 SHALL 是纯内存操作，返回独立只读的输入关联及 envelope；只有语义与生命周期相同的私有逻辑可以复用，不得把用户输入编码为工具结果。

Stop 续轮 SHALL 具有独立 typed 准备契约，封闭区分反馈单独交付和反馈+真实 steering；两种来源/角色不混合，不能把 Hook 变成 UserInput 或工具结果。只复用语义/生命周期相同的纯内存 resolution 与候选预检骨架。continued 决定先冻结最终模型字节，预备对象只有在后续一/三记录交付 batch Sync 后 finalize 一次；未提交失败 discard 一次，不能自动补空清理行为。复合 finalize 是有界原子内存提交；native revision 按实际一/两个 entries 推进，context revision 另叠加既有 checkpoint 计数，不新增并行 pending owner。

#### Scenario: Reject feedback before durability
- **WHEN** 冻结反馈的 append/Sync 失败或其 prepared 对象非法
- **THEN** 不推进 committed revision、不发后续请求；未提交 staging 被明确丢弃，不自动重跑脚本

startup/resume SHALL 在同一 Conversation admission 下准备适用的异步上下文、SessionStart 上下文及真实初始输入，基于同一候选快照预检实际模型请求，由唯一 owner 负责收口。完整批次成功 Sync 后以有界内存操作原子 finalize 同批全部原生条目，原生和上下文 revision 随实际增量推进。compact SHALL 在 checkpoint 已 Sync 并安装且适用 PostCompact 收口之后，使用同一 Conversation admission 骨架准备一个新窗口增量。关闭事实成功 Sync 后才发布该增量。该增量不改写已安装摘要、任务状态或使用量。后续候选和宿主投影使用实际有效窗口的新 revision。

#### Scenario: Discard refused context before a writer accepts it
- **WHEN** 规范上下文候选预检触发确定的预算或编码上限，或在候选提交接收前取消
- **THEN** 唯一准备 owner 恰好一次 discard，已提交 native history 保持原字节，已经安装的 checkpoint 保留

#### Scenario: Await the confirmed combined Sync result
- **WHEN** 带上下文的首轮提交已被 writer 接收，提交期间收到取消
- **THEN** owner 等待提交结果，确认 Sync 成功时原子 finalize 全部原生条目一次。不可确定时不发新请求、不重试或拆分该批次

### Requirement: Stop native delivery preserves pending feedback and genuine steering

Provider SHALL 将已保存 continued 决定的最终冻结文本作为交付来源，独立编码 hook_feedback；有实际 claim 时才另编码完整真实 user_inputs 和 InputAssociation，原生顺序为反馈后真实用户。候选预检必须同时计入两种来源、全部原文字节、已有 Skill、文件和已准入的同步提示附件；重建候选不重新展开附件或读取文件。只有真实附件在交付 Sync/finalize 后按原契约产生本 turn Skill 资源资格，Hook 正文不能激活 Skill 或 Read/artifact/工具权限。

候选摘要只读取旧 committed 窗口，prepared 候选必须先 discard，最终反馈和真实输入暂不加入该摘要。重建后输出字节、InputIDs、附件、编码次序与窗口/请求 footprint 必须一致；真实输入被拒绝可重建反馈单独交付，不重做摘要。原生交付在 Session feedback_pending 状态下通过角色/来源/正文交叉验证，不按 batch 长度或文本标签猜测。

恢复允许纯内存编码尚未交付的冻结反馈，不能重新渲染、添加 recovery 文本或改变 wrapper；没有已保存的真实 user_inputs 就不能恢复 claim。相同已补偿事实下 native bytes/order、下一完整请求、opaque、footprint 与 fingerprints 必须等价，绝不重新执行或联网。

#### Scenario: Deliver both sources atomically
- **WHEN** 冻结反馈后实际领取一个合法用户纠正
- **THEN** 两个不同角色的 native entries 同批 Sync/finalize，用户原 ID/附件保持，反馈在前且不伪造 InputID；revision 按两个 entries 推进

#### Scenario: Recover only the frozen obligation
- **WHEN** continued 已保存，但没有一/三记录 native 交付
- **THEN** 只从冻结最终文本构造一条反馈，零输入恢复/渲染/脚本/网络，编码与不中断的同一事实相同

#### Scenario: Preserve an explicit Skill correction
- **WHEN** Stop 续轮领取的真实用户输入含已经准备的 Skill 附件
- **THEN** 预算/编码包含完整附件，原文和附件分别保留；资源资格只在 Sync/finalize 后生效，Hook 内容不能代替附件

### Requirement: Native file inputs use one mandatory current metadata shape

两家 Provider 的唯一当前 user_inputs 关联元数据 SHALL 包含必需、非 null 的 files 数组；无文件时为 []。每个数组项 MUST 关联本次 InputIDs 中一个真实身份和其非空有序文件附件集合，同身份不得重复出现，组顺序与输入顺序一致。文件集合 MUST 校验引用、实际范围、截断、大小与内容派生 digest，最多八项；既有 Skill 关联保持独立。缺失必需字段、未知字段、重复成员、空集合、错关联或不合法冻结数据 MUST 整体拒绝。

files 项 SHALL 只包含 input_id 和 attachments。附件的必需字段为 path、selection、total_lines、actual_start_line、actual_end_line、ends_mid_line、truncated、content、digest；selection 只接受 whole 或带必需 start_line/end_line 的 lines，拒绝不属于当前 kind 的字段。digest MUST 为除自身外全部附件字段 canonical bytes 的小写 SHA-256。原生文件文本 SHALL 是固定标题 `# Attached workspace file\n`、同一不含 digest 的 canonical JSON 和末尾换行，不含格式版本。total_lines、原始 LF 行数、请求/实际范围及部分末行/完整性 MUST 单独交叉验证；一致性 digest 不替代这些语义检查。

每条原生用户消息 SHALL 按原始文字、可选 Skill、按引用顺序排列的文件包装及适用的同步 UserPromptSubmit 上下文编码；Anthropic 使用自身 text blocks，OpenAI 使用自身 input_text parts。strict codec MUST 校验类型、数量、角色、输入关联和全部包装 bytes 一致；非空文件集合必须恰好等于原文解析得到的完整有序唯一引用集合，不接受部分、额外项或乱序。原文字面 @ 且 files 为空 SHALL 合法；恢复不能据此自行激活附件。

文件附件契约 SHALL 直接替换唯一当前结构和不可变 current fixture，不增加 entry kind、外层 Session record、版本标记、旧 reader、迁移器或可选 activation record；旧开发结构缺失 files 必须失败关闭。

#### Scenario: Encode text Skill and files in the same native input
- **WHEN** 一个合法输入包含原文、Skill 和两个文件附件，没有同步检查附件
- **THEN** 两家分别编码四个有序文本块，与共享关联元数据一致，保持同一真实 InputID

#### Scenario: Reject a missing semantic field
- **WHEN** 存储的 user_inputs metadata 缺失 files，即使其余字段和 checksum 合法
- **THEN** 当前 codec 拒绝整份历史，不选择旧 reader、不 repair 或重写 journal

#### Scenario: Reject a forged attachment block
- **WHEN** 文件元数据、原引用、块数量/顺序或原生包装正文互不一致
- **THEN** 恢复事务性失败，无部分 Conversation、来源读取或外部副作用

#### Scenario: Reject an internally inconsistent range with a valid digest
- **WHEN** checksum、digest 与原生文本相互一致，但源总行数、实际范围、部分末行或完整性与正文冲突
- **THEN** 在 repair 前拒绝整份历史，journal bytes 不变，不把摘要校验当作语义证明

#### Scenario: Reject a partial reference set
- **WHEN** 原文有两个不同显式文件引用，但非空 metadata 和原生块只保存其中一项
- **THEN** 当前恢复拒绝，不能把遗漏项解释成无文件的 literal 输入

## ADDED Requirements

### Requirement: Async context preserves real provenance and sampling boundaries

两家 Provider SHALL 为 async_hook_context 维护独立的用户级数据来源。Anthropic 使用 user 文本块，OpenAI 使用 user 的 input_text。只编码授权且完整的规范数据包装，实际可见正文与安全来源按准入次序排列。运行身份、`activation_id`、目标 turn/sample、声明与摘要等核验凭据保留在私有元数据中。不得伪造 InputID、工具配对、Stop 决定或 usage，不提升为 system/developer 指令。原生角色只许用于 session/jsonl-store 的三种异步交付，不得由消息文本推断。

仅在一次采样边界内，异步上下文与同批的初始输入及可选 SessionStart、工具后的可选 steering、或无 calls 的已完成 sample 共享一次纯内存准备和提交裁决。MUST 预检包括正文、附件和既有历史在内的真实请求，未提交的组合不得污染历史。成功 Sync 后按实际原生条目数量原子推进 revision。初始交付须有真实输入，工具后交付要求输出已配对，额外续轮须验证该 turn 未用过机会且采样额度足够。

无 calls 续轮 MUST 在现有 `PreparedSample` 的同一提交所有权下，以当前已提交窗口、该 sample 和异步增量预览下一次请求，不能为后者另取 Conversation 提交权。预览不得提前 finalize、释放或覆盖当前候选，不更新已提交历史、缓存基线或 WebSocket 续写身份。仅异步段无法满足额度时，舍弃扩展，原 sample 仍可走正常完成或 Stop 路径。writer 接纳前确定取消则由原 owner 整体 discard 一次。接纳后成功 Sync 即使收到取消也必须原子 finalize 两个原生增量一次，保留唯一 sample 的计量。未能确认提交时按原有故障边界停止接纳。

在线恢复、离线投影和 checkpoint 已覆盖的历史均 SHALL 对账来源事件、获授权的声明、运行与目标归属、角色、同批位置、顺序、长度及规范正文摘要。使用 Session 已核实的目标 `turn_started.activation_id` 与准入、结束和交付凭据交叉验证，手动压缩的异步 SessionStart 使用实际准入身份，不虚构源回合。拒绝重复消费、伪造、跨实例或跨线程借用。对相同配置、已提交事实、待提交输入和合格附件，两家恢复与不中断路径的完整请求 canonical bytes、原生顺序、opaque 内容、footprint、revision 与指纹必须等价。未交付内容及私有关联身份不进入模型或稳定前缀。

#### Scenario: Retain the original prepared sample on preview overflow
- **WHEN** 两家 Provider 已持有无 calls 的待提交 sample，附加异步上下文的预览超过请求预算
- **THEN** 未提前确认或清除 sample，也不重新发请求。原 owner 仍可对该 sample 完成一次正常提交，原生顺序、revision 和缓存基线与未扩展时一致

#### Scenario: Restore the same initial delivery on both providers
- **WHEN** 异步上下文、SessionStart 和真实首条输入一起提交并恢复
- **THEN** 两家均按该顺序恢复三个原生增量，仅原输入保有真实 InputID。恢复后的下一完整请求和指纹与不中断路径一致

#### Scenario: Reject duplicated consumption after compaction
- **WHEN** 同一异步运行已在 checkpoint 前交付，又被附到其后的合法原生增量，即使校验和正确
- **THEN** 整体拒绝恢复与预览，不截断原文件、不重发请求

### Requirement: Prompt check context accompanies only its submitted input

user_inputs SHALL 使用独立、必需且非 null 的有序同步检查附件集合，无附件为空。仅同一真实 InputID 通过检查且实际交付时可带对应的完整模型正文及声明关联。正文按获准声明次序排在该输入原文、适用的 Skill 和文件之后。适用于 initial、工具 steering 和 Stop 真实纠正。候选与恢复必须核对输入身份、决策、来源、顺序、实际编码、长度和摘要。附件不制造额外原生条目、授予资源权限或改写原文。更换当前 fixture，拒绝旧开发结构。

#### Scenario: Preserve separate sources in a single input
- **WHEN** 同一纠正有 Skill、文件和同步检查上下文，另一输入未通过
- **THEN** 只在已提交纠正的真实原生输入里按序保留这些来源，原有 InputID 和召回文本不变。冒用另一输入的检查证据被拒绝
