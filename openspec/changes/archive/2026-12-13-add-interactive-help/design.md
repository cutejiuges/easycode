## Context

现有用户入口见 `docs/roadmap/capability-status.md`。P5 已有补全、会话分支、计划审阅、问卷和任务展示。用 `/con` 能发现命令，却无法从中了解 Esc 何时取回输入、何时停止，或怎样显式调用与内置命令同名的技能。完整宿主的 14 个拼写包括 `/fork` 别名。详情见 [提案](proposal.md)。

### 选题依据

| 候选 | 已有基础 | 仍需解决的依赖 | 本阶段判断 |
| --- | --- | --- | --- |
| P5 交互帮助 | 首词补全、冻结目录、焦点和终端宽高预算 | 展示与真实按键一致、保护输入 | 优先，用户可立即查阅现有能力 |
| P5 费用面板 | `internal/tui/cache.go` 已展示最近用量的值或状态 | 模型定价来源、混合缓存费用和累计范围 | 独立定义计量后再做 |
| P3 后台命令 | 前台 Exec 和有界输出 | 进程句柄、stdin、沙箱和退出所有权 | 需单独验证进程生命周期 |
| P6 MCP 和 P7 子代理 | `internal/extension/mcp/mcp.go` 与 `internal/subagent/control.go` 为预留接口 | 工具发现与信任、子线程接管与回收 | 不在帮助中显示未接入的能力 |

### 参考实现与取舍

核对本地只读快照。Claude Code 2.1.88 使用 `a8a678c` 下的 `restored-src/src/`，Codex 使用 `48056df0e4` 下的 `codex-rs/tui/src/`。行号对应这两个快照。

| 参考路径 | 源码行为 | EasyCode 的选择 |
| --- | --- | --- |
| Claude `commands/help/{index.ts,help.tsx}`、`components/HelpV2/HelpV2.tsx` 26–60、69–104、138–156 | 本地组件接收当前命令，默认 General，区分内置与自定义，过滤隐藏项。处理函数不使用参数 | 保留三页，第三页展示实际可调用的 Skills。沿用本地无参命令的严格校验，不引入 `/h`、`/?` 或通用 `--help` 语法 |
| Claude `components/HelpV2/Commands.tsx` 27–64、`components/design-system/Tabs.tsx` 83–84、125–170、296–305 | 列表只读，依据高度控制可见数量。页头和列表有两层焦点，向下进入列表，首项向上回页头 | 保留只读浏览。EasyCode 单层导航，切页始终可用，避免空列表、窄屏或目录错误卡住焦点 |
| Claude `hooks/useTypeahead.tsx` 1136–1147、`utils/suggestions/commandSuggestions.ts` 503–538、`screens/REPL.tsx` 3312–3362、3521–3532 | Enter 使用选中建议，空闲直接提交清空命令和光标，另行暂存的输入独立恢复。手输命令可进入历史 | 成功消费本次命令，失败恢复接受前的原稿。沿用现有普通输入历史和回填保护，帮助不写历史 |
| Claude `screens/REPL.tsx` 3160–3194、`utils/handlePromptSubmit.ts` 227–252、313–350、`utils/processUserInput/processSlashCommand.tsx` 581–612 | 活动回合的即时路径有条件，help 没有声明 immediate。部分界面可生成本地命令记录 | 帮助直接使用已冻结数据，活动时也可立即阅读，不入队、不发起采样、不写转录 |
| Claude `components/PromptInput/PromptInput.tsx` 854–860、1688–1696 及同目录 `PromptInputFooter.tsx` 121–137，`components/HelpV2/General.tsx` 16 | 按编辑结果为问号切换页脚，Esc 先关闭。普通页脚会避让候选和高优先级提示，General 复用快捷键视图 | 复用说明，触发改为明确的单键事件，禁止从草稿结果推测 |
| Codex `bottom_pane/chat_composer.rs` 4040–4083、6755–6854、8101–8122，`bottom_pane/chat_composer/slash_input.rs` 315–327、343–349、494–505 | 空输入且无粘贴时触发，任务进行中可保持。弹窗记住选中身份，Enter 使用可用选中项 | 跟随当前高亮，保持现有确定性排序。Tab 仍只填入或重开。该快照没有同名 `/help` 命令 |
| Codex `bottom_pane/shortcut_overlay.rs` 192–255、464–476，`shortcut_help.rs` 28–79，`bottom_pane/chat_composer/status_surface_tests.rs` 978–1075 | 按实际绑定与状态说明操作，列宽不足时减少列数、优先保留关闭提示。测试核对输入区及光标位置 | 按 EasyCode 的实际键义和行预算裁剪，速查期间只有一处关闭提示，保留输入和队首 |
| Codex `app/composer_hints_tests.rs` 180–243、`bottom_pane/mod.rs` 3137–3163 | Esc 先关闭速查，回看位置与其他通知保持，高优先级交互使用自己的 Esc | 保护历史阅读锚点、未读提示和队列。沿用 EasyCode 当前的单次定向取消与退出规则 |

## Goals / Non-Goals

- 完整帮助页独占普通按键，轻量速查允许用户接着输入。两者只使用当前会话已有的事实，不创建后台任务。
- 产品类比限于已实现的入口和键义。比如 Shift+Tab 只在符合条件的聊天编辑器中切换 Plan，在帮助页中切换到上一页。
- 不引入通用命令框架、二次搜索、可配置键位、键盘图、自动发现或联网文档。保留已有补全搜索、`/effort help`、CLI 和非交互分派。

## Decisions

### 1. 投影同一份命令目录

在 `internal/tui/completion.go` 的内置候选中加入 help，保留既有排序、查找、字节预算和 256 项 Skill 额度。以 `isHostSlashName` 统一标记交互专属裸名。跨宿主 `domain.IsReservedSkillSlashName` 还被 `internal/extension/skill/local.go` 和文件解析使用，扩大它会改变非交互同名技能与受保护正文的解释。

- `NewModel` 按会话提供的模式能力构造初始目录。`chat_shell.go` 的 `mount` 仅在具备交互选择器宿主时启用切换能力并重建目录。读取最终发布的 `completionCatalog.entries`，不能写死命令总数。切换会话后只取新实例的目录，打开帮助不复扫来源。
- 目录已按类型和名称排序，按类型分段。Commands 与 Skills 只为可见范围构造行。目录有效但没有用户可调用项时仅 Skills 显示空态。`WithSkills` 构建失败时整个目录可能为空指针，两张目录页均提示不可用，仍可手输命令进入 General。不得从未筛选的 `model.skills` 拼出替代目录。
- `skills.go` 的 `skillInvocationText` 已按同名保留决定前缀，而 `renderSkills` 目前固定显示斜杠。提取不含插入空格的调用拼写，供帮助与 `/skills` 的可调用行共用，编辑时再补分隔符。保留 `/skills` 的不可用、仅模型、被遮蔽及来源诊断。帮助只展示补全允许的手动项。插件限定名完整保留。
- 沿用 `file_completion.go` 的 `findFileMentionTarget` 对精确宿主命令的判断。`/help @src` 无文件发现，`$help @src` 沿用普通流程。用户先前编辑普通正文或不完整首词产生的独立工作仍按原生命周期结算。

### 2. 先确认本次选择，再决定是否消费草稿

`completion_state.go` 的 `refreshTarget` 在筛选后保留仍有效的选中身份。完全匹配排在首项也不能据此推断选中首项。`model.go` 的部分精确命令和交接判断早于通用候选处理。处理涉及 help 的冲突时按以下次序执行，保持其他入口原有顺序。

1. 保留已有独占焦点、等待状态、粘贴、显式换行、反斜杠续行和分支标题例外。保护 `/rewind` 及取回输入的原始首词意图，不能绕过原样发送确认。`composer_history.go` 的普通历史召回仍按原文本规则处理。
2. 只有普通 Enter 和当前可见、可接受的候选参与选择。以当前目标与高亮身份为准。原稿是 `/help` 但高亮 `/helper` 时交给原技能补全，只填入。若在其他名称中高亮 help，则避免原精确命令提前执行，复用已有候选替换、上限和后缀处理。无候选或已抑制时仅精确小写首词命中。不得为了此判断重新排序或改变无关命令的键义。
3. 手输和候选共用一次本地校验。使用 `SplitInputHead` 保留的整个后缀，纯空白通过。候选替换超限沿用已有的原子拒绝。参数失败时按需用 `restoreComposer` 还原按键前的原稿、字素光标和历史位置，针对原目标抑制自动重开，允许后续主动 Tab。英文反馈不包含输入内容。
4. 成功打开时使用现有 `composer.clear` 一次性清空本次命令和临时补全内容，结束普通历史浏览，不增加历史条目。退出时不再次写入编辑器。原设计若恢复 `/hel` 且抑制补全，下一次 Enter 有机会把前缀交给模型。此处不沿用 Skills 浏览面板的成功恢复分支。

### 3. 按可见焦点决定按键归属

在 `internal/tui/help.go` 实现小型值状态，记录当前界面、页签和三个页内位置。关闭为零值，速查与完整帮助互斥。展示函数可放在 `help_view.go`。沿用 `chat_focus.go`、`model.go` 的统一路由，不设置全局键表、回调注册或独立事件循环。

| 当前界面或状态 | 输入 | 处理 |
| --- | --- | --- |
| 已关闭的会话、交接、问卷、Hook 信任、审批 | 任意 | 原界面优先。阻塞交互临时覆盖完整帮助，解除后恢复原页。速查失去焦点则收起 |
| 提交、取回、模式切换待决、取消清理、Plan 实施接纳后等待启动 | `?` 或帮助提交 | 不进入帮助。原来可编辑的输入仍按字面编辑，原来冻结的仍冻结。若启动保护中允许提交且识别出帮助意图，本地提示忙碌并保留原稿，不能退回普通模型输入 |
| 空稿速查可用 | 单个非粘贴、非 Alt 的 ASCII 问号 | 切换速查。只看当前解码事件，删除、召回、取回和粘贴后的文本不触发 |
| 速查 | Esc 或再次单按问号 | 只收起，在通用 Esc 清理 effort 通知及队列取回之前消费 |
| 速查 | 其他按键或非空粘贴 | 先收起，再由原输入路径处理一次，包括首字符、换行、导航与 Ctrl+C。空粘贴仍无操作 |
| 帮助页 | Tab、Shift+Tab、左右键 | 循环切页，不发模式请求。空态和失败态也能切页 |
| 帮助页 | 上下键、翻页、Home、End | 有可辨条目才在页内移动。Ctrl+O、Enter、正文与粘贴不下传 |
| 帮助页 | Esc 或空闲 Ctrl+C | 只关闭面板。速查的空闲空稿 Ctrl+C 仍按普通编辑器退出 |
| 两种界面 | 活动 Ctrl+C | 收起帮助，交给 `handleCancelKey` 以已有 turn 或独立压缩身份定向取消一次，保留原有去重和清理反馈 |

`chatComposerEditable` 没有排除 `planReview.starting`，而 `handleKey` 在该阶段保护 Esc 和 Ctrl+C。帮助入口须同时判断启动保护，不能产生按 Esc 退不出的速查。反向处理 `projectPlanReviewOffer` 时，完整帮助由焦点判定挡住自动审阅，速查须显式参与既有浮层判断。保留有效候选供之后手动 `/plan review`，关闭帮助不重放通知。会话故障和宿主切换继续由现有 owner 处理。

### 4. 视图、提示与空间分配

普通终端下的 Commands 示例，选择标记表示阅读位置。底部操作提示只列当前界面接受的键。

```text
EasyCode Help     General   [Commands]   Skills

  /context                    Inspect context budget
  /effort [level|auto|reset]  Set next operation reasoning effort
> /help                       Show help and shortcuts
  /hooks                      Browse command hooks

Tab/Shift+Tab  switch   Up/Down  browse   Esc  close
```

- General 使用分组的聊天快捷键说明，速查取其中最常用的条目。以现有可用操作决定内容，说明 Esc 在补全、队列和活动中的优先级，Ctrl+C 空闲退出及活动停止，Ctrl+R/D 只处理返还输入，Ctrl+T 有任务时展开，Shift+Tab 在无补全且空闲时切换模式。条件项用固定位置或语义身份保证刷新后仍在原项。页面导航键单独展示。
- 三页各自保存浏览项，缩放按条目重新计算可见范围与页步长。复用 `safeCompletionText` 的有界转义及显示列宽裁剪。窄屏先保留实际调用名、当前页、选择标记和退出方式，压缩参数与说明。极小窗口只提示扩大窗口，保留位置和退出键。所有外部来源只用冻结目录中的安全标识。
- 使用 `chat_space.go` 的共享预算。先为输入区、模式、固定状态和队列留行。将 `input.go` 的队列行数与文案渲染分开，按同一份可见条数、汇总和提示行计算，避免为判断问号是否可用而反复转义整条队列。提示采用原输入区提示行，换文案不增加行高，不从 `composerChatRows` 递归调用空间判定。
- 宽度至少 24 列且固定区域扣除后至少剩两行时才启用。宽屏保留发送和换行提示，完整追加 `? for shortcuts`。紧凑布局可用 `? help | Ctrl+J newline`，General 提供全部换行方式。禁止把发现提示截成半句。打开速查后替换发现提示，保持一个可见的关闭提示和 `/help` 入口，如 `Esc close | /help`。同步调整队列提示，宽屏的 `Up/Esc` 和窄屏的 `Esc edit` 都不能继续宣称 Esc 会取回。关闭恢复当前状态对应的提示。
- 速查只占两至六行。按实际可读列数安排内容，空间充足时给主线保留至少一行。速查占用在 `auxiliaryLayout` 和 `transcriptHeight` 中共用一次计算，任务、effort、主线各自只使用剩余额度。保持输入光标可见和任务展开选择。尺寸、状态或焦点变化后在 Update 收起不可见速查，View 只读。普通流式更新不会无故关闭或重开帮助。

### 5. 防止帮助按键触发正文查询

`Model.Update` 在非 resize 的消息后调用 `scheduleHydration`，还可能结束 `main.awaitingProjection` 并再次查询。`transcript_hydration.go` 根据可见锚点选择尚未读取的正文，可能发送 `ReadTranscriptBody`。因此只检查面板自身是否返回空命令会漏掉公共处理产生的读取。

- 在当前消息的按键处理结果中区分「仅由帮助消费」与「继续原操作」。该信号只在本次更新内有效，不通过渲染文字、返回命令是否为空或更新后的开关状态推断。打开、翻页、无效按键和关闭都可能需要保护，参数错误也属于本地处理。
- 仅由帮助消费时保留必要的内存排版和候选失效，跳过该消息触发的主线补读及交接结算。不能按“帮助可见”整体暂停 Update。真实控制事件、已有查询结果、传递给原处理者的输入、活动取消和退出仍走原有调度与清理。新增可见正文留到正常导航或事实更新，再由既有 owner 按预算读取。
- 面板翻页不调用主线的 `navigateTranscript`，不重置 `reading.detached`、源锚点或 `newContent`。缩放或主线内容变化时沿用 `transcriptViewport.restore` 与原有淘汰提示。退出时不能用打开前的整份转录快照覆盖在途进展。

## Risks / Trade-offs

- 同名技能和首字符问号改变使用习惯。文档注明 `$help` 和显式粘贴。保护基于终端已解码的事件，不承诺辨认缺少粘贴标记的逐键输入。
- 当前帮助只说明条件，最终可执行性仍由现有命令准入决定。无需新增忙碌状态查询、权限判断或能力探测。
- 脚本预算已满。复用现有 Go 场景和原生终端驱动，不新增常驻脚本、进程矩阵或快照集合。

## 验证与回退

按 [任务清单](tasks.md) 分别验证高亮与输入语义、回看与读取次数、双 Provider 请求等价和真实终端恢复。测试必须先证明相关界面确实打开，再比较副作用。原生 PTY 驱动直接装配聊天 Model，不能据此断言已挂载完整会话切换目录。

无需存储或配置迁移。回退时整体撤销帮助相关的 TUI、测试、文档和规格改动，既有会话保持原样。
