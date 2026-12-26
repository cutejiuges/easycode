## MODIFIED Requirements

### Requirement: Status separates active settings from the committed window

Status SHALL 展示版本、Provider 和受限模型名、Session ID、用于恢复的完整 Thread ID、已确认标题或带 `/rename` 提示的未命名状态、存在时的直接父线程、普通请求工作模式和活动状态。明确标识活动操作的阶段与捕获 effort、下一次选择及来源，保留省略和显式 none 的差别。压缩期间普通请求模式不得误标为摘要的实际模式。

窗口部分 SHALL 展示已提交普通上下文的估算、完整容量、预留输出、安全余量和预算状态，另列扣除两项预留后的有效输入上限，标明估算占该上限的已用比例或达到、超出上限的状态，遵循 `tui/context-commands` 的精确边界。完整容量与有效输入上限必须各有标识。估算未知、未配置以及观测失败时分别标明，不猜剩余额度或用量。保留 `/context` 与 `/cache` 详细查询提示。

#### Scenario: Read an idle restored branch
- **WHEN** 用户打开已命名分支，当前为 Default，启动 effort 省略，窗口未配置
- **THEN** Status 明示标题、当前与父线程、空闲和省略设置，显示可得估算及窗口未配置，不显示臆测的剩余比例

#### Scenario: Inspect a pending selection
- **WHEN** 已发出的查询取得一份活动 Plan 回合使用 high、后续选择 low 且已请求取消的快照
- **THEN** 面板明确区分捕获值、后续值和取消阶段，不提前显示空闲或声称 low 已发送。关闭面板不提前解除原有取消状态

#### Scenario: Explain a budget with reserves
- **WHEN** 已提交估算为 95,000，窗口容量为 100,000，预留输出 8,000，安全余量 2,000
- **THEN** Status 保留估算和两项预留，同时标明完整容量 100,000、有效输入上限 90,000 和已超过输入上限。切到 Usage 时不会将 95,000 用作累计 token

## ADDED Requirements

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
