## MODIFIED Requirements

### Requirement: Importers accept an explicit skills only subset

四种格式 SHALL 只有一套当前内部技能贡献语义。Agent Plugins、Codex 和 Claude 外部格式只导入技能。仅原生 EasyCode manifest 另可声明下述受限 Hook 来源。manifest MUST 是不超过 64 KiB、嵌套不超过 16 层的合法无歧义 UTF-8 JSON 对象；所有层级重复成员、null、错误类型、尾随内容、未知字段和有损 Unicode MUST 拒绝。

必需 name SHALL 为 1–64 bytes 的小写 ASCII 字母/数字/单连字符 slug，首尾为字母或数字，不自动重命名。共有可选字段 SHALL 仅包括 version、description、author、homepage、repository、license、keywords。version 非空且最多 128 bytes；description 最多 1024 bytes；author 仅允许 name/email/url 字符串；其他字符串最多 2048 bytes；keywords 最多 32 项、每项最多 64 bytes。metadata 中的地址 MUST NOT 被访问，version MUST NOT 用作内部兼容选择。

EasyCode、Codex JSON 和 Claude JSON SHALL 支持可选 skills 字符串或 1–8 项非空字符串数组：缺省使用 `./skills`，显式值替代默认根。Agent Plugins SHALL 只使用约定 `./skills`，不接受顶层 skills；extensions 仅允许缺省或空对象。系统 MUST NOT 对整个外部生态宣称完整兼容。

三种外部格式中的显式 `hooks`，以及任何格式中的 mcpServers/mcp_servers、agents、commands、outputStyles、lspServers、apps 或非空 extensions SHALL 整体禁用插件并报告 `plugin_unsupported_contribution`，不能只丢弃这些声明而发布成功贡献。其他未知字段 SHALL 报告 `plugin_unsupported_field`。未声明的其他目录不得被扫描或执行。仅提供技能的插件 SHALL 标明 `Skills only`，原生插件的 Hook 声明须单独标识。

#### Scenario: Import equivalent minimal skill packages
- **WHEN** 四种格式分别以合法 metadata 描述同一类技能包
- **THEN** 都能形成具名的技能贡献，并保留可解释的 importer 来源身份

#### Scenario: Use explicit paths without implicit defaults
- **WHEN** 非 Agent Plugins manifest 显式声明 custom roots，同时默认 skills 目录也存在
- **THEN** 仅发现显式 roots，默认目录不会被额外并入

#### Scenario: Reject unsupported behavior even when empty
- **WHEN** 任一外部 manifest 声明 hooks，或任一 manifest 声明 commands、MCP 等未支持行为，值为空或非空
- **THEN** 整个插件不可用，相关目标文件未被读取，其他插件和本地技能仍可用

#### Scenario: Reject ambiguous or excessive JSON
- **WHEN** manifest 包含嵌套重复键、null、非法代理字符、尾随 JSON 或超深/超长内容
- **THEN** 在发布贡献前拒绝，错误只含稳定英文 code，不回显文件内容

### Requirement: Skill roots and namespaces resolve deterministically

manifest root SHALL 以 `./` 开头，其余部分为最多 4096 bytes、最多 128 组件的规范相对路径；MUST 拒绝空值、`.`/`..`、绝对路径、反斜杠、盘符、NUL、重复分隔符和非规范 clean 结果。roots SHALL 按规范相对路径排序、去重；不得执行 glob 或递归扫描。

EasyCode/Claude/Codex JSON 技能根存在 SKILL.md 时 SHALL 作为单技能根，非法直接主文档 MUST NOT 回退扫描；否则只发现直接子目录的 SKILL.md，本轮不递归更深层。EasyCode/Claude 的 leaf SHALL 使用实际 Skill 目录 basename，显式 frontmatter.name 必须相同；Codex 的 leaf SHALL 使用合法 frontmatter.name，缺省取该 basename。Agent Plugins SHALL 只接受约定 skills 根的直接子目录，leaf 使用 Codex 规则；若 skills/SKILL.md 本身存在则整体报告 plugin_unsupported_layout，不视为 empty 或单技能根。其他主文档/调用策略沿用 extension/local-skills 的严格子集。

默认 skills 目录缺失 SHALL 产生零技能，仍可接纳合法的原生 Hook 声明。两类贡献均为空且没有错误时插件状态为 empty。显式 roots 任一缺失或不可读 SHALL 使整个插件 unavailable，不发布遗漏根的部分快照或其 Hook。

插件技能 SHALL 只以 `plugin:leaf` 提供，恰好一层冒号，每段最多 64 bytes，总长最多 129 bytes。不得为插件技能创建裸名别名，不得改变已有 local 裸名的来源优先级。

#### Scenario: Discover a collection and a direct skill root
- **WHEN** 合法插件分别提供 skills/review/SKILL.md 或 custom-root/SKILL.md
- **THEN** 按各自确定 leaf 规则发现限定名，只把 metadata 加入目录，正文按需加载

#### Scenario: Preserve importer specific reference names
- **WHEN** Skill 目录名与 frontmatter.name 不同，分别通过 Claude 和 Codex importer 加载
- **THEN** Claude 按本轮严格目录名子集拒绝不匹配项而不改调用名，Codex 保留合法 frontmatter 引用名；集合根和单技能根的命名结果一致

#### Scenario: Reject a direct root in Agent Plugins format
- **WHEN** Agent Plugins 的 skills/SKILL.md 存在，同时或另有 skills/review/SKILL.md
- **THEN** 插件报告不支持的布局，不选择任意一个、不递归回退、不展示为合法空插件

#### Scenario: Do not fall back from a broken direct document
- **WHEN** root/SKILL.md 存在但非法，root 下另有合法子目录技能
- **THEN** 该 root 不通过集合扫描绕过错误

#### Scenario: Keep bare and qualified names independent
- **WHEN** 本地存在 review，qa 和 docs 插件也各有 review
- **THEN** 三项分别为 review、qa:review、docs:review，不产生隐式遮蔽

#### Scenario: Reject one missing declared root atomically
- **WHEN** 一个插件的多个显式 roots 中有一个不可读或不存在
- **THEN** 整插件 unavailable，其他 roots 不单独发布为完整成功插件

#### Scenario: Load a hook package without a default skills directory
- **WHEN** 原生插件只声明合法 Hook，未声明 skills 且没有默认技能目录
- **THEN** 该插件贡献零技能和实际声明的 Hook，不产生同名 Skill 或工具，也不显示为空插件

### Requirement: Source checks and reads stay bound to actual descriptors

发现、manifest、Hook 声明文件、主文档及资源读取 SHALL 逐段拒绝 symlink、特殊文件和越界访问，检查类型、目录身份、权限策略和读取必须绑定实际打开的 FD。检查一个路径后重新使用未绑定路径读取 MUST NOT 视为安全保证。文件在打开边界被替换为 symlink/特殊文件、脱离已验证范围或使冻结绑定不匹配时 SHALL 确定失败，不能读取违规替代目标；已打开的合法 FD 不得因之后路径改名而切换到另一文件。合法资源正文在新请求时可按既有规则变化，不要求冻结全部未读取资源。

插件/技能读取根与私有 Session/artifact 存储 MUST 不相同且互不包含；此关系 SHALL 由实际已打开目录身份与祖先关系判断，不以字符串前缀替代。来源检查后 MUST 从同一已验证的实际 Skill 目录 FD 完成资源相对读取，不得把整个插件目录当作该 Skill 的资源根，不能访问兄弟技能或私有存储。缺少等价安全 opener 的平台 SHALL 报告不支持，不回退普通文件读取。

#### Scenario: Reject a replacement at each open boundary
- **WHEN** 确定性注入将 plugin root、manifest、Hook 声明文件及其路径组件、SKILL.md 或资源替换为 symlink/特殊文件
- **THEN** 不读取目标正文，返回安全错误，所有 owned FD 最终关闭

#### Scenario: Refuse private storage overlap
- **WHEN** 插件或技能读取根与 Session/artifact 目录相同、位于其内或包含它
- **THEN** 该来源被拒绝，模型不能通过技能资源读取私有 journal 或输出

#### Scenario: Fail safely on unsupported platforms
- **WHEN** 平台没有可实现相同安全语义的 opener
- **THEN** 插件标记 unavailable，不跟随链接或放宽文件类型检查

#### Scenario: Check source permissions when importing or reloading declarations
- **WHEN** 原生 Hook 来源的实际根、选定 manifest、声明文件或它们在插件内的来源目录允许 group/other 写入，或声明文件在读取期间变化
- **THEN** 按命令 Hook 的来源权限规则拒绝该绑定。首次加载隔离该插件，已有快照重载失败时保留旧快照，不读取替换目标或启动脚本

### Requirement: Plugin snapshots are frozen bounded and failure isolated

系统 SHALL 在旧事实恢复与 reconciliation 完成后，为未来调用一次性冻结插件来源、Skill 目录与原生 Hook 文件绑定，并在任何用户工作启动或未来 Provider 请求前安装完成。取消 SHALL 不发布部分候选，来源加载不启动隐藏 goroutine。列表、补全、模型 metadata 与正文解析 SHALL 使用同一来源快照，返回值不得共享调用方可变状态。

每插件 SHALL 最多 8 个 roots、256 个技能候选，全部插件最多 1024 个技能候选。每 root 原始目录枚举最多 1024 项，每插件累计最多 2048 项、全部插件最多 8192 项；普通文件、非法名称、无主文档目录和重复项均计入原始枚举额度。读取 SHALL 在上限加一时检测超限，禁止先读取无限列表再截断。启动主文档与适用调用策略副文件合计最多 16 MiB；无效候选和副文件也计费。诊断最多 256 项，溢出保留计数与安全 code。单技能沿用 64 KiB 主文档/资源、16 KiB 参数、128 KiB 包装正文；本地与插件合计最多 256 个可用技能，模型 metadata 最多 64 KiB。

系统 SHALL 先保留已有本地合法获胜项，再按插件 ID ASCII 顺序原子纳入每插件合法集合；使合并数量/目录 bytes 超限的插件 SHALL 整体 `plugin_catalog_limit`，不得挤掉本地项或截取任意前 N 项。根级/插件级超限回滚当前插件，受全局额度影响的剩余插件明确 unavailable；普通聊天、其他已合法来源和旧历史保持可用。首次加载不自动回退旧快照。插件和 Skill 不自动热加载，显式 Hook 重载只适用于已接纳的固定绑定。

系统 SHALL 先完成全部 manifest ID/冲突判定，再按插件 ID 和规范相对路径消费技能扫描额度，按插件 ID 的 ASCII 顺序在用户及项目之后纳入各插件的 Hook 声明；最终插件状态、可用技能数、已纳入的 Hook 声明数与诊断 SHALL 在策略、冲突和全量纳入预算确定后同时发布，不能用 manifest 初步成功状态替代最终目录状态。

#### Scenario: Share one frozen view
- **WHEN** 插件发现完成后磁盘新增一个技能，用户浏览插件、技能与补全
- **THEN** 三处都只显示已冻结条目，不各自重新扫描或扩展模型目录

#### Scenario: Preserve local skills when a plugin exceeds catalog limits
- **WHEN** 某插件的完整合法集合会使合并上限超出
- **THEN** 整插件拒绝，本地与此前已合法插件保留，结果不依赖文件枚举顺序

#### Scenario: Bound unrelated directory entries
- **WHEN** 来源包含超过原始枚举上限的大量普通文件、非法名称或没有 SKILL.md 的目录
- **THEN** 有界检测并拒绝该来源，不无限扫描或错误发布 empty；其他已合法来源不被重新选择

#### Scenario: Publish counts after final catalog admission
- **WHEN** manifest 合法但有效策略、名称冲突或合并目录额度导致技能未被纳入
- **THEN** 插件面板、技能列表、补全与模型目录同时反映最终结果，没有过期 available 状态或错误计数

#### Scenario: Cancel loading without a partial publication
- **WHEN** 加载在来源读取中被取消
- **THEN** 不启动 Provider 工作、不发布半份快照，打开资源完成清理

#### Scenario: Recover before inspecting future plugin sources
- **WHEN** 已有中断 turn 需要离线补偿，同时新 plugin-dir 无效
- **THEN** 旧事实先按既有规则收口，新来源错误只限制未来插件调用

#### Scenario: Isolate an invalid plugin before publishing the initial snapshot
- **WHEN** 一个插件的声明文件非法、丢失或使合并 Hook 数量超过上限，另有合法来源
- **THEN** 该插件不发布任何技能或 Hook，不消耗其他来源可用的声明名额。保留其安全诊断及无歧义的 ID 冲突判定，其他合法插件和用户、项目来源按各自规则纳入
- **THEN** 插件错误不被解释为用户或项目配置损坏，也不能使无效的用户或项目配置通过检查

#### Scenario: Count a repeated directory once and reject conflicting plugin IDs
- **WHEN** 一实际目录被重复传入，或两个实际目录声明同一插件 ID 且带有不同的 Hook
- **THEN** 前者只贡献一份声明，后者两个插件的技能与 Hook 均不发布。参数顺序不决定胜者

### Requirement: Plugin skills preserve authority and cache separation

插件技能 SHALL 复用现有 Skill 输入、结果、ledger、并发与预算，不新增模型工具。显式目录仅允许读取声明、指令与同来源资源，不授予写文件、进程、网络、Hook 信任或审批委托。加载与参数展开 MUST NOT 执行 shell、插件变量、环境引用、include 或插件脚本。user-invocable/disable-model-invocation SHALL 保持现有独立规则。

稳定模型目录 SHALL 只包含实际发送的 Skill metadata、限定名称和安全来源；插件正文、Hook 声明及其授权状态、version、UI 状态/诊断、绝对路径、CLI 参数顺序和文件时间 MUST NOT 污染稳定前缀。metadata 变化仅使相应 Skill 目录内容指纹改变；未调用正文变化不改变 metadata 指纹，新调用实际发送的正文变化才改变对应历史尾部。仅 version、副文件 interface 或其他未发送注解变化即使改变私有来源/附件 revision，相同 Content 与有效 metadata 下也 MUST 保持请求 bytes 和历史内容指纹相同，不把 digest 或私有绑定加入 prompt。浏览与选择不得改变 Session 或请求。

#### Scenario: Keep plugin instructions inert
- **WHEN** 正文或参数含 shell 元字符、反引号、环境变量或 CLAUDE_PLUGIN_ROOT 表达式
- **THEN** 只作为普通文本提供，不执行进程、不展开宿主信息、不提高工具权限

#### Scenario: Preserve stable bytes after moving a plugin
- **WHEN** 同内容插件在不同宿主绝对目录加载且参数/枚举顺序不同
- **THEN** 模型目录 canonical bytes、来源身份和内容 fingerprint 一致

#### Scenario: Separate metadata and body invalidation
- **WHEN** 分别只修改未调用技能正文或可见 metadata，并重新启动
- **THEN** 前者保持 metadata 指纹，后者准确改变 skill_catalog 指纹，其他稳定来源指纹不受影响

#### Scenario: Keep private binding changes outside visible history fingerprints
- **WHEN** 重新加载只改变非模型注解的插件，两次生成的 Skill.Content 与有效 metadata 相同但私有 revision 不同
- **THEN** 两家各自发送的附件正文、request canonical bytes、footprint 和历史内容 fingerprint 相同，只有私有来源关联事实可不同

#### Scenario: Keep hook changes out of the skill catalog
- **WHEN** 只更改已绑定的 Hook 声明文件并手动重载成功，尚无已交付的模型反馈
- **THEN** 技能目录、已准备附件、资源访问资格和两家 Provider 的稳定请求前缀及内容指纹均不改变，不把 Hook 变成可显式调用的 Skill

### Requirement: Closing a source retains ownership until every read finishes

插件来源 SHALL 具有唯一关闭 owner、明确的关闭接收线性化点和最终完成信号，覆盖模型读取、尚未进入输入 admission 的显式准备及受理中的 Hook 声明重载。关闭接收后 MUST 拒绝新读取、取消在途读取并保留仍被使用的原根；等待超时 SHALL 升级为取消并关闭在途读取自己的文件 handle，但 MUST NOT 据此提前归还借用、宣告清理完成或释放仍被借用的原根。最后一个读取释放或关闭发起者只能由一个完成实际清理，重复关闭复用最终结果。

持有的插件根目录最多 32 个，同时在途来源读取最多 16 个；超出并发额度 SHALL 以 skill_source_busy 拒绝且不读取文件或提交输入。所有读取成功、错误、取消和加载回滚路径 SHALL 最终释放 handle；来源完成后才能释放其依赖的私有存储检查资源。不通过每次等待创建 helper goroutine，也不得在持有状态锁时执行 I/O、回调、等待或 Close。

#### Scenario: Close while an explicit preparation has not reached admission
- **WHEN** 一个显式 Prepare 被确定性阻塞，此时运行关闭并触发等待超时
- **THEN** 根/handle 所有权保持且完成信号未触发，新读取被拒绝；解除阻塞后读取取消、清理恰好一次并发出最终完成信号，没有该输入事实

#### Scenario: Close after concurrent model and host reads
- **WHEN** 模型与宿主读取同时在途，随后重复关闭来源
- **THEN** 每项 handle 都完成释放，原根只关闭一次，不因 Runtime 已结束而提前释放存储边界

#### Scenario: Reject additional reads at the source concurrency limit
- **WHEN** 16 个来源读取已获得接收，另一个模型/宿主读取到达
- **THEN** 额外读取返回 skill_source_busy，文件读取与 journal bytes 不增加，已有读取不被无条件丢弃

#### Scenario: Close while a plugin hook file is being read
- **WHEN** 重载在读取声明文件时被确定性阻塞，关闭已被接纳
- **THEN** 取消在途读取，拒绝后续读取，不安装未完成快照，待实际借用释放才关闭原根并报告完成

## ADDED Requirements

### Requirement: Only native plugins may contribute one restricted command declaration file

仅本次 `--plugin-dir` 明确选中并通过冲突和来源校验的 `.easycode-plugin/plugin.json` SHALL 支持可选的顶层 `hooks` 字符串，例如 `"./hooks/hooks.json"`。缺省表示无 Hook，不探测惯例路径。显式值 MUST 指向插件根内一个常规文件，沿用技能根的 `./` 前缀、规范相对路径、长度和组件上限。数组、内联声明、目录、绝对路径、穿越、glob、URL、变量及路径展开 MUST 拒绝，不能回退另一个 manifest、自动补文件名或把声明文件当作脚本运行。

声明文件 SHALL 严格复用 `extension/command-hooks` 的唯一当前 `{"hooks":{...}}` 结构、事件与同步/异步能力、输入输出和来源权限约束。每插件一个来源，上限 64 KiB、32 条声明，与用户及项目共同受 64 条合并上限和每目标每事件 8 条匹配上限约束。来源身份 SHALL 绑定插件 ID、选定原生 manifest 及其固定相对路径，声明身份另含来源修订与 Hook ID。不得因同名、同命令、同路径文本或同 ID 跨来源共享信任。不同来源保留各自声明数组顺序。

插件命令 MUST 经过与其他来源相同的逐项审查、实际工作区绑定、只读禁网沙箱、披露和预算检查。系统 MUST NOT 提供插件根变量、脚本路径替换、额外搜索路径、插件工作目录、额外文件读取根或特权执行器。加载、重载、浏览和 Skill 调用均不执行声明或授予信任。插件声明永远不得获得代批委托，在 `PermissionRequest` 中也不得据其输出批准工具。无交互入口沿用对应事件的无信任行为。

#### Scenario: Import an explicitly declared command without granting authority
- **WHEN** 原生插件同时提供技能和 `"hooks":"./hooks/hooks.json"`，声明与用户来源中的一条命令同名同内容
- **THEN** 加载只发布各自独立的声明，显式选择插件、调用技能或信任用户声明均不能授权插件命令。仅对合法触发且已单独获准的插件声明使用现有命令沙箱

#### Scenario: Ignore undeclared files and reject alternative syntax
- **WHEN** 插件根存在惯例 Hook 文件但未声明路径，或原生 manifest 改为声明路径数组、内联对象、越界路径或插件根变量
- **THEN** 缺省时不读取文件。非法显式值使整个插件失效，不尝试其他位置或更低优先级格式

#### Scenario: Refuse delegated approval from a plugin
- **WHEN** 受信的插件 PermissionRequest 返回批准文件修改或命令的结果
- **THEN** 此结果不能建立工具批准、委托或后续授权，不跳过必要的人工审批

### Requirement: Manual reload preserves the selected plugin and skill bindings

手动重载 SHALL 仅重读已接纳插件绑定的声明文件，并验证同一实际插件根、选定 manifest 原始内容与相对路径绑定仍有效。不得重新发现插件、导入启动时未纳入的来源、切换 manifest 或刷新任何技能及其资源权限。绑定、权限、预算或候选配置任一失败或提交前取消 MUST 放弃整批 Hook 变更，保留先前快照与授权状态并返回安全诊断。成功时与其他 Hook 来源一次发布，遵循相同的来源修订失效和宿主交接规则。

#### Scenario: Decline a manifest redirection during reload
- **WHEN** 已接纳的 manifest 被改为指向另一个合法声明文件，用户同时更新了项目 Hook 并请求重载
- **THEN** 不读取重定向目标，不发布项目或插件的部分变更。旧快照和技能目录保持，后续技能读取仍校验原有 manifest 绑定

#### Scenario: Replace only the declared hook content
- **WHEN** 已接纳绑定仍有效，仅声明内容改变，磁盘上另有新插件或技能
- **THEN** 成功重载只更新已接纳来源的 Hook 快照及相应授权状态，不发现新插件、扫描技能或改变已排队的附件
