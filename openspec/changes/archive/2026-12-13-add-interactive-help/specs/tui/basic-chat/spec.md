## MODIFIED Requirements

### Requirement: Cancel and quit behavior is unambiguous

普通聊天按当前可见焦点处理 Esc。帮助页或快捷键速查可见时，Esc SHALL 只关闭当前帮助界面，保持队列和活动回合不变，不连带关闭仍有效的其他通知。补全可见且激活时，Esc SHALL 仅关闭候选并保留草稿、队列和活动回合。相同名称未编辑时不得由流式事件或 resize 立即重开补全。既无局部浮层、也无激活补全时，活动回合的 Esc SHALL 优先取回 queued auto，没有可取回输入才定向停止。其他局部浮层沿用自身的 Esc 规则。

Ctrl+C SHALL 定向停止当前活动回合或独立手动压缩，不退出进程。完整帮助页先关闭，空闲时仅关闭该页。速查仍使用普通输入区的 Ctrl+C 语义，空闲空稿时退出。普通字符 `q` MUST 由当前聚焦控件处理，不能作为全局退出快捷键。

有审批、问卷或 Hook 信任等待时，活动交互 SHALL 优先于普通只读面板接受渲染与按键。被覆盖的只读面板、位置和草稿保留，阻塞交互解除后按原规则恢复。审批正在编辑尚未提交的拒绝反馈时，首次 Esc 仅返回审批选项。其他审批状态的 Esc 或审批中的 Ctrl+C SHALL 发送与显示中 turn identity 匹配的定向 stop，并立即禁用重复决定。TUI 必须等待 Runtime 的 resolved/terminal 事件后关闭审批，不得本地伪造批准、拒绝或文件结果。活动 turn 在只读面板打开时收到 Ctrl+C 仍 SHALL 定向取消一次，独立手动压缩沿用其实际 compaction ID。

停止时 SHALL 返还未消费的 auto 输入，保留严格下一 turn 的输入，已认领的输入等待确定结算。返还内容进入有界不可执行托盘，不覆盖现有草稿、不截断、不自动重提。托盘与 queued/claimed 共用展示预算，取回或丢弃前不能无限接收新 auto。

#### Scenario: Interrupt a streaming turn
- **WHEN** assistant 正在 streaming，用户按 Ctrl+C，或在没有局部浮层、补全和可取回输入时按 Esc
- **THEN** TUI请求取消当前turn并保留已经显示的transcript
- **THEN** 清理结束后TUI返回可输入状态

#### Scenario: Interrupt an approval
- **WHEN** 当前审批不在编辑未提交的拒绝反馈且用户按 Esc，或用户在审批中按 Ctrl+C
- **THEN** TUI发送匹配 turn 的 stop并阻止再次提交decision
- **THEN** Runtime收口后overlay关闭且Patch未被TUI直接执行

#### Scenario: Exit while idle
- **WHEN** 普通聊天输入区空闲、输入为空且用户按 Ctrl+C，包括仅速查可见的情况
- **THEN** 应用正常退出并恢复终端状态

#### Scenario: Type the letter q
- **WHEN** 聊天输入框聚焦且用户输入`q`
- **THEN** `q`出现在草稿中且应用不退出

#### Scenario: Return more than one draft can hold
- **WHEN** 停止返还多条合计超过 4 MiB 的输入
- **THEN** 托盘保留每条完整文本，用户逐条取回；当前草稿不变，不自动执行

#### Scenario: Close completion before retracting or stopping
- **WHEN** 活动 turn 中有 queued auto 和可见补全，用户连续按两次独立 Esc
- **THEN** 首次只关闭补全，第二次才按既有规则取回 queued auto；首次不产生停止或取回请求

#### Scenario: Keep direct control C cancellation
- **WHEN** 活动 turn 中有可见补全，用户按 Ctrl+C
- **THEN** 直接沿用当前 turn 定向停止规则，不吞掉中断或退出请求

#### Scenario: Give approval focus over a skills or hooks browser
- **WHEN** 用户在活动 turn 打开只读 Skills 或 Hooks 浏览，随后收到工具批准请求
- **THEN** 审批可见并接收按键，面板按键不泄漏到审批或 composer，解除审批后恢复既有浏览位置和草稿

### Requirement: Composer editing preserves grapheme boundaries

除空稿速查快捷键外，聊天 composer SHALL 支持在光标处插入文本、按扩展字素移动左右光标、用 Backspace 删除前一字素和 Delete 删除后一字素。光标 MUST 始终处于合法字素边界。Home/End 与 Ctrl+A/E SHALL 移到逻辑行首/尾，Ctrl+B/F SHALL 等价于左/右。输入补全激活时上下键 SHALL 选择候选；未激活补全时，上下键 SHALL 优先在软折行后的视觉行之间移动并保留目标显示列；较短行不得使光标越界或落在字素中间。水平移动、修改文本、resize 和历史切换 SHALL 重置目标列。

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
