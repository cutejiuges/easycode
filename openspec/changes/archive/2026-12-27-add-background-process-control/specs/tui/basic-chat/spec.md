## MODIFIED Requirements

### Requirement: Command approval follows Claude Code interaction semantics

Exec 安全摘要 SHALL 简洁说明前台启动、符合条件时可由用户转后台、工作区写入、无网络和主动脱离的进程可能继续运行。不得将 sandbox 或进程组描述成任意进程树的回收保证。

TUI SHALL 将类型化 Exec 审批请求显示为独占焦点的确认区，展示完整命令、工作区相对目录、超时与安全能力摘要。仅按内核给定顺序提供 `Yes`、`No` 和 `Abort turn`，并写明 Yes 仅允许本次。初始焦点 SHALL 为 `No`，方向键在可用选项间循环，Enter 只提交匹配身份与指纹的决定，普通字符不得修改聊天草稿。不得提供会话级命令授权、内联修改命令、覆盖沙箱或模型未请求的环境设置。

命令超过视口时确认区 SHALL 在自身区域滚动，并持续显示工作目录、超时、当前选择和阅读位置。极长目录须明确提示省略并可在当前区内完整阅读，未完整呈现前不得批准。调整尺寸只改变布局，不改变候选、焦点或决定语义。无法验证决策集合、身份或指纹时 MUST 失败关闭并请求中断当前轮。

命令审批 SHALL 在当前对话底部占据独占焦点，按空间保留可辨识的本轮上下文，突出当前完整有效命令和仅限本次的范围。序号按本轮新接纳的交互式命令审批从 1 递增，与文件审批、命令正文行数、翻页及重绘无关。单页正文不得显示伪命令计数，多页只显示明确的行范围。Ctrl+G 在当前审批切换只读全览，包含完整有效命令、目录、授权原因和保存限制。全览不接受决定，返回保留选择和阅读位置。PgUp/PgDn 和可用的正文滚轮只滚动本区。改写后须直接提示改写、来源及有效输入。

标题、命令、风险、当前选择与状态 SHALL 通过位置和文字区分，支持颜色时辅以有区别的样式。排版须按终端显示列和完整字素预算，输入副本中的控制字符和方向控制不得控制终端或伪装界面。若当前对象、安全约束、范围或决定无法安全呈现，MUST 明示调整窗口并禁用提交，保留定向停止。输入改写保留至少 32×18 的审查门槛。

#### Scenario: Render a command approval
- **WHEN** TUI在固定尺寸收到合法Exec approval request
- **THEN** snapshot包含完整命令、相对workdir、timeout、三个有序选择和默认聚焦的`No`
- **THEN** snapshot不包含绝对workspace、PID、环境值或Provider wire

#### Scenario: Allow one command
- **WHEN** 用户聚焦的 `Yes` 已完整展示并按 Enter
- **THEN** TUI提交matching `allow_once` response并禁用重复提交

#### Scenario: Deny without mutating the command
- **WHEN** 用户选择`No`
- **THEN** 当前命令不执行，聊天composer保持原样，模型只能通过新tool call提出新命令

#### Scenario: Distinguish a new approval from visual lines
- **WHEN** 本轮文件写入获准后，第一条单行命令已解决，随后申请第二条多行命令
- **THEN** 界面区分命令审批 #1 与 #2，文件审批未参与编号，单页不显示 `Command 1-1 of 1`，多页位置仅指正文行
- **THEN** 第二条命令和允许一次的范围清楚可见，查看完整原因后返回原请求，默认 No 未改变

#### Scenario: Review a rewritten or wide command
- **WHEN** 有输入改写的命令包含长相对路径、中文、组合字素、终端控制和多行参数
- **THEN** 当前确认区标明输入改写和来源，只展示有效候选，翻页可读完整安全副本，命令正文与风险、选项不混淆
- **THEN** 缩至 32×18 以下或可用空间不足时无法提交，恢复尺寸后保持候选、反馈与阅读位置，不自动发送

#### Scenario: Review the complete work directory before allowing
- **WHEN** 两个长相对目录的首尾相同，当前目录无法在固定栏完整显示
- **THEN** 用户能在同一确认区读到被省略的中段，完整目录尚未呈现前不能批准，始终可以定向停止

#### Scenario: Inspect the entire request without acting
- **WHEN** 在长命令中按 Ctrl+G，逐行、翻页或滚动到尾部并按 Enter
- **THEN** 能看到有效参数末尾和完整原因，不投递任何决定，不滚动背景，不触发会话详情。再次 Ctrl+G 回到原审批

#### Scenario: Edit a refusal safely
- **WHEN** 拒绝反馈含组合字素与多行粘贴，随后粘贴整段会超过 16 KiB 的文字
- **THEN** 超限输入整次拒绝并提示，原内容不损坏。可以移动和按字素删除，退出编辑保留有反馈提示，明确拒绝时才附带

#### Scenario: Keep the review keyboard accessible
- **WHEN** 颜色关闭或无鼠标能力，用户在 No 上按 Tab 输入反馈，再按 Esc
- **THEN** 首次 Esc 退出编辑且未中断，方向键能循环，拒绝才附带该请求至多 16 KiB 的反馈，其他选择和后续请求不携带
- **THEN** 翻页和输入只作用于当前审批，粘贴不能产生决定，非编辑态 Esc 或任意态 Ctrl+C 仍可定向停止

### Requirement: Command progress and result use a compact Claude-style timeline

命令排队时TUI SHALL显示紧凑命令与`Waiting`；执行后主线显示`Running`和至多三行近期输出，相对 workdir、elapsed time 与累计输出规模在详情查看；完成后显示exit code或timeout/cancelled/failed状态以及truncated提示。普通视图的命令摘要最多两行和160个Unicode code points。Ctrl+O SHALL 打开完整对话 transcript，定位当前锚点或最新活动，↑/↓ 选择、Enter 进入详情，复用完整命令和冻结 preview；运行中只显示有界 recent 输出。

详情 SHALL 支持 Tab 切换 stdout/stderr、PgUp/PgDn 有界分页与 resize；Esc 从详情返回列表，再次 Esc 返回主线，Ctrl+O 退出 transcript 并恢复主线位置与草稿。命令详情中 Ctrl+C 仍定向中断当前回合，普通字符和 Enter 不得修改 composer 或提交并发 turn。显示副本 SHALL清理终端控制字符，不改变候选和冻结结果。

获得交接确认的命令 SHALL 在同一行继续显示受管状态，按普通回合规则接受草稿、追加或排队输入。工具位置提交后允许来源回合继续。后台进程不占用下一轮输入焦点，当前回合中断与 `/ps` 单项停止分别绑定各自目标。

#### Scenario: Inspect a completed command
- **WHEN** 用户在命令终态后按 Ctrl+O 并选择该命令进入详情
- **THEN** 详情从同一宿主历史取得完整有效命令和冻结有界结果，超过活动摘要时也能阅读余下内容。存在当前线程已授权的保存引用时通过 typed 宿主查询异步获取首个输出页
- **THEN** View/resize 不读取外部资源，分页 I/O 只在异步查询执行，不改变候选或冻结模型输出预算

TUI 只能消费 typed RuntimeEvent 和宿主 typed transcript/detail 查询结果，不得直接读取 executor、Session、文件系统、PID 或 Provider native item。活动 Exec 期间 composer 不得提交并发 turn，定向 interrupt 保持可用。未交接命令在完成清理并发布终态后才可恢复空闲输入。

#### Scenario: Render deterministic command progress
- **WHEN** 固定进度序列包含统一 tool started、两个 Exec progress 和 completed
- **THEN** 固定尺寸snapshot依次展示Waiting、Running、至多三行近期输出和最终 exit code，详情包含 elapsed/bytes

#### Scenario: Show a truncated result safely
- **WHEN** 命令结果报告omitted bytes
- **THEN** TUI显示稳定省略提示与保留头尾，不尝试读取未授权artifact或绝对临时路径

#### Scenario: Wait for cleanup after interrupt
- **WHEN** 用户中断一个有子进程的前台命令
- **THEN** TUI保持取消中状态直到Runtime terminal，并且下一turn不会与旧进程cleanup重叠

列表每页 SHALL 不超过 50 项，保存内容单页请求不超过 64 KiB 原始 bytes，最多缓存 4 页、每页展示文本不超过 256 KiB。查询 MUST 绑定当前 thread 与选择 generation，切换或关闭后丢弃旧回复。保存完整性与预览省略 SHALL 分别显示；missing/corrupt 仍保留原冻结 preview，用户查看 MUST NOT 触发模型请求或工具 ledger。

#### Scenario: Ignore a late page
- **WHEN** 用户从命令 A 切换到 B 后 A 的页回复到达
- **THEN** B 的内容与游标不受影响，旧请求被取消并由 owner 收尾

#### Scenario: Browse restored commands
- **WHEN** 恢复后打开列表并查看属于当前线程的较早命令 stderr
- **THEN** 按 seq 找到历史命令、独立切流翻页，零 Provider 请求、零 tool ledger 写入

#### Scenario: Show partial storage
- **WHEN** artifact 只保存前段而预览包含末尾
- **THEN** 详情明确标注保存范围，stored EOF 不被显示为完整输出结束

主线 SHALL 按 tui/tool-transcript 覆盖全部已实现工具，提供确定性 Read/Search 分组和明显异常状态，并移除持续调试式 Status 行。审批焦点高于 transcript；浏览不得改变 composer、原生请求或工具执行事实。列表中的正文按 64 KiB UTF-8 页查询，不为折叠或 resize 构建全部历史行。旧 Ctrl+O 命令列表入口 SHALL 被本交互替换，不并存第二套浏览状态。

#### Scenario: Preserve draft across transcript and approval
- **WHEN** 用户带草稿浏览 Read/Search 组时出现审批
- **THEN** 审批获得焦点，浏览按键不处理；审批完成后恢复原浏览位置，退出后草稿不变

#### Scenario: Show a saved ancestor command without a local read action
- **WHEN** 用户在分支按 Ctrl+O 查看某个祖先线程已保存的 stdout 或 stderr
- **THEN** 详情保留冻结预览与保存状态，并给出生成该项的完整线程 ID。没有针对祖先的首屏原文查询或分页入口；选择本线程已授权的命令仍可分页。

#### Scenario: Continue editing after a handoff
- **WHEN** 命令已交接，用户在原回合继续采样期间编辑下一条输入
- **THEN** 不丢弃草稿，不启动并行回合，原命令在下一轮仍可用 `/ps` 查看

### Requirement: Composer editing preserves grapheme boundaries

除空稿速查快捷键外，聊天 composer SHALL 支持在光标处插入文本、按扩展字素移动左右光标、用 Backspace 删除前一字素和 Delete 删除后一字素。光标 MUST 始终处于合法字素边界。Home/End 与 Ctrl+A/E SHALL 移到逻辑行首/尾，Ctrl+B/F SHALL 等价于左/右，只有受限 Shell 就绪满 2 秒、符合 tui/background-commands 且空稿中已呈现转后台提示的 Ctrl+B 例外。输入补全激活时上下键 SHALL 选择候选；未激活补全时，上下键 SHALL 优先在软折行后的视觉行之间移动并保留目标显示列；较短行不得使光标越界或落在字素中间。水平移动、修改文本、resize 和历史切换 SHALL 重置目标列。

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

### Requirement: Shell approval exposes the actual foreground scope before a decision

命令审批 SHALL 让用户在决定前读到完整的有效命令、工作区相对目录、超时、前台启动、转后台与脱离限制、工作区写入、禁网及每流、每次、每线程与总保存额度。普通命令与已有改写审阅均可在当前确认区或其只读展开区查看完整权限说明。保留显式单次同意、默认拒绝、拒绝反馈及中止回合，MUST NOT 以构建支持或历史批准替代本次同意。

审批 SHALL 写明命令始终先在前台启动，符合条件后可由用户转后台。切换不改变授权、工作目录、超时、沙箱和额度，审批本身不提供后台启动选项。

#### Scenario: Review a command with the default directory and no rewrite

- **WHEN** 两家协议分别请求在默认目录执行命令，输入未被改写
- **THEN** 用户看到 `.`、实际超时、有效命令和安全说明，可核对私有输出最多每流 16 MiB、每次 32 MiB、每线程 256 MiB、总计 1 GiB。额度是上限，不承诺一定保存
- **THEN** 仍只有允许本次、拒绝和中止回合三种决定。默认 `No`，可用 Tab 输入拒绝反馈。拒绝不改草稿，不发起沙箱探测或留下可复用授权

#### Scenario: Keep long or rewritten input reviewable across a resize

- **WHEN** 命令跨多行，目录很长，或安全说明含改写来源，审阅时用户滚动并调整终端尺寸
- **THEN** 完整目录、命令、说明和来源均可在当前审批内读到。固定栏省略的目录内容须先完整呈现才能批准。查看完整说明本身不提交决定。用户能识别当前目录、超时、滚动位置和选择。显示副本处理控制字符及宽字符，不能修改待执行字节
- **THEN** 尺寸不足以辨认关键信息和选项时，提示调整窗口并阻止盲目批准，保留中断。恢复尺寸后保留原候选、选择和反馈。提交中不得重复提交，过期响应不能关闭当前审批

#### Scenario: Keep background control outside the approval
- **WHEN** 用户正在阅读命令，按下 Ctrl+B 或仅同意本次执行
- **THEN** 审批不能触发后台运行，只有实际受限命令启动后按独立操作才能交接
