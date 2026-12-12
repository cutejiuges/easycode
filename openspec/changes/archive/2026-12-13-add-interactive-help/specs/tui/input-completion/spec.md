## MODIFIED Requirements

### Requirement: Completion offers only available explicit actions

TUI SHALL 为 `/` 提供已实现的 `/help`、`/cache`、`/context`、`/compact`、`/effort`、`/skills`、`/hooks`、`/plugins`、`/tasks`、`/rename`、`/resume`、`/plan`、`/branch`、`/fork`、`/rewind` 和可显式调用 Skill，为 `$` 仅提供可显式调用 Skill。`/help` 只在交互聊天保留，`/resume`、`/plan`、`/branch`、`/fork` 和 `/rewind` 按当前交互宿主启用的能力保留。Skill SHALL 来自本会话冻结的展示目录，仅包含状态 available、user-invocable=true 的获胜条目；disable-model-invocation=true 不得排除合法手动调用。invalid、unsupported、shadowed、unavailable 和 model-only 条目 MUST NOT 成为可接受候选。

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

#### Scenario: Discover help and the colliding Skill
- **WHEN** 冻结目录中存在用户可调用的 help 与 qa:help，用户在聊天输入中查询 `/hel`、`$hel` 和 `/qa:hel`
- **THEN** 可分别找到内置命令、手动 Skill 和限定插件 Skill。`/skills` 对可显式调用条目按实际调用拼写展示，选择裸名时显示并填入 `$help`，限定名仍为 `/qa:help`。原有禁用项、仅模型项和来源诊断不变，内置项不占用 Skill 名额

## ADDED Requirements

### Requirement: Help dispatch respects the visible completion and submission result

交互聊天 SHALL 在输入准备前处理本地帮助。普通 Enter 在可见且可接受的候选中选择 help 时，按已补全的名称和保留的原后缀提交一次。若原首词恰为 `/help`，但当前高亮其他候选，MUST 按可见选择处理，不能优先打开帮助。选中技能仍只填入。Tab 只补全或按已有规则重开列表。不得借此变更与 help 无关的命令分派、排序或选中身份。

没有可接受候选时，只有精确小写首词 `/help` 才 SHALL 作为帮助命令。粘贴只编辑，显式换行和反斜杠续行优先。完整后缀仅含空白视为无参，非空白参数 SHALL 在本地报告不含原文的英文 `invalid_command`。精确命令后的 `@` 不得启动文件候选、读取规则或准备附件。路径、正文中间的命令词及 `/effort help` 等已有用法保持原语义。

成功打开帮助时 SHALL 只消费本次命令草稿，结束该次普通历史浏览并清空输入框，关闭后不回填命令、候选前缀或补全空格。失败时 SHALL 保留提交前的原始正文、字素光标及历史浏览位置，按当前尺寸排版。由候选触发的参数错误以接受候选前为准，旧候选不得自动重开。补全替换超限仍按原编辑契约原子拒绝。帮助及错误均不新增历史条目、不进入队列或模型。若 Plan 实施已接纳且正在等待启动，原保护规则优先。此时若能提交并识别出帮助意图，SHALL 在本地提示忙碌并保留原稿，不打开面板或回退到普通输入。

`/rewind` 回填及保留该意图的取回输入 SHALL 遵守 tui/rewind 的原样发送确认和首词保护。首词仍保留时，原正文或强制 Skill 意图优先于本地命令和补全。合法 `$help` 及限定 Skill 仍可附带文件。一次性 headless 与 stream-json MUST 保持原有正文或显式 Skill 分派。

#### Scenario: Do not submit an abandoned completion prefix
- **WHEN** 用户在 `/hel` 的 help 候选上按 Enter 打开帮助，随后按 Esc 再按 Enter
- **THEN** 输入框为空，不发送 `/hel`、不重新打开帮助，也不新增回顾条目。若第一步按 Tab，只填入 `/help `

#### Scenario: Respect an explicitly selected Skill over an exact spelling
- **WHEN** 输入框内是 `/help`，用户已将可见高亮移至合法 Skill `/helper` 并按普通 Enter
- **THEN** 仅填入 `/helper `，不打开帮助也不加载技能。若在原 `/help` 上先关闭候选再提交，则只打开帮助

#### Scenario: Use the chosen help entry when editing a different name
- **WHEN** 用户将光标移到其他命令的名称内，明确选中可见的 help 候选并按普通 Enter
- **THEN** 提交 help 并按保留的后缀校验，不执行替换前的命令。仅空白后缀时打开帮助并清空本次命令

#### Scenario: Reject malformed arguments locally
- **WHEN** 用户提交 `/help @src/ma`，或在 `/hel bad` 的名称区用 Enter 接受 help
- **THEN** 两者均报告英文命令错误，保留各自提交前的正文和光标，没有附件读取或模型调用。精确 `/help` 的参数不产生文件发现，`/hel bad` 不变成 `/help bad`

#### Scenario: Keep protected and non-interactive inputs out of help
- **WHEN** 历史分支回填了原正文或显式 Skill `/help`，或一次性 headless 和 stream-json 收到同名输入
- **THEN** 回填未编辑时仍需确认，首词未变时按原意图处理。非交互输入照常分派，不打开帮助。普通 `$help @src/main.go` 仍按技能与文件规则准备
