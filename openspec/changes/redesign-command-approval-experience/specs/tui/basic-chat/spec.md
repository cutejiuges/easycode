## MODIFIED Requirements

### Requirement: Command approval follows Claude Code interaction semantics

Exec 安全摘要 SHALL 简洁说明仅支持前台命令、工作区写入、无网络和主动脱离的进程可能继续运行。不得将 sandbox 或进程组描述成任意进程树的回收保证。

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

## ADDED Requirements

### Requirement: Successive command decisions retain trustworthy context

交互式命令审批 SHALL 仅接受本挂载、本轮匹配的待审请求，并在同轮下一次审批中显示上次已解决命令的序号、决定及真实可知的执行状态，空间允许时附安全命令摘要。允许一次、执行接纳和最终结果 MUST 可区分。解决后决定在原 Shell 活动内衔接，不能额外制造历史项。新调用必须新确认，不能继承上次选择、反馈、授权或成功状态。不得用命令文字、时间或显示序号代替身份校验。

#### Scenario: Approve a probe then decline the actual command
- **WHEN** 用户允许一次查找编译器，工具真实退出 0，下一条编译运行命令很快申请
- **THEN** 即使中间画面被合并，第二框仍显示上次允许一次和 exit 0、本次不同的命令与默认 No
- **THEN** 拒绝后能区分首次成功和本次拒绝，第一条只启动一次，第二条没有启动

#### Scenario: Repeat the same text with different identity
- **WHEN** 两个依次合法提出的命令文本相同但请求与调用身份不同
- **THEN** 后一项有新序号并独立等待确认。前一项已获许可但尚无退出证据时绝不显示成功或 exit 0

#### Scenario: Handle duplicate or conflicting events
- **WHEN** 当前命令请求原样再次到达，或刚解决的旧请求原样重到
- **THEN** 当前选择、反馈、锁定和序号不重置，不重新打开已解决项，不再发出决定
- **WHEN** 当前相同身份的候选冲突，或未解决时出现另一请求企图替换
- **THEN** 当前交互区显示安全错误并禁用决定，定向中断相关轮，不覆盖或自动批准候选

#### Scenario: Keep context local to the live turn
- **WHEN** 轮已终止、会话换绑或恢复历史后收到旧回执
- **THEN** 不改变新的焦点或请求，不继承旧序号或临时上项，不从历史工具成功推断用户曾批准

### Requirement: Command decisions bind to the displayed choice and authoritative resolution

TUI SHALL 只在当前可操作请求、选择、编辑内容、焦点和尺寸对应的画面已完整写出后处理确认。未展示、被合并、失效、短写或被覆盖的决定 MUST NOT 提交或排队补发。提交后立即锁定，区分正在提交、已接收待解决和已解决。相同尝试至多投递一次。提交失败的安全原因及可行动作须在当前审批内可见，只有明确尚未调用宿主且仍有有效目标时才允许重选重试。无法确认是否送达时不得再次投递。

解决 SHALL 以匹配当前轮、请求、调用和候选的权威事件为准。旧尝试回执不得清除后一次错误、解锁或重新打开审批。停止和换绑按原有所有权撤销操作，直到实际轮终态才允许下一轮。被抢占的草稿、浏览位置和详情选择按仍然有效的来源恢复。

#### Scenario: Confirm only a visible selection
- **WHEN** 用户快按方向键与 Enter，所选 Yes 尚未完整写出，随后有合并帧、部分写入或焦点切换
- **THEN** 不投递未显示的选择，不把这次 Enter 转交其他层。可继续交互时提示重新确认
- **THEN** 当前选择真正显示后一次明确 Enter 只发送一次，提交期间连按无效，下一请求从 No 开始

#### Scenario: Keep held Enter from activating the next surface
- **WHEN** 一次确认后紧接的 Enter 重复到达，新请求或原有聊天草稿已显示
- **THEN** 短时重复不会自动拒绝、允许或发出草稿，提示重新选择或松开，主动改选后可在显示完成时正常确认

#### Scenario: Accept actual result ordering
- **WHEN** 拒绝的工具终态先于审批解决出现，或已允许的命令随后返回 success 与 exit 2
- **THEN** 前者锁定至匹配解决且只汇总一次拒绝，后者保留允许与非零退出，不能显示为成功。两种结果在下一次审批均可辨识

#### Scenario: Separate receipt from resolution
- **WHEN** 发送成功返回，尚未收到匹配解决和工具开始事件
- **THEN** 确认区显示已接收待确认且不可再次提交，不显示已执行或成功
- **WHEN** 解决事件先于本地返回到达，之后旧回调报告错误
- **THEN** 界面保持权威结果，旧错误不重开审批或污染下一个请求

#### Scenario: Distinguish unsent from uncertain delivery
- **WHEN** 有效审批在调用宿主前明确未发出
- **THEN** 当前层显示未发送和重选提示，重置 No 且保留同请求反馈，重画前不能再次投递
- **WHEN** 决定已尝试送达但无法确定是否接收
- **THEN** 当前层说明未确认并保持锁定，允许定向停止。只有权威解决或生命周期终止才能收口

#### Scenario: Restore the interrupted reading surface
- **WHEN** 带草稿浏览历史或详情时命令审批抢占，用户翻页、确认或中断
- **THEN** 原阅读层不消费这些按键，已发生的有效更新不会回滚，审批结束后按原来源恢复位置和草稿
