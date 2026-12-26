## MODIFIED Requirements

### Requirement: Context plans are immutable validated snapshots

上下文计划 SHALL 使用唯一当前的强类型 shape，并深拷贝所有调用方可变输入；纯内存 plan MUST NOT 携带固定 format revision 或按 revision 选择 validator。计划 MUST 拒绝未知来源 kind、重复来源、非法顺序、空 source revision、非法 Tool Catalog、非法项目指令快照、非法 Skill 目录、非法估算状态、Provider family 不匹配及无效缓存计划。所有返回 slice、bytes 或嵌套值的读取操作 MUST 返回独立副本。

计划 SHALL 把 `provider_profile` 与当前操作已声明的 `tool_catalog` 映射为 stable cache segments，把可选 `project_instructions` 映射为 project-stable cache segment，把可选 `skill_catalog` 映射为 project-stable segment，把 `committed_history` 映射为 turn-stable segment，把 `current_input` 映射为 volatile segment，并复用 `context/cache-plan` 的 canonical JSON、排序和 stable prefix fingerprint 契约。Tool Catalog 的 canonical bytes、source revision、fingerprint 与估算 SHALL 覆盖实际发送给对应 Provider 的全部 facade schema/description。普通模式使用包含 Read、Glob、Grep、Patch、Write、Exec、ReadArtifact、Skill、Question、Task 的完整目录，Plan Mode 依照 tool/invocation-loop 使用七项定义。Exec 动态 command、workdir、timeout、approval、sandbox 临时状态与环境实际值不得进入 catalog source。来源生命周期、source revision 与缓存稳定级别 MUST 保持为不同的强类型概念。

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
- **THEN** 两次得到同一十能力定义 bytes 与新 fingerprint，失效来源明确为 tool_catalog

任务进度的静态 schema/description SHALL 纳入同一 tool_catalog source，并遵循两家 facade 的确定性定义；添加该能力必须可解释地改变目录 revision/fingerprint。动态任务标签、activeForm、状态、说明、当前列表、折叠/焦点、更新来源 sequence/turn/invocation 不得进入稳定目录或 profile。任务内容在原生历史或 checkpoint 包装中的变化 SHALL 只改变适用历史尾部及完整请求，不改变已冻结工具定义。仅来源身份不同而实际列表和其他模型内容相同，内容 fingerprint MUST 相同。

#### Scenario: Add task progress to the complete catalog
- **WHEN** 两次以不同注册顺序构造含 TodoWrite/update_plan 的完整当前目录
- **THEN** 两次得到相同十能力 canonical 定义及新 fingerprint，失效来源为 tool_catalog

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

## ADDED Requirements

### Requirement: 初始摘要只参与目标的有效历史规划

初始摘要 SHALL 使用现有 `committed_history` 的 summary 内容参与规划，不增加额外来源或 `current_input` 正文。共享语义估算与目标 Provider 对完整原生包装的 footprint 必须来自同一窗口，沿用单一覆盖值和 unknown 规则。不能累加两份正文、加入父窗口占用、把源端生成用量当作长度，或以源配置替代已冻结的目标上下文。任务状态从目标真实成功的工具事实派生，初始为 none，不附加任务内容标识。

初始摘要的原始正文和有效后缀 SHALL 参与历史内容指纹。来源服务、父线程、切点证据、正文校验值、生成身份、审阅进度、计量及保存时间不进入模型内容和内容指纹。预算按目标自身实际配置和上下文核对，不裁剪摘要。创建前须按 `context/fork-summary` 独立确认已配置窗口内仍有输入余量。估算不完整与明确超限须分开报告，普通输入的预算判定保持不变。首个本地 checkpoint 生效后，只有新摘要包装和有效后缀参与估算，原始摘要不再贡献正文或估算。

#### Scenario: 只改变摘要正文
- **WHEN** 相同目标设置、目录和修订的两份初始摘要长度相同、正文不同
- **THEN** 历史内容指纹不同，稳定前缀不变。仅改变来源关联而正文相同时，历史内容指纹相同。线程路由选择独立于内容指纹

#### Scenario: 核对目标完整包装
- **WHEN** 初始摘要语义估算为 100，目标完整原生包装估算为 125，源端还有已完成任务与工具输出
- **THEN** 历史估算为 125，不引入父线程的任务、输出或用量。目标后来安装本地 checkpoint 时按届时的新窗口重新计算
