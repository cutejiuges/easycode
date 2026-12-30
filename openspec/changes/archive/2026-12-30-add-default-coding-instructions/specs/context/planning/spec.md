## MODIFIED Requirements

### Requirement: Context planning uses typed ordered sources

上下文规划 SHALL 只接收强类型的 Provider profile、当前操作冻结的已声明 Tool Catalog snapshot、可选项目指令快照、可选 Skill metadata 快照、已提交有效窗口语义快照、Provider 原生历史 footprint、不携带额外正文的当前采样状态、可选任务内容 stamp 和可选预算。来源 MUST 按 `provider_profile`、`tool_catalog`、可选 `mcp_catalog`、可选 `project_instructions`、可选 `skill_catalog`、`committed_history`、`current_input` 的固定顺序出现；本次采样无已共享动态入口时 MUST 省略 `mcp_catalog`，无项目指令文档时 MUST 省略 `project_instructions`，无可向模型披露的 Skill 时 MUST 省略 `skill_catalog`。规划不得隐式读取时间戳、随机 ID、cwd、环境变量、Session 路径、git 状态、文件系统或网络。

`provider_profile` SHALL 只包含 Provider family、model、既有显式 schema revision、实际发送的执行指令摘要以及实际非默认普通请求策略的确定性身份，不得包含 API key、base URL 凭据、配置路径或其他 secret。`planning_instructions_digest` MUST 为实际普通采样指令原文的 UTF-8 字节的 SHA-256 小写十六进制值。source revision MUST 为 profile canonical bytes 的 SHA-256 小写十六进制值。相同指令和相同实际请求策略在配置来源不同时仍使用同一身份。不得递增固定 revision、增加格式版本路由或从 profile 反向重建原生历史。`tool_catalog` SHALL 只包含内置分区的 catalog revision、稳定排序的 facade schema canonical bytes 与内容派生 fingerprint，不得包含 executor、invocation/call identity、权限临时状态或 workspace 绝对路径。`mcp_catalog` SHALL 只包含从已确认选择中实际发送给对应协议的有序动态声明及内容派生身份，不能带入连接代次、授权状态、执行绑定、未选条目、选择草稿、运行进度、来源文件、argv 或绝对路径。`project_instructions` SHALL 只包含经过发现契约验证的不可变快照、内容派生 revision、截断状态和项目根相对来源，不得包含绝对项目根或启动 cwd。规划 MUST 是纯内存操作，且不得修改输入快照或 Provider 原生历史。

普通采样 SHALL 按角色与工作模式在默认编程、Plan 规划、Explore 和 Review 四者中使用唯一适用的指令。`provider_profile` 的估算 SHALL 以 `byte_heuristic_v1` 覆盖这份正文一次，按 UTF-8 字节数除以四向上取整，不另计摘要字段。每次普通采样的规划与 Provider 编译 SHALL 共用该次有效的目录快照。普通输入预检、工具或问卷后的同回合续写以及压缩前后用于普通采样的窗口比较，均 SHALL 使用相应操作冻结的执行指令与实际适用的目录。复核导致动态声明收缩时，按收缩后的快照重做对应规划。独立生成摘要 SHALL 只估算该摘要的实际请求，不因普通窗口含有编程指令、Plan 指令或动态声明而加计。执行指令的正文和身份不得作为项目指令、当前输入或已提交历史另计。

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
- **WHEN** 默认编程指令相同，所有可选推理和输出字段省略，或显式 Anthropic 输出值与默认 4096 完全相同且没有其他变化
- **THEN** 相同普通请求属性得到包含编程指令摘要的同一份 profile bytes，显示的 explicit/default 来源不参与指纹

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
- **THEN** 两次均只计算一份默认编程指令并携带其摘要，均不携带 Plan 指令或模式序号。两次的 canonical bytes、source revision、估算和稳定前缀指纹相同

#### Scenario: Place the shared set before project and Skill content
- **WHEN** 本轮同时有 MCP 工具、项目指令和 Skill 目录
- **THEN** 只在内置工具与项目指令之间增加一个 `mcp_catalog`，声明估算恰好一次，执行资格变化不作为模型内容

#### Scenario: Plan only the reviewed subset
- **WHEN** 完整发现超过 64 项但选择了两项，另一次以相反的勾选顺序确认同两项，其他输入相同
- **THEN** 估算、顺序、canonical bytes 和组合指纹一致。未选工具的名称、说明和约束不参与请求、估算或预检，也不会被错误判断为超额

#### Scenario: Account for default instructions at the input limit
- **WHEN** 默认主操作的候选输入和冻结来源包含默认编程指令，计入该正文后窗口恰达或超过预算边界
- **THEN** 固定窗口和来源时预检与普通采样计量一致。普通有效输入限额启用、估算已知且自动压缩关闭时，等于限额可通过预算检查，超过一 token 则在该输入提交前拒绝。预算通过仍须检查请求编码上限
- **THEN** 压缩前后比较的普通候选窗口均包含同一份指令，独立摘要只按自身实际请求估算。摘要分支目标的首次普通窗口按目标指令估算

#### Scenario: Isolate a change to the default instruction text
- **WHEN** 只改变主代理编程指令原文，保持其他普通请求来源和配置不变
- **THEN** 在来源指纹中仅 `provider_profile` 的内容身份和受它影响的组合指纹改变，工具、动态声明、项目指令、Skill 及原生历史各自的来源指纹不变。指纹不代表实际缓存命中

#### Scenario: Separate the trigger estimate from the summary and replacement
- **WHEN** 普通候选计入一次指令后恰达自动压缩阈值，策略开启、未受抑制且已有可压缩窗口
- **THEN** 候选满足压缩触发条件。摘要生成基于已提交窗口，待提交输入不进入摘要。独立预检应用自身输出上限和安全余量
- **THEN** 替换候选按后续普通模式计量，必须可计量、严格缩小且不超限才可安装。实际待提交输入仍须通过最终预检，不能借摘要的较低成本获得准入
