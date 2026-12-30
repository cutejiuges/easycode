## MODIFIED Requirements

### Requirement: Composer editing preserves grapheme boundaries

除空稿速查快捷键外，聊天 composer SHALL 支持在光标处插入文本、按扩展字素移动左右光标、用 Backspace 删除前一字素和 Delete 删除后一字素。光标 MUST 始终处于合法字素边界。Home/End 与 Ctrl+A/E SHALL 移到逻辑行首/尾，Ctrl+B/F SHALL 等价于左/右，只有空稿中已实际呈现唯一合格的转后台提示时 Ctrl+B 例外。Shell 须就绪满 2 秒并符合 tui/background-commands。单项只读委派须在子首输入确认满 2 秒后符合 tui/tool-transcript。两种资格独立，委派不要求平台提供 Shell。同一按键至多交接一个当前可见的确定目标，目标混淆或帧过期时不触发交接。输入补全激活时上下键 SHALL 选择候选；未激活补全时，上下键 SHALL 优先在软折行后的视觉行之间移动并保留目标显示列；较短行不得使光标越界或落在字素中间。水平移动、修改文本、resize 和历史切换 SHALL 重置目标列。

Alt+Enter 与 Ctrl+J SHALL 插入 LF。普通 Enter 且光标前一字素为反斜杠时 SHALL 以 LF 替换该反斜杠，不提交。交互式 `/branch` 或 `/fork` 的明确标题末尾是例外，普通 Enter 提交时 SHALL 保留该反斜杠作为标题字符。输入中的 CRLF 和独立 CR SHALL 规范化为 LF，不做其他 Unicode 规范化。输入补全可见且激活时手动 Tab SHALL 只接受候选；当前合法目标因 Esc、粘贴或 modal 返回而被抑制且有可显示匹配时，手动 Tab SHALL 只重新打开列表；其他未激活补全时手动 Tab SHALL 保持无操作。粘贴中的 Tab 属于正文，不接受候选。空闲 Esc SHALL 先关闭激活补全并保留草稿；无激活补全的空闲 Esc 和空闲非空草稿 Ctrl+C SHALL 保持草稿，空闲空草稿 Ctrl+C 的退出语义不变。

普通 Enter 的反斜杠续行和显式换行 SHALL 在补全提交或内置 slash 命令分派之前处理，明确分支标题末尾的反斜杠按前述规则处理。仅实际提交意图可执行内置命令或沿用补全提交，续行保留草稿其余内容。

仅在聊天编辑器有焦点、草稿严格为空、可编辑且有显示空间时，单个非 Alt、非粘贴的 ASCII `?` 字符事件 SHALL 切换速查，不写入正文。显式粘贴、同一事件的多字符输入、非空草稿（含空白）、全角问号与其他编辑框沿用原规则。删除、历史召回、取回或回填导致草稿恰为 `?` 不触发速查。提交、取回、模式切换等待、Plan 实施接纳后等待启动、取消清理或其他独占交互期间 MUST NOT 开启速查或覆盖原保护语义。

速查可用时 SHALL 提供完整的发现提示，宽屏显示 `? for shortcuts`，短提示保留明确的换行方式。打开后替换发现提示，保留 `/help` 入口和一处清晰的关闭提示。队列行不得同时提示用 Esc 取回。再次单按 `?` 或 Esc 只关闭速查。其他按键先收起再按原路径处理一次，包括首字符、非空粘贴和 Ctrl+C。空粘贴无操作。

输入区、模式和固定状态、可见队列、速查、通知、任务及主线 SHALL 共用实际终端行列预算。速查至少需要 24 列和扣除必要区域后两个可用行，最多占六行。空间不够时不显示开启提示也不截获问号，普通可编辑文本按原样写入。尺寸、状态或焦点变化使速查不可见时 SHALL 收起并释放按键，恢复条件后不自动重开。不改变任务展开选择、队列内容和主线阅读状态。

#### Scenario: Edit inside a Unicode line
- **WHEN** 用户在中文、组合重音或 ZWJ emoji 之间移动、插入和前后删除
- **THEN** 操作以完整字素为单位，结果为合法 UTF-8，其他正文保持不变

#### Scenario: Preserve a preferred column
- **WHEN** 无激活补全，用户从长视觉行向下经过短行后继续进入长行
- **THEN** 短行光标停在合法可达边界，下一长行恢复原目标显示列

#### Scenario: Insert newlines without submitting
- **WHEN** 用户按 Alt+Enter、Ctrl+J，或在普通正文的反斜杠后按普通 Enter
- **THEN** 只插入规定的换行，不产生提交、历史条目或 Provider 请求

#### Scenario: Keep multiline editing separate from exit
- **WHEN** 用户空闲且无 queued 输入时在非空草稿按 Esc 或 Ctrl+C
- **THEN** 草稿保持原样，应用不退出且不提交

#### Scenario: Complete only with an active visible candidate
- **WHEN** 聊天 composer 收到手动 Tab
- **THEN** 有激活可见候选时只完成当前选择；合法被抑制目标存在可显示匹配时只重开列表；其他无候选或候选因极小尺寸不可见时保持无操作；不提交或加载 Skill

#### Scenario: Keep newline keys literal while completing
- **WHEN** 补全期间按 Alt+Enter 或 Ctrl+J
- **THEN** 按既有规则插入 LF，不接受候选、不提交

#### Scenario: Continue a slash draft without executing it
- **WHEN** composer 输入 `/rename demo\` 且光标紧跟反斜杠，用户按普通 Enter
- **THEN** 反斜杠换成 LF，保留草稿，Session title 和 journal 不发生变化

#### Scenario: Keep a trailing backslash in an explicit branch title
- **WHEN** composer 输入 `/branch demo\` 或 `/fork demo\`，且光标位于标题末尾，用户按普通 Enter
- **THEN** 按本地分支规则提交包含原样反斜杠的标题。Alt+Enter 或 Ctrl+J 则只编辑草稿，不请求创建分支

#### Scenario: Toggle shortcuts without taking queued input
- **WHEN** 活动回合有 queued 输入，空草稿单按 `?` 后按 Esc
- **THEN** 速查打开时队列行没有冲突的 Esc 提示。首次 Esc 只收起速查，草稿仍为空且队列不变，仍有效的通知未被清除。之后独立 Esc 才走原取回语义

#### Scenario: Continue editing without losing the first character
- **WHEN** 速查可见时用户开始输入 `/help` 或显式粘贴以 `?` 开头的多行文字
- **THEN** 速查收起，首字符和后续输入按原规则处理一次，粘贴内按键不执行

#### Scenario: Keep ordinary question marks literal
- **WHEN** 用户在非空草稿输入问号、显式粘贴单个问号、在同一字符事件输入多个字符，或在无法显示速查的编辑框输入问号
- **THEN** 文字按原编辑规则写入，未打开速查，未触发新回合

#### Scenario: Release a shortcut guide when it no longer fits
- **WHEN** 速查打开时窗口缩小或队列增长导致无可用行
- **THEN** 速查收起，保留输入区与队首，Esc 不会被隐藏的速查截获，窗口恢复时不自动重开

#### Scenario: Distinguish Ctrl+C between the two idle surfaces
- **WHEN** 用户在空闲的完整帮助页中按 Ctrl+C，或在空闲空稿的速查中按 Ctrl+C
- **THEN** 前者只关闭帮助页，后者沿用空稿退出并恢复终端的规则

#### Scenario: Protect a pending plan implementation
- **WHEN** 方案确认已被接纳，当前正等待实施回合启动，用户按问号、Esc 或 Ctrl+C
- **THEN** 不启用速查或覆盖启动保护。Esc 和 Ctrl+C 不退出进程，不给后续回合留下中断意图

#### Scenario: Keep cursor motion when the composer contains text
- **WHEN** 有可交接的命令但草稿中有一个由多个字符组成的字素，用户按 Ctrl+B
- **THEN** 按原规则左移一个完整字素，不转后台。仅空草稿显示该操作且满足交互条件时才允许交接

#### Scenario: Choose the action shown for the foreground target
- **WHEN** 终端刚显示 Agent 的交接提示，该项已经结束，另一条 Shell 命令正在准备
- **THEN** 旧按键不交接任何任务。只有 Shell 自身就绪且对应提示实际显示后才可交接。编辑框内含空格、组合字符或文字时 Ctrl+B 保持原编辑动作

#### Scenario: Keep the agent shortcut independent of the Shell panel
- **WHEN** 平台没有受管 Shell，当前聊天仍支持前台只读委派，原行已经实际显示该项的交接提示
- **THEN** 空稿按 Ctrl+B 只对该委派生效。不新增 Shell 控制、命令审批或 /ps。非空稿和粘贴保持编辑语义
