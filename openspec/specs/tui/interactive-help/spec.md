# tui/interactive-help Specification

## Purpose

让用户在聊天终端中查询当前会话实际提供的快捷键、内置命令和可显式调用的技能，保护正在编辑的草稿及进行中的操作，并使帮助内容与输入提示保持一致。

## Requirements

### Requirement: Interactive help provides a read-only guide

普通交互聊天的编辑框可接受命令时，用户 SHALL 能提交无参 `/help` 立即打开本地只读帮助，空闲及普通活动回合均可使用。快速连续提交按当前可见焦点逐个处理，打开后不重复派发。成功和失败后的输入框状态遵守 tui/input-completion。每次打开默认显示 General，另有 Commands 和 Skills。Tab 或右键切至下一页，Shift+Tab 或左键切至上一页，两端循环。每页可用上下键逐项、PageUp/PageDown 按可见项数、Home/End 到首尾浏览。切页再返回 SHALL 保留本次各页的浏览项。空列表、目录不可用或窗口过小时仍可切页和关闭，列表不可辨时不能暗中改变浏览项。Esc 关闭。普通 Enter、粘贴和其他编辑按键 MUST NOT 填入、执行、批准、切换工作模式或改动聊天草稿。

#### Scenario: Read help without executing a command
- **WHEN** 用户提交 `/help`，从 General 进入 Commands，定位到 `/compact` 并按 Enter、切页再返回
- **THEN** 仍可看到原浏览项，未执行压缩，Shift+Tab 只切换页面，原工作模式保持

#### Scenario: Return to the empty composer after a successful command
- **WHEN** 用户在活动回合打开帮助，粘贴多行文本、改变窗口尺寸并按 Esc
- **THEN** 帮助关闭，按当前窗口显示空输入框，可直接输入下一条消息。期间没有提交、取回或停止，输入历史不新增命令

### Requirement: Help reflects the active command and Skill catalogue

Commands SHALL 按本会话内置补全目录的稳定顺序展示名称、已有的参数提示和说明。显示范围随宿主能力决定，临时忙碌不增删入口。Skills SHALL 只列当前可显式调用的获胜条目，展示合法调用拼写、可用的参数提示、说明和安全来源。禁止模型自行调用但允许用户调用的条目仍可见。有效目录无可调用技能时仅 Skills 提示空态。若整份目录不可用，Commands 和 Skills 均 SHALL 明示不可用，手输 `/help` 与 General 仍可用。不重新扫描或启用被排除的来源。

General 与空稿速查 SHALL 共用一致的快捷键语义。General 说明发送与换行、`/`、`$`、`@`、补全与提交的区别、历史与队列、取消和退出、转录阅读、任务和可用的模式切换。条件操作 MUST 标注适用条件或按状态显示。区分编辑器快捷键与面板本身的导航键，明确聊天输入框有返还项时 Ctrl+R 优先逐条取回、Ctrl+D 逐条丢弃，没有返还项时 Ctrl+R 打开当前会话的输入历史搜索。General SHALL 用固定位置的条目说明搜索内 Ctrl+R 或 ↑ 查找更早的匹配，↓ 返回较新的匹配，Enter 或 Tab 只回填，Esc 取消，Ctrl+C 在有可停止工作时还会停止。返还项变化不得引起当前浏览项跳动。

速查以常用操作为主，提供 `/help` 入口和关闭提示。显示空间有限时 SHALL 优先为可用的 Ctrl+R 留一个位置，按当前状态只显示取回或搜索。没有返还项时不把 Ctrl+D 列作可用操作。无法启动搜索时不提供搜索提示。完整帮助只说明条件，不消费返还项。回填后退出搜索帮助，编辑框按实际分派提示下一步。

#### Scenario: Discover available commands without advertising missing ones
- **WHEN** 用户分别在支持和不支持会话切换、Plan Mode 的宿主中查看帮助
- **THEN** Commands 与各自补全一致，仅在相应能力存在时展示 `/resume`、`/branch`、`/fork`、`/rewind` 或 `/plan`，快捷键不暗示未提供的模式切换

#### Scenario: See the effective invocation spelling
- **WHEN** 当前目录包含同名手动技能 help、插件技能 qa:help、仅模型可用项和被遮蔽项
- **THEN** Commands 显示内置 `/help`，Skills 显示 `$help`、`/qa:help` 和各自来源，排除仅模型可用项和被遮蔽项，不加载正文

#### Scenario: Distinguish empty and unavailable catalogues
- **WHEN** 用户在没有可手动调用技能的会话，或目录构建失败的会话中手输 `/help`
- **THEN** 两者都能浏览 General。前者能查看内置命令，Skills 明示没有可调用项。后者两张目录页均明示不可用，用户仍可切页、退出

#### Scenario: Explain keyboard actions while there is pending work
- **WHEN** 用户在有队列的活动回合查看快捷键
- **THEN** 能区分普通输入区 Esc 优先取回、Ctrl+C 定向停止和帮助内 Esc 关闭，速查与 General 对相同键的说明一致

#### Scenario: Discover the correct action for Ctrl R
- **WHEN** 用户在聊天输入框查阅 General 和有足够空间的空稿速查，期间出现返还输入，取回全部返还项后再次查阅
- **THEN** General 能区分两种用途并说明搜索不会直接提交。速查在有返还项时仅将 Ctrl+R 标为取回，清空后标为历史搜索。完整帮助页内按键不启动搜索或消费托盘。速查上的 Ctrl+R 先收起速查，再按输入框当时的状态处理一次

#### Scenario: Keep the shortcut actionable in a narrow layout
- **WHEN** 28×10 的空稿速查只有一列，用户打开时没有返还项，随后发生输入返还
- **THEN** Ctrl+R 在同一可见位置从搜索切换到取回，仍可看到关闭和完整帮助入口。General 中的当前浏览项不因状态变化而跳到另一操作。若回填的是字面 `/new`，编辑区没有创建会话的提示

### Requirement: Blocking interactions retain priority over help

问卷、Hook 信任和工具审批 SHALL 优先于帮助和速查显示并独占按键。阻塞交互解除后，已打开的完整帮助页和浏览项 SHALL 保留。轻量速查在焦点被接管时收起。普通流式事件不关闭仍符合显示条件的速查。方案就绪不自动抢占任一界面。Esc 关闭及翻页 MUST NOT 中断工作。当前活动回合或独立手动压缩期间按 Ctrl+C SHALL 收起当前帮助界面并沿用既有定向中断和去重规则。流式事件和尺寸变化不得重开已关闭的帮助。

#### Scenario: Resume a page after an approval
- **WHEN** 用户在 Skills 页浏览时收到审批请求，在审批界面交互后返回
- **THEN** 审批期间看不到帮助且按键只作用于审批，返回后原页、浏览项及聊天草稿保持

#### Scenario: Stop active work directly
- **WHEN** 用户在只读帮助或速查中对进行中的回合按 Ctrl+C
- **THEN** 帮助界面收起，沿用原回合身份定向停止一次，用户能看到既有清理状态，不误退出或取回输入。独立手动压缩只使用其自身的压缩身份

#### Scenario: Defer optional plan review
- **WHEN** 用户正在查看帮助或速查，当前 Plan 回合结束并提供可审阅的方案
- **THEN** 保留当前帮助焦点，不自动打开审阅。退出帮助后可按既有条件手动使用 `/plan review`

### Requirement: Help fits the terminal and has no execution side effects

显示 SHALL 遵守实际窗口行列和终端安全转义规则，提供无色可辨的当前页、浏览项和关闭提示。尺寸不足时可精简、截断或仅提示扩大窗口，恢复尺寸后保留原浏览身份。Skill 等外部元数据 MUST NOT 执行终端控制、泄露绝对来源路径或影响真实调用文本。

由帮助界面独自处理的打开、导航、关闭及无效按键，以及窗口缩放，SHALL 只更新本地显示和约定的编辑状态。不得因浏览触发历史正文补读、文件发现、附件准备、磁盘读取、外部请求、权限、Hook、工具、新增输入历史、排队或 Session 写入。已在途的查询、真实回合事件及应继续传递的输入或取消按原规则处理。

用户向上回看时，帮助翻页 MUST NOT 翻动主线、清除新内容提示或强制跟随尾部。尺寸与内容不变时关闭速查应恢复原阅读位置。期间有尺寸或内容变化时按既有转录锚点与淘汰规则恢复。

在已提交历史、上下文来源、实际冻结附件与操作捕获的完整推理设置一致时，分别经过浏览和未浏览的路径提交同一最终正文，双 Provider 各自的请求 canonical bytes、原生项顺序及缓存指纹 SHALL 保持等价。恢复后显式重选相同设置再比较后续请求。

#### Scenario: Read hostile metadata on a small terminal
- **WHEN** 在无色终端浏览含超长文本、控制字符、双向字符及宽字符的技能说明，窗口从 80x24 缩至 28x10 和 1x1 再恢复
- **THEN** 无可执行控制序列、行列越界或选择丢失，恢复后可继续浏览并关闭

#### Scenario: Keep the reading anchor while new text arrives
- **WHEN** 用户在主线向上回看，打开速查或完整帮助，期间收到新文本并在完整帮助中翻页
- **THEN** 关闭后仍在原阅读位置并能看到新内容提示。只有用户显式返回主线尾部才恢复跟随

#### Scenario: Avoid reading newly visible transcript bodies on help keys
- **WHEN** 缩放后主线有尚未读取的正文，用户按 `?` 打开、Esc 关闭，或在帮助页切页、滚动和退出
- **THEN** 这些操作不新增正文读取，不提前结束等待中的转录交接。已有查询结果照常处理，后续正常导航或事实更新仍按原规则加载

#### Scenario: Inspect a resumed session before submitting
- **WHEN** 相同历史的两个会话副本中只有一个先浏览帮助和速查，之后都提交同一技能输入
- **THEN** 帮助操作本身没有产生请求及日志事实，提交和再次恢复后的后续请求、原生顺序与缓存身份分别等价

### Requirement: Help explains scrolling and native selection

速查与完整帮助 SHALL 区分主线回看和 Ctrl+O 详情。空间允许时速查提示翻屏与返回，完整帮助的 General 提供实际可用的键盘替代、滚轮区域、直达首尾、回到原提问、详情方向与退出层级、暂停跟随与选字方式。提示和真实可用动作保持一致，窄屏沿用原有帮助高度与焦点规则，不新增常驻栏。

#### Scenario: Discover scrolling without losing the current place
- **WHEN** 用户在旧消息处打开速查或完整帮助、浏览并关闭
- **THEN** 能了解主线 PgUp 向早、PgDn 向新、Ctrl+Home 到最早可见位置、Ctrl+L 或 Ctrl+End 返回最新，以及可用时的点击操作。帮助说明首个未读提示及发送或排队成功后的回到最新行为
- **THEN** 帮助按键和滚轮不移动背景聊天，不清除新内容提示，不启动历史补读或改变草稿

#### Scenario: Explain keyboard fallback on a narrow terminal
- **WHEN** 鼠标不可用或关闭，且窗口过窄无法展示完整速查行
- **THEN** 可通过完整帮助找到纯键盘导航，不将鼠标操作显示为必需步骤或保证所有终端能发送组合键。关闭后仍保持草稿、编辑光标和阅读状态

#### Scenario: Explain the question link and keep shortcut ownership
- **WHEN** 用户浏览 General 后返回聊天，打开空稿速查，再按 Esc、问号或其他有效按键
- **THEN** 帮助说明只有显示可定位的置顶问题时才可点击或按 Ctrl+↑ 回到原提问。组合键不可用时可逐屏回看。普通 ↑ 保留召回和队列操作
- **THEN** 速查本身的 Esc 或问号只关闭速查。普通首键按原规则关闭后交给对应层处理一次，粘贴不解释成快捷键。速查里的滚轮和点击不透传给主线

#### Scenario: Explain selection and resuming without a jump
- **WHEN** 当前终端允许鼠标报告，或用户已用 Ctrl+] 关闭报告
- **THEN** 帮助说明 Ctrl+] 交还终端选字、暂停跟随与重新启用的条件，期间仍能键盘浏览。出现新内容后重新启用不会自动跳到末尾，Ctrl+L 可直接返回
- **THEN** 仅描述终端自身支持的选择和复制方式，不声称能在应用内跨页拖选或自动写剪贴板

#### Scenario: Explain local movement within transcript details
- **WHEN** 用户查找 Ctrl+O 的阅读方式
- **THEN** 帮助解释倒序列表向下为更早、正文向下为后文，滚轮与翻屏先移动本层可见行，再读相邻范围。Enter 查看当前条目，Esc 逐层返回，Ctrl+O 直接关详情，详情按键不移动背景
