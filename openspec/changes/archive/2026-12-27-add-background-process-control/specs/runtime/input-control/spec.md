## MODIFIED Requirements

### Requirement: Runtime commands are versioned and strongly typed

内部输入控制面 SHALL为`submit_input`、`submit_conversational_input`、`retract_inputs`、`stop_turn`、`resolve_tool_approval`、`interrupt`、`shutdown`、`query_context`、`compact_context`和`cancel_compaction`提供唯一当前的强类型command、专属constructor和validator；内部command不携带format revision，也不存在按revision选择的decoder。每条command MUST携带非空request identity；`submit_input` MUST携带合法UTF-8、去除外围空白后非空且不超过4 MiB的文本；`resolve_tool_approval` MUST携带expected active turn ID、approval request ID、invocation ID、candidate fingerprint、允许的typed decision和仅适用于deny的可选16 KiB反馈；`interrupt` MUST携带预期活动`turn_id`，`shutdown` MUST NOT接受无关payload。

command kind与typed payload不匹配、非法ID/fingerprint/decision、非法UTF-8、超限内容和不适用于该kind的字段 MUST在产生排队、approval fact、turn ID、Session写入或Provider/工具副作用前失败。command、提交结果与拒绝原因 MUST NOT使用或暴露无约束`any`。外部headless stream-json的`version: 1`仍只投影当前已支持的外部command；本变更不向无交互外部协议暴露可阻塞的approval response wire，也不得把外部wire version复制进Runtime核心类型。

命令观察 `watch_commands`、交接 `background_exec` 与单项停止 `stop_background_exec` SHALL 仅在交互控制面提供，每种操作均需强类型输入、独立构造、严格解码和校验。观察不接受进程参数，交接和停止必须核对激活、会话、线程、来源回合、调用和执行准入序号。禁止接受 PID、显示位置、工具名称或任意命令文本作为授权。

#### Scenario: Accept a valid submit command
- **WHEN** 宿主提交具有唯一request identity和合法文本的当前`submit_input`
- **THEN** 控制面返回强类型提交结果，并且后续生命周期可以通过同一request identity关联

#### Scenario: Accept a correlated approval command
- **WHEN** 交互式宿主提交与当前active turn、request、invocation和fingerprint匹配的`resolve_tool_approval`
- **THEN** 控制面返回强类型accepted结果并把decision交给唯一turn owner

#### Scenario: Reject an invalid command without side effects
- **WHEN** command包含未知kind、非法target turn、空白/超限文本、过期approval identity或kind/payload不匹配
- **THEN** 控制面返回稳定英文`invalid_command`、`invalid_input`或`stale_approval`错误
- **THEN** command不进入队列、不写approval fact、不分配turn ID且不调用Provider或executor

#### Scenario: Adapt the current external protocol once
- **WHEN** headless adapter成功解码一个stream-json`version: 1`command
- **THEN** adapter构造不含version的内部强类型command
- **THEN** Runtime不暴露外部JSON decoder或第二套版本化command DTO

自动输入 SHALL 使用与严格输入相同的正文校验；retract 必须携带 1 至 64 个合法、非重复 InputIDs，stop 必须携带 expected turn ID。新增命令同样具有专属强类型构造与严格验证，不能复用无约束 payload。

新增上下文命令 SHALL 具有专属构造与严格 validator；compact instructions 为至多 16 KiB 合法 UTF-8，可为空，cancel 必须指定合法 expected CompactionID；query 不接受正文/目标身份。压缩事件必须有 session/thread/CompactionID 及经校验的 manual/auto scope。手动 scope 不含 TurnID，自动 scope 关联真实活动 TurnID 与目标 sample index。查询快照为 thread scope。普通 turn 事件原有身份校验不放宽。

#### Scenario: Reject a mixed operation scope
- **WHEN** 手动压缩或对应取消使用 TurnID、自动压缩缺失真实活动 scope、普通 turn 事件带压缩身份，或查询带正文
- **THEN** 在 admission/副作用前拒绝，不能补默认身份或借用最近 turn

#### Scenario: Reject a stale or forged command target
- **WHEN** 请求只携带 PID、当前序号却属于旧挂载或控制负载与类型不符
- **THEN** 不产生控制副作用，不写 Session，不排队。外部无交互协议保持不变

### Requirement: Interactive session handoff reserves a truly idle source before preparing a target

交互宿主 SHALL 在打开聊天内选择器、直接准备恢复目标、暂存新根会话或读取分支创建的源切点之前，向当前交互控制实例申请强类型交接许可。恢复、分支与新建根会话共享一个交接许可，源实例同一时刻最多持有一个。强类型交接意图区分这三条宿主路径，许可只对本次交接请求与源实例有效。唯一输入控制 owner 只在 accepting、Runtime 和 journal 健康、输入队列及 claim 为空、所有普通 turn 和手动压缩 worker 已真实结束，且无进行中的可变更控制操作时才可接纳申请并独占本次准备阶段。turn worker 启动但 durable started 尚未发布、已发布 terminal 但 worker 或 stream 仍在收口，以及同轮自动压缩期间均为忙。三种交接均不得排队等待许可。宿主还 SHALL 在本地存在未确认输入、回收中输入或待处理的返还文本时阻止切换。新建根会话在请求时及接受接管前均须满足上述条件，未决的模式切换或实施输入接纳也不得被绕过。

接纳前输入准备和交接许可 SHALL 有唯一顺序。已进入交互接纳路径的输入，包括正在准备的 Skill 或文件附件，使切换以 `session_busy` 拒绝，输入按原契约继续。交接许可先成功时，源侧新输入与状态变更 SHALL 在准备正文、排队或改变状态之前被拒绝。检查覆盖所有源侧入口，包括直接送达控制 owner 的工具审批、Hook 信任响应、预审、委托、停用或恢复、信任重置和声明重载，以及取回、会话命名、effort 设置和手动压缩。许可成立后可继续纯只读观测和关闭。只有当前分支许可的宿主可按下述独立准入规则另行发起一次分支摘要生成。许可期间禁止其他写入和信任变更。

接收方 owner SHALL 在同一次有界状态转换中检查取消信号并决定是否安装许可。接收前已取消 MUST 不建立许可。许可接收后 MUST 交付确定的许可结果，或在同一尝试撤销时完成释放并确认释放结果。界面离开当前焦点或调用方取消等待时，宿主仍负责处理该结果。已撤销尝试只有在确认未安装许可或确认许可已释放后才可结束。释放和确认绑定源实例与尝试身份，旧结果不得释放后来取得的许可或恢复旧焦点。

接纳交接准备后 SHALL 冻结新的后台接纳和通知（仅另行确认的源摘要操作可按专属规则派发本次检查与请求观察），取消仍在排队或运行的后台工作，在源 writer 与 lease 仍属原实例时等待必要清理及已接纳写入的确定结果。此期间禁止读分支切点或准备目标。只有未关闭运行均已结算且源仍健康才可交付可用许可。交接前取消须等已启动的清理结束，不重启已取消命令，不触发切换的 SessionEnd。已确认且仅待交付的内容不构成活动 worker，不转移给目标。

宿主接受接管时 SHALL 在同一次状态转换中核对源仍为当前健康实例且持有本次许可，目标为同一次尝试已准备完成并仍可用的候选，宿主和尝试均未取消。分支和新根的目标 ID 由宿主生成，必须与本次请求绑定且不同于源 ID。原请求身份在生成目标 ID 后保持不变。新根在发布接纳时 SHALL 绑定实际生成的 SessionID 和 ThreadID，两者各自不同于源。接管只接受本次已确认保存、两个 ID 均相符、无父线程、标题与请求一致且初始历史确实为空的候选。发布结论独立于候选及首屏校验，错误候选不得替换或抹去已取得的真实结果。接管前取消或目标失败，且源健康、该尝试清理完成时，释放匹配许可并让源继续使用原控制实例、已提交输入历史、草稿和运行设置。源意外故障、关闭或失去可用状态 SHALL 进入宿主终态清理，禁止把源重新开放为可用聊天。接受新根交接与确定原实例的唯一退役原因 SHALL 是同一个决定。若原实例已进入退役，禁止再接受。接管成功后许可保持至源侧最终关闭。接管后关闭、取消或故障 SHALL 沿宿主终态路径处理。目标仍可用且原实例的适用 SessionEnd、源 worker、控制流及 journal writer/lease 均已完成关闭后，才允许目标接收输入。

此许可仅供进程内交互宿主使用。分支与新根 journal 的创建、发布结果和清理由宿主分别按 `session/branch` 和 `session/fresh-session` 契约负责。交接许可本身 MUST NOT 创建 RuntimeCommand/Event kind、Session record 或 headless wire 操作，也不得发起 Provider、Tool 或 Hook 调用。用户另行确认的分支摘要生成独立于申请许可。已有后台运行的结算属于源实例，接管被接受后触发的源退役独立于创建和许可。

交接接纳前 SHALL 将已接管但尚未完成结算的 Shell 视为源仍忙碌，保留原工作，不能据此默认为用户同意停止。接纳后关闭其他后台工作的既有规则不变。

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

## ADDED Requirements

### Requirement: Interactive process control has one targeted admission point

交接和停止 SHALL 与启动、退出、时限、取消和关闭有唯一确定的先后。接纳前取消无副作用，接纳后即使调用者取消也必须返回确定决定。接纳时复核单调时限与真实执行对象。同一请求或已不合格的目标不得重复生效。接纳不代表已经交接或进程终止。

#### Scenario: Choose one outcome at exit
- **WHEN** 交接请求与命令退出竞争
- **THEN** 退出或停止先被观察时只交付前台结论。交接先接纳则保留真实结论直至回执和原生输出已提交，不能同时发布两个工具结果

#### Scenario: Recheck identity after requesting termination
- **WHEN** 停止在有效对象上被接纳，实际退出已发生或清理回调抵达时同一会话已在处理新命令
- **THEN** 使用原执行实际结论。旧请求不移除或停止新命令，不能因停止请求成功就伪造已取消

#### Scenario: Target the intended lifetime
- **WHEN** 一条命令已接管，用户中断仍活动的来源回合、仅停止该命令或中断下一回合
- **THEN** 第一种连同原命令一起取消，第二种仅影响选中进程，第三种保留上一轮命令。重复停止不再发送新的停止请求

### Requirement: A session observes and settles background work independently

`command_update` SHALL 关联本次观察请求与活动实例，修订单调递增。首次快照与已安装结算序号共同确定观察起点。中间进度可合并，已确认完成按序可取。控制请求的结果不可合并或被进度替代。只在可写边界串行提交结算，禁止在受保护的连续事实间插入。关闭 MUST 冻结接纳并保留唯一清理责任与最终完成信号。

#### Scenario: Do not lose completion between observation and an update
- **WHEN** 观察建立、前后台交接与真实退出接近，且没有任何新输出
- **THEN** 执行方立即唤醒等待者。首次状态和后续修订覆盖全部已接纳变化，不能等待下一块输出。观察建立失败不开放交接

#### Scenario: Drain without waiting for user input
- **WHEN** 当前回合已返回，命令结束且用户尚未输入
- **THEN** 空闲路径收取结论并通知宿主，不启动回合或网络请求。慢速观察者不影响输出排空和回收

#### Scenario: Wait for a legal write boundary
- **WHEN** 实际完成发生在另一回合的输入选择、原生提交、压缩或其他受保护提交期间
- **THEN** 先完成资源清理，等待首个合法边界再写一次独立结论。等待时不释放写入屏障，不向受保护前缀插入记录

#### Scenario: Drain input and stop the owner on every exit
- **WHEN** 仅输入侧正常关闭，或用户明确退出、宿主断开，或 Hook 清理已返回错误
- **THEN** 正常排空保留既有输入次序，显式退出和断开立即请求终止。所有路径均处理残留命令和待结论，清理完成前不释放存储与租约，不提前报告整个会话已关闭

#### Scenario: Keep ownership after shutdown timeout
- **WHEN** 正常或异常关闭期间读端、进程或保存仍未完成，关闭请求超时
- **THEN** 继续持有原资源与 writer 租约，允许升级停止，等待真实最终完成并处理可确定事实，禁止遗弃后改由新实例操作
