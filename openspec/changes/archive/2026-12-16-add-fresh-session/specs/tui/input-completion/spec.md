## MODIFIED Requirements

### Requirement: Completion offers only available explicit actions

TUI SHALL 为 `/` 提供已实现的 `/help`、`/cache`、`/context`、`/compact`、`/effort`、`/skills`、`/hooks`、`/plugins`、`/tasks`、`/rename`、`/resume`、`/plan`、`/branch`、`/fork`、`/rewind`、`/clear`、`/new`、`/status`、`/usage` 和可显式调用 Skill，为 `$` 仅提供可显式调用 Skill。`/help`、`/status` 和 `/usage` 只在交互聊天保留。`/resume`、`/plan`、`/branch`、`/fork`、`/rewind`、`/clear` 和 `/new` 按当前交互宿主启用的能力保留。Skill SHALL 来自本会话冻结的展示目录，仅包含状态 available、user-invocable=true 的获胜条目；disable-model-invocation=true 不得排除合法手动调用。invalid、unsupported、shadowed、unavailable 和 model-only 条目 MUST NOT 成为可接受候选。

内置命令 SHALL 优先占用同名 slash；同名 Skill SHALL 仍可在 `$` 列表发现。候选 SHALL 包含名称、简短说明，以及 Skill 的参数提示和不含绝对路径的来源；参数提示只供展示，不写入调用参数。不提供未实现命令。

插件候选 SHALL 使用完整 plugin:leaf 限定名，与 /plugins 和 /skills 来自所有策略、冲突及预算纳入后同一最终冻结目录，不提供裸名别名或冲突来源；Codex 有效策略禁止模型调用的合法手动项仍可补全。原有裸名 plugins Skill 仅在 $ 列表占用该名称，/plugins 为内置命令，/skills 选择这类保留名技能也必须填入 $name。总 Skill 候选仍最多 256 项，内置候选不得挤占 Skill 上限。

#### Scenario: Discover commands and manual skills
- **WHEN** 用户分别输入 `/` 与 `$`
- **THEN** 前者显示当前可用的内置命令及合法显式 Skill，后者只显示合法显式 Skill，包括禁止模型自行调用的条目

#### Scenario: Respect a broken winning source
- **WHEN** 同名低优先级 Skill 被非法高优先级来源遮蔽
- **THEN** 两种候选列表均不提供该低优先级 Skill，不重新选择来源

#### Scenario: Keep a colliding skill reachable
- **WHEN** 存在名为 cache 的可显式调用 Skill
- **THEN** `/cache` 只代表内置命令，`$cache` 代表该 Skill，两个列表均无同名歧义

#### Scenario: Discover qualified skills and plugin browser
- **WHEN** 用户分别查询 /plug、/qa: 与 $qa:
- **THEN** 可发现 plugins 内置命令与合法 qa 限定技能，manual-only 保持可见，禁用项不进入可接受候选

#### Scenario: Complete effort without hiding a skill
- **WHEN** 合法本地 Skill 名为 effort，用户浏览 /eff、$eff 或从 /skills 选择该 Skill
- **THEN** /eff 提供内置 effort，$eff 提供技能，/skills 选择填入 $effort；Tab 只填入，内置 Enter 只经正常命令路径查询一次

#### Scenario: Preserve arguments when accepting effort
- **WHEN** 草稿为 /eff status 或 /eff high extra，用户在名称区接受 effort 内置候选
- **THEN** 仅补全首词，保留全部参数；status 走同一查询，非法多参数仍安全拒绝且草稿保持，不生成参数候选或重复通知

#### Scenario: Discover tasks without hiding the colliding skill
- **WHEN** 合法可显式调用 Skill 名为 tasks，用户浏览 `/ta`、`$ta` 或从 `/skills` 选择该 Skill
- **THEN** slash 提供内置 tasks，dollar 提供该 Skill，`/skills` 选择填入 `$tasks`，原 256 项 Skill 上限保持

#### Scenario: Complete a tasks query through the existing command path
- **WHEN** 用户对 `/ta` 的 tasks 内置候选分别使用 Tab 和普通 Enter，或在 `/ta unexpected` 名称区接受该候选
- **THEN** Tab 只填入 `/tasks `，普通 Enter 只查询一次当前任务；既有参数完整保留，非法参数经本地命令校验拒绝，不向模型提交或重复查询

#### Scenario: Discover rename without hiding the colliding skill
- **WHEN** 合法可显式调用 Skill 名为 rename，用户浏览 `/ren`、`$ren` 或从 `/skills` 选择该 Skill
- **THEN** slash 提供内置 rename，dollar 提供该 Skill，`/skills` 选择填入 `$rename`；原 256 项 Skill 上限不变

#### Scenario: Complete rename through the normal command path
- **WHEN** 会话空闲且无等待输入，用户对 `/ren` 的 rename 内置候选使用 Tab 或普通 Enter，或在 `/ren Next iteration` 的名称区接受候选
- **THEN** Tab 仅填入命令词和原有分隔符规则要求的空格；无参数时普通 Enter 打开标题编辑器，不保存标题；带参数的普通 Enter 保留完整标题参数并沿用同一验证和接纳规则，不重复保存或提交给模型

#### Scenario: Discover plan without hiding the colliding skill
- **WHEN** 合法可显式调用的 Skill 名为 plan，用户浏览 `/pla`、`$pla` 或从 `/skills` 选择该 Skill
- **THEN** slash 提供内置 plan，dollar 提供该 Skill，`/skills` 选择填入 `$plan`，原 256 项 Skill 上限保持

#### Scenario: Complete plan through the existing command path
- **WHEN** 用户通过 Tab 或普通 Enter 接受 `/pla` 的内置 Plan 候选，或在 `/pla off` 的命令词上接受候选
- **THEN** Tab 只补全名称并保留参数，普通 Enter 经本地 Plan 命令规则请求一次状态或切换，错误不转换为模型输入

#### Scenario: Keep at signs in local plan arguments literal
- **WHEN** 在 TUI 编辑 `/plan @src` 或 `$plan @src`，且存在可显式调用的同名 Skill
- **THEN** 内置命令参数中的 `@` 不产生文件发现或读取，非法参数在本地拒绝；显式 Skill 的 `@` 按既有文件引用流程处理

#### Scenario: Discover status and usage without hiding manual skills
- **WHEN** 同时有可手动调用的 status、usage、qa:usage，用户用 slash、美元前缀或 `/skills` 选择
- **THEN** 两个裸 slash 优先内置查询，同名技能分别可用 `$status`、`$usage`，技能列表填入美元入口，限定插件名照常可选，技能总容量不变

#### Scenario: Discover help and the colliding Skill
- **WHEN** 冻结目录中存在用户可调用的 help 与 qa:help，用户在聊天输入中查询 `/hel`、`$hel` 和 `/qa:hel`
- **THEN** 可分别找到内置命令、手动 Skill 和限定插件 Skill。`/skills` 对可显式调用条目按实际调用拼写展示，选择裸名时显示并填入 `$help`，限定名仍为 `/qa:help`。原有禁用项、仅模型项和来源诊断不变，内置项不占用 Skill 名额

### Requirement: Candidate search and selection are deterministic

命令与 Skill 的名称匹配 SHALL 使用 ASCII 大小写无关查询，按完全匹配、前缀匹配、名称子序列、说明子串依次排序；只保留命中项。同一等级 SHALL 按内置命令优先、规范名称 ASCII 升序、来源身份升序稳定排序。空查询 SHALL 依相同类别及名称/来源次序提供全部候选。不使用时间、随机值、文件枚举顺序、历史调用次数或远端结果排序。

↑/↓ SHALL 在当前匹配列表循环选择；当编辑后的完整首词新近精确命中小写 `/status`、`/usage`、`/clear` 或 `/new`，对应内置命令已启用且光标在名称末尾，SHALL 将高亮移至该内置项。其他查询变化中仍命中的选择 SHALL 按稳定候选身份保留，否则选首项。目录或编辑目标改变时 SHALL 重新验证选择。无匹配项 SHALL 关闭候选，不吞掉普通 Enter、上下键或 Esc。

#### Scenario: Prefer a precise command name
- **WHEN** 查询与一个名称完全匹配，同时与其他名称前缀或说明命中
- **THEN** 完全匹配排第一，重复同样输入获得相同列表顺序

#### Scenario: Preserve a selected source under filtering
- **WHEN** 用户选择一个候选后继续输入，所选身份仍在结果中，未触发上述精确命中条件
- **THEN** 选择保持该候选；不再命中时选择新的首项

#### Scenario: Ignore discovery enumeration order
- **WHEN** 同一合法冻结目录以不同条目枚举顺序注入两个 TUI
- **THEN** 相同查询的候选、选择顺序和展示完全一致

#### Scenario: Align exact matches with the visible action
- **WHEN** 同时存在 `/status` 与合法的 `/status-report` 技能，用户在 `/sta` 高亮后者并继续输入至精确的 `/status`
- **THEN** 高亮移至 status，直接 Enter 打开状态面板。若用户在精确命中后主动移至 status-report 再按 Enter，则只填入所选技能，不执行查询或技能

#### Scenario: Align a newly typed fresh session command without overriding a later choice
- **WHEN** 用户逐字输入至精确的 `/new`，另有名称仍匹配的 `/new-feature` 技能
- **THEN** 此刻高亮内置 new。若随后主动改选 new-feature 再按 Enter，只填入技能，当前会话保持原状

### Requirement: File completion resolves the editable mention at the current cursor

文件 @ 补全 SHALL 在正文任意位置按当前光标的路径编辑区确定目标，共用显式文件引用语法；不得把命令/Skill 的首词限制扩大到文件，也不得改变 /、$ 的原有激活范围。目标 MUST 在字符和字素合法边界内，允许未闭合引号作为编辑中状态；email、转义、@@、行内/围栏代码不得激活。光标进入 #L 范围、引用之后或其他正文 MUST 不激活路径补全；已有范围与 token 外正文保留，不 fuzzy 修正范围。

精确内置命令的参数 SHALL 按原命令语义保持文字，文件目标识别前沿用共同内置命令的保留名判断。交互宿主已启用的专属命令（`/help`、`/status`、`/usage`、`/resume`、`/branch`、`/fork`、`/rewind`、`/clear`、`/new`、`/plan`）的参数同样不得开启文件搜索或规则读取，补全与提交使用同一个精确识别规则。保留原首词的历史草稿按 `tui/rewind` 感知正文或显式 Skill 意图，仍遵循文件语法中的跨宿主保留名限制。既有内置命令、256 项 Skill 容量、同名 Skill 的 $ 入口 MUST 保持。通过 `$name` 或插件限定名调用的合法 Skill 仍可在交互正文参数中明确附带文件。

#### Scenario: Complete a file in the middle of a multiline draft
- **WHEN** 用户在多行正文中间的 @src/ma 光标处选择 src/main.go，后面已有行范围及文字
- **THEN** 只替换目标路径，行范围、其他正文和合法字素光标保持，尾部不被覆盖

#### Scenario: Keep command and Skill targeting unchanged
- **WHEN** 用户编辑 text $review、/tmp/file 或 /review args 的参数区
- **THEN** 原 /、$ 补全仍不激活，只有满足独立文件语法的 @ 目标可以开启文件候选

#### Scenario: Keep local effort and compaction arguments literal
- **WHEN** 用户编辑或提交 /effort @src/main.go、/compact 保留 @src/main.go 或其他精确内置命令的参数
- **THEN** 不开启文件候选、不读规则或文件；effort 参数按原契约拒绝，compact 仍处理原 instructions，不新增附件

#### Scenario: Keep an effort-named Skill available with files
- **WHEN** 合法同名 Skill 通过 $effort @src/main.go 调用，且展示目录已包含完整 256 项 Skill
- **THEN** @ 目标仍可查询及在正式提交后准备，/effort 内置候选和全部 Skill 容量保持，技能选择不误执行本地设置

#### Scenario: Keep a title containing an at sign literal
- **WHEN** 用户编辑或提交 `/rename Review @src/main.go`、`/branch Review @src/main.go` 或 `/fork Review @src/main.go`，或在会话标题编辑器中输入相同标题
- **THEN** 不开启文件候选、不读规则或文件、不冻结附件；`@` 和余下标题按标题契约处理，合法的 `$rename`、`$branch`、`$fork` Skill 调用仍使用普通 Skill 输入的文件规则

#### Scenario: Keep file references available for a resume-named Skill
- **WHEN** 用户分别编辑精确内置 `/resume @src/ma` 和合法 Skill 调用 `$resume @src/ma`
- **THEN** 前者没有文件候选，普通提交时报告参数非法。后者按既有文件语义开启候选，正式提交时正常准备附件

## ADDED Requirements

### Requirement: Fresh session commands keep literal titles and original input intent

`/clear` 与 `/new` SHALL 只在支持交接的交互聊天保留。补全和帮助展示两个入口、可选标题及等价关系。合法同名技能在帮助、补全和 `/skills` 保留对应的 `$clear` 或 `$new`，限定插件名不变。两种 headless 输入仍按原正文和显式 Skill 规则处理。

在支持切换的交互聊天内，普通历史召回、历史分支回填和取回输入中原为正文或显式技能的 `/clear`、`/new` 首词 MUST 保留原意图，优先于新建命令和补全。正文按正文提交。显式技能通过当前来源重新准备，缺失或不可用时拒绝并保留草稿，不转成命令或正文。只编辑参数、移动光标或调整尺寸不解除保护，实际改掉首词才恢复常规分派。相邻同文折叠时保留最近一条的意图，不扩大输入历史预算。只有仍需原样发送确认的历史分支草稿沿用既有确认流程。

可见候选的 Tab 只填入。普通 Enter 按当前可见选择处理，选中内置命令时保留原后缀并提交一次，选中技能则只填入。列表被关闭、因空间不足不可见或候选已失效时，不得以旧选择或缩写发起新建，手输命令只识别精确小写首词。精确命令的后缀 SHALL 作为原始标题参数在本地校验，沿用 session/titles 的单行、控制字符、Unicode Zs 和 256 UTF-8 bytes 限制。省略或全 Zs 时不设标题。引号、@ 和标题末尾的反斜杠为字面内容。解码粘贴、Alt+Enter 与 Ctrl+J 只编辑。命令不得触发文件发现、附件准备、模型、输入队列或回顾。忙碌、无效标题、接管前取消或可恢复失败时，保留手工提交前或接受补全前的原始草稿、字素光标与回顾位置，旧候选不自动重开。错误为不回显非法参数的英文提示。

#### Scenario: Preserve a colliding skill and its file arguments
- **WHEN** 已启用手动技能 clear 和 qa:new，用户查询补全并编辑 `/clear 复核 @src` 或 `$clear @src`
- **THEN** 前者只校验标题，不查询文件，后者沿用技能和文件规则。插件技能仍可用 `/qa:new`，内置命令不占用任何技能名额

#### Scenario: Reject a control character before normalization
- **WHEN** 用户粘贴含尾部换行或 Tab 的 `/new`，之后独立按 Enter
- **THEN** 粘贴只更新草稿，提交报告本地错误并保留草稿，不创建默认会话

#### Scenario: Keep pre-completion text on cancellation
- **WHEN** 用户在 `/cle 新项目` 的名称区接受 clear 候选，随后取消或得知源忙碌
- **THEN** 至多发起一次新建请求，恢复 `/cle 新项目` 和接受前光标，未提交任何模型输入

#### Scenario: Never execute a hidden fresh candidate
- **WHEN** 用户在 `/cle` 名称区看到 clear 候选，随后按 Esc 关闭列表或缩小窗口使候选不可见，再按普通 Enter
- **THEN** 不依据旧高亮发起新建，沿用无可见候选的首词规则。输入完整 `/clear` 后的独立 Enter 仍可按本地命令处理

#### Scenario: Recall a formerly valid skill without starting a session
- **WHEN** 通过上下键召回已恢复线程中曾作为 Skill 提交的 `/new 原参数`，只修改参数后提交，当前没有可调用的同名技能
- **THEN** 显示本地技能错误并保留草稿，不向模型降级提交或新建线程。若最新一次相同正文原为普通对话，则召回按正文处理

#### Scenario: Take back an input with protected intent
- **WHEN** 已确认的历史正文以 `/clear` 开头，被返还后用户取回并再次提交
- **THEN** 仍按原正文意图处理，不重复要求历史分支确认，不触发新建命令

#### Scenario: Preserve protected input
- **WHEN** 历史分支回填以 `/new` 开头的原正文且仍保留首词意图，或非交互宿主收到同名输入
- **THEN** 前者按原确认规则提交正文，后者走原输入分派，均不切换会话
