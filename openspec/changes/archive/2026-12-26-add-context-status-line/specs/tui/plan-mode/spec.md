## MODIFIED Requirements

### Requirement: The composer offers explicit local planning controls

对于单行输入，`/plan` SHALL 进入 Plan，已在 Plan 时报告同一模式。`/plan off` SHALL 返回普通模式，已在普通模式时报告同一模式。`/plan review` SHALL 在空闲 Plan 会话中打开当前有效方案的本地审阅。其他参数、作为 `/plan` 参数的多行正文、没有有效方案或当前无法审阅的手动打开请求 MUST 在本地拒绝并保留草稿。当前焦点为没有弹层、补全选择或待提交操作的普通编辑器时，`Shift+Tab` SHALL 请求在这两个模式间切换并保留现有草稿、光标和输入历史。接纳的 slash 命令只消费命令草稿，无模型调用或聊天历史条目。

等待模式确认期间，普通编辑区 SHALL 冻结原草稿，拒绝编辑、粘贴、再次提交和会话交接，继续处理尺寸和既有控制消息。宿主只在收到匹配当前交互实例与请求的确认后更新模式。命令错误、忙碌拒绝或接纳前取消 MUST 保留当前已确认模式，并恢复操作前草稿、光标和 recall 位置。若由补全 Enter 触发，则以按键前的原稿为准。空闲待决时 Esc 和 Ctrl+C SHALL 请求取消模式控制，等待确定拒绝、接纳确认或控制流结束。已接纳的模式仍以关联确认显示。模式取消不得产生当前或下一回合的中断意图，已有活动回合、取消和退出继续使用原控制规则。

普通粘贴事件 MUST 仅编辑草稿。补全 Tab MUST 只填写命令名，普通 Enter 才走本地命令提交。问卷、审批、Hook 信任、历史及其他弹层保有其焦点和按键语义。用户 SHALL 能在普通编辑区通过纯文本识别 `Plan mode · read-only`，成功退出及新建或恢复交互会话时可在首次提交前识别 `Default`。普通编辑器只有在切换实际可用且空间足够时才显示 `Shift+Tab: switch mode`，有补全、活动工作、排队输入、交接或冲突控制时不能误导。模式控制待决时优先提示 `Esc: cancel mode change`，当前有效方案可审阅时优先提示 `/plan review`。较小布局优先保留输入区、模式短标签和必要操作，可缩短模式名以放下完整动作。不能用状态观察代替命令确认。独占弹层优先保持原焦点和操作提示，有额外空间时显示模式，退回编辑区后恢复完整模式提示。极小终端按现有宽高守卫裁剪，禁色不影响辨识或停止操作。

#### Scenario: Enter planning without submitting work

- **WHEN** 空闲的普通会话接受单行 `/plan`
- **THEN** 命令离开编辑器且出现 Plan Mode 状态；请求计数和输入历史不增加

#### Scenario: Switch with an unfinished draft

- **WHEN** 空闲普通编辑器中已有正文和非末尾光标，用户按 `Shift+Tab`
- **THEN** 接纳后模式更新，正文、光标和 recall 位置保持原样，直到用户主动提交

#### Scenario: Preserve focus in a plan question

- **WHEN** Plan Mode 下结构化问卷取得焦点，用户按 `Shift+Tab`
- **THEN** 问卷沿用返回行为，Plan Mode 保持；问卷关闭后才可能从编辑器切换

#### Scenario: Keep paste and busy commands local

- **WHEN** 用户粘贴 `/plan off` 或 `/plan review`、提交带无效参数的命令，或在有操作存续时尝试切换
- **THEN** 粘贴自身不触发切换或审阅，错误或忙碌拒绝保留草稿与原模式，不把该命令送给模型

#### Scenario: Preserve an edit across a delayed mode decision

- **WHEN** 用户从 `/pla off` 用补全 Enter 发起控制，结果延迟，窗口调整且用户粘贴文字或尝试打开恢复入口
- **THEN** 待决期间没有新草稿、模型提交或交接，实际拒绝恢复按键前的正文、光标和 recall，实际接受只消费原命令一次

#### Scenario: Cancel mode control without interrupting the next turn

- **WHEN** 空闲的待决控制收到 Esc 或 Ctrl+C，并分别在 owner 接纳之前及之后完成取消信号
- **THEN** 前者保持原模式和草稿，后者仍显示权威的已接纳模式；独立提交的下一回合不继承旧取消

#### Scenario: Show the effective mode after a handoff

- **WHEN** 用户恢复一份包含 Plan 正文的会话，或从 Plan 成功退出
- **THEN** 首次可提交输入前可识别当前 `Default`，保留既有转录阅读；迟到的旧宿主确认不得改变提示或草稿

#### Scenario: Show only actions that can be taken
- **WHEN** 编辑器先处于有足够空间的空闲状态，随后显示补全、存在排队输入或等待模式决定
- **THEN** 88×24 空闲可切换且没有审阅邀请时，即使模型名很长也可识别完整切换提示，补全和忙碌期间不提示切换，待决时能容纳则显示完整取消提示。观察消息不能确认切换或解冻草稿

#### Scenario: Reserve space for review before passive fields
- **WHEN** 用户有可审阅的方案与未完成草稿，模型名很长，终端从 88 列缩到只能容纳短模式和审阅入口
- **THEN** 宽屏可辨认 `Plan mode · read-only · /plan review`，窄屏保留 `Plan · /plan review`，不截断命令或自动消费邀请
