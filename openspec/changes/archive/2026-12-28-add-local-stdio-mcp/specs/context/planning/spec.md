## MODIFIED Requirements

### Requirement: Context planning uses typed ordered sources

上下文规划 SHALL 只接收强类型的 Provider profile、当前操作冻结的已声明 Tool Catalog snapshot、可选项目指令快照、可选 Skill metadata 快照、已提交有效窗口语义快照、Provider 原生历史 footprint、不携带额外正文的当前采样状态、可选任务内容 stamp 和可选预算。来源 MUST 按 `provider_profile`、`tool_catalog`、可选 `mcp_catalog`、可选 `project_instructions`、可选 `skill_catalog`、`committed_history`、`current_input` 的固定顺序出现；本次采样无已共享动态入口时 MUST 省略 `mcp_catalog`，无项目指令文档时 MUST 省略 `project_instructions`，无可向模型披露的 Skill 时 MUST 省略 `skill_catalog`。规划不得隐式读取时间戳、随机 ID、cwd、环境变量、Session 路径、git 状态、文件系统或网络。

`provider_profile` SHALL 只包含 Provider family、model、既有显式 schema revision 以及实际非默认普通请求策略的确定性身份，不得包含 API key、base URL 凭据、配置路径或其他 secret。新设置省略时 profile canonical bytes 和 source revision MUST 与既有默认基线一致。不得递增固定 revision、增加格式版本路由或从 profile 反向重建原生历史。`tool_catalog` SHALL 只包含内置分区的 catalog revision、稳定排序的 facade schema canonical bytes 与内容派生 fingerprint，不得包含 executor、invocation/call identity、权限临时状态或 workspace 绝对路径。`mcp_catalog` SHALL 只包含从已确认选择中实际发送给对应协议的有序动态声明及内容派生身份，不能带入连接代次、授权状态、执行绑定、未选条目、选择草稿、运行进度、来源文件、argv 或绝对路径。`project_instructions` SHALL 只包含经过发现契约验证的不可变快照、内容派生 revision、截断状态和项目根相对来源，不得包含绝对项目根或启动 cwd。规划 MUST 是纯内存操作，且不得修改输入快照或 Provider 原生历史。

Plan Mode 的普通采样 SHALL 在 `provider_profile` 的 canonical 内容使用由实际发送的本机固定规划指令正文派生的身份。该来源的估算 SHALL 覆盖这份正文一次。当前操作冻结的已声明目录 SHALL 同时供规划与 Provider 编译使用。普通输入预检、工具或问卷后的同回合续写以及压缩前后用于普通采样的窗口比较，均 SHALL 使用相应操作冻结的规划指令与目录。摘要请求本身沿用独立的实际 wire 估算与既有摘要契约。规划指令的正文和身份不得作为项目指令、当前输入或已提交历史另计。

#### Scenario: Plan the same inputs twice
- **WHEN** 两次规划使用相同 profile、Tool Catalog、项目指令快照、Skill metadata、有效窗口语义快照、原生 footprint、当前输入和预算
- **THEN** 两次计划的来源顺序、revision、估算、预算状态、canonical cache segments 和指纹完全一致

#### Scenario: Exclude ambient process state
- **WHEN** 规划输入不变但当前时间、cwd、环境变量、Session 文件路径或随机调用 identity 发生变化
- **THEN** 计划的 canonical bytes、分段指纹和预算判定保持不变

#### Scenario: Keep secrets out of the profile source
- **WHEN** 相同 family、model 和 Tool Catalog 使用不同 API key、workspace 绝对位置或带凭据的配置来源
- **THEN** `provider_profile`、`tool_catalog` 与稳定前缀指纹保持一致
- **THEN** 计划摘要、错误和诊断不包含 API key、URL 凭据或 workspace 绝对路径

#### Scenario: Omit an empty project source
- **WHEN** 项目指令快照不含任何选中文档、Skill 目录为空且无已共享工具
- **THEN** 计划保持 `provider_profile`、`tool_catalog`、`committed_history`、`current_input` 的固定顺序
- **THEN** cache segments、stable prefix fingerprint 和预算结果不因空占位而改变

输入提交前 SHALL 以已提交历史加 prepared inputs 的独立候选历史进行纯内存规划；候选语义视图仅用于估算，候选请求只能由 Provider 原生历史构造。实际网络采样前全部文本已经提交。current_input 保留为无额外正文的采样标记，不保留旧 Text/continuation 双 shape。

规划历史 SHALL 为 Provider 从有效窗口产生的只读语义快照，摘要具有独立来源类型，不伪造 user InputID/turn；完整历史只供 recall/transcript。prepared inputs 的候选预检 SHALL 同样基于有效窗口。current_input 仍无额外正文，source 顺序与稳定级别不变。

#### Scenario: Plan after a successful compaction
- **WHEN** 完整原生历史很大但成功 checkpoint 已替换有效窗口
- **THEN** committed_history 只计摘要与其后增量，完整历史不再进入覆盖估算；请求仍由原生窗口编译

Skill metadata SHALL 只包含实际发送的稳定名称、描述、调用策略与相对来源；正文、绝对路径、digest 检查的文件身份和队列状态不得进入稳定目录。

#### Scenario: Plan a skill catalog
- **WHEN** 模型可用 Skill metadata 非空
- **THEN** skill_catalog 在项目指令之后、已提交历史之前出现，其估算覆盖实际发送的目录文本

#### Scenario: Attribute a reasoning policy change
- **WHEN** 只改变实际发送的普通推理/输出属性，其他上下文来源不变
- **THEN** provider_profile 的内容派生身份、分段及稳定前缀 fingerprint 发生可解释变化，tools/project/skills/history 各自指纹不变

#### Scenario: Preserve default profile identity
- **WHEN** 所有新增字段省略，或显式 Anthropic 输出值与既有 4096 完全相同且没有其他变化
- **THEN** 相同普通请求属性得到既有 profile bytes；显示的 explicit/default 来源不参与指纹

#### Scenario: Change only the requested thinking display
- **WHEN** 仅将实际发送的 Anthropic display 从省略改为 summarized 或 omitted
- **THEN** provider_profile 和请求属性记录该明确变化，tools/project/skills/native 内容指纹不变；不能从模型名推定省略等于某个显式值

推理 raw/normalized usage SHALL 只作为完成样本或摘要的计量事实，不进入 profile、工具目录、prompt 或 stable prefix；读取计量不改变输入估算方法，也不能用累计 thinking 消耗替代当前窗口 footprint。

任务清单 SHALL 只通过已提交的对应 Provider 原生调用/结果及 checkpoint 的原生摘要包装进入有效历史；普通 sample 不再从当前列表投影重复注入清单。任务进度不新增上下文 source，固定来源顺序保持不变，current_input 仍无额外正文。压缩来源的完整 typed 任务快照只用于验证和构造有来源的 checkpoint 包装，不允许共享语义视图反向重建调用 wire。

#### Scenario: Plan a task update without an extra source
- **WHEN** TodoWrite 或 update_plan 的原生调用与结果已提交
- **THEN** 规划仍使用原固定 source 顺序，任务参数/结果由 committed_history 的原生 footprint 覆盖，不再增加 task source 或 current_input 正文

#### Scenario: Plan a task-preserving checkpoint
- **WHEN** checkpoint 原生摘要包装包含精确任务快照，而语义摘要仍为真实模型 generation
- **THEN** 规划读取同一有效窗口的语义摘要和完整原生 footprint，不把宿主清单包装伪装成模型 generation 或追加新的用户任务

任务内容 stamp SHALL 仅存在于同一 committed_history 的 canonical 元数据，不是新增 source、prompt 段、token 贡献或普通 TurnInput 附件。none 时必须省略 task_content_digest；clear/snapshot 时该字段 SHALL 是 SHA-256(CanonicalJSON({state, update})) 的 64 位小写十六进制字符串，其中 update 为纯 domain.TaskUpdate。规范内容不包含工具 facade profile、result_sequence、turn_id、invocation_id、CompactionID 或其他关联身份；不能对包含这些字段的整个 TaskInput/TaskProgressState/checkpoint payload 求 hash 代替。

普通采样、prepared 输入候选预检、摘要预检/替换候选与恢复后的规划 SHALL 分别绑定对应已验证窗口的任务状态并从它派生 stamp，不能使用尚未成功提交的候选、未来更新或错误窗口的清单。stamp 不改通用 NativeHistoryFootprint 契约，不产生网络正文，也不使已由原生历史/摘要包装覆盖的任务文字再估算一次。语义摘要仍为真实模型 generation。

#### Scenario: Bind task content metadata to each planning window
- **WHEN** 当前、输入候选、摘要候选和恢复规划分别使用某个已验证窗口
- **THEN** 每份规划的任务 stamp 来自该窗口对应状态，来源顺序和 token 估算规则不变，普通 TurnInput 与实际请求不新增任务正文

#### Scenario: Attribute a Plan Mode switch to the actual request sources
- **WHEN** 固定同一 Provider、推理设置和原生窗口，分别规划普通模式和 Plan Mode 的普通请求
- **THEN** Plan 的规划指令由 `provider_profile` 计入一次，`tool_catalog` 准确反映已声明定义，两项分别得到与实际内容对应的不同 revision 和 fingerprint，稳定前缀指纹随之变化
- **THEN** 来源顺序及项目指令、Skill 和历史内容保持一致。切换次数、界面状态和请求关联身份不进入规划内容

#### Scenario: Compare candidate windows under the captured Plan Mode sources
- **WHEN** Plan Mode 操作触发手动或自动压缩并评估继续普通采样所用的候选窗口
- **THEN** 压缩前后均用同一份冻结的规划指令和已声明目录比较普通请求窗口
- **THEN** 摘要请求的独立估算与预检对应实际摘要请求，摘要生成与原生 checkpoint 沿用既有语义

#### Scenario: Return to the same default profile identity
- **WHEN** 两次规划都处于普通模式且实际模型内容与设置相同，中间曾选中 Plan Mode
- **THEN** 普通模式不产生规划指令字段、额外正文估算或模式序号，其 canonical bytes、source revision 及稳定前缀指纹与既有普通基线相同

#### Scenario: Place the shared set before project and Skill content
- **WHEN** 本轮同时有 MCP 工具、项目指令和 Skill 目录
- **THEN** 只在内置工具与项目指令之间增加一个 `mcp_catalog`，声明估算恰好一次，执行资格变化不作为模型内容

#### Scenario: Plan only the reviewed subset
- **WHEN** 完整发现超过 64 项但选择了两项，另一次以相反的勾选顺序确认同两项，其他输入相同
- **THEN** 估算、顺序、canonical bytes 和组合指纹一致。未选工具的名称、说明和约束不参与请求、估算或预检，也不会被错误判断为超额

### Requirement: Context plans are immutable validated snapshots

上下文计划 SHALL 使用唯一当前的强类型 shape，并深拷贝所有调用方可变输入；纯内存 plan MUST NOT 携带固定 format revision 或按 revision 选择 validator。计划 MUST 拒绝未知来源 kind、重复来源、非法顺序、空 source revision、非法 Tool Catalog、非法项目指令快照、非法 Skill 目录、非法估算状态、Provider family 不匹配及无效缓存计划。所有返回 slice、bytes 或嵌套值的读取操作 MUST 返回独立副本。

计划 SHALL 把 `provider_profile` 与当前操作已声明的 `tool_catalog` 映射为 stable cache segments，把可选 `mcp_catalog` 映射为 session-stable cache segment，把可选 `project_instructions` 映射为 project-stable cache segment，把可选 `skill_catalog` 映射为 project-stable segment，把 `committed_history` 映射为 turn-stable segment，把 `current_input` 映射为 volatile segment，并复用 `context/cache-plan` 的 canonical JSON、排序和 stable prefix fingerprint 契约。Tool Catalog 的内置与可选动态分区各自的 canonical bytes、source revision、fingerprint 与估算合计 SHALL 覆盖实际发送给对应 Provider 的全部 facade schema/description。普通模式使用包含 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、Task 的内置目录及本次已授权的动态后缀，Plan Mode 依照 tool/invocation-loop 使用七项定义。Exec 动态 command、workdir、timeout、approval、sandbox 临时状态与环境实际值不得进入 catalog source。来源生命周期、source revision 与缓存稳定级别 MUST 保持为不同的强类型概念。

#### Scenario: Mutate caller-owned planning inputs
- **WHEN** 调用方在计划创建后修改原 Tool Catalog bytes、项目指令、语义 turn slice、有序消息 buffer 或 getter 返回的数据
- **THEN** 计划中的来源、估算、canonical segments 和指纹保持不变

#### Scenario: Reject a malformed source sequence
- **WHEN** 来源缺失必需项、包含重复 kind，或 `tool_catalog` 不在 profile 与可选项目指令之间
- **THEN** 规划失败且不返回可供 Runtime 或 Provider 使用的部分计划

#### Scenario: Change only the volatile input
- **WHEN** 调用方尝试仅替换 current_input 为携带新正文的旧开发 shape
- **THEN** 当前 validator 拒绝旧 shape；合法追加必须先提交历史，不能通过 volatile input 绕过持久化
- **THEN** 拒绝操作不改变已有计划的 stable prefix fingerprint

#### Scenario: Change project instructions
- **WHEN** 仅项目指令的规范化内容或项目根相对来源发生变化
- **THEN** project-stable segment、计划总估算和 stable prefix fingerprint 发生变化
- **THEN** tool catalog、committed history 与 current input segments 保持不变

#### Scenario: Change the Tool Catalog
- **WHEN** 任一当前facade的schema、description或catalog source revision发生变化
- **THEN** tool catalog segment、计划总估算与stable prefix fingerprint发生变化并可定位到该source revision
- **THEN** committed history 与 current input segments 保持不变

#### Scenario: Keep command world state out of the stable prefix
- **WHEN** catalog定义不变但实际command、workdir、环境值、approval identity或sandbox实例状态变化
- **THEN** tool catalog canonical bytes、source revision与stable prefix fingerprint保持不变

#### Scenario: Avoid a context-plan version router
- **WHEN** Runtime 规划当前 Provider 请求
- **THEN** ContextPlan API 不要求永远等于常量的 plan revision，且生产代码不存在旧计划 decoder 分支

artifact ID、保存状态、存储目录、实时配额与读取游标 MUST NOT 进入 stable catalog source。

#### Scenario: Keep artifact activity outside the stable prefix
- **WHEN** 同一 catalog 下创建、读取、删除输出对象或改变配额使用量
- **THEN** catalog canonical bytes、source revision 和 stable prefix fingerprint 不变；估算包含 ReadArtifact 实际 facade schema

committed_history 的 cache canonical 正文 SHALL 仅含封闭 summary/text/skill_attachment/file_attachment kind、有序角色和文本；同一来源的 canonical 元数据另允许下述有界任务内容 stamp，不包含 InputID、turn ID、facade profile 或展示状态。同内容不同关联身份必须得到相同内容 fingerprint。

#### Scenario: Keep identity out of cache content
- **WHEN** 仅改变输入和 turn 身份但原生可见内容及其顺序相同
- **THEN** 请求与语义规划内容 fingerprint 相同，stable prefix 不变

committed_history source revision SHALL 使用独立单调 context revision；含初始摘要的目标以一为起点，空白根以零为起点，普通 native commit 和成功 checkpoint 各推进一次。复制原生前缀的分支保留被复制窗口的修订。分支摘要生成和审阅不推进源修订，失败或查询不推进。摘要正文按有来源标记的文本参与该尾部分段 canonical 内容，CompactionID、原始记录位置和时间不得进入内容 fingerprint。既有“角色/文本”规范在摘要出现时扩展为封闭 summary/text/skill_attachment/file_attachment kind，仍不得纳入展示身份。

#### Scenario: Change only compaction identity
- **WHEN** 两个窗口的摘要与增量内容、source revisions 相同但 CompactionID 或 Session 路径不同
- **THEN** 请求 canonical bytes、历史内容 fingerprint 和 stable prefix fingerprint 一致

#### Scenario: Retain a stable prefix across compaction
- **WHEN** 只成功替换有效历史，profile/tools/project instructions/skill catalog 不变
- **THEN** 稳定前缀 fingerprint 不变，committed_history 的 revision/内容 fingerprint 发生可解释变化

#### Scenario: Change skill metadata without dynamic paths
- **WHEN** 只改变 Skill 描述或调用策略
- **THEN** skill_catalog 的 revision、fingerprint 和估算发生可解释变化；仅移动绝对根目录而相对内容不变时指纹保持不变

#### Scenario: Load a body into the history tail
- **WHEN** 同一目录下成功调用 Skill
- **THEN** 正文只计入有效历史一次，不改变 metadata 或稳定工具 schema，不再通过 current_input 重复计量

Question 的静态 schema/description SHALL 纳入同一 tool_catalog source；新增定义改变该来源 revision/fingerprint 和其下游稳定前缀，不能伪称新增工具后 prefix 不变。动态问题、选择、说明、提问 request identity、结果 allowance 和窗口焦点不得进入稳定 catalog；已提交原生调用/结果由原生 footprint 覆盖，不以额外 current_input 或 skill_catalog 重复计量。

#### Scenario: Separate question definitions from answers
- **WHEN** catalog 定义不变，仅问题、回答、UI、身份或剩余额度变化
- **THEN** 稳定 catalog bytes/revision/fingerprint 不变，实际已提交历史按内容改变尾部和完整请求 fingerprint

#### Scenario: Add a question definition deterministically
- **WHEN** 将提问定义加入当前完整 catalog 并以不同注册顺序构造
- **THEN** 两次得到同一十项内置能力定义 bytes 与新 fingerprint，失效来源明确为 tool_catalog

任务进度的静态 schema/description SHALL 纳入同一 tool_catalog source，并遵循两家 facade 的确定性定义；添加该能力必须可解释地改变目录 revision/fingerprint。动态任务标签、activeForm、状态、说明、当前列表、折叠/焦点、更新来源 sequence/turn/invocation 不得进入稳定目录或 profile。任务内容在原生历史或 checkpoint 包装中的变化 SHALL 只改变适用历史尾部及完整请求，不改变已冻结工具定义。仅来源身份不同而实际列表和其他模型内容相同，内容 fingerprint MUST 相同。

#### Scenario: Add task progress to the complete catalog
- **WHEN** 两次以不同注册顺序构造含 TodoWrite/update_plan 的完整当前目录
- **THEN** 两次得到相同十项内置能力 canonical 定义及新 fingerprint，失效来源为 tool_catalog

#### Scenario: Change task state without changing the stable prefix
- **WHEN** 静态目录不变，模型把同一任务从 pending 更新到 completed 或用户折叠列表
- **THEN** 状态更新只改变已提交历史尾部，折叠不改变任何请求；tool_catalog canonical bytes/revision/fingerprint 保持不变

#### Scenario: Keep task provenance out of model content
- **WHEN** 两份合法 checkpoint 的模型摘要及规范任务内容相同，仅来源 seq、turn、invocation 或 CompactionID 不同
- **THEN** 实际摘要包装 bytes 和内容 fingerprint 相同，来源仍分别在 typed metadata 中验证

任务内容 stamp SHALL 使用固定 canonical 规则，none 省略与 clear/snapshot 有 digest 是同一当前规划契约中的语义分支，不是历史格式、内部版本或兼容 reader。对任意相同 context revision、估算状态/token 数和模型摘要，规范任务内容不同 MUST 使 committed_history 内容 fingerprint 不同；只改变结果来源或 facade profile 而规范 domain 更新相同 MUST 得到相同 stamp 和内容 fingerprint。none 与成功 clear 即使均无条目也必须可区分。stamp 无法验证、kind/digest 不一致或使用错误窗口状态时 MUST 拒绝计划，不能用 token 数相同掩盖内容差异。

#### Scenario: Distinguish equal-sized task snapshots in history fingerprints
- **WHEN** 两份已验证窗口的 context revision、估算方法/状态/token 数、语义消息及真实模型摘要相同，仅规范任务内容由同长度 A 改为 B
- **THEN** 两份 committed_history 内容 stamp 与 fingerprint 不同，provider_profile/tool_catalog/project/skill 稳定段不变

#### Scenario: Exclude source identity and facade profile from the stamp
- **WHEN** 两份合法状态具有相同 kind 及规范 domain.TaskUpdate，仅来源 seq/turn/invocation/CompactionID 或原调用 facade profile 不同
- **THEN** stamp、任务参考正文与 committed_history 内容 fingerprint 相同，不把工具输入 profile 或持久化关联字段带入规划内容；不据此宣称两家 Provider 的完整原生包装结构相同

#### Scenario: Distinguish no task from an explicit empty update
- **WHEN** 一个窗口从无成功任务更新，另一个窗口最新成功更新是无说明的空列表
- **THEN** none 窗口省略 stamp，clear 窗口带规范空更新的 digest，二者 committed_history canonical 内容不同

#### Scenario: Match the declared tools in Plan Mode
- **WHEN** 普通采样冻结了 Plan Mode 的已声明目录
- **THEN** `tool_catalog` 的顺序、canonical 定义、内容派生身份和估算覆盖 Read、Glob、Grep、ReadArtifact、Skill、Question 与任务进度，恢复完整声明时得到普通模式对应的目录身份
- **THEN** 变动可定位到 `tool_catalog` 来源，原生历史中的既有调用与结果保留原内容身份

#### Scenario: 区分初始摘要和本地用户输入
- **WHEN** 用户在刚创建或恢复的摘要分支查看上下文，尚未提交任何真实输入
- **THEN** committed_history 的修订为一。相同目标、实际来源与正文在恢复后得到相同的规划、体量及分段指纹。下一真实输入按本地实际提交的增量推进修订，不把初始摘要变成普通输入

#### Scenario: Keep builtin identity stable when only MCP changes
- **WHEN** 固定模型与其他上下文，仅更换一项实际发送的 MCP 定义
- **THEN** `tool_catalog` 的字节、估算、revision 和 fingerprint 不变，`mcp_catalog` 的内容身份与组合稳定前缀改变。省略动态后缀时返回原有基线

#### Scenario: Count the exact request under compaction
- **WHEN** 带动态目录的普通操作需要压缩
- **THEN** 摘要请求只按内置定义和禁止工具选择的实际请求预检，安装后普通窗口重新包含适用的动态声明，不借摘要较小的目录通过普通预算
