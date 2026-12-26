# tui/session-status Specification

## Purpose

让用户在交互式聊天内快速确认当前工作线程、执行设置和窗口预算，并在同一面板核对本线程已保存的模型用量。浏览时保留编辑进度、正在运行的工作及终端输入安全边界。

## Requirements

### Requirement: Two local commands open the same read-only panel

交互 TUI SHALL 在编辑框可提交且没有保留历史首词意图时，识别精确小写首词 `/status` 和 `/usage`，分别打开 Status 与 Usage 页。接受候选时以实际补全后的首词分派。只接受空白后缀，其他参数本地拒绝并保留原稿，英文错误不回显参数。直接提交非精确首词、正文中的命令样式文本和历史草稿按原规则处理。命令及结果 MUST NOT 成为普通聊天输入、输入回顾、附件、会话记录或聊天消息。

完整命令（含 Tab 补全后独立提交）在合法打开时 SHALL 被消费。直接从不同首词选择候选时保存接受前的原稿及字素光标。打开失败或参数无效时保留提交前原稿。两类退出路径均恢复阅读位置，不能自动重开候选。

每次打开 SHALL 请求一次当前线程快照，查询等待、成功、可恢复失败均可关闭。只有同一挂载实例、会话、线程、请求和当前查询代次的已接纳快照才可显示。接纳结果本身不能当作数据。旧面板的延迟结果或错误不得夺回焦点。控制流关闭时作废查询并沿用会话关闭界面。查询失败只显示安全英文原因，旧数据不能作为新结果。面板标注打开时快照，切页、恢复焦点或缩放不重新查询，关闭再打开才获取新观测。

#### Scenario: Inspect an active session
- **WHEN** 模型正在流式生成且编辑框可接收输入，用户提交 `/usage`，切换到 Status 再返回
- **THEN** 直接打开 Usage，仅一次本地查询，两页基于同一份快照，后续流式内容仍由原会话接收

#### Scenario: Keep the chosen tab while waiting
- **WHEN** 用户通过 `/status` 打开面板，在快照到达前切至 Usage，之后收到本次成功结果或错误
- **THEN** 保持在 Usage 页，成功时展示该页数据，失败时只显示本次安全错误。两种状态均可 Esc 关闭，未额外查询

#### Scenario: Ignore older panels and older openings
- **WHEN** `/cache` 或 `/context` 已接纳但数据未展示，用户打开 `/usage`，关闭后立即重开 `/status`，旧结果随后到达
- **THEN** 只有最后打开的 Status 面板可安装匹配的结果，旧查询不会弹出面板、重置标签、覆盖错误或覆盖新稿

#### Scenario: Reject arguments and preserve ordinary text
- **WHEN** 用户提交 `/status @src`、`/usage extra`，或发送正文 `explain /status`
- **THEN** 前两项在本地拒绝，不读取文件或发送内容，第三项按普通对话处理

#### Scenario: Close before the snapshot arrives
- **WHEN** 用户在查询完成前退出并开始编辑，随后旧回执、错误或快照迟到，包括切换离开再返回同一线程的情况
- **THEN** 不重开面板，不修改新草稿、焦点、消息或当前查询

### Requirement: Status separates active settings from the committed window

Status SHALL 展示版本、Provider 和受限模型名、Session ID、用于恢复的完整 Thread ID、已确认标题或带 `/rename` 提示的未命名状态、存在时的直接父线程、普通请求工作模式和活动状态。明确标识活动操作的阶段与捕获 effort、下一次选择及来源，保留省略和显式 none 的差别。压缩期间普通请求模式不得误标为摘要的实际模式。

Status SHALL 按本次挂载的实际配置显示名称与选择来源，区分命令行、环境、文件默认和交互选择。单目标配置只标明单目标，不虚构名称。与 `/model current` 的选择一致，两个入口按同一激活实例区分活动操作捕获的 effort、下一次值及来源，沿用既有只读结果的新旧判断。浏览、待确认、仅已保存或取消的目标不得覆盖当前值。此处不得显示服务标识或摘要、原始配置、路径或密钥信息。

窗口部分 SHALL 展示已提交普通上下文的估算、完整容量、预留输出、安全余量和预算状态，另列扣除两项预留后的有效输入上限，标明估算占该上限的已用比例或达到、超出上限的状态，遵循 `tui/context-commands` 的精确边界。完整容量与有效输入上限必须各有标识。估算未知、未配置以及观测失败时分别标明，不猜剩余额度或用量。保留 `/context` 与 `/cache` 详细查询提示。

#### Scenario: Read an idle restored branch
- **WHEN** 用户打开已命名分支，当前为 Default，启动 effort 省略，窗口未配置
- **THEN** Status 明示标题、当前与父线程、空闲和省略设置，显示可得估算及窗口未配置，不显示臆测的剩余比例

#### Scenario: Inspect a pending selection
- **WHEN** 已发出的查询取得一份活动 Plan 回合使用 high、后续选择 low 且已请求取消的快照
- **THEN** 面板明确区分捕获值、后续值和取消阶段，不提前显示空闲或声称 low 已发送。关闭面板不提前解除原有取消状态。对同一快照使用 `/model current` 也分别标注 high 和 low，不把临时选择说成启动默认

#### Scenario: Explain a budget with reserves
- **WHEN** 已提交估算为 95,000，窗口容量为 100,000，预留输出 8,000，安全余量 2,000
- **THEN** Status 保留估算和两项预留，同时标明完整容量 100,000、有效输入上限 90,000 和已超过输入上限。切到 Usage 时不会将 95,000 用作累计 token

#### Scenario: Show the active choice even when two services use the same model
- **WHEN** 用户以 `--profile work` 启动，选择同名模型的 `lab` 后取消，再次选择并成功进入新会话
- **THEN** 两次打开 Status 分别可见 `work` 来自命令行、`lab` 来自交互选择，原会话迟到的状态不改变新选择

### Requirement: Usage reports only local thread evidence

Usage SHALL 明示当前线程范围、分支不含继承历史、普通采样可来自后来失败的回合，以及数据只覆盖已保存的观测。分别展示普通采样、压缩成功、压缩失败且有观测的次数及组内五项 token、缓存读取比例。另列无用量证据的压缩失败次数。为当前线程的分支摘要（Fork summaries）另外展示有观测的操作次数及同口径指标，并区分无证据的终态次数。明示生成不代表分支已发布，缺少用量证据不能推断是否计费。复用摘要、导入摘要和取消发布不产生额外用量。推理量 SHALL 标注已含在输出中。区分已知零、未知、不适用、无观测和溢出。只有可计算的比例显示百分比并保留一位小数。不可计算时标明不可用，空组标记无观测。不得展示金额、订阅剩余、虚构限额或跨线程总账。

#### Scenario: Inspect a fresh branch with history
- **WHEN** 新分支保留祖先的非空上下文，尚无本地采样或压缩
- **THEN** Status 仍可显示上下文估算，Usage 提示只统计当前线程且各组无观测，不能将未观测写成已报告的零 token

#### Scenario: Inspect partial observations
- **WHEN** 普通组显示已知 output 和缺失的 reasoning_output，有一次被拒绝的摘要有计量，另一次中断没有计量
- **THEN** 仍可读普通输出和未知推理、失败压缩的独立用量，以及另一次无观测计数，用户不会看到包含未知项的精确总账

#### Scenario: Show a known zero alongside an unknown
- **WHEN** 普通采样缺少缓存写入量，成功压缩报告未缓存输入 400、缓存读取 1,600、缓存写入 0
- **THEN** 普通组标注写入未知且比例不可用，压缩成功组明确展示写入 0 与 80.0%。空组没有虚构比例

#### Scenario: Discard the branch after generation

- **WHEN** 用户在 A 生成有用量证据的分支摘要后放弃创建，再次打开用量面板或重启 A
- **THEN** 只在 A 的分支摘要组看到一次观测。普通采样、压缩成功和失败组均不变，没有目标用量

#### Scenario: A summary branch has context before its first turn

- **WHEN** 进入只有已授权摘要的 B，尚未发送任何输入
- **THEN** 普通窗口估算包含摘要，所有本线程用量组均无观测，不把源端用量或占用估算当作目标开销

### Requirement: Panel navigation preserves terminal ownership and the original draft

打开后页签立即接受导航。Tab、Shift+Tab 或左右键 SHALL 循环切页，上下键和 PageUp/PageDown 滚动，保留各页滚动位置并在 resize 后限制在有效范围。Esc 只关闭，按当前布局恢复应保留的草稿和阅读位置。面板内 Enter、粘贴、续行键和聊天快捷键不得穿透、改写草稿、切换工作模式或操作输入队列。审批、提问与 Hook 审查 MUST 优先显示和消费输入，离开后恢复原页。Plan 审阅邀请不得覆盖面板或被查询消费。

等待、浏览和错误期间，Ctrl+C SHALL 先关闭，再按实时有效目标至多取消一次。自动压缩定位所属回合，手动压缩定位压缩自身。无可取消目标时只关闭。普通回合、自动或手动压缩已经请求取消且正在清理时禁止新开状态查询，原有编辑、队列和取消规则不变。

渲染 MUST 只读已安装数据，使用终端安全文本和实际列宽，按统一高度布局两页。NO_COLOR 仍可识别当前页与状态。窄屏分组纵排，完整标识可通过滚动读取。按宽度收紧页脚，区分 Esc 关闭与 Ctrl+C 停止当前工作，后者只在有实时可取消目标时提示。极小尺寸优先保留能容纳的退出提示。

#### Scenario: Navigate without changing mode or the queue
- **WHEN** 用户在活动回合有排队输入时打开面板，按 Shift+Tab、PageDown、粘贴换行并按 Esc
- **THEN** 切页和滚动有效，模式、队列及运行操作不变，恢复应保留的草稿和阅读位置，不触发新输入

#### Scenario: Route an arriving approval safely
- **WHEN** 面板等待或浏览时有问卷、审批或 Hook 审查到达
- **THEN** 对应界面优先处理后续输入，查询回执不遮挡该界面或改变决定。解除阻塞后回到原页和有效滚动位置，草稿不变且没有第二次查询

#### Scenario: Preserve a plan review while reading
- **WHEN** Plan 回合在浏览期间结束，收到仍有效的审阅邀请
- **THEN** 状态面板不被覆盖，退出后仍可用 `/plan review` 审阅，未自动批准或启动实现

#### Scenario: Stop running work while inspecting it
- **WHEN** 窗口处于状态查询等待或浏览中，活动回合或手动压缩尚未结束，用户按 Ctrl+C
- **THEN** 关闭面板，按聊天此刻已发布的活动身份请求原有取消，不使用面板打开时的历史身份。没有可取消身份时仅关闭，不设置延迟中断，不影响之后启动的工作

#### Scenario: Respect manual cancellation cleanup
- **WHEN** 手动压缩已请求取消且仍在清理，用户通过完整命令或候选 Enter 尝试打开面板
- **THEN** 不新发查询、不重复取消、不转成普通输入，保留原稿和队列。清理后按现有规则恢复可用操作

#### Scenario: Resize safely without color
- **WHEN** 模型名含控制字符或长文本，终端从正常尺寸缩到 28x10、1x1 后恢复且启用 NO_COLOR
- **THEN** 无终端控制注入或布局越界，28x10 可通过滚动和折行读全线程 ID，工作进行中仍可见切页、滚动、关闭与停止提示。极小时仍能按 Esc 退出，恢复后继续停留在原页

### Requirement: The mounted composer observes its own session independently of panels

当前交互聊天 SHALL 在正式挂载后登记一次观察，使用已有有序控制流。登记回执本身不构成数据。只有等待登记结果时匹配的拒绝或调用失败才能判定登记失败。已接纳后同一身份的重复拒绝、迟到的调用错误和其他登记结果均不能清除该观察。登记及安装须有已绑定的完整会话和线程身份。只有与此次挂载代次、会话、线程和已接纳观察身份均匹配的完整更新才可替换状态。首份未到时明确加载，登记失败时显示不可用并保留已确认模式和独立查询，禁止自动循环重试。无效的当前更新不得显示旧估算或回显载荷。较旧选择、跨实例、旧挂载和已关闭观察的消息 MUST NOT 覆盖有效状态。退役或控制流关闭时使观察失效。

观察更新 SHALL 只改变常驻展示，不改变面板的等待、查询身份、打开时快照、标签及滚动位置，不消费草稿、抢焦点、重放通知、补读转录、触发补全查询或生成输入。显式命令确认与实时可取消目标各沿用原有权威来源。切页、缩放、关闭面板、打开帮助或恢复焦点不重新登记。状态到达不能触发工作模式确认、审批、审阅或中断。

#### Scenario: Recover without carrying an older mount
- **WHEN** 从 A 切至 B 又恢复 A，首个 A 的回执、更新和错误在最后一次挂载后到达
- **THEN** 只接受最后一次挂载匹配的结果，加载期间不沿用旧模型、旧窗口、旧任务或默认剩余比例。只打开选择器或切换失败不重复登记

#### Scenario: Keep an open panel frozen
- **WHEN** 用户打开 /usage 后改看 Status，运行中的回合发布新窗口，审批到达又解除，用户关闭面板
- **THEN** 两页仍共用原查询，审批获得焦点，解除后页签及滚动位置保持。退出后常驻行显示最新可用值，原草稿、光标和阅读锚点保持

#### Scenario: Keep editing when observation is unavailable
- **WHEN** 当前登记失败或当前更新无效，随后用户继续编辑并单独打开 /status
- **THEN** 常驻行不再显示虚假的加载或旧数字，输入和单次查询仍可用。查询不能替代登记或开启循环重试，错误中没有原始配置

### Requirement: The status line distinguishes captured effort from future settings

状态行 SHALL 在空间允许时展示当前工作模式、Provider、受限模型标识、实际捕获与下次选定的 effort，以及按 `tui/context-commands` 解释的普通已提交窗口。空闲标明下次选择，活动时展示捕获值，仅有实际请求值差异时成组展示捕获值和下次值。省略字段、显式 none、未知状态 MUST 可分辨，reset 按启动设置解释。捕获不代表已发送。出现较新的设置确认或活动身份与观察不一致时，暂时隐藏相冲突的部分，禁止拼接跨操作的设置和窗口。

启动、工具等待、审批、Stop 续轮、同轮自动摘要、取消请求及终态后的清理期间 SHALL 遵循 `runtime/effort-control`。已收到终态但尚未收到清理后状态时可保留同一操作的捕获用于展示，不能据此恢复取消目标或宣称已空闲。手动摘要使用独立捕获。活动进度和压缩结果沿用现有展示，不能由百分比或估算推断进度、成功或失败。

#### Scenario: Keep the active and pending pair until cleanup
- **WHEN** high 回合接纳 low，期间发生自动摘要，终态到达后清理尚未完成
- **THEN** 有空间时显示 `high · next low`，不提前切为 `next low`。清理完成后若仍空闲显示下次 low，若已直接启动新操作则展示其实际捕获

#### Scenario: Distinguish an omitted value from an explicit one
- **WHEN** 启动为显式 none，用户先选择 auto 后 reset，或仅将显式值的来源改为相同启动值
- **THEN** auto 显示 omitted，reset 恢复 none，来源变化本身不会产生待切换标记

#### Scenario: Avoid cross-operation state
- **WHEN** 已收到新操作启动或模式确认，而上次观察仍描述旧操作和窗口
- **THEN** 新操作不能显示旧操作的捕获或冲突的窗口，匹配的完整投影到达后恢复展示，原有取消目标不受影响

### Requirement: The composer shares one bounded row with status information

常驻状态 SHALL 复用现有模式行。相同尺寸和焦点下加载、就绪、错误及数值变化不能增减常驻行或引起正文和输入区跳动。优先保留输入、光标、队列、当前交互、必要操作及模式。同一模式动作位按取消待决切换、审阅、可用的模式切换互斥选择，遵守 `tui/plan-mode`。窄屏空间不足时普通切换提示为上限警告让位。余量依次用于达到或超过上限的警告、捕获与待切换组合、普通窗口、单个活动捕获或空闲下次选择、必要的任务补位、模型与 Provider、其他普通提示。弹层、补全、速查与紧凑布局沿用原有焦点和统一高度优先级。

每个片段 SHALL 按终端实际列宽使用安全完整或紧凑文本，无法完整表达时整体隐藏，不截断动作、警告或形成方向不明的百分比。禁色下语义仍可辨认。渲染和缩放 MUST 仅使用已安装的内存数据。

#### Scenario: Preserve geometry and focus
- **WHEN** 在普通聊天中从加载切到长模型名及高压力，随后打开候选、速查、问卷或 Hook 审查
- **THEN** 单次状态替换不增加高度或改变阅读位置，当前交互仍拥有焦点，原来的输入、队首与选中候选遵守同一高度预算

#### Scenario: Resize without losing essential labels
- **WHEN** 禁色终端从宽屏缩至 40 列、28×10、20×5、1×1 再恢复，同时有长模型名、排队输入和待切换设置
- **THEN** 不横向溢出或产生额外物理行，操作及模式优先于普通片段。28×10 保留 `[queued]` 队首，20×5 只复用能容纳的原模式行，1×1 不绘制常驻行，可编辑时保留输入光标，冻结时不伪造编辑光标。恢复后从现有数据重排，不重新查询
