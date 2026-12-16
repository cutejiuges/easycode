## MODIFIED Requirements

### Requirement: Completion offers only available explicit actions

TUI SHALL 为 `/` 提供已实现的 `/cache`、`/context`、`/compact`、`/effort`、`/skills`、`/hooks`、`/plugins`、`/tasks`、`/rename`、`/resume`、`/plan`、`/branch`、`/fork`、`/rewind`、`/status`、`/usage` 和可显式调用 Skill，为 `$` 仅提供可显式调用 Skill。`/plan`、`/branch`、`/fork`、`/rewind`、`/status` 和 `/usage` 的同名保留只作用于交互式 TUI。Skill SHALL 来自本会话冻结的展示目录，仅包含状态 available、user-invocable=true 的获胜条目；disable-model-invocation=true 不得排除合法手动调用。invalid、unsupported、shadowed、unavailable 和 model-only 条目 MUST NOT 成为可接受候选。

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

### Requirement: Candidate search and selection are deterministic

命令与 Skill 的名称匹配 SHALL 使用 ASCII 大小写无关查询，按完全匹配、前缀匹配、名称子序列、说明子串依次排序；只保留命中项。同一等级 SHALL 按内置命令优先、规范名称 ASCII 升序、来源身份升序稳定排序。空查询 SHALL 依相同类别及名称/来源次序提供全部候选。不使用时间、随机值、文件枚举顺序、历史调用次数或远端结果排序。

↑/↓ SHALL 在当前匹配列表循环选择；当编辑后的完整首词新近精确命中小写 `/status` 或 `/usage` 且光标在名称末尾，SHALL 将高亮移至该内置项。其他查询变化中仍命中的选择 SHALL 按稳定候选身份保留，否则选首项。目录或编辑目标改变时 SHALL 重新验证选择。无匹配项 SHALL 关闭候选，不吞掉普通 Enter、上下键或 Esc。

#### Scenario: Prefer a precise command name
- **WHEN** 查询与一个名称完全匹配，同时与其他名称前缀或说明命中
- **THEN** 完全匹配排第一，重复同样输入获得相同列表顺序

#### Scenario: Preserve a selected source under filtering
- **WHEN** 用户选择一个候选后继续输入，所选身份仍在结果中，未触发上述两个精确命中条件
- **THEN** 选择保持该候选；不再命中时选择新的首项

#### Scenario: Ignore discovery enumeration order
- **WHEN** 同一合法冻结目录以不同条目枚举顺序注入两个 TUI
- **THEN** 相同查询的候选、选择顺序和展示完全一致

#### Scenario: Align exact matches with the visible action
- **WHEN** 同时存在 `/status` 与合法的 `/status-report` 技能，用户在 `/sta` 高亮后者并继续输入至精确的 `/status`
- **THEN** 高亮移至 status，直接 Enter 打开状态面板。若用户在精确命中后主动移至 status-report 再按 Enter，则只填入所选技能，不执行查询或技能

## ADDED Requirements

### Requirement: Status and usage completion preserve local intent and focus

两个命令 SHALL 共用交互专属首词保留规则。Tab 只补全高亮项并保留原参数。普通 Enter 接受可见的内置候选时，按补全后的首词及原参数走一次正常分派，不能越过用户主动移动后的选择。没有可接受候选时只按真实小写首词识别这两个命令。大小写无关的候选匹配不改变直接提交的大小写语义。粘贴、Alt+Enter、Ctrl+J 和反斜杠续行沿用既有规则。

完整命令及其参数中的 `@` MUST NOT 启动文件发现或读取。接受状态候选本身不得启动附件准备，非空白参数在本地拒绝。无效参数或本地拒绝保留接受前的原稿和光标。合法打开时，若接受前已是完整对应命令，则消费命令。若首词经候选替换才成为该命令，则退出时按当前布局恢复接受前的草稿与字素光标。面板内按键不得交给命令或文件候选，流式输出和 resize 不重开旧候选。

保留首词意图的 `/rewind` 草稿 MUST 沿用普通正文或显式技能的既有语义。合法美元前缀技能仍可使用文件引用。两种 headless 路径 SHALL 保持现有技能和普通文本分派，不运行状态查询。

#### Scenario: Complete without losing the draft
- **WHEN** 用户在 `/sta` 上按 Tab，或在相同原稿上按普通 Enter 接受 status 候选后缩放并按 Esc
- **THEN** Tab 仅完成首词，直接在前缀上按 Enter 只打开一次面板，关闭后还原 `/sta` 及其光标且候选未重开

#### Scenario: Consume a submitted complete command once
- **WHEN** 用户直接提交 `/status`、在 `/usa` 通过 Tab 填入 `/usage ` 再按 Enter，或粘贴完整的 `/usage` 后独立按 Enter
- **THEN** 各自只打开一次对应页，关闭后编辑框为空，下一次 Enter 不重开面板，命令不加入输入回顾

#### Scenario: Separate completion matching from literal dispatch
- **WHEN** 用户对手工输入的 `/Status` 显式接受可见的 status 候选，或粘贴 `/Status` 后在候选受抑制时直接提交
- **THEN** 前者按已补全的 `/status` 打开一次面板，后者按原输入分派，不自动改写大小写或触发状态查询

#### Scenario: Keep rejected parameters out of file discovery
- **WHEN** 用户在 `/usa @src` 名称处接受 usage 内置候选，或单独编辑合法 `$usage @src`
- **THEN** 前者在命令分派时拒绝且保留原参数与原稿，不因接受内置候选准备文件，后者沿用技能输入的引用规则

#### Scenario: Preserve noninteractive and recalled intent
- **WHEN** 非交互宿主收到同名 slash 文本，或历史分支回填以 `/status` 开头的正文或技能调用且用户仍保留首词
- **THEN** 已有普通正文或技能分派保持有效，没有打开面板或新增外部控制事件
