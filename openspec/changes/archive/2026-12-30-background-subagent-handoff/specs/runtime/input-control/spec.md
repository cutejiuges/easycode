## MODIFIED Requirements

### Requirement: Interrupt is targeted and race-safe

`interrupt` SHALL 只在其 expected turn ID 与当前活动 turn 完全匹配时请求取消，并返回 `interrupting` 结果。空闲状态 SHALL 返回 `no_active_turn`，目标已被新 turn 替换 SHALL 返回 `turn_mismatch`；两种拒绝都不得取消任何 turn、改变队列或产生 Provider 副作用。重复 interrupt 和 interrupt 与 terminal 的竞态 MUST 保持当前 turn 唯一 durable terminal，且不得误取消随后启动的 turn。

仅活动 turn 首次接纳匹配的 interrupt 或 stop_turn 且实际开始取消时，SHALL 在取消和应答之后按 extension/lifecycle-hooks 派发一次 Interrupt 观察。仅向该回合中断时仍活动的关联后台任务传播取消，覆盖已受理交接但仍在提交回执或配对的项，作废尚未交付的关联 Hook 反馈，保留已提交事实。已接纳的委派交接仍须按真实结果收尾，已结算的委派结论仍归原线程。重复、错目标、已决定成功、宿主关闭及空闲时均不产生这项观察。观察不能重新接管前台操作或影响以后回合。其后的 Interrupt 和适用的 PostModelRequest(cancelled) 用实例仍可控制的独立清理期限完成，不复用已取消的任务上下文。

#### Scenario: Interrupt the expected active turn

- **WHEN** interrupt 的 expected turn ID 与当前活动 turn 相同
- **THEN** owner 请求取消该 turn，并等待 Runtime 产生唯一 durable failure terminal
- **THEN** 队列保持 FIFO，后续输入只在被取消 turn 收口后启动

#### Scenario: Reject a stale interrupt

- **WHEN** interrupt 指向已经结束的 turn，而另一 turn 当前正在运行
- **THEN** owner 返回 `turn_mismatch` 且不取消当前 turn

#### Scenario: Ignore repeated cancellation side effects

- **WHEN** 同一活动 turn 收到重复的有效 interrupt
- **THEN** Provider cancellation 最多被有效触发一次，Runtime 仍只发布一个 terminal

#### Scenario: Preserve a background child after the parent terminal
- **WHEN** 父终态已经确认，原 worker 仍在收尾，此时收到指向原回合的迟到中断
- **THEN** 不再向已交接子任务传播取消，不派发新的 Interrupt。后续若需停止该项，仍须经匹配的后台停止或宿主关闭

#### Scenario: Keep observer identity across cancellation
- **WHEN** 同一活动审批期间先接纳 stop_turn，随后迟到 interrupt 与审批响应
- **THEN** 原请求只取消一次，至多派发一次关联该 turn 的 Interrupt。已作废的后台反馈不能转入下一回合

### Requirement: Interactive session handoff reserves a truly idle source before preparing a target

交互宿主 SHALL 在打开聊天内选择器、直接准备恢复目标、暂存新根会话或读取分支创建的源切点之前，向当前交互控制实例申请强类型交接许可。恢复、分支与新建根会话共享一个交接许可，源实例同一时刻最多持有一个。强类型交接意图区分这三条宿主路径，许可只对本次交接请求与源实例有效。唯一输入控制 owner 只在 accepting、Runtime 和 journal 健康、输入队列及 claim 为空、所有普通 turn 和手动压缩 worker 已真实结束，且无进行中的可变更控制操作时才可接纳申请并独占本次准备阶段。turn worker 启动但 durable started 尚未发布、已发布 terminal 但 worker 或 stream 仍在收口，以及同轮自动压缩期间均为忙。三种交接均不得排队等待许可。宿主还 SHALL 在本地存在未确认输入、回收中输入或待处理的返还文本时阻止切换。新建根会话在请求时及接受接管前均须满足上述条件，未决的模式切换或实施输入接纳也不得被绕过。

接纳前输入准备和交接许可 SHALL 有唯一顺序。已进入交互接纳路径的输入，包括正在准备的 Skill 或文件附件，使切换以 `session_busy` 拒绝，输入按原契约继续。交接许可先成功时，源侧新输入与状态变更 SHALL 在准备正文、排队或改变状态之前被拒绝。检查覆盖所有源侧入口，包括直接送达控制 owner 的工具审批、Hook 信任响应、预审、委托、停用或恢复、信任重置和声明重载，以及取回、会话命名、effort 设置和手动压缩。许可成立后可继续纯只读观测和关闭。只有当前分支许可的宿主可按下述独立准入规则另行发起一次分支摘要生成。许可期间禁止其他写入和信任变更。

接收方 owner SHALL 在同一次有界状态转换中检查取消信号并决定是否安装许可。接收前已取消 MUST 不建立许可。许可接收后 MUST 交付确定的许可结果，或在同一尝试撤销时完成释放并确认释放结果。界面离开当前焦点或调用方取消等待时，宿主仍负责处理该结果。已撤销尝试只有在确认未安装许可或确认许可已释放后才可结束。释放和确认绑定源实例与尝试身份，旧结果不得释放后来取得的许可或恢复旧焦点。

接纳交接准备后 SHALL 冻结新的后台接纳和通知（仅另行确认的源摘要操作可按专属规则派发本次检查与请求观察），取消仍在排队或运行的后台工作，在源 writer 与 lease 仍属原实例时等待必要清理及已接纳写入的确定结果。此期间禁止读分支切点或准备目标。只有未关闭运行均已结算且源仍健康才可交付可用许可。交接前取消须等已启动的清理结束，不重启已取消命令，不触发切换的 SessionEnd。已确认且仅待交付的内容不构成活动 worker，不转移给目标。

宿主接受接管时 SHALL 在同一次状态转换中核对源仍为当前健康实例且持有本次许可，目标为同一次尝试已准备完成并仍可用的候选，宿主和尝试均未取消。分支和新根的目标 ID 由宿主生成，必须与本次请求绑定且不同于源 ID。原请求身份在生成目标 ID 后保持不变。新根在发布接纳时 SHALL 绑定实际生成的 SessionID 和 ThreadID，两者各自不同于源。接管只接受本次已确认保存、两个 ID 均相符、无父线程、标题与请求一致且初始历史确实为空的候选。发布结论独立于候选及首屏校验，错误候选不得替换或抹去已取得的真实结果。接管前取消或目标失败，且源健康、该尝试清理完成时，释放匹配许可并让源继续使用原控制实例、已提交输入历史、草稿和运行设置。源意外故障、关闭或失去可用状态 SHALL 进入宿主终态清理，禁止把源重新开放为可用聊天。接受新根交接与确定原实例的唯一退役原因 SHALL 是同一个决定。若原实例已进入退役，禁止再接受。接管成功后许可保持至源侧最终关闭。接管后关闭、取消或故障 SHALL 沿宿主终态路径处理。目标仍可用且原实例的适用 SessionEnd、源 worker、控制流及 journal writer/lease 均已完成关闭后，才允许目标接收输入。

此许可仅供进程内交互宿主使用。分支与新根 journal 的创建、发布结果和清理由宿主分别按 `session/branch` 和 `session/fresh-session` 契约负责。交接许可本身 MUST NOT 创建 RuntimeCommand/Event kind、Session record 或 headless wire 操作，也不得发起 Provider、Tool 或 Hook 调用。用户另行确认的分支摘要生成独立于申请许可。已有后台运行的结算属于源实例，接管被接受后触发的源退役独立于创建和许可。

交接接纳前 SHALL 将已接管但尚未完成结算的 Shell 或子代理视为源仍忙碌，保留原工作，不能据此默认为用户同意停止。接纳后关闭其他后台工作的既有规则不变。

#### Scenario: Reject while an operation is actually finishing
- **WHEN** 源回合或手动摘要的 terminal 已发布，但其 worker 或 stream 清理被确定性屏障暂停，用户请求切换
- **THEN** 不发放许可、不开始目标准备，源操作按原生命周期完成。完成清理后可重新申请许可

#### Scenario: Serialize a resume with input preparation
- **WHEN** 交接申请与带 Skill 或文件引用的输入接纳竞争
- **THEN** 已进入接纳路径的输入照常继续并阻止切换。许可先成立时该输入在附件准备或排队前被拒绝，且源控制实例保持空闲

#### Scenario: Reject a permit cancelled before the receiving owner's decision
- **WHEN** 交接请求在到达 owner 后被确定性屏障暂停，取消在 owner 检查接收条件之前发生
- **THEN** owner 确定拒绝该请求，源继续接纳输入而无需等待释放任何许可

#### Scenario: Resolve a permit accepted before the caller stops waiting
- **WHEN** owner 安装许可后，结果交付被确定性屏障暂停，用户已取消该尝试，随后又发起新尝试
- **THEN** 宿主以原身份取得确定结果并完成释放确认后才结束原尝试。晚到的旧确认无法释放新许可、重新打开选择器或恢复旧焦点

#### Scenario: Reject a direct mutation while a permit is held
- **WHEN** 源持有交接许可，Hook 信任重置或其他可变操作直接到达控制 owner
- **THEN** 原信任与运行状态保持不变，交接继续等待目标结果或确认取消

#### Scenario: Retain original controls after a cancelled or rejected resume
- **WHEN** 已持有交接许可且源仍健康，用户在接管前取消或目标在准备中被可恢复地拒绝
- **THEN** 该尝试完成清理后释放自身许可，原输入和运行设置保持可用，迟到结果无法锁定或切换源会话

#### Scenario: Prevent handoff when either instance closes before acceptance
- **WHEN** 在目标就绪和宿主接管之间注入实例关闭
- **THEN** 目标关闭时拒绝接管并在清理后恢复健康的源。源关闭时走宿主终态清理，候选不挂载，源不再接收输入

#### Scenario: Commit one handoff and close the original ingress
- **WHEN** 已就绪目标成功获得一次接管，同一请求再次确认或上一尝试的释放消息随后到达
- **THEN** 源侧持续拒绝输入或变更，关闭原资源后才放行目标输入，重复与过期操作不影响任一会话

#### Scenario: Give resume and branch one source admission order
- **WHEN** 当前源实例先后或并发接收聊天内恢复与分支请求，已有一次成功取得交接许可
- **THEN** 只有持有许可的尝试可以继续准备目标。另一尝试不得读切点、创建 journal、发动切换或接管同一许可

#### Scenario: Bind a generated branch target without retargeting the request
- **WHEN** 分支请求已获许可，且宿主生成新 thread ID 后收到过期、错误目标 ID 或已撤销尝试的候选
- **THEN** 请求身份保持原值，仅本次匹配源实例、许可、已验证目标 ID 的健康候选可接管。宿主仍交付匹配尝试的确定清理与发布结果

#### Scenario: Resolve a background attempt before a handoff
- **WHEN** 源已无前台工作，接收交接申请后某后台任务的清理或结束写入被确定性暂停
- **THEN** 暂不读取切点、准备目标或交付可用许可，源 lease 保持。取消也须等清理结论，迟到消息不启用已撤销的交接

#### Scenario: Keep a returned input on the source while a root is prepared
- **WHEN** 新根准备期间、接管接受之前，源侧收到匹配的输入返还或仍有实施输入等待启动
- **THEN** 禁止接受切换。确认清理并释放许可后，健康源仍可处置原输入且无自动重发。已保存的目标按实际发布结果报告

#### Scenario: Reserve one fresh root and bind the exact candidate
- **WHEN** 新根请求与恢复、分支、输入或 Hook 重载竞争，随后有过期或绑定其他目标的创建结果送达
- **THEN** 只有本次真正空闲且持有匹配意图许可的请求能准备目标。不得接受来自其他请求、源身份、原 SessionID、非空历史或错误目标的候选。接管前源仍保有其提交事实和控制状态

#### Scenario: Keep the trusted result when a prepared candidate disagrees
- **WHEN** 已保存的新根候选仅 ThreadID 相符，但 SessionID、标题、父线程或首屏内容与本次创建不符
- **THEN** 拒绝接管并清理错误候选，保留本次实际发布的目标 ID 及结论。不得使用候选提供的另一身份，也不允许其接收输入

#### Scenario: Accept a fresh root only while both instances are live
- **WHEN** 新根已成功发布，但在宿主确认接管前目标关闭或源不再健康
- **THEN** 已保存的新根仍按真实分类报告。目标关闭且源健康时确认清理后可回到源。源不健康则进入宿主终态清理，不能重新开放输入

#### Scenario: Fail to finish retiring the source after acceptance
- **WHEN** 宿主已经接受新根交接，源 writer 最终关闭受阻并随后报告失败，期间用户又请求退出
- **THEN** 持有资源直到取得最终清理结果。源不重新接收输入，目标不激活，宿主报告关闭失败并保留目标已保存的结论

#### Scenario: Require explicit stop before changing sessions
- **WHEN** 后台命令仍在执行、停止或等待安装结算，用户尝试取得恢复、新根或分支许可
- **THEN** 立即拒绝并提示等待或使用 `/ps`，不终止命令，不准备目标。结算后可重新申请

#### Scenario: Avoid switching away from the only background owner
- **WHEN** 仍有后台委派在运行、停止、关闭或等待结算安装时用户请求恢复、新根、换模型接管或分支
- **THEN** 返回 `session_busy` 并提示 Ctrl+O。不得启动交接准备、自动停止、修改子设置或读取切点。仅待进入原生历史的结果不阻止申请，不随申请转移

## ADDED Requirements

### Requirement: Background delegation controls bind one interactive activation

仅当前交互宿主 SHALL 通过有序命令入口使用 `watch_background_subagent`、`background_subagent`、`stop_background_subagent`。均须有独立有效请求身份，遵守接纳前撤销、接纳后等确定回执及未决去重。目标封闭绑定观察激活、会话、直接父线程、来源回合、父本地调用、子线程及父启动序号。停止后台项还须有已配对的交接回执序号。观察无目标。拒绝无效身份、混入其他命令的字段、相同父子、过期目标和缺失字段。禁止经模型、Hook、headless 控制流、历史或转录查询取得控制权。

控制者 MUST 在实际接收时复核宿主、撤销、执行健康与目标资格。交接只适用于活动来源回合。后台停止不要求来源回合仍在运行。三种进程内命令接纳后分别用 `watching`、`resolving`、`stopping` 应答，停止回执须晚于发出取消，不能等到连接关闭才应答。失配的交接或停止目标使用仅限这两类命令的 `background_subagent_mismatch` 与固定英文 `background subagent target is no longer available`。宿主关闭及会话失效沿用专属拒绝。禁止扩大前台 `subagent_mismatch` 或公开流式响应的取值范围。

#### Scenario: Stop a background task from a later turn
- **WHEN** 原线程已开始新回合，同挂载用户按已显示的原目标确认停止，随后重复或改用其他调用身份再请求
- **THEN** 只向匹配的原执行发一次取消。不得停止新回合、等待同名替代项、追加用户消息、触发父 Interrupt 或虚构取消成功

#### Scenario: Reject a stale session and wrong control kind
- **WHEN** 同一线程重新激活后重放旧目标，或向 Shell、前台停止、公开 stream-json 入口发送后台委派目标
- **THEN** 拒绝且无控制效果，不能重新打开子线程或通过错误响应泄漏任务内容

### Requirement: Observation distinguishes control replies from replaceable progress

每个交互挂载 SHALL 最多建立一个有效观察，不依赖 Shell 可用性。先发有序观察回执，再发可靠首份 `background_subagent_update`。首份含非空观察身份、单调修订、已安装结算序号和当前可见状态。观察请求身份、观察实例身份与持久激活身份必须分别核对。恢复后的待交付项仅可查看。快照限一项，无子正文，区分可交接、交接中、运行、停止中、清理中、保存中和待交付，按阶段提供目标、统计、允许动作、父是否在等待和已知容量限制。无当前项仍保留结算高位。

后续更新 SHALL 可合并，统计每项最多每 100 ms 一次，资格改变独立唤醒。控制回执不得合并，回执之后不得再交付其前准备的过期权限。观察结束撤销控制资格，不撤销已接受动作、不丢失待结算值。未结算项阻止变更模式、Hook 和 MCP。已配对且可停的项在父空闲时同样允许单停。

#### Scenario: Start without Shell or without a usable observer
- **WHEN** 当前平台没有受管 Shell，或宿主未能建立可靠的委派观察
- **THEN** 前者仍能独立观察和控制符合条件的委派。后者不得显示交接资格，保留原前台执行和前台单项停止，不产生新的外部命令

#### Scenario: Recover a gap in progress updates
- **WHEN** 前台进度全部丢失，或一次界面更新合并了两次结算、一次停止回执和迟到的旧状态
- **THEN** 仍能依据当前观察判定操作。停止回执有序且不合并。按已安装的原线程序号可有界取得两个独立结论，旧帧不能复活控制或重复通知
