## MODIFIED Requirements

### Requirement: Restore validates all native commits transactionally

恢复会话前，对应Provider SHALL只接收 Session 语义回放计划中已通过 lifecycle 校验的目标初始摘要、原生增量和压缩 checkpoint，并按seq校验其family、wire、commit shape、结构、角色/边界和原生不变量。只有所有待恢复提交均有效时才能创建可用Conversation；任一损坏、不匹配或不受支持的提交 MUST使恢复整体失败，不得加载前缀后继续网络请求。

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

恢复 SHALL 从本线程实际起点开始，按 Session seq 交错验证初始摘要、普通增量、压缩和分支摘要的来源证据及 checkpoint。每份来源必须匹配此前 committed/context revision、前驱、有效原生内容 digest、family/wire/model。无已安装 checkpoint 时，空白起点使用 `root`，摘要起点使用 `imported` 并核对初始摘要正文 SHA-256。已有 checkpoint 时只允许最近一次真实安装的 checkpoint ID。三类前驱互斥，分支摘要生成本身不产生前驱。`previous` 的唯一当前编码要求 `root` 显式存在。为 true 时只含该字段。为 false 时必须且只能附加 `checkpoint_id` 或 `imported_sha256` 之一。后者使用初始正文的 64 位小写十六进制 SHA-256，仅允许在摘要起点尚无本地 checkpoint 且已有真实增量时使用。不接受省略必需字段、null 或跨分支字段混用。完整旧原生历史仍验证工具配对和 opaque 结构；checkpoint 不得掩盖被覆盖区域损坏。最新 checkpoint 非法时 MUST 整体拒绝，不回退旧 checkpoint，不调用网络。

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

#### Scenario: 拒绝隐藏在后继压缩之前的错误前驱
- **WHEN** 目标已有初始摘要和本地真实输入，首次本地压缩来源却指向 root、其他正文摘要值或源端的压缩 ID，后面还有完整的 checkpoint
- **THEN** 在线恢复和离线预览均拒绝，既不修复日志也不启用部分窗口。后继合法记录不能掩盖早期错误

### Requirement: Native history exposes a private context footprint

每个受支持 Provider Conversation SHALL 从已成功提交的原生历史生成只读、强类型的上下文 footprint。footprint MUST 表示下一次请求会重放的已提交原生内容总估算，包括可见文本以及 Anthropic thinking/signature/redacted thinking、OpenAI reasoning/encrypted content 和受控未知原生项；不得计入 usage、response ID、transport metadata 或尚未提交的 streaming staging。

footprint SHALL 只暴露 Provider family、可恢复等价的单调 context revision、版本化 estimator method、`estimated` 或 `unknown` 状态及 token 数，不得暴露原生 item、正文、signature、encrypted bytes、raw JSON 或可逆摘要。没有初始摘要、普通提交和 checkpoint 时 context revision SHALL 为零。初始摘要生效时起点为一，每个成功 finalized native commit 或 checkpoint 再恰好推进一次。分支摘要的生成、复用、审阅或放弃均不改变源修订，失败或 staging sample 不得推进。读取 footprint MUST 是无网络、文件、数据库和进程副作用的内存操作，不得修改原生历史或后续请求编译结果。

#### Scenario: Estimate committed opaque Anthropic history

- **WHEN** Anthropic 已提交历史包含文本、thinking/signature 和 redacted thinking blocks
- **THEN** footprint 估算下一次 Messages 请求会重放的全部相关原生内容
- **THEN** 返回值不包含 block 正文、signature 或 redacted data

#### Scenario: Estimate committed encrypted OpenAI history

- **WHEN** OpenAI 已提交历史包含 message、reasoning summary、encrypted content 和受支持未知 item
- **THEN** footprint 估算下一次 Responses 请求会重放的全部相关原生内容
- **THEN** 返回值不包含 item、summary 正文、encrypted bytes 或 raw JSON

#### Scenario: Exclude an active staging turn

- **WHEN** Conversation 正在归并一个尚未成功 durable finalize 的 sample
- **THEN** footprint 与该 sample 开始前一致
- **THEN** 已独立提交的当前用户输入仍计入 footprint，未提交的部分 assistant 输出不计入

#### Scenario: Advance revision only after native commit

- **WHEN** 一个 prepared sample 已完成但尚未 durable finalize，随后成功 finalize
- **THEN** finalize 前 footprint revision 不变，finalize 后恰好增加一次
- **THEN** 重复或失败 finalize 不会再次推进 revision

#### Scenario: Preserve request compilation after measuring

- **WHEN** 对同一 Conversation 读取一次或多次 footprint 后编译下一轮请求
- **THEN** 请求的原生 item 顺序、canonical bytes 和 cache fingerprint 与未读取 footprint 时完全相同

footprint SHALL 仅覆盖当前有效原生窗口；完整 native committed revision 与 context revision 是不同概念。checkpoint 推进 context revision 而不增加普通 native commit 数；不得将归档全文估算与窗口 footprint 合并。

#### Scenario: Advance only the context revision on compaction
- **WHEN** 一个有效 checkpoint 成功 Sync 并 finalize
- **THEN** context revision 恰好推进一次，普通 native committed revision 和原 item 顺序不变，footprint 只计算新窗口

#### Scenario: 初始摘要只贡献一次窗口体量
- **WHEN** 刚激活摘要分支且尚未输入
- **THEN** 普通原生提交数为零，context revision 为一，footprint 覆盖目标实际发送的完整历史参考包装一次，无源原生历史、生成响应或源任务段的额外占用

### Requirement: Restored native footprint matches uninterrupted history

对于相同 Provider 配置和相同初始窗口、已提交 native commits 和 checkpoints，从 Session 恢复的 Conversation SHALL 产生与未退出进程的 Conversation 相同 family、context revision、estimator method、估算状态和 token 数。恢复路径 MUST 从已验证的 Provider-native history 重新计算 footprint，不得从 `SemanticHistoryView`、RuntimeEvent、normalized usage 或 Session 错误摘要反推 opaque 内容。

#### Scenario: Compare uninterrupted and restored Anthropic footprints

- **WHEN** Anthropic 会话持久化包含 opaque thinking 的 commits 并从相同 commits 恢复
- **THEN** restored 与 uninterrupted footprint 完全相同

#### Scenario: Compare uninterrupted and restored OpenAI footprints

- **WHEN** OpenAI 会话持久化包含 encrypted reasoning 的 commits 并从相同 commits 恢复
- **THEN** restored 与 uninterrupted footprint 完全相同

#### Scenario: Reject corrupt history before footprint use

- **WHEN** 任一 native commit 无法通过既有事务性恢复校验
- **THEN** Provider 不返回可供 footprint 读取的部分 Conversation
- **THEN** Runtime 不会使用部分历史继续规划或发起网络请求

#### Scenario: 无父日志也能恢复相同的体量
- **WHEN** 两个方向的摘要分支分别在首次输入前和又一次本地压缩后独立恢复，父日志不可用
- **THEN** 同一分支的即时与恢复窗口具有相同的体量、修订与有效原生顺序，不需要源服务配置或补发摘要请求

### Requirement: Ordinary native reads scale with the active window

两家 Provider 在存在已验证初始摘要或 checkpoint 时，普通采样、输入及续轮候选准备、工具输出预检与准备、窗口投影和规划 SHALL 各自在一次读取中取得一致的已提交范围、摘要和修订。不同操作独立取值。固定有效窗口与候选时，每次操作 MUST NOT 复制或逐条重验已归档原生条目，也不得逐次复制整个前缀身份集合。候选的预览和检查只能基于其捕获的事实及本次候选。

#### Scenario: Grow only the archived prefix
- **WHEN** 分别在相同摘要内容、有效原生后缀、候选和配置下扩大已归档前缀
- **THEN** 各日常路径复制和逐条重验的归档条目数均为零，处理的活动条目数不随前缀增长
- **THEN** 各组仍使用各自真实的来源与修订，不能为了得到相同指标而固定修订或省略必要的配对检查

#### Scenario: Read across a concurrent publication
- **WHEN** 只读投影已经捕获窗口，另一合法操作随后发布新批次或 checkpoint
- **THEN** 读取只观察到一个完整版本，原生摘要在请求中仅出现一次，语义视图将摘要与正文分离，体量和上下文修订与该版本一致
- **THEN** 改动返回的可写值不能改变已提交内容。新读取观察新版本，不能看到旧摘要搭配新条目或新修订

#### Scenario: Distinguish the covered prefix from the current revision
- **WHEN** 初始摘要计数 I 为零或一，已有 C 个已安装 checkpoint、N 条普通原生提交，此时安装下一次 checkpoint，随后又发布 A 条普通原生提交
- **THEN** 来源修订为 N 和 N+C+I，安装后上下文修订为 N+C+I+1，追加后为 N+C+I+1+A。初始摘要和 checkpoint 都不占普通原生序号。覆盖初始摘要后 I 保持不变
- **THEN** 当前请求按已安装的原生摘要与 A 条后缀构造。后缀为空时不重复截断或用归档正文填充

#### Scenario: Preserve the uncompressed and historical views
- **WHEN** 尚无初始摘要和 checkpoint，或者显式查询完整历史、历史样本或指定原生序号后的转录
- **THEN** 按原有范围返回真实条目，既不把摘要伪造成历史条目，也不截掉请求范围内已归档的内容

#### Scenario: 第二次压缩只计算当前替换窗口
- **WHEN** 含初始摘要的目标已安装首个本地 checkpoint，新增普通提交后再次压缩
- **THEN** 新来源以首个本地 checkpoint 为前驱，摘要请求只有它的原生摘要与后续有效增量，不再加入初始摘要。普通提交数、真实工具配对和身份校验均按完整目标历史计算

## ADDED Requirements

### Requirement: 目标初始摘要具有独立的原生边界

目标 Provider SHALL 仅将用户最终授权的完整摘要文本用于持久发布。授权前允许按同一候选在内存中完成实际编码、验证和预算预检，不能提前写入或发送。它必须是非空白、至多 256 KiB 的合法 UTF-8，逐字保留原始空白和换行，以正文原始 UTF-8 字节的 SHA-256 供关联校验。来源必须是源 Provider 从已验证 checkpoint 的生成证据或本次完整成功生成中按 `context/fork-summary` 选定的唯一最终正文，不得直接合并该次生成的全部助手消息。禁止使用语义历史、终端展示字节、源请求包装或整份源 generation 构造目标内容。

目标 SHALL 使用现有的历史参考包装，只说明摘要来自较早对话、没有提出新请求或授予权限。Messages 使用一条 user 文本消息，Responses 使用一个 user 的 input_text 消息项。不得附加自动继续指令、源任务快照、来源身份、原生推理、用量或可执行权限。唯一当前的目标原生包装仅在首批 `thread_summary_forked` 中保存一次，不能另存正文副本、伪造输入或生成结果，也不能占用普通增量的 kind、ordinal、TurnID、InputID 或 checkpoint 身份。未发布的候选不能使目标成为当前会话。

目标解码 SHALL 在本线程起点严格验证来源类型、目标 family、wire、model、唯一位置、字段、角色、原生项数量及顺序、编码上限、规范包装与正文摘要值。必须从已保存的目标原生内容中无损取得正文，不能按正文中的标签或命令推断角色或截取片段。核验时的纯内存比对不得取代已保存的包装。正式恢复、派生和离线预览均须从头验证，不查找父文件、访问源服务或恢复父线程能力。

初始摘要在首次本地成功压缩前 SHALL 仅作为目标有效窗口的第一项，按序追加本地真实增量。它不能使普通采样、工具续写、Stop、异步补充或再压缩获得资格。首次真实输入及其获准的上下文沿用真实提交位置。相同目标线程、实际设置、目录、项目指令、获准上下文和输入下，直接续写与恢复续写的完整请求规范字节、原生顺序、体量与缓存指纹必须相同。

#### Scenario: 从一种协议带入纯文本历史参考
- **WHEN** 两家分别作为源，摘要生成含推理和可见文本，原会话还有任务列表、工具结果和文件附件
- **THEN** 目标只编码经过审阅的可见摘要。首次输入前没有请求，首份请求在真实输入及其获准上下文之前包含一次目标原生摘要。源模型私有项、调用、附件和任务状态均未被复制

#### Scenario: 拒绝错误或重复的初始摘要
- **WHEN** 外层校验和正确，但原生项角色、完整包装、正文摘要值或目标协议不符，或初始摘要出现两次、出现在普通提交之后
- **THEN** 拒绝发布、恢复和离线预览，不回退空白窗口，不访问源文件或网络

#### Scenario: 逐字保留看似控制指令的正文
- **WHEN** 授权文本中有首尾换行、结束标签、斜杠命令或类似工具调用的文本
- **THEN** 恢复后的正文摘要值和原生内容与授权时逐字一致，不解析为命令、授权、任务更新或额外消息

### Requirement: Repeated non-installing operations verify the unchanged native window once per replay

目标初始摘要 SHALL 在本地普通原生提交之前恢复。源端每个已完成或待补偿的独立生成均须在其开始位置验证来源，不生成 checkpoint 或普通增量。对同一次回放中连续作用于同一未变原生窗口的操作，系统 MUST 复用从已验证窗口实际计算的当前来源证据，逐次比较各自声明。不得信任首条记录提供的 digest、跳过单次计量核验或跨线程、回放共享。起点改变、普通原生追加或成功安装 checkpoint 后必须按新窗口验证。

#### Scenario: Several abandoned summaries on one large window

- **WHEN** 用户多次生成后放弃创建，最后一次只有开始记录，期间只有记账和检查事实
- **THEN** 同一回放对不变窗口只计算一次来源，每次按原位置比对。任何一次声明被替换均在修复或补偿前拒绝。新增真实提交后再使用旧证据必须失败
