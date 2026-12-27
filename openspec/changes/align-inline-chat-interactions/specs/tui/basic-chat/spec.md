## MODIFIED Requirements

### Requirement: File approval uses a Claude-style deterministic overlay

TUI SHALL 让当前聊天底部替换输入编辑器，使用上方可见对话和下方固定选择。审批拥有独占焦点，不得清空主线或另画居中弹窗。显示工作区相对路径、风险、完整有界差异和内核批准的决策。普通 Patch 为 Yes、当前会话允许编辑、No。只创建仅提供单次 Yes 和 No，明确入口与永不覆盖。初始选择 No。方向键切换可用项，Enter 只提交当前已显示的选项。

只有`No`聚焦时Tab SHALL切换到拒绝反馈编辑器，提示用户说明“应该怎么做”；反馈为合法UTF-8，去除外围空白后至多16 KiB。反馈编辑器的Enter提交deny，Esc先退出反馈编辑器并保留确认区，再次Esc按中断语义处理。`Yes`与session allow不接受反馈，也不得提供候选内联编辑。Runtime声明的decision集合缺失、未知或与当前确认区 identity不一致时，TUI必须失败关闭而不是猜测默认批准。

固定尺寸不足以完整显示diff时，确认区 SHALL在自身viewport中滚动并持续显示路径、选择和当前位置；不得截断diff后仍允许批准。颜色不可用时仍须用文本、分隔线和焦点标记区分新增、删除和当前选择。resize只改变布局，不改变request、草稿、反馈或焦点语义。

Write approval SHALL 沿用同一底部区域、默认 No、反馈、键盘隔离、滚动与 resize 契约，但使用明确的 Create file / Overwrite file 标题。create 展示完整新内容或全新增 diff、空文件说明、行/字节数和缺失父目录清单；overwrite 展示完整变化 diff。内容中控制字符必须可见转义而不执行终端控制。

Write 的 session allow 标签 SHALL 明确仅授权本 Runtime 的创建和覆盖，不沿用 Patch 的 all edits 标签，也不能授权 Patch/Exec。TUI MUST 仅渲染已验证的封闭 presentation，不访问文件系统、不修改候选、不自行推断操作或扩充 decisions。approval resolved 只表示决议已收口，不表示文件写入成功。

#### Scenario: Render an approval at a normal terminal size
- **WHEN** TUI在固定尺寸收到合法Patch approval request
- **THEN** snapshot包含相对路径、完整diff、三个有序选择和默认聚焦的`No`
- **THEN** snapshot不包含workspace绝对路径、完整未变文件或Provider wire

#### Scenario: Allow one patch
- **WHEN** 用户聚焦`Yes`并按Enter
- **THEN** TUI提交匹配identity和fingerprint的`allow_once`response且禁用重复提交

#### Scenario: Allow edits for the current Runtime session
- **WHEN** 用户聚焦session选项并按Enter
- **THEN** TUI提交`allow_session`，其标签明确限定为当前session
- **THEN** TUI不写用户配置、项目配置或持久权限规则

#### Scenario: Deny with guidance
- **WHEN** 用户在`No`上按Tab、输入合法反馈并提交
- **THEN** TUI提交deny与该反馈，聊天composer内容不变
- **THEN** 确认区关闭后模型可通过新的tool call提出修订方案

#### Scenario: Scroll a large bounded diff
- **WHEN** 完整合法diff超过当前确认区 viewport但未超过内核大小边界
- **THEN** 用户可以滚动查看全部diff且选择始终可达
- **THEN** resize后显示内容仍来自同一candidate fingerprint

#### Scenario: Fail closed on an unsupported decision set
- **WHEN** approval event缺少`No`、含未知decision或identity与当前活动turn不匹配
- **THEN** TUI不发送allow response并以安全错误请求中断当前turn

#### Scenario: Render a new empty file
- **WHEN** Write create 候选 content 为空并需要创建父目录
- **THEN** 固定 snapshot 包含 Create file、空文件说明、全部目录、Write 专属选择和默认 No

#### Scenario: Render overwrite distinctly
- **WHEN** Write 覆盖一个已有空文件或非空文件
- **THEN** 标题为 Overwrite file，显示同一候选的完整 diff，不能将空 base 显示成 create

#### Scenario: Preserve draft while scrolling Write preview
- **WHEN** 在小窗口中滚动、resize 或输入拒绝反馈
- **THEN** 聊天草稿保持原样且按键不会提交给模型，identity 和 fingerprint 不改变

#### Scenario: Keep rendering free of filesystem effects
- **WHEN** 多次渲染同一个 Write approval
- **THEN** 不读取目标、不探测目录、不重新生成候选或授予权限

#### Scenario: Keep the conversation visible while deciding
- **WHEN** 正在阅读的会话收到文件创建、覆盖或更新请求
- **THEN** 常规高度保留真实聊天上下文，路径、差异、权限范围与提交选项在原输入区接管交互，长内容可审阅至末尾，决定后恢复草稿和回翻位置
- **THEN** 窗口不足、选择尚未呈现、重复 Enter、粘贴及鼠标点击不能产生批准

### Requirement: Command approval follows Claude Code interaction semantics

Exec 安全摘要 SHALL 简洁说明仅支持前台命令、工作区写入、无网络和主动脱离的进程可能继续运行。不得将 sandbox 或进程组描述成任意进程树的回收保证。

TUI SHALL 将类型化 Exec 审批请求显示为独占焦点的确认区，展示完整命令、工作区相对目录、超时与安全能力摘要。仅按内核给定顺序提供 `Yes`、`No` 和 `Abort turn`，并写明 Yes 仅允许本次。初始焦点 SHALL 为 `No`，方向键在可用选项间循环，Enter 只提交匹配身份与指纹的决定，普通字符不得修改聊天草稿。不得提供会话级命令授权、内联修改命令、覆盖沙箱或模型未请求的环境设置。

命令超过视口时确认区 SHALL 在自身区域滚动，并持续显示工作目录、超时、当前选择和阅读位置。极长目录须明确提示省略并可在当前区内完整阅读，未完整呈现前不得批准。调整尺寸只改变布局，不改变候选、焦点或决定语义。无法验证决策集合、身份或指纹时 MUST 失败关闭并请求中断当前轮。

命令审批 SHALL 在当前对话底部替换输入控件并独占焦点，沿用与文件审批相同的历史行与底部布局，按空间保留可辨识的本轮上下文，突出当前完整有效命令和仅限本次的范围。序号按本轮新接纳的交互式命令审批从 1 递增，与文件审批、命令正文行数、翻页及重绘无关。单页正文不得显示伪命令计数，多页只显示明确的行范围。Ctrl+G 在当前审批切换只读全览，包含完整有效命令、目录、授权原因和保存限制。全览不接受决定，返回保留选择和阅读位置。PgUp/PgDn 和可用的正文滚轮只滚动本区。改写后须直接提示改写、来源及有效输入。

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
