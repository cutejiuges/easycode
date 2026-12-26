## MODIFIED Requirements

### Requirement: Completion offers only available explicit actions

TUI SHALL 为 `/` 提供已实现的 `/help`、`/changes`、`/diff`、`/model`、`/cache`、`/context`、`/compact`、`/effort`、`/skills`、`/hooks`、`/plugins`、`/tasks`、`/rename`、`/resume`、`/plan`、`/branch`、`/fork`、`/rewind`、`/clear`、`/new`、`/status`、`/usage` 和可显式调用 Skill，为 `$` 仅提供可显式调用 Skill。`/help`、`/changes`、`/diff`、`/model`、`/status` 和 `/usage` 只在交互聊天保留。`/model` 在单目标和命名配置下均可发现，临时忙碌不移除命令。`/resume`、`/plan`、`/branch`、`/fork`、`/rewind`、`/clear` 和 `/new` 按当前交互宿主启用的能力保留。Skill SHALL 来自本会话冻结的展示目录，仅包含状态 available、user-invocable=true 的获胜条目；disable-model-invocation=true 不得排除合法手动调用。invalid、unsupported、shadowed、unavailable 和 model-only 条目 MUST NOT 成为可接受候选。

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

#### Scenario: Discover review and a skill with the same name

- **WHEN** 交互目录同时包含内置审阅、可手动调用的裸名 changes 和插件限定名 qa:changes
- **THEN** 补全和帮助的 Commands 显示 `/changes`，Skills 与 `/skills` 对相应条目使用 `$changes` 和 `/qa:changes`，不挤占 Skill 容量

#### Scenario: Discover the workspace review alongside a colliding skill

- **WHEN** 普通交互聊天有可手动调用的 diff 和 qa:diff，用户查看命令补全、帮助及 `/skills`
- **THEN** Commands 和 slash 候选以 `/diff` 表示工作区审阅，并与 `/changes` 区分。技能展示与填入分别使用 `$diff` 和 `/qa:diff`，内置命令不占 Skill 容量。目录展示不探测 Git，临时忙碌不移除命令

#### Scenario: Discover model selection and its colliding skills
- **WHEN** 交互宿主使用单目标配置，冻结目录中有可手动调用的 model 与 qa:model
- **THEN** 命令补全和帮助的 Commands 展示 `/model`。技能补全、帮助的 Skills 和 `/skills` 分别使用 `$model` 与 `/qa:model`，选择技能只填入对应拼写，不减少技能容量

### Requirement: Candidate search and selection are deterministic

命令与 Skill 的名称匹配 SHALL 使用 ASCII 大小写无关查询，按完全匹配、前缀匹配、名称子序列、说明子串依次排序；只保留命中项。同一等级 SHALL 按内置命令优先、规范名称 ASCII 升序、来源身份升序稳定排序。空查询 SHALL 依相同类别及名称/来源次序提供全部候选。不使用时间、随机值、文件枚举顺序、历史调用次数或远端结果排序。

↑/↓ SHALL 在当前匹配列表循环选择；当编辑后的完整首词新近精确命中小写 `/changes`、`/diff`、`/model`、`/status`、`/usage`、`/clear` 或 `/new`，对应内置命令已启用且光标在名称末尾，SHALL 将高亮移至该内置项。其他查询变化中仍命中的选择 SHALL 按稳定候选身份保留，否则选首项。目录或编辑目标改变时 SHALL 重新验证选择。无匹配项 SHALL 关闭候选，不吞掉普通 Enter、上下键或 Esc。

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

#### Scenario: Select the exact local review command

- **WHEN** 已高亮其他仍匹配的候选，用户刚输入完整小写 `/changes` 且光标在名称末尾
- **THEN** 可见高亮移到该内置命令，之后仍可手动改选

#### Scenario: Align a typed diff command while preserving a deliberate later selection

- **WHEN** 用户高亮仍匹配的 `/diff-tool` 后将首词补足为小写 `/diff`，光标停在词尾
- **THEN** 选中内置项。随后主动改选 `/diff-tool` 再按 Enter 只填入技能，不启动审阅或加载技能

#### Scenario: Keep an intentional selection after typing model
- **WHEN** 输入完整 `/model` 时另有匹配的 `/model-check` 技能
- **THEN** 先高亮内置项。用户再主动选中该技能并按 Enter 时，只填入技能，不打开模型选择或提交输入

### Requirement: Completion respects modal focus paste and cancellation

审批、问卷、Hook 信任及浏览、Skills 列表、Plugins 列表及详情、上下文/缓存面板、模型选择及其确认与交接、工作区差异列表及详情（含加载和刷新）、任务完整清单面板、会话标题编辑及保存等待、transcript 浏览、提交/取回等待、取消清理期间 SHALL 保留各自的独占输入焦点；补全不可见且不得处理它们的按键。普通聊天中候选可见时 Esc SHALL 仅关闭候选，保持草稿、光标、历史、输入队列与活动 turn 不变；相同名称未编辑时，流式事件或 resize MUST NOT 立即重开候选。关闭后独立 Esc SHALL 沿用现有取回/停止语义。普通 Ctrl+C SHALL 沿用活动 turn 的停止及空闲退出规则，不被补全吞掉。

显式标识为 paste 的事件 SHALL 先作为整体文本插入，内含 Tab、Enter、Esc、Ctrl+C 均不得接受候选、提交或取消。因该粘贴形成的当前目标 SHALL 暂不自动弹出候选，直到后续独立名称编辑或显式 Tab 请求；后续独立 Enter SHALL 直接执行现有提交规则，不将已粘贴文字改为相似候选。

#### Scenario: Dismiss while a turn and queue are active
- **WHEN** 有活动 turn、queued 输入及可见候选，用户按 Esc
- **THEN** 仅候选关闭；后续流式增量不重开它，再次 Esc 才按现有规则取回队列

#### Scenario: Isolate approval input
- **WHEN** 候选显示期间出现审批或问卷
- **THEN** 候选失去焦点且不可见，Tab/Enter/方向键/粘贴只由该独占界面处理

#### Scenario: Paste a command as literal text
- **WHEN** 候选打开时粘贴含换行、Tab 和控制字符的命令文本
- **THEN** 仅进行既有有界原子插入，内部按键无行为，后续独立 Enter 不接受旧候选

#### Scenario: Stop directly with control C
- **WHEN** 可见候选期间有活动 turn，用户按 Ctrl+C
- **THEN** 定向停止当前 turn，等待唯一 owner 完成清理，不先要求关闭候选

#### Scenario: Keep plugin navigation exclusive
- **WHEN** 从可见补全进入 /plugins 的列表或详情
- **THEN** 补全关闭且不处理面板按键，Esc 返回保持打开前草稿，流式事件不重开旧候选

#### Scenario: Preserve the actual pre completion command draft
- **WHEN** 用户以 Enter 接受 /plug 的 plugins 内置候选，再从插件面板取消，期间发生 resize
- **THEN** composer 恢复原 /plug 正文与光标，保持当前窗口布局，不保留补全附加空格、提交输入或自动重开候选

#### Scenario: Preserve exclusive task panel focus and the actual draft
- **WHEN** 用户以 Enter 接受 `/ta` 的 tasks 内置候选，在任务面板导航、接收更新和 resize 后取消返回
- **THEN** 补全不处理面板按键，composer 恢复原 `/ta` 正文与光标并采用当前布局，不保留接受时附加的空格、不提交输入也不自动重开旧候选

#### Scenario: Preserve exclusive rename editor focus and the original draft
- **WHEN** 空闲且无等待输入的会话中，用户以 Enter 接受 `/ren` 的 rename 内置候选，在标题编辑器内输入文字并取消
- **THEN** 补全不处理编辑器按键，composer 恢复原 `/ren` 正文与光标，保持候选关闭，取消没有保存标题或提交输入

#### Scenario: Do not deliver review navigation to completion

- **WHEN** 用户在可见候选上打开工作区差异，加载中粘贴含控制字符的文本，在详情按方向键、返回并缩放
- **THEN** 按键和粘贴只交给当前焦点，旧候选不会接受按键、自动重开或修改草稿

### Requirement: File completion resolves the editable mention at the current cursor

文件 @ 补全 SHALL 在正文任意位置按当前光标的路径编辑区确定目标，共用显式文件引用语法；不得把命令/Skill 的首词限制扩大到文件，也不得改变 /、$ 的原有激活范围。目标 MUST 在字符和字素合法边界内，允许未闭合引号作为编辑中状态；email、转义、@@、行内/围栏代码不得激活。光标进入 #L 范围、引用之后或其他正文 MUST 不激活路径补全；已有范围与 token 外正文保留，不 fuzzy 修正范围。

精确内置命令的参数 SHALL 按原命令语义保持文字，文件目标识别前沿用共同内置命令的保留名判断。交互宿主已启用的专属命令（`/help`、`/changes`、`/diff`、`/model`、`/status`、`/usage`、`/resume`、`/branch`、`/fork`、`/rewind`、`/clear`、`/new`、`/plan`）的参数同样不得开启文件搜索或规则读取，补全与提交使用同一个精确识别规则。保留原首词的历史草稿按 `tui/rewind` 感知正文或显式 Skill 意图，仍遵循文件语法中的跨宿主保留名限制。既有内置命令、256 项 Skill 容量、同名 Skill 的 $ 入口 MUST 保持。通过 `$name` 或插件限定名调用的合法 Skill 仍可在交互正文参数中明确附带文件。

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

#### Scenario: Do not look up files in a review command

- **WHEN** 编辑 `/changes @src/file` 或 `$changes @src/file`
- **THEN** 前者不查询工作区或规则文件，提交时本地拒绝参数。后者在该 Skill 可用时仍遵循既有附件语义

#### Scenario: Keep workspace review arguments literal

- **WHEN** 分别编辑 `/diff @src/file` 和可调用的 `$diff @src/file`、`/qa:diff @src/file`
- **THEN** 前者不发现文件、不读规则，提交时在本地拒绝。后两者沿用现有引用和附件准备规则

#### Scenario: Keep profile arguments out of file discovery
- **WHEN** 用户分别编辑 `/model @src` 和可调用的 `$model @src`
- **THEN** 前者不启动文件发现或读取，提交时在本地拒绝。后者仍按技能和文件引用规则处理

## ADDED Requirements

### Requirement: Model selection respects local submission and protected first words

普通 Enter SHALL 按当前可见且可接受的候选分派，选中内置项时保留完整后缀并只提交一次。没有可接受候选时仅识别精确小写首词 `/model`。Tab 只补全首词，不补全配置名。粘贴、显式换行及反斜杠续行遵守既有编辑规则。无参、保留词 `current` 与单个配置名按 `tui/model-selection` 在本地处理。非法参数和未知名称不得回退为技能或正文。命令及其错误不得进入输入回顾、队列、附件准备、模型或输入 Hook。

忙碌拒绝、参数错误、取消或可恢复失败 SHALL 保留普通提交前的正文、字素光标和回顾位置。通过候选提交时以接受前为准。返回时按当前尺寸排版，不自动重开旧候选。`/model` 确认被更高优先级的焦点抢占时，取消旧选择并按 `tui/model-selection` 保留有效回执。相同按键不得同时应用于确认页和源交互。

普通召回、历史分支回填与取回输入中原为正文或显式 Skill 的 `/model` 首词 MUST 保留原意图，优先于命令和补全。仅编辑参数不解除保护，相邻同文折叠保留最近意图。仍需原样发送确认的草稿沿用 `tui/rewind`。原显式 Skill 按当前来源重新准备，不可用时拒绝且保留草稿。实际改变首词后恢复普通分派。一次性 headless 与 stream-json 仍按正文和显式技能规则处理。

#### Scenario: Cancel a completed selection without losing the draft
- **WHEN** 用户在 `/mo lab` 的名称处选择 model 并按普通 Enter，调整窗口后取消
- **THEN** 只进入一次目标确认。原稿恢复为 `/mo lab` 且光标位置不变。若最初按 Tab，则只补全为 `/model lab`

#### Scenario: Ignore an old match
- **WHEN** 用户关闭 `/mo` 的候选或缩小窗口至候选不可见，随后按普通 Enter
- **THEN** 不因先前高亮打开模型选择。粘贴的完整命令也须另行手动提交

#### Scenario: Respect an earlier use of the same word
- **WHEN** 召回原正文 `/model current`，或取回原显式技能 `/model lab` 并只改参数
- **THEN** 前者仍按正文处理。后者只准备原技能，技能缺失时保留原稿。两者都不查询或切换配置

#### Scenario: Leave noninteractive routing intact
- **WHEN** 一次性 headless 或 stream-json 收到 `/model lab`
- **THEN** 仍按已有显式技能或普通输入规则处理，不打开选择器、不创建额外会话
