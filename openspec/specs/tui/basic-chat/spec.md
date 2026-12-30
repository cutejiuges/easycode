# tui/basic-chat Specification

## Purpose

定义首个可用的 Bubble Tea 文本 Chat/REPL 交互，使用户能够通过已配置的 OpenAI Responses 或 Anthropic Messages 服务连续提交输入、观察流式回复、取消当前 turn 并从错误中恢复。

## Requirements

### Requirement: TUI starts with a validated OpenAI conversation

交互模式 SHALL 在进入可提交状态前加载并校验 provider family、`base_url`、API key 和 model。选择 `openai` 时 SHALL 创建 OpenAI Responses conversation；选择 `anthropic` 时 SHALL 创建 Anthropic Messages conversation。无效配置或未知 provider MUST 在网络请求前返回明确错误，应用不得静默切换 wire 或回退到另一 Provider。

#### Scenario: Start with valid OpenAI configuration

- **WHEN** 用户提供有效的 OpenAI family、API prefix、API key 和 model
- **THEN** TUI 使用 OpenAI Responses conversation 进入空闲且可输入状态

#### Scenario: Start with valid Anthropic configuration

- **WHEN** 用户提供有效的 Anthropic family、API prefix、API key 和 model
- **THEN** TUI 使用 Anthropic Messages conversation 进入空闲且可输入状态

#### Scenario: Reject incomplete configuration

- **WHEN** base URL、API key 或 model 缺失或无效
- **THEN** 应用在发起模型请求前返回 `invalid_configuration`
- **THEN** 输出不包含 API key

#### Scenario: Reject unsupported provider in this slice

- **WHEN** 配置包含 Anthropic 和 OpenAI 以外的 provider family
- **THEN** 应用在网络请求前返回明确的配置或 provider unavailable 错误
- **THEN** 应用不静默选择 OpenAI、Anthropic 或其他 wire

### Requirement: User can submit and observe a streaming text turn

空闲或普通运行状态下，用户 SHALL 能编辑多行文本；未激活输入补全时，通过普通 Enter 提交合法非空白输入。补全激活时普通 Enter SHALL 按 tui/input-completion 的命令/Skill 接受规则处理；换行快捷键与反斜杠换行规则 SHALL 优先于补全和提交。正文 SHALL 保留输入规范化后的缩进、内部换行、尾部空格和尾换行，不得以 trim 改写；空白判断仅用于拒绝空输入。等待本次 admission 时 MUST 保留并冻结提交草稿，不能重复提交；接收成功后运行中允许继续编辑并提交自动输入。

提交接收成功后 TUI SHALL 显示未保存的队列预览，收到 committed 事件才按 InputID 在正式 transcript 显示恰好一条用户消息，并按 RuntimeEvent 顺序增量显示 assistant 文本。接收仅表示进程内 admission，不得声称 Session 已 durable。接收失败 SHALL 恢复原草稿、光标和历史浏览状态，且不增加已接收用户消息或输入历史。接收成功后的 turn 失败 MUST NOT 自动恢复 pending 草稿、重新提交或重试工具。

Runtime发布`tool_approval_requested`时，TUI SHALL暂停聊天composer的键盘路由并进入与该request identity绑定的modal approval overlay。overlay解决前的普通字符、Enter、方向键、Tab和粘贴不得修改或提交聊天草稿；已有草稿、光标和历史浏览状态必须保留，并在overlay关闭后恢复。TUI只通过强类型`resolve_tool_approval`或定向interrupt响应当前request，不得直接调用Policy、Session、Provider或Patch executor。

#### Scenario: Submit a non-empty prompt
- **WHEN** 用户在空闲状态输入文本并按普通 Enter，既不匹配换行规则，也没有激活补全
- **THEN** 输入进入等待接收状态，最多发起一次提交
- **THEN** 接收成功后显示队列预览，持续消费控制流；输入 committed 后 transcript 增加该用户消息

#### Scenario: Ignore an empty submission
- **WHEN** 输入仅为空白且用户按普通 Enter
- **THEN** TUI 不启动 Provider 请求且 transcript 不增加空消息，草稿保持原样

#### Scenario: Render ordered text deltas
- **WHEN** Runtime依次产生多个`assistant_text_delta`
- **THEN** TUI将增量按事件顺序追加到当前assistant消息

#### Scenario: Preserve the composer under an approval overlay
- **WHEN** 用户已有未提交草稿且当前turn打开approval overlay
- **THEN** overlay期间的按键和粘贴只路由到approval状态机，聊天草稿逐字节保持不变
- **THEN** overlay解决后原草稿、光标和浏览状态恢复且不会自动提交，resize只允许调整显示布局

#### Scenario: Prevent concurrent submission
- **WHEN** 提交或取回正在等待接收，或 approval 占据焦点且用户按 Enter
- **THEN** TUI不发起第二次提交、不排队，当前输入保持唯一执行路径

#### Scenario: Preserve multiline content exactly after normalization
- **WHEN** 草稿包含首行缩进、多行代码、尾部空格和尾换行并被接收
- **THEN** 提交的正文与草稿内容一致，不进行外围空白删除或 Unicode 规范化
- **THEN** 两种 Provider 都接收同一正文，终端尺寸与光标位置不进入模型请求

#### Scenario: Recover a rejected submission
- **WHEN** 提交接收返回错误
- **THEN** TUI 恢复提交前草稿、光标和历史浏览状态并显示安全英文错误
- **THEN** transcript 和输入历史中不增加该次输入，也不自动重试

#### Scenario: Keep an accepted failed turn distinct from rejection
- **WHEN** 提交已被接收，随后 Provider 失败、事件流异常或用户取消
- **THEN** 已显示的用户消息和输入历史保留，不自动恢复为待提交草稿或启动第二次执行

#### Scenario: Interrupt while admission is pending
- **WHEN** 提交接收尚未返回时用户按 Esc 或 Ctrl+C
- **THEN** TUI 保留取消意图，若接收成功则沿用当前会话中断路径并等待清理
- **THEN** 若接收失败则恢复草稿并清除取消意图，不误取消后续 turn

committed 用户消息 SHALL 结束前一个 assistant 文本 cell，后续 delta 创建新 cell；全部控制反馈与 RuntimeEvent 由同一长期有序消费者处理。

#### Scenario: Queue while a tool turn runs
- **WHEN** 普通工具运行期间用户编辑，且无激活补全时 Enter 提交
- **THEN** 草稿接收成功才清除，队列显示 queued，安全点提交后准确移入 transcript，不建立并发 stream

#### Scenario: Route completion acceptance through the existing submission path
- **WHEN** 用户用普通 Enter 接受一个内置命令候选
- **THEN** 补全完整名称后沿用本地命令的既有校验与控制路径，最多执行一次，不把部分命令提交给模型

#### Scenario: Keep Skill acceptance separate from admission
- **WHEN** 用户用普通 Enter 接受一个 Skill 候选
- **THEN** 只填入草稿，后续独立 Enter 才进入正常准备和 admission

### Requirement: Conversation continues in memory

一次成功 turn 结束后，TUI SHALL 返回可输入状态并允许提交下一轮。后续 turn SHALL 使用同一个会话级 Runtime 和启动时所选 Provider 的原生历史；Anthropic 与 OpenAI 历史不得互相转换或共享。

用户显式恢复兼容根线程或分支，或完成交互式分支切换时，TUI SHALL 在接受新输入前使用 `HistoryProjector` 的语义视图按 turn 顺序初始化 transcript，并继续使用已恢复的 Provider 原生历史。TUI MUST NOT 解析 JSONL payload、Provider wire、signature 或 encrypted reasoning。未指定 resume 的普通启动 SHALL 创建新 Session，不得隐式恢复最近历史；运行中切换 Provider 仍不属于本能力。

#### Scenario: Submit a second turn

- **WHEN** 任一已支持 Provider 的第一轮 completed 后用户提交第二条输入
- **THEN** TUI 启动下一轮并继续在同一 transcript 中显示消息
- **THEN** 所选 Provider 使用第一轮已提交的自身原生历史构建请求

#### Scenario: Submit a second OpenAI turn

- **WHEN** 使用 OpenAI conversation 的第一轮 completed 后用户提交第二条输入
- **THEN** TUI 启动下一轮并继续在同一 transcript 中显示消息
- **THEN** OpenAI Provider 使用第一轮已提交的 Responses 原生历史构建请求

#### Scenario: Submit a second Anthropic turn

- **WHEN** 使用 Anthropic conversation 的第一轮 completed 后用户提交第二条输入
- **THEN** TUI 启动下一轮并继续在同一 transcript 中显示消息
- **THEN** Anthropic Provider 使用第一轮已提交的 Messages 原生历史构建请求

#### Scenario: Restart the process

- **WHEN** 用户退出、重新启动 EasyCode 并显式选择兼容的根线程或分支
- **THEN** TUI 在进入 idle 前显示已完成 turn 的用户与 assistant 可见文本
- **THEN** 后续 turn 使用恢复后的对应 Provider native history

#### Scenario: Initialize the branch before enabling input

- **WHEN** 新分支完成交接，或者用户重启并恢复已有分支
- **THEN** TUI 在可提交下一输入前初始化已验证的目标 transcript，按原顺序展示继承及分支自身的可见历史
- **THEN** 下一 turn 使用分支对应 Provider 的原生历史，创建分支的命令与源草稿不会成为分支输入

#### Scenario: Restart without resume

- **WHEN** 用户退出并在未指定 resume 的情况下重新启动 EasyCode
- **THEN** TUI 进入一个新的空 Session，不自动选择旧历史

#### Scenario: Keep the selected provider fixed for a conversation

- **WHEN** 一个新建或恢复的 conversation 已按某个 Provider 创建
- **THEN** 后续 turn 继续使用该 Provider，且应用不会把另一 Provider 的原生历史注入当前请求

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

### Requirement: Failure is visible and recoverable

provider、stream protocol、timeout 或配置以外的 turn 错误 SHALL 以安全英文错误摘要显示。失败不得清除已有 transcript，且清理完成后用户 SHALL 能提交新的 turn。

#### Scenario: Display provider failure

- **WHEN** Runtime 产生 `turn_failed`
- **THEN** TUI 显示不含 secret 和请求正文的错误摘要
- **THEN** 已完成和已显示的消息仍保留

#### Scenario: Submit after failure

- **WHEN** 失败 turn 已完成清理且用户提交新输入
- **THEN** TUI 可以启动新的 turn
- **THEN** 失败 turn 的部分 assistant output 不进入 Provider 已提交历史

### Requirement: File approval uses a Claude-style deterministic overlay

TUI SHALL将typed Patch approval request投影为居中的modal overlay，按稳定顺序显示workspace相对路径、稳定英文风险摘要、完整有界unified diff和内核提供的三个选择：`Yes`、`Yes, allow all edits during this session`、`No`。初始焦点 SHALL为`No`；上下方向键在允许选择间循环，Enter提交当前选择，TUI不得根据终端尺寸或Provider来源改变决定语义。

只有`No`聚焦时Tab SHALL切换到拒绝反馈编辑器，提示用户说明“应该怎么做”；反馈为合法UTF-8，去除外围空白后至多16 KiB。反馈编辑器的Enter提交deny，Esc先退出反馈编辑器并保留overlay，再次Esc按中断语义处理。`Yes`与session allow不接受反馈，也不得提供候选内联编辑。Runtime声明的decision集合缺失、未知或与当前overlay identity不一致时，TUI必须失败关闭而不是猜测默认批准。

固定尺寸不足以完整显示diff时，overlay SHALL在自身viewport中滚动并持续显示路径、选择和当前位置；不得截断diff后仍允许批准。颜色不可用时仍须用文本、边框和焦点标记区分新增、删除和当前选择。resize只改变布局，不改变request、草稿、反馈或焦点语义。

Write approval SHALL 沿用同一 modal、默认 No、反馈、键盘隔离、滚动与 resize 契约，但使用明确的 Create file / Overwrite file 标题。create 展示完整新内容或全新增 diff、空文件说明、行/字节数和缺失父目录清单；overwrite 展示完整变化 diff。内容中控制字符必须可见转义而不执行终端控制。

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
- **THEN** overlay关闭后模型可通过新的tool call提出修订方案

#### Scenario: Scroll a large bounded diff
- **WHEN** 完整合法diff超过当前overlay viewport但未超过内核大小边界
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

### Requirement: Explicit text paste is atomic and bounded

对终端已解码并显式标识为 paste 的文本，TUI SHALL 在光标处原子插入规范化后的整个文本，内部换行、Tab、Esc、Ctrl+C 等内容 MUST NOT 被解释成操作键。随后到达的独立普通 Enter SHALL 按普通提交规则处理。空 paste SHALL 无操作。

草稿 MUST 不超过 4 MiB UTF-8 字节；插入或粘贴使规范化后的正文超限时 SHALL 整次拒绝、保持此前草稿及光标并显示不含正文的安全英文错误，不得截断后假装成功。

支持说明 MUST 明确：安全粘贴保证基于显式 bracketed paste/已解码事件；无此标记的输入按普通按键处理。不得声称 Shift+Enter 在所有终端可用、原始终端字节无损或草稿限额覆盖解码前缓冲。输入区帮助 SHALL 提供 Alt+Enter/Ctrl+J 等明确支持的换行方式。

#### Scenario: Paste code containing newlines and control characters
- **WHEN** 空闲 composer 收到含 CRLF、独立 CR、LF、Tab、Esc 和 Ctrl+C 的显式 paste
- **THEN** 换行规范化后一次插入，控制字符作为正文保留且不触发提交、取消或审批
- **THEN** 只有后续独立的操作键才能产生相应行为

#### Scenario: Reject an oversized paste atomically
- **WHEN** 新 paste 会使草稿超过 4 MiB
- **THEN** 原草稿、光标和历史浏览状态不变，显示安全错误，不生成部分新正文

#### Scenario: Accept the exact input limit
- **WHEN** 规范化后的输入恰好为 4 MiB 且不是全空白
- **THEN** 草稿可被编辑与提交，不因字符数或显示转义长度被错误拒绝

#### Scenario: Paste into a modal or an active turn
- **WHEN** 审批、命令详情或提交/取回等待占据输入焦点时收到 paste
- **THEN** 聊天草稿不变，不提交、不排队，也不把 paste 内部控制字符解释为批准或中断

### Requirement: Session input recall is bounded and preserves the working draft

TUI SHALL 提供当前 thread 的内存输入历史：以已有恢复语义视图中的用户文本初始化，并加入本进程接收成功的输入。不得访问全局输入历史、另写历史文件或从 UI 历史反向构建 Provider 请求。种子输入 SHALL 使用相同换行规范化；单条超限或全空白种子不进入 recall，不影响既有 transcript。

历史 SHALL 同时限制为最多 100 条及正文合计 8 MiB；相邻完全相同的输入折叠，超过任一预算按最旧优先淘汰。历史淘汰不影响 Session 事实。

输入补全激活时上下键 SHALL 仅选择候选，不进入 recall 或取回队列。未激活补全时，空草稿首视觉行按 Up SHALL 优先取回 queued auto；无 queued auto 时，以及其他符合 recall 条件的首视觉行 Up，才进入较旧历史，在末视觉行按 Down SHALL 进入较新历史；普通上下移动优先。首次浏览 SHALL 保存当前草稿与光标，包括纯空白草稿。越过最新条目 SHALL 恢复保存的草稿与光标。上翻召回后光标放在首视觉行最后一个可停靠位置，下翻召回后放在正文末尾。编辑召回文本 SHALL 结束浏览并将其作为当前工作草稿，不改写历史条目；这时之前保存的浏览前草稿被放弃。无条目、最旧边界以及非浏览状态底部 Down SHALL 无操作。

#### Scenario: Return from history to the original draft
- **WHEN** 用户浏览历史且没有修改召回文本，候选关闭后下翻越过最新条目
- **THEN** 原草稿包括空白、光标位置均恢复，不自动提交

#### Scenario: Adopt an edited recalled prompt
- **WHEN** 用户修改一个召回条目
- **THEN** 修改后的内容成为当前工作草稿并结束历史浏览，已存历史不变
- **THEN** 该修改只有在新的提交接收成功后才进入输入历史

#### Scenario: Evict old entries without changing the journal
- **WHEN** 新条目使条数或总字节预算超限
- **THEN** 最旧条目被淘汰直到同时满足预算，Session records 不变

#### Scenario: Seed recall from a resumed thread
- **WHEN** 应用已提供恢复后的语义历史视图
- **THEN** TUI 从其中用户文本生成有界 recall，不读取 journal 或 Provider native payload

recall SHALL 从有序已提交用户消息初始化；accepted live 输入加入后，committed 不得重复加入。取回指定 IDs 前必须校验按 FIFO 以 LF 连接并接原草稿的总量不超过 4 MiB，等待时冻结草稿，失败不得修改；新增队列项不得被连带取回。

#### Scenario: Lose a retract race without losing the draft
- **WHEN** 取回前输入已经被 claim
- **THEN** 显示 input_not_queued，原草稿/光标/队列事实不变，不复制已被消费的正文

#### Scenario: Navigate suggestions without changing recall
- **WHEN** composer 正在浏览一条召回输入且候选激活，用户按上下键
- **THEN** 只改变候选选择，历史条目、浏览前保存草稿和当前光标不变；接受补全作为正常编辑结束 recall

### Requirement: Prompt search respects the active input owner

聊天编辑框中的普通 Ctrl+R SHALL 先按既有规则取回最早的返还输入。没有返还项且编辑器可用时，它 SHALL 打开当前会话的输入历史搜索，收起速查、命令、技能和文件候选。普通键指非粘贴且不带 Alt 的按键。已有排队项、队列已满、活动回合及可编辑的手动压缩均不单独阻止搜索。等待提交、取回、模式确认、操作启动、停止清理或会话交接时 MUST NOT 打开搜索。会话选择器列表中的 Ctrl+R 仍刷新。

搜索独占按键。Esc SHALL 仅关闭搜索。Ctrl+C 关闭搜索，只有存在可停止目标时才按当前身份停止一次。审批、问卷和 Hook 信任优先，解除后在原聊天恢复搜索。流式输出、正常回合结束、Plan 邀请及新返还项均不得抢走搜索焦点。会话关闭、退役、替换编辑来源或重新挂载时 MUST 清除本次搜索。被消费的按键不再交给下层。

#### Scenario: Recover a returned input before searching
- **WHEN** 草稿非空且有两条返还输入，用户逐次按 Ctrl+R
- **THEN** 每次至多取回队首一项，合并超限时草稿和托盘均不改变，取回成功或失败的这次按键均不打开搜索。返还项全部处理完后再按一次才打开空查询

#### Scenario: Keep queue control outside the search
- **WHEN** 活动回合有排队输入，用户从空稿速查进入搜索，输入关键词得到两条匹配。此时有输入返还，用户继续按 Ctrl+R、Ctrl+D、Ctrl+B、Ctrl+O，最后按 Esc
- **THEN** 搜索内仅 Ctrl+R 浏览较早匹配，其他按键没有丢弃、交接或打开详情。界面提示有返还输入。Esc 不取回、不停止，回到聊天后可显式取回

#### Scenario: Respect a pending operation
- **WHEN** 已接纳的启动请求尚未取得回合身份，或正在等待取回、Plan 实施启动或压缩停止清理，用户按 Ctrl+R
- **THEN** 不打开搜索，不缓存快捷键。原操作照常结算。回合正式开始后即使原请求仍在，也允许用户再次按键搜索

#### Scenario: Prioritize a blocking request and resume the same search
- **WHEN** 用户已选中较早匹配，期间出现审批、问卷或 Hook 信任，并在该界面操作和缩放
- **THEN** 搜索隐藏且不接收这些按键。解除后原查询和选择仍在，草稿、有效的控制结果及新内容提示保留。若其间发起停止，等待清理时不能回填或重复停止。旧聊天退役后，下一次挂载没有旧查询或可接受的旧结果

#### Scenario: Stop only active work
- **WHEN** 分别在空闲空稿、普通活动回合、随回合进行的自动压缩和独立手动压缩期间打开搜索并按 Ctrl+C
- **THEN** 空闲时只退出搜索，不退出应用。普通回合和自动压缩只中断所属回合，手动压缩只停止该次压缩。均不提交草稿，不给后续工作留下中断意图

### Requirement: Prompt search uses the current bounded recall window

搜索 SHALL 只取打开时本线程上下键召回的实际窗口。窗口沿用已有的换行规范化、全空白过滤和相邻同文折叠规则，最多 100 条、正文合计不超过 8 MiB、单项不超过 4 MiB。超出预算先淘汰最旧项，再按搜索规则去重。只包括恢复进入该窗口的用户原文、本进程已接纳的对话输入、已提交的 Plan 实施正文和已有的可召回本地命令。MUST NOT 从其他会话、磁盘、返还托盘、未提交草稿或转录补入候选，不额外收录助手回答、工具、Hook、推理、Skill 正文或文件内容。

空查询 SHALL 隐藏历史正文，不可接受。非空查询在每条完整输入内按连续子串匹配，ASCII 字母忽略大小写，其余字符精确匹配，不修剪空白，不做 Unicode 归一化。按最近到最早排序，完全相同的原文保留最近一次及其意图，不重写普通召回列表。有效查询变化回到最近命中。Ctrl+R 或 ↑ 找较早一项，↓ 找较新一项，边界不循环。无历史、等待输入查询和无匹配须可区分。结果失效后 MUST NOT 接受旧匹配。

#### Scenario: Find a later line without including other sources
- **WHEN** 恢复会话后，某条用户原文最后一行含 `Retry 支付`，助手回复和文件内容也含这段文字，另一条较旧的输入已被淘汰
- **THEN** 搜索 `retry 支付` 仅匹配窗口内该用户输入，预览能看到命中位置，省略的部分有提示。搜索不会读回被淘汰的输入

#### Scenario: Navigate unique matches without changing recall
- **WHEN** 窗口从早到晚有 `Check A`、`check B`、`Check A`，用户输入 `check`，连续向前再向后浏览
- **THEN** 首项为最近的 `Check A`，较早一项为 `check B`，到边界仍保留当前项，返回后仍有两项。关闭搜索后普通上下键仍可依次到达原三条

#### Scenario: Keep an open search stable while history changes
- **WHEN** 先前被退回的对话输入已从托盘丢弃但仍在召回窗口中，搜索期间 Plan 实施正文正式提交，追加到普通历史且挤出最早一项
- **THEN** 本次搜索的候选、计数、已选原文和顺序保持不变。下一次打开按新的召回窗口取值。取消不撤销新增事实，回填也不消费或重新排队任何输入

#### Scenario: Keep empty and failed searches inert
- **WHEN** 用户打开搜索，先输入命中的查询，再追加至无匹配并按 Enter，最后按 Ctrl+U 清空并按 Tab
- **THEN** 只有实际选中可辨认匹配时才可回填。无匹配和空查询不展示旧结果、不退出搜索、不改草稿

### Requirement: Prompt search edits the query independently

搜索 SHALL 以空查询开始。普通文字、空格、多字符输入和显式粘贴只编辑查询，最多 256 个 Unicode 码点。粘贴中 CR、LF、Tab 各转为一个空格，其他控制字符、非法码点或超限输入整次拒绝，给出不含输入正文的英文提示，保留原查询与选择。空粘贴无操作。Backspace 或 Ctrl+H 删除最后一个完整字素，Ctrl+U 清空，空查询继续删除不退出。粘贴内的按键、Alt+Enter、Ctrl+J、Shift+Tab 和其他未分配按键 MUST NOT 选择、提交或执行聊天动作。

#### Scenario: Type and paste a query without invoking the composer
- **WHEN** 搜索中键入 `?`、`/`、`$` 或 `@`，粘贴含 CRLF 和 Tab 的文字，再按 Alt+Enter、Ctrl+J、Shift+Tab
- **THEN** 特殊前缀仍是查询文字，CRLF 变为两个空格，Tab 变为一个空格。没有速查、补全、模式切换、回填或提交

#### Scenario: Reject the whole invalid edit
- **WHEN** 查询中已有中文、组合重音和 ZWJ 表情，用户删除一个字素，再分别粘贴含 Esc 的文本及超出剩余容量的文本
- **THEN** 删除不拆字素。每次拒绝均保留原查询、选择和草稿，提示不回显被拒内容。下一次有效编辑或清空后撤下错误，按新查询重新匹配

### Requirement: Prompt search accepts only the visible selection

搜索 SHALL 显示当前会话范围、查询、匹配位置和命中附近的摘要，最近项靠近下方查询框。选中标志与首处命中在无色时仍可辨认。控制和双向字符仅作安全显示。查询尾部与插入点一致，具备可靠定位时沿用真实终端光标，失焦或被覆盖时撤下。搜索不移动背景阅读位置，不提供背景点击、滚动或按键目标。

接入整帧写入确认的终端 SHALL 只允许接受本次挂载、当前焦点和尺寸下已经完整显示的当前匹配。查询、选择或有效几何变化后须重新显示。回到可编辑聊天画面前，连续普通 Enter 或 Tab MUST NOT 触发发送、执行命令或接受补全。缺少帧回执能力的界面沿用本地键盘交互，仍只允许接受可辨认的当前项。空间不足时不能盲选或暗中移动，仍可关闭或停止工作。

#### Scenario: Never accept a replaced or unpainted result
- **WHEN** 可见匹配为 A，用户切到同样宽度的 B，或改为同长度查询，先后发生合帧、旧帧迟到、失焦、重新获焦或短写
- **THEN** 之前的画面不能确认新匹配。正常写出当前结果前的 Enter 和 Tab 不回填、不延迟执行。相同选择和布局下的流式刷新不要求用户反复等待。短写沿用原输出失败处理

#### Scenario: Prevent repeated selection keys from submitting a draft
- **WHEN** 用户在已显示的结果上按 Enter 或 Tab，编辑框尚未完整显示时紧接着再按确认键
- **THEN** 仅第一次回填，后续确认不发送、不排队、不打开或接受补全。显示当前编辑框后下一次独立按键才按普通规则处理。审批等更高优先级操作继续由各自界面接收

#### Scenario: Keep selections and Unicode text identifiable across a resize
- **WHEN** 命中在长输入末行、组合字素内部或控制字符旁边，窗口从 80×24 缩到 28×10、1×1 再恢复
- **THEN** 28×10 可搜索和导航，摘要标记命中及省略方向，预览无控制序列注入或越界。极小窗口不接受文本、移动或回填，恢复后查询、选中身份不变。摘要、样式和省略标记均不进入原文

### Requirement: Prompt search restores an editable draft and its intent

普通 Enter 或 Tab SHALL 只用选中条目的完整召回原文一次性替换当前草稿，光标移至末尾，结束普通历史浏览，抑制命令、技能和文件补全。关闭而未接受时 SHALL 保留原草稿、字素光标、普通历史导航和原样发送确认。历史同时追加时，保留仍可召回的位置和浏览前的工作稿，不复活已淘汰条目。

与当前或浏览前受保护草稿完全同文时 SHALL 保留原有保护，优先保留尚需原样发送确认的草稿。其他结果以最近同文条目的意图为准。首词未改变时，已知的普通正文和显式技能意图优先于同名命令。原有本地命令维持命令语义。本进程新接纳的默认对话输入在其自身提交事实到达前沿用正常解析，之后新开的搜索以该次提交是否携带技能为准。禁止从显示文字推断已加载的技能，迟到的提交不得改变其他同文条目的意图。仅实际改变首词才解除其意图保护。下一次独立操作才允许按原规则续行、确认、执行命令或准备输入，提示 SHALL 与实际动作一致。

#### Scenario: Restore a draft under active history navigation
- **WHEN** 用户从带空白和多行的半成稿上翻，打开搜索并修改查询，缩小再放大窗口，按 Esc 后下翻越过最新项
- **THEN** 搜索关闭时仍在原召回位置。越过最新项后恢复之前保存的工作草稿和光标，没有被搜索词或预览覆盖

#### Scenario: Preserve the selected text and intent
- **WHEN** 用户分别回填带缩进和尾换行的多行输入、原为正文的 `/compact @src/x`、原为技能的 `/model` 或本地命令 `/effort help`
- **THEN** 保留完整召回字节，绝不立即执行。另行提交时第一项按当前交互规则准备，第二项不压缩且保留字面文件引用，第三项按当前来源准备技能，不可用时保留草稿并报错。最后一项才执行原本地命令

#### Scenario: Resolve duplicate text and keep the rewind guard
- **WHEN** 同一原文先后曾是不同意图，用户从普通草稿和同文受保护的历史分支草稿分别接受该结果
- **THEN** 普通草稿使用最近一次意图。历史分支草稿保留其原意图和原样发送确认，即使用户先上翻到别项再搜索回来。普通提交键打开确认并默认返回编辑。更改参数解除原样确认但保留首词意图，移动光标或缩放不解除任何保护

#### Scenario: Bind a late confirmation to its original input
- **WHEN** 两份同文对话输入先后进入召回，较早一份的提交确认在同文折叠之后才到达。用户打开搜索，期间较新一份的技能提交也得到确认
- **THEN** 较早确认不改写最近一项。本次搜索仍按打开时的意图回填。下次搜索保留较新输入的已确认技能意图。关闭搜索后，其他输入接纳失败时恢复草稿也不能丢失这项已确认事实

#### Scenario: Show the action that the restored draft will perform
- **WHEN** 原为字面正文的 `/new` 回到编辑框，随后用户按普通 Enter，或用户回填以反斜杠结尾的普通正文并按 Enter
- **THEN** 前者不提示或发起创建会话，仍需原样确认时提示确认。后者按原续行规则处理，不发送。只有真正按创建命令分派的输入才可提示创建

### Requirement: Searching prompts has no execution or persistence effects

打开、修改查询、导航、缩放、退出和回填 SHALL 仅操作本地界面。搜索本身 MUST NOT 触发历史正文补读、工作区发现、附件准备、网络、工具、权限请求、Hook 执行、排队、会话写入或增加输入历史。已有操作仍按各自身份结算，用户明确停止或撤销在途文件候选沿用原路径。旧的补全和局部反馈不得重新打开候选或改写回填结果。查询及展示状态不得写入会话、模型请求、诊断日志、遥测或缓存来源。无头输入和外部控制协议维持原行为。

#### Scenario: Continue the same conversation after searching
- **WHEN** 在已提交历史、输入意图、实际附件、上下文来源与推理设置一致的条件下，一条路径手输，另一条先搜索并回填，再各自显式提交相同最终文本，随后对照未中断与恢复续写
- **THEN** 正式提交前检索与回填没有新增请求或日志事实。两种 Provider 分别保持请求规范字节、原生项顺序和缓存指纹一致

#### Scenario: Discard stale completions and preserve live facts
- **WHEN** 在文件候选尚未返回时打开搜索，期间收到旧文件结果、设置回执和实时消息，随后回填另一条输入
- **THEN** 旧候选与过期的局部反馈不能覆盖当前输入。仍有效的设置观测和真实消息保留，返回聊天时能看到期间的新内容，搜索操作没有额外读取附件、发起文件搜索或补读历史正文

### Requirement: Composer layout is safe deterministic and cursor aware

输入区 SHALL 根据终端宽高软折行，最多显示 8 行正文并在尺寸受限时进一步收缩，光标始终在可见区域。resize MUST 不改变正文、字节光标或历史条目。窄屏 SHALL 优先显示光标和正文，再按可用空间显示提示。尚未取得尺寸时按 80x24 渲染。光标移动与显示 SHALL 使用一致的字素/显示列映射，纯 render 不执行 I/O 或修改业务状态。

LF SHALL 显示为换行，Tab SHALL 按 4 列制表位展示。C0（LF/Tab 除外）、DEL、C1、双向控制字符 SHALL 显示为可见转义，不得执行原始终端控制。相同安全显示规则 SHALL 用于已提交用户消息。展示副本 MUST NOT 回写正文、Provider 请求、Session 或 cache fingerprint。无色模式 SHALL 仍提供可见的插入位置，转义显示和光标标记不得造成正文光标落在字素中间。

普通聊天 SHALL 在同一终端视图下沿提供可辨识的输入区域。空间充足时，上下分隔线围合编辑正文，首个可见输入行有独立提示符，续行与首行正文左对齐。空且可编辑时显示简短占位和插入位置。占位、光标、行号、分隔与提示 MUST NOT 进入草稿、补全、召回或提交。冻结态不得暗示可以提交。输入随草稿向上增高，正文不足一屏时留白位于聊天内容与底部控件之间。

同尺寸、同编辑行数及焦点下，正文增长、消息换行和常驻状态值更新 MUST NOT 推动编辑区上下跳动。发送、换行、帮助和已有回看入口按真实可用性及空间取舍，避免重复提示。保留现有单行状态字段的语义和优先级，不另增常驻状态行。空间不足时先舍弃装饰与提示，优先保留光标、草稿、可操作队首、当前候选与必要动作。阻塞交互继续优先接管焦点。

#### Scenario: Resize a long draft
- **WHEN** 多行或长单行草稿在正常、窄屏和极小尺寸之间切换
- **THEN** 正文和字节光标不变，视口调整使插入位置可见且不出现负尺寸或越界

#### Scenario: Keep the caret in a smaller allocated input area
- **WHEN** 八行以上的草稿末尾有光标，终端尺寸不变，队列、候选和错误通知把可用编辑区压缩到两行，随后这些控件退出
- **THEN** 实际显示的编辑行始终包含插入位置。上下移动先走真实软折行，仅在整份草稿首尾按原规则召回，Home/End 仍按逻辑行。缩放和辅助行收放不改变原始字节、光标或历史导航状态
- **THEN** 候选仍可辨识时选中项与当前动作同时可见。宽度或高度不足时隐藏并停用候选接受键，不能把不可见的旧候选提交或插入

#### Scenario: Render a terminal escape safely before and after submission
- **WHEN** 草稿包含终端控制字符并随后被接收
- **THEN** 输入区与用户 transcript 均显示可见转义，不输出可执行的原始控制字符
- **THEN** 提交正文保留输入规范化后的原值

#### Scenario: Keep UI state out of requests
- **WHEN** 同一正文经过不同尺寸、光标移动或历史浏览后被提交
- **THEN** 双 Provider 的对应请求 canonical bytes 与稳定前缀不受这些 UI 操作影响
- **THEN** 同一已提交历史在 uninterrupted 与 restored 路径生成等价的后续请求、原生 item 顺序与 fingerprint

#### Scenario: Render without color
- **WHEN** 输入区以无色方式显示含中文、emoji 和软折行的草稿
- **THEN** 仍能识别插入位置，显示列计算与光标移动一致

#### Scenario: Recognize an idle input immediately
- **WHEN** 以 80×24 打开无草稿的普通聊天，历史很短或尚无历史
- **THEN** 输入区位于下沿，具有上下边界、单一提示符、可见插入位置、占位和可用的输入引导。输入可发送内容后提示发送
- **THEN** 输入首个字素后占位消失，清空后恢复，空稿 Enter 不会发送占位，空稿速查与候选规则不变

#### Scenario: Keep the editing position stable during output
- **WHEN** 编辑含硬换行和软折行的草稿，后台输出从不足一屏增长到多屏并刷新状态值
- **THEN** 相同布局下编辑区底部与插入位置的屏幕行保持稳定，续行不重复提示符，出现屏外历史时可发现回看方式
- **THEN** 草稿超过可用行数后仅移动编辑视口，返回短草稿后恢复可用聊天高度

#### Scenario: Preserve controls before decorations
- **WHEN** 有队列、长草稿或候选时调整到 28×10、20×5、1×1 再放大
- **THEN** 28×10 的可操作队首、适用的取回操作与激活的选中候选按焦点保留，补全占用按键时只提示真实可用的操作。20×5 不因装饰丢失光标或必要操作，1×1 可编辑时仅保留可见插入位置
- **THEN** 冻结、审批、问卷或 Hook 审查时不显示可提交的假光标，恢复后正文、光标、队列和选择保持正确

#### Scenario: Avoid double wrapping at an explicit newline
- **WHEN** 一行恰好用完可编辑列后输入单个 LF、继续输入中文并在行尾与下一行之间移动
- **THEN** 只产生一次逻辑换行，不插入额外空行。只有用户连续输入的 LF 才保留相应空白行，末列仍可定位插入点

### Requirement: Interactive operations are bound to a live host

宿主 SHALL 在交互操作实际执行时检查会话寿命，为需要 Context 的操作提供独立的取消范围，保留上游值、期限和取消信号。长期 UI 状态不得保存 Context 或以后台 Context 继续操作。缺少必需上下文、执行权已撤销或宿主已停止接纳时 MUST 拒绝尚未开始的调用。已开始的调用由目标按自身提交点决定结果，撤销不代表退出。仍有效的请求按原有交互规则解除等待并保留应恢复的输入，失败使用安全英文反馈。

#### Scenario: An operation has no valid context

- **WHEN** 聊天装配缺失必需的生命周期，或提交、查询、审批、问卷、Hook 信任等操作无法取得有效上下文
- **THEN** 相应目标未被调用，未产生输入、授权、回答或读取副作用，当前请求不得永久停留在发送中

#### Scenario: A scheduled command starts after retirement

- **WHEN** 某次挂载的命令尚未执行，该会话已关闭或命令所属请求已撤销
- **THEN** 命令迟到执行时不得再发起目标调用，也不得影响新挂载，即使新挂载指向相同线程

#### Scenario: One panel yields while other work continues

- **WHEN** 用户关闭或替换仍在等待的面板查询，旧响应、快照或交付错误随后到达
- **THEN** 旧查询不得重开面板、覆盖新请求或再次恢复草稿，活动回合和其他有效查询保持独立

#### Scenario: A panel closes after acceptance but before its snapshot

- **WHEN** `/context` 或 `/cache` 已收到成功接纳，快照尚未到达，用户关闭该次查询或切换会话
- **THEN** 关闭只作用于对应查询，保留已经结算的输入事实，不误触取回、退出或下一回合的停止。该查询的迟到快照不得打开面板
- **THEN** 对应请求尚未接纳就关闭时，恢复应保留的草稿一次。更高优先级交互已经消费的键不能同时关闭它

#### Scenario: A reminder outlives the wait that produced it

- **WHEN** 提醒已生成但尚未投递，用户已有新交互、原等待结束或会话已退役
- **THEN** 尚未开始投递的旧提醒不得再调用通知目标。已交付的提醒由控制器按原等待身份复核，不因界面刷新重复投递

### Requirement: Interactive cancellation follows the authoritative admission outcome

TUI MUST 区分撤销本次交付、显式请求停止、显式取回和关闭。进入控制器的命令 SHALL 按自身提交点和确定回执结算。调用返回不得重复安装有序反馈。停止意图只作用于可证明关联的目标。过期的局部反馈不得撤销已确认的设置或恢复旧界面。

#### Scenario: Cancellation wins before admission

- **WHEN** 提交在开始执行前已撤销，或在接纳前取消并确认未接纳
- **THEN** 草稿、光标与历史浏览状态恢复一次，未增加输入记录，旧停止意图不得触及下一次提交

#### Scenario: Explicit stop races with a starting input

- **WHEN** 用户在等待接纳时显式请求停止，随后输入被确认立即启动，匹配的回合开始事件到达
- **THEN** 按已接纳输入结算一次，仅对该回合发送一次定向停止，等待真实终态，不把已接纳输入恢复成未提交草稿

#### Scenario: A queued input outlives its submission context

- **WHEN** 输入已进入队列，交付上下文结束或用户已要求停止原活动回合
- **THEN** 不产生隐式取回、重提或对后续无关回合的停止，预览、认领和返还遵循控制器的有序状态

#### Scenario: A compaction has its own stop target

- **WHEN** 手动压缩在停止意图之后才确认启动，或用户停止回合内自动压缩
- **THEN** 前者只定向取消已接纳的压缩，后者只中断所属回合，迟到失败不能撤销另一目标的等待

#### Scenario: An active turn overlaps a pending submission

- **WHEN** 活动回合期间追加输入仍在准备，用户明确停止当前工作，随后自动压缩开始或该输入获准排队
- **THEN** 可撤销尚未接纳的准备。停止只针对已显示的回合一次，自动压缩不得重复中断所属回合。排队输入按实际认领或返还结算，不转移停止意图

#### Scenario: Admission succeeds before the control stream closes

- **WHEN** 只有接纳事实已经确认，后续快照、回合开始或终态尚未到达，控制流关闭
- **THEN** 保留最后确认的事实并按原关闭规则报告未确认的结果，不推断拒绝、重复提交或保留可作用于另一请求的停止意图

#### Scenario: Resolving a blocking request races with its terminal

- **WHEN** 审批、问卷或信任回复已发送，原交互已解决或终止，同类新请求出现后旧交付错误才返回
- **THEN** 新请求的选择、反馈和可操作性保持不变，不重复回复或本地伪造已解决事实

### Requirement: Session handoff and shutdown retain ownership of interactive operations

会话切换准备、候选聊天和来源聊天 SHALL 具有可区分的有效期。宿主关闭时 MUST 先拒绝新操作并取消在途操作，允许控制流解除背压，等待已实际开始的操作结束后再释放其借用的资源。最终清理不得依赖 UI 继续接收消息，调用方超时不转移清理责任。

#### Scenario: A candidate is rejected or activated

- **WHEN** 候选准备被取消，或候选成功接管后结束本次切换操作
- **THEN** 接受候选前的取消只回收候选并保留健康来源，已经发布的创建结果仍可定位。激活后仍能在目标上查询和提交，来源迟到结果无效

#### Scenario: Source retirement fails after acceptance

- **WHEN** 交接已经接受，来源清理失败或目标在激活前结束
- **THEN** 不重新启用已经退役的来源，不向未激活候选投递聊天命令，宿主完成剩余清理并保留失败与已发布创建事实

#### Scenario: The terminal exits with work in flight

- **WHEN** 宿主不再消费控制输出，存在尚未运行的命令和已开始的操作，关闭等待达到期限
- **THEN** 未运行的命令不占用清理等待，已开始的操作收到取消，控制器可退出，唯一清理方在操作结束后完成资源释放并保留失败信息

### Requirement: Each interaction settles against one effective focus

聊天界面 SHALL 以同一优先级决定可操作界面、渲染和按键去向。一次按键只能按进入时的有效焦点解释一次，允许该语义规定的组合动作，MUST NOT 因关闭、抢占或恢复而向下一个焦点再次派发。被覆盖界面只恢复仍然有效的本地状态，期间收到的有效控制结果不得被旧快照回滚。

#### Scenario: A blocking interaction covers a focused surface

- **WHEN** 用户在帮助、技能或转录页浏览时收到问卷、Hook 信任或审批，随后输入、粘贴、调整窗口或处理决定
- **THEN** 只有最高优先级交互接收按键，解除后可恢复仍有效的浏览身份与草稿，已失效的速查或候选不被强行重开
- **THEN** 在被覆盖期间已完成的提交或取回不会因恢复界面而重做

#### Scenario: Closing an overlay does not replay its key

- **WHEN** 一个 Esc 已用于退出拒绝反馈编辑、关闭帮助、收起补全或从详情返回
- **THEN** 同一个按键不得继续关闭下一层、取回输入、停止回合或退出终端，后续按键按新焦点重新判定

#### Scenario: Different local modes own their exit key

- **WHEN** 用户在问卷编辑、审批反馈、Hook 信任决定或从插件进入的 Hook 浏览页按 Esc
- **THEN** 仅按当前模式执行退回、拒绝或返回原页等已有动作。浏览返回仍保留有效的插件选择，局部退出不触发下一层的取消或决定

#### Scenario: The first edit follows a quick reference

- **WHEN** 编辑器的速查可见时收到第一个普通编辑键，或用户在空闲的完整帮助中按 Ctrl+C
- **THEN** 前者收起速查并且只执行一次编辑，后者仅关闭帮助，均不发出停止或退出请求

#### Scenario: One stop is issued across a focus transition

- **WHEN** 用户在允许关闭并停止活动工作的界面按 Ctrl+C，焦点随即变化，停止尚未结算
- **THEN** 只对规定的回合或独立手动压缩发送一次停止，重复按键不产生第二次决定或意外退出

#### Scenario: A draft competes with completion and a local command

- **WHEN** 含补全的草稿发生提交、局部命令分派或恢复，期间到达较早的文件候选或控制反馈
- **THEN** 每次操作只按其实际结果更新一次正文、光标、历史、选择及原始发送意图，过期候选不能覆盖新编辑或成为一次提交

#### Scenario: A task panel spans confirmed changes

- **WHEN** 用户从候选进入任务面板，期间任务更新、队列返还或主线提交，随后关闭面板
- **THEN** 在当前布局恢复仍属该次打开的原稿、字素光标与有效阅读锚点。保留最新有效历史、任务事实、返还输入与新内容标记，不因草稿修订值重复接受旧检索结果

### Requirement: Ordered control projection preserves independent interactions

同一会话的命令回执、输入状态、事件与关闭信号 SHALL 按交付顺序各处理一次。与当前操作匹配的更新可以影响多个关联界面，MUST NOT 清除无关交互、重复发送操作或跳过后续反馈。本地导航、渲染和尺寸变化不得借由刷新其他界面产生额外业务调用。

#### Scenario: Turn settlement occurs behind a panel

- **WHEN** 阻塞交互、输入队列和只读面板同时存在，收到匹配的已解决、提交或终态事实
- **THEN** 各界面只结算对应事实，保留仍有效的草稿、面板与队列状态，后续回合可继续接收控制反馈

#### Scenario: A rejected projection cannot clear a later interaction

- **WHEN** 收到其他会话的事件、与已知活动身份冲突的终态或失效请求的局部回复，随后收到本次操作的有效控制项
- **THEN** 前者不得重置当前等待、审批、计划或提示，后者仍按序处理一次。合法的启动前失败即使没有活动回合也能结束对应的等待

#### Scenario: Output delivery ends with work still visible

- **WHEN** 最后一项已确认结果到达，控制流关闭且尚有未确认的等待
- **THEN** 已确认事实保留，未确认操作按各自关闭语义收口，既不再次订阅已关闭的流，也不通过自动重提猜测结果

#### Scenario: A local refresh has no unrelated side effects

- **WHEN** 用户浏览帮助、调整窗口或重复渲染时恰有可补读正文、文件候选或待处理通知
- **THEN** 这些本地操作不会触发正文补读、索引查询、提交、授权或重复交接，已在途结果与用户交互对提醒的既有作用仍然有效

#### Scenario: A file target is revealed by resize

- **WHEN** 尺寸变化使已有文件补全目标可以展示，或在已有查询尚未返回时再次缩放
- **THEN** 仅重算布局、选择和可见性，不发出新检索或增设等待者。下次允许检索时按当前目标判断是否需要请求，旧行不得因重新可见而生效

#### Scenario: A session switch supersedes local state

- **WHEN** 切换被拒绝，或切换完成后来源界面的延迟消息到达
- **THEN** 前者按原有规则恢复来源输入和有效交互，后者只展示目标自身初始化结果与明确指定的交接草稿，不继承来源的面板、候选或待回复决定

#### Scenario: A resize arrives after acceptance and before activation

- **WHEN** 宿主已接受候选，目标尚未激活，期间发生缩放并到达来源的嵌套批次
- **THEN** 只保存最新窗口尺寸，不再由来源发起查询或提交。目标激活后按最新尺寸展示，初始订阅与必要读取各按原有规则启动一次

### Requirement: Retired panel snapshots cannot veto unrelated controls

聊天界面 SHALL 依据当前交互的有效状态分别决定按键归属、编辑、控制提交和会话切换。已关闭面板的过期忙碌快照 MUST NOT 持续阻止其他有效操作。界面的可操作状态不得替代宿主的最终准入，也不得清空仍在途的请求或未处理输入。

#### Scenario: Request handoff after leaving a busy browser

- **WHEN** Hook 浏览器曾收到忙碌快照，用户随后关闭浏览器，相关工作结束，当前聊天已符合切换条件
- **THEN** 无须重新打开浏览器即可请求切换。真实许可仍由宿主处理。接管前宿主拒绝或候选撤销，且已确认清理成功和来源健康时，保留来源、原草稿和真实宿主反馈。接管后不得重新接受来源输入
- **THEN** 仍有待处理输入、标题修改、推理设置变更或真实进行中的操作时，原有对应限制继续生效

#### Scenario: Keep different exclusions for browsing and switching

- **WHEN** 当前没有管理请求或真实运行，输入队列中只有已退回但尚未处理的条目
- **THEN** 保留该条目，会话切换仍被阻止。已退回条目本身不禁止原本允许的 Hook 管理。已领取和待接纳输入继续受各自限制
- **WHEN** 用户离开曾经忙碌的浏览器并请求查看已有的新会话来源
- **THEN** 旧快照不再阻止来源查看。单纯的查询或设置提示不会被误当成仍在进行的设置写入。新建会话准备就绪时仍需按当前状态复核切换资格

#### Scenario: Preserve a preempted interaction

- **WHEN** 审批、问卷或信任请求抢占已打开的界面，随后收到回执、刷新、尺寸变化或取消
- **THEN** 保持原焦点优先级。同一按键不得继续传给下层。仅恢复仍有效的选择和草稿，不发送重复命令。真实关闭后迟到消息不得重新激活界面

### Requirement: Interactive caret and visible regions follow the presented frame

具备可靠定位能力的交互终端 SHALL 将真实终端光标停在当前获焦编辑器的插入点，与用户看到的字素位置和输入法预编辑位置一致。显示标记不得挤移后文、拆开字素或额外制造折行。未取得尺寸、无法可靠定位或极小时 SHALL 使用可见且不改变正文的降级表示。冻结或失焦时不得保留背景编辑光标。无色显示仍应提供可见定位，非交互输出不增加终端指令。

正文、编辑器、活动、辅助与覆盖区域 SHALL 使用同一份尺寸与焦点结果。可交互区域仅依据本次挂载已完整写出的有效画面。被合并、被裁去、部分写入或失效的画面 MUST NOT 作为已显示的依据。终端控制信息仅在输出边界消费，不能泄漏内部标记，关闭和取消后恢复程序接管的光标状态。

#### Scenario: Type Chinese in a wrapped draft
- **WHEN** 在支持定位的交互终端，用户在含中文、组合字符、emoji、Tab 的多行草稿中间使用输入法，期间发生后台刷新与缩放
- **THEN** 最终显示的真实光标与可见插入点位于同一行列，输入法预编辑参考该位置，后方内容不随光标移动而整体右移
- **THEN** 弹层获得焦点后原插入点失效，返回时按新尺寸恢复，取消和退出不留下错误的光标位置或可见性

#### Scenario: Separate initial estimates from terminal measurements
- **WHEN** 首次启动尚无终端尺寸、首份实测尺寸恰好与默认值相同，或快速缩小再恢复原尺寸
- **THEN** 估排期间不按默认尺寸定位或声明任何可点击区域。即使宽高数值相同也要重新确认当次画面，旧尺寸或旧会话的写入结果不能重新生效
- **THEN** 空稿、只移动光标且正文不变、最后一列和没有底部状态行时，真实插入点与同一画面的编辑位置一致

#### Scenario: Handle focus changes and control writes between frames
- **WHEN** 编辑期间报告失焦、重新获焦、切换鼠标模式、出现独占层、恢复终端或退出
- **THEN** 失焦和独占时撤下背景插入点。普通模式输出完成后仍有效的编辑位置继续可见。恢复或重排后的第一帧以新基准绘制，不错行、不清除最后一行正文
- **THEN** 控制消息本身不修改草稿、不确认选择、不重置等待提醒。无焦点报告的终端仍能键盘编辑，关闭后不遗留程序接管的终端模式

#### Scenario: Discard superseded or incomplete screens
- **WHEN** 两次重排仅最后一帧实际写出，或输出遇到短写、关闭、尺寸变化或会话换绑
- **THEN** 仅完整且仍有效的画面提供区域与光标坐标，旧几何不能跨挂载生效，失败沿用原输出错误路径
- **THEN** 普通终端内容不含内部关联标记。重复读取界面不改变代次、不写终端、不触发业务动作

### Requirement: Chat guidance reflects the currently available action

普通编辑区 SHALL 按真实焦点与输入状态显示最重要的可用动作。区分普通发送、活动回合排队、取回、候选接受、等待接收与停止清理。只有确实可用时才提示中断或退出。独占交互只展示当前层动作。工作期间 SHALL 依据已有可观察事实提供至多一行紧凑阶段反馈，结束即释放，不用虚构耗时、完成率或工具终态。相同高度下阶段变化不得使输入跳动。

#### Scenario: Present queue and candidate actions without misleading shortcuts
- **WHEN** 空闲时开始输入，随后进入活动回合，出现排队输入、补全候选和待接收状态
- **THEN** 主动作依次匹配发送、排队、可用的队列操作和候选接受。候选占用的按键不再提示为取回或发送，等待接收时不提供第二次提交
- **THEN** 28×10 下队首、必要队列操作、选中候选与光标在预算内，不额外增加教学行或隐藏重要警告

#### Scenario: Report actual progress through interruption
- **WHEN** 发生真实推理、工具执行、审批占用、停止清理并结束
- **THEN** 阶段反馈只显示实际活动及适用操作，不重复已有提示或暴露原始参数。审批时由审批界面接管，停止清理时不再引导发送，结束后保留真实结果并释放临时行

#### Scenario: Show the actual next action on a recalled or special draft
- **WHEN** 草稿是仅空白、未编辑的回退输入、末尾反斜杠、带明确标题的 `/branch` 或 `/fork`，或正处于文件候选刷新和命令补全
- **THEN** 按真实情况提示无发送、确认后发送、续行、保留标题末尾反斜杠、等待或执行及回填。候选隐藏、撤销、过期和重开后不沿用旧动作
- **THEN** 补全只接受原有输入规则允许的目标。Tab 重新打开与接受区分，Shift+Tab 不与可见候选冲突，不因显示提示而执行命令或访问文件

#### Scenario: Paste a long draft without activating controls
- **WHEN** 收到带粘贴标记的多行正文，包含单独问号、命令前缀、Tab、回车、终端控制文字、中文和表情
- **THEN** 按原编辑规则作为一次输入处理，换行规范化，原文不变成占位或摘要。没有触发速查、补全接受、提交、模式切换或队列操作
- **THEN** 超出原输入上限时拒绝整个改动并保留之前的草稿和光标。正常长稿显示所在行范围和被省略方向，仍可逐字编辑，收起后不保留过期行号

#### Scenario: Keep the original decision visible under a reminder
- **WHEN** 等待提醒出现时顶部正在显示提问、错误、审批或问卷，或活动期间只有 Patch、任务与状态内容改变
- **THEN** 提醒只使用已经分配的安全位置，不替换当前决定、正文首行、候选、输入或错误原因。动作、真实光标与区域同步更新
- **THEN** 工作提示不重复推理、停止或审核状态，不改变现有提醒的等待身份、开始时间及只触发一次的规则

### Requirement: Shell approval exposes the actual foreground scope before a decision

命令审批 SHALL 让用户在决定前读到完整的有效命令、工作区相对目录、超时、前台启动、转后台与脱离限制、工作区写入、禁网及每流、每次、每线程与总保存额度。普通命令与已有改写审阅均可在当前确认区或其只读展开区查看完整权限说明。保留显式单次同意、默认拒绝、拒绝反馈及中止回合，MUST NOT 以构建支持或历史批准替代本次同意。

Linux 命令审批 SHALL 在决定前明确说明隔离中可能读取和执行当前 CLI 单文件，安装目录不因该绑定获得额外授权。不得显示绝对安装路径或推断本次后端已经就绪。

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

#### Scenario: Review the executable scope before allowing the command

- **WHEN** 用户审阅普通、多行或改写后的 Linux 命令，或调整窗口导致完整说明无法直接展示
- **THEN** 在原确认区保留可辨识的单文件提示和完整审阅途径。容纳不了核心提示及安全操作时不能盲批，拒绝与中断仍安全。不会增加授权选项、运行检查或改变其他平台的范围

### Requirement: Shell feedback distinguishes startup limits from command results

聊天界面 SHALL 在现有 Shell 活动和详情内按已确认的状态、错误码和退出信息解释结果。对于缺少命令适配、无法建立沙箱、私有布局不安全或普通启动失败的执行，用户 MUST 能分辨属于哪种限制，并获得简短、安全的英文指引。不得引导用户绕过隔离、授予永久权限或自动重试。不得根据命令文本、输出、当前机器的平台或当前诊断结果改写历史结论。

#### Scenario: Explain why an approved shell could not start

- **WHEN** 已批准的 Shell 确认因隔离准备拒绝而未启动，记录为 `error`、`sandbox_unavailable` 且无已知命令退出码
- **THEN** 主线可辨识沙箱不可用，详情明确命令未启动、本次未完成验证，并以条件式英文给出 Linux 的 `easycode sandbox check` 入口，说明使用同一份已核验安装，未显示辅助进程退出码、底层诊断、绝对宿主路径或伪造的命令输出
- **THEN** 窄屏仍可进入详情。查看、改变终端尺寸和恢复均不触发探测、审批或执行

#### Scenario: Distinguish absent support from an unsafe layout

- **WHEN** 命令分别因 `unsupported_platform` 和 `unsafe_storage_layout` 返回错误
- **THEN** 前者指出当前调用所用构建缺少支持，后者提示检查工作区、配置与私有存储的位置。不能将两者显示为同一种运行权限问题

#### Scenario: Keep the last outcome distinct from the next approval

- **WHEN** 本轮第一条命令因沙箱限制未能启动，模型又提交了一条摘要相同但调用身份不同的命令
- **THEN** 前一条的失败只属于原调用。新命令要求独立决定，不能沿用旧批准、拒绝反馈或运行状态。上一条的迟到通知不得改变本次选择

#### Scenario: Avoid announcing a shell launch during setup

- **WHEN** 执行已接纳但仍在准备隔离，随后启动失败或用户中断
- **THEN** `Running` 只表示本次执行正在处理，不展示虚构的命令输出或成功启动提示。`process_start_failed` 说明无法启动进程，已确认中断则显示 `cancelled`。人工或同步检查拒绝不出现虚假的运行状态
- **THEN** 定向中断后仍等待终态，超时与中断分别可辨认。已保存的用户输出保持可查，未知退出码不显示为 0

#### Scenario: Keep a real exit separate from uncertain cleanup

- **WHEN** 命令已运行后返回非零退出码并打印类似沙箱错误的文本，另一次命令清理无法确认
- **THEN** 前者显示确定的退出码，可按原有规则查看输出。后者优先标记结果不确定并提示先核对现场。即使已知前台退出码也不声称整个调用成功、未运行或可以安全重试。单独保存失败只改变保存标记

#### Scenario: Keep guidance local to interactive display

- **WHEN** 用户在聊天中查看失败详情，或在无交互模式请求同一命令
- **THEN** 本地指引只在对应 Shell 结果的开头出现一次，不污染输入、已保存的流、翻页偏移和返回位置。关闭详情恢复原草稿和焦点
- **THEN** 显示说明不进入模型预览、后续请求、Session 或无交互输出。没有新增决策选项、重试入口或平台探测

#### Scenario: Keep guidance local to the recorded result

- **WHEN** 逐项查看未能建立沙箱、审批拒绝、布局冲突、真实非零退出和结果未知的历史
- **THEN** 仅已确认的 `sandbox_unavailable` 且无已知退出码的 Shell 详情附加这条静态指引。其他结果保持各自说明，切换平台查看不改判。指引不作为待输入文本、命令按钮、模型回执、Session 内容或日志保存

#### Scenario: Resume work after the host becomes ready

- **WHEN** 前一次工具修改已提交，随后批准的验证命令因沙箱不可用而未启动。用户日后另一次固定检查通过并恢复会话
- **THEN** 原修改与未执行的验证仍分别可辨。用户可继续聊天、读取和按次批准修改。不会重放补丁、补跑命令、推断项目已验证或将实测标为原调用成功。若再次请求命令，仍需新调用和默认拒绝的逐次决定
- **THEN** 查看失败详情不提供加载共享规则、系统配置操作、特权指令、切换环境或无隔离重试。不要求用户将系统日志、安装路径或实测内容发给模型
