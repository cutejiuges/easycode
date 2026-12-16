## MODIFIED Requirements

### Requirement: One owner decides admission and turn execution

每个活动thread SHALL只有一个输入控制owner串行决定command admission、活动turn身份、活动approval、follow-up queue转换和关闭状态。空闲时接受的`submit_input` SHALL得到`starting` disposition；存在活动turn时接受的输入 SHALL得到`queued` disposition并进入该Session实例持有的FIFO follow-up queue。`resolve_tool_approval`只能路由到同一owner当前记录的一个活动request，不进入follow-up queue，也不得启动新turn。

并发调用方不得通过先读取状态再自行启动turn或完成approval的方式绕过owner。任意时刻最多一个`RunTurn`可以修改该Conversation；输入 MUST 按 admission FIFO 处理，正文不得拼接、重排或并行执行。严格 submit_input 保持每条一个独立 turn；自动输入只可领取队首连续自动前缀，在完整工具输出或 Stop continued 冻结决定已闭合的合法安全点进入当前 turn，或在空闲时形成一个含多条独立消息的新 turn。严格输入是不可跨越的 FIFO 屏障；任何输入均不得注入活动 stream 或 approval feedback。

#### Scenario: Serialize concurrent submissions
- **WHEN** 两个submit在空闲thread上并发到达
- **THEN** owner按唯一顺序接受它们，恰好一个得到`starting`，另一个得到`queued`
- **THEN** Provider任意时刻只存在一个活动stream

#### Scenario: Route approval without creating a turn
- **WHEN** 当前turn等待approval且匹配response到达
- **THEN** owner把response交给该turn并保持原turn identity
- **THEN** response不进入普通输入FIFO、不生成用户turn也不建立并发Provider stream

#### Scenario: Preserve one input per turn
- **WHEN** 活动turn期间连续接受两个严格 submit_input follow-up输入
- **THEN** 当前turn先收口，两个输入再按FIFO各自启动新的独立turn
- **THEN** 系统不拼接两个文本，也不把它们加入当前turn的Provider请求

#### Scenario: Close the lost-wakeup window
- **WHEN** 新输入或approval response在owner观察状态转换之间到达
- **THEN** owner重新观察已接受工作并最终处理它
- **THEN** 命令不会滞留到下一条无关命令到达后才执行

同一 owner SHALL 同时管理压缩与普通 turn，任意时刻最多一个前台操作 worker，后台 Hook 不得修改前台状态、接收审批或写入会话历史；手动压缩命令只在 idle 且输入队列为空时接受，不能跨越 FIFO；自动摘要沿统一 worker 的合法采样候选安全点运行，不新建并行 owner。活动压缩期间接受的新输入只能 queued，不能 claim 或进入摘要；context.query 可读最近已提交快照。查询和控制不得被网络等待阻塞。

#### Scenario: Serialize a compact and a submit race
- **WHEN** idle 状态下 compact 与 input submit 并发到达
- **THEN** owner 先接受 compact 时输入 queued；先接受 submit 时 compact 被 session_busy 拒绝，任意时刻只有一个网络 worker

Stop 自动续轮 SHALL 在 continued 冻结决定已保存且下一普通 sample 有余量后，由原输入 owner 领取一次队首连续 auto；strict-next 仍不可跨越，Hook 自身不创建 InputID 或改变真实正文。通过/拒绝检查后未续轮的队列仍沿原下一 turn 路径。反馈与合法 claimed 输入先组成候选；新到 queued 输入不进入已冻结候选或进行中的摘要。

#### Scenario: Deliver a correction before a stop continuation
- **WHEN** Stop 运行时依次排队 auto A、strict-next B、auto C，随后合法 continued
- **THEN** 下一普通请求之前只领取 A，原 ID/正文不变，B/C 保留 FIFO，任意时刻仍只有一个 worker

#### Scenario: Keep the next-turn path after a passed check
- **WHEN** Stop 通过且队列有待输入
- **THEN** 当前 turn 按唯一成功 terminal 关闭，再按原 FIFO 启动后续 turn，不伪造一次 Hook 续轮

### Requirement: Interrupt is targeted and race-safe

`interrupt` SHALL 只在其 expected turn ID 与当前活动 turn 完全匹配时请求取消，并返回 `interrupting` 结果。空闲状态 SHALL 返回 `no_active_turn`，目标已被新 turn 替换 SHALL 返回 `turn_mismatch`；两种拒绝都不得取消任何 turn、改变队列或产生 Provider 副作用。重复 interrupt 和 interrupt 与 terminal 的竞态 MUST 保持当前 turn 唯一 durable terminal，且不得误取消随后启动的 turn。

仅活动 turn 首次接纳匹配的 interrupt 或 stop_turn 且实际开始取消时，SHALL 在取消和应答之后按 extension/lifecycle-hooks 派发一次 Interrupt 观察。仅取消该回合在中断接纳前的关联后台任务，作废尚未交付的关联结果，保留已提交事实。重复、错目标、已决定成功、宿主关闭及空闲时均不产生这项观察。观察不能重新接管前台操作或影响以后回合。其后的 Interrupt 和适用的 PostModelRequest(cancelled) 用实例仍可控制的独立清理期限完成，不复用已取消的任务上下文。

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

#### Scenario: Keep observer identity across cancellation
- **WHEN** 同一活动审批期间先接纳 stop_turn，随后迟到 interrupt 与审批响应
- **THEN** 原请求只取消一次，至多派发一次关联该 turn 的 Interrupt。已作废的后台反馈不能转入下一回合

### Requirement: Graceful input close and explicit shutdown are distinct

输入关闭 SHALL 停止新的 admission，但允许活动 turn 和所有已接受 follow-up 按 FIFO 完成；队列排空、最后一个 Provider 输出 channel 关闭且对应 turn 清理结束后，owner SHALL 进入实例退役清理，完成后才发布最终完成信号。显式 `shutdown` SHALL 原子停止 admission、请求取消匹配的活动 turn，并以稳定 `session_shutdown` 结果终止所有尚未开始的排队输入；它 MUST 等待活动 turn 的 durable terminal、Provider channel 关闭、Runtime 清理和 owner 最终完成信号后才确认关闭完成。

shutdown 等待 context 到期可以使调用方停止等待，但 MUST NOT 放弃资源所有权、关闭仍可能被发送的 channel 或留下无 owner goroutine。关闭开始后的新命令 SHALL 以稳定 `session_closing` 拒绝，重复 shutdown MUST 幂等地观察同一最终完成结果。

退役 SHALL 停止接受新后台工作，撤销等待通知，取消并等待普通后台进程、排队项与关联写入的最终结算，作废未交付正文。按 extension/lifecycle-hooks 只为已激活实例选取一次 SessionEnd 原因。健康 writer 与有效工作区须覆盖相应命令及其清理，SessionEnd 不向 writer 追加记录，不以等待超时提前释放 journal、workspace 或 lease。宿主对控制循环结束和最终资源关闭分别等待，只有确定最终 Sync、关闭和 lease 释放后才可宣称会话关闭。

#### Scenario: Drain accepted work after input closes

- **WHEN** 输入源 EOF 时一个 turn 活跃且队列仍有两个输入
- **THEN** owner 拒绝后续新 admission，但按顺序完成活动 turn 和两个 follow-up
- **THEN** 最终完成信号只在最后一个 Provider channel 关闭且 turn 清理结束后关闭

#### Scenario: Shutdown an active session

- **WHEN** 显式 shutdown 在一个 turn 活跃且队列非空时被接受
- **THEN** owner 取消活动 turn、为每个未启动输入产生 `session_shutdown` 结果并保持它们不被执行
- **THEN** shutdown 只在活动 turn durable 收口、Provider channel 关闭并完成清理后确认完成

#### Scenario: Retain cleanup ownership after timeout

- **WHEN** shutdown 调用方的等待 context 到期但 Provider 清理仍阻塞
- **THEN** 调用方获得 timeout，唯一 owner 仍继续执行 transport 强制取消或升级路径并等待最终完成
- **THEN** Session writer、lease、stream 和事件 channel 不失去 cleanup owner

#### Scenario: Drain the retiring generation before release
- **WHEN** 已接收 shutdown，但后台结果或 SessionEnd 清理尚未确定，随后调用方超时并重复关闭
- **THEN** 同一 owner 等待真实结算，没有新的后台接纳、重复结束命令或 lease 提前释放

### Requirement: Compaction control preserves admission queue and cleanup ownership

compact 的基础纯内存预检失败 SHALL rejected，零 durable 写入、Hook 和网络。成功 admission SHALL 返回独立 CompactionID，RequestID 只作进程内关联。原压缩 owner SHALL 持有从接纳到同步检查信任、执行、最终摘要、终态和 cleanup 的同一活动身份。started 必须在 Sync 后发布，completed 必须在 Sync/finalize 后发布；每个 accepted compact SHALL 获得唯一终态，started 尚未持久化的确定失败也必须有失败响应但不得伪造 durable started。无法确定 durable 状态时 SHALL poison 并报告安全失败，不声称已完成持久化收口。

cancel 只作用于匹配的活动 CompactionID，idle 返回 no_active_compaction，目标不同返回 compaction_mismatch；重复请求不能重复执行，旧 turn interrupt 不取消压缩。取消交付只表示 cancelling；writer 已接受完成提交后必须等待确定结果。操作结束且同步 Hook 与 stream cleanup 完成后才执行 queued 工作。成功保留 FIFO；普通失败/取消返还 queued auto、保留 strict-next；poison/shutdown 停止后续业务接纳，健康 writer 下的退役结算另按关闭规则执行。EOF 排空，shutdown/断管取消并等待唯一 cleanup owner，超时不得提前释放 writer/lease。

#### Scenario: Cancel a stale operation
- **WHEN** cancel 指向旧 CompactionID，而另一个压缩或普通 turn 正在运行
- **THEN** 拒绝且当前操作/队列不变

#### Scenario: Keep queued text outside a summary
- **WHEN** 压缩前检查或摘要期间接受新的 auto 和 strict-next 输入
- **THEN** 它们有界排队且不进入冻结来源窗口；成功后按原 FIFO 继续

#### Scenario: Return automatic work after failure
- **WHEN** 压缩普通失败且有 queued auto/strict-next
- **THEN** auto returned、strict-next 保持顺序；只在失败收口和清理后继续普通队列

#### Scenario: Own cleanup beyond a shutdown timeout
- **WHEN** PreCompact 命令或摘要 stream 在 shutdown 后清理阻塞
- **THEN** owner 继续强制取消/等待固定 done，lease 不释放、不得启动新 worker

#### Scenario: Reject a duplicate request identity
- **WHEN** 相同 RequestID 的 compact/query/cancel 在保留的去重范围内再次提交
- **THEN** 返回 duplicate_request，不重复压缩、查询结果发布或取消副作用

同步压缩前检查的信任请求、应答、活动与摘要准入通知 SHALL 具有严格类型并仅交付交互宿主。控制 owner MUST 根据 SessionID、ThreadID、CompactionID 和真实压缩 scope 校验当前操作。信任应答还必须精确匹配当前信任请求身份、冻结计划及声明。手动压缩使用独立 CompactionID 并且没有普通 TurnID。自动检查使用当前活动 TurnID 和 sample index 指定的真实压缩操作。错配、重复、已取消或已收口的应答 MUST 在更新授权状态或启动检查前拒绝。等待审查和进程清理 SHALL 保持控制和取消可响应。唯一压缩 owner 持有整个检查和摘要操作。

只有当前操作的真实终态可以结束相应的已启动压缩。Hook 及摘要准入通知必须在已 durable 的 started 之后出现，并保持当前 CompactionID、最近 committed 查询及窗口 revision。若当前自动压缩 worker 在 started 成功 Sync 前取消或失败，控制 owner MUST 接纳该真实作用域的唯一 `durable=false` 失败通知，不伪造 started，不关闭其他活动操作。若写入状态不确定，仍执行 poison 和关闭接纳。手动压缩保留 accepted response 和唯一终态。

#### Scenario: Resolve trust without fabricating a manual turn
- **WHEN** 手动压缩等待审查，收到精确匹配的当前声明及压缩身份的响应
- **THEN** 同一压缩 owner 唤醒当前检查等待，普通 turn 数、输入队列及普通工具审批均未变化

#### Scenario: Reject an unrelated or late compaction trust response
- **WHEN** 检查应答指向另一作用域、另一个 compaction、错误声明或已取消的等待
- **THEN** 信任状态和 Hook 启动次数保持原值，不得将该应答转用于当前或后续操作

#### Scenario: Cancel the owner of the current check
- **WHEN** 手动 PreCompact 收到匹配的 cancel_compaction，或自动 PreCompact 所属活动 turn 被定向 interrupt
- **THEN** 撤销当前等待或取消当前检查进程，等待现有 owner 完成清理。取消先于尚未生效的信任时，撤销等待即可，既不建立信任，也不要求额外的 resolved 通知

#### Scenario: Observe cancellation after a positive gate write
- **WHEN** writer 已接纳检查通过决定，取消在该决定 Sync 期间到达，尚未接纳 Provider 请求
- **THEN** 保留确定提交的决定，以 `compaction_cancelled` 无摘要计量收口，当前操作零摘要请求。检查通过不覆盖既有 checkpoint 完成 Sync 后的安装语义

#### Scenario: Correlate failure without a durable auto start
- **WHEN** 当前自动尝试在 started 提交前确定取消，或 started 的 Sync 结果不确定
- **THEN** 无 started 或检查通知，唯一失败关联原 submit 与真实作用域，前者保留取消语义，后者关闭接纳。两者均不误分类为压缩身份错误

### Requirement: Interactive session handoff reserves a truly idle source before preparing a target

交互宿主 SHALL 在打开聊天内选择器、直接准备恢复目标或读取分支创建的源切点之前，向当前交互控制实例申请强类型交接许可。恢复与分支共享一个交接许可，源实例同一时刻最多持有一个。强类型交接意图区分两条宿主路径，许可只对本次交接请求与源实例有效。唯一输入控制 owner 只在 accepting、Runtime 和 journal 健康、输入队列及 claim 为空、所有普通 turn 和手动压缩 worker 已真实结束，且无进行中的可变更控制操作时才可接纳申请并独占本次准备阶段。turn worker 启动但 durable started 尚未发布、已发布 terminal 但 worker 或 stream 仍在收口，以及同轮自动压缩期间均为忙。恢复和分支创建不得排队等待许可。宿主还 SHALL 在本地存在未确认输入、回收中输入或待处理的返还文本时阻止切换。

接纳前输入准备和交接许可 SHALL 有唯一顺序。已进入交互接纳路径的输入，包括正在准备的 Skill 或文件附件，使切换以 `session_busy` 拒绝，输入按原契约继续。交接许可先成功时，源侧新输入与状态变更 SHALL 在准备正文、排队或改变状态之前被拒绝。检查覆盖所有源侧入口，包括直接送达控制 owner 的工具审批、Hook 信任响应、预审、委托、停用或恢复、信任重置和声明重载，以及取回、会话命名、effort 设置和手动压缩。许可成立后可继续纯只读观测和关闭。

接收方 owner SHALL 在同一次有界状态转换中检查取消信号并决定是否安装许可。接收前已取消 MUST 不建立许可。许可接收后 MUST 交付确定的许可结果，或在同一尝试撤销时完成释放并确认释放结果。界面离开当前焦点或调用方取消等待时，宿主仍负责处理该结果。已撤销尝试只有在确认未安装许可或确认许可已释放后才可结束。释放和确认绑定源实例与尝试身份，旧结果不得释放后来取得的许可或恢复旧焦点。

接纳交接准备后 SHALL 冻结新的后台接纳和通知，取消仍在排队或运行的后台工作，在源 writer 与 lease 仍属原实例时等待必要清理及已接纳写入的确定结果。此期间禁止读分支切点或准备目标。只有未关闭运行均已结算且源仍健康才可交付可用许可。交接前取消须等已启动的清理结束，不重启已取消命令，不触发切换的 SessionEnd。已确认且仅待交付的内容不构成活动 worker，不转移给目标。

宿主接受接管时 SHALL 在同一次状态转换中核对源仍为当前健康实例且持有本次许可，目标为同一次尝试已准备完成并仍可用的候选，宿主和尝试均未取消。分支目标 ID 由宿主生成，必须与本次请求绑定且不同于源 ID。原请求身份在生成目标 ID 后保持不变。接管前取消或目标失败，且源健康、该尝试清理完成时，释放匹配许可并让源继续使用原控制实例、已提交输入历史、草稿和运行设置。源意外故障、关闭或失去可用状态 SHALL 进入宿主终态清理，禁止把源重新开放为可用聊天。接管成功后许可保持至源侧最终关闭。接管后关闭、取消或故障 SHALL 沿宿主终态路径处理。目标仍可用且原实例的适用 SessionEnd、源 worker、控制流及 journal writer/lease 均已完成关闭后，才允许目标接收输入。

此许可仅供进程内交互宿主使用。分支 journal 的创建、发布结果和清理由宿主的分支生命周期按 `session/branch` 契约负责。交接许可本身 MUST NOT 创建 RuntimeCommand/Event kind、Session record 或 headless wire 操作，也不得发起 Provider、Tool 或 Hook 调用。已有后台运行的结算属于源实例，接管被接受后触发的源退役独立于创建和许可。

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

## ADDED Requirements

### Requirement: Hook controls apply only to the current idle generation

交互宿主与 Runtime 控制 owner SHALL 以同一接纳顺序处理预审、独立委托或撤销委托、停用、恢复、重置和手动重载。强类型操作必须携带唯一请求身份、预期激活实例、当前快照 generation 和适用于本次操作的精确目标。管理入口仅在输入准备、队列、claim、前台操作、审批、后台执行及结算、交接、其他变更和关闭均不占用时可用。只有已准备的待投反馈时仍可撤销授权。控制端在实际接收时重新核对，不接受旧列表下标、同名替换项或跨实例响应。忙、过期、撤销或目标错配不修改当前状态，也不能排队留到未来执行。在空闲预审、委托和停用面板中取消不等于执行时拒绝，不写入决定或代批凭据。显式撤回代批只清除委托，普通信任不因此丢失。

应用持有快照的加载与发布责任，控制 owner 保证操作期间不会同时接纳互斥业务。候选加载、验证和取消不得在锁内等待外部操作。发布前失败或取消 MUST 保留完整旧快照、授权及仍有效的待投内容。发布成功后当前实例和该宿主后续接管使用同一份新快照，按来源是否变化处理原实例的决定、停用、委托与迟到结果。新实例不得继承旧授权。预审及重载本身零脚本、工具和模型执行，不新增 headless 控制命令。

#### Scenario: Reject an old review after replacement
- **WHEN** 宿主重载成功后仍收到旧 generation 对同名声明的信任或代批请求
- **THEN** 接收方拒绝该请求，新快照与授权不变，即使当前会话已再次空闲

#### Scenario: Serialize reload and handoff
- **WHEN** 重载已接纳但尚未发布，此时提交恢复或分支请求
- **THEN** 本次切换以忙拒绝，不准备目标。重载成功后重新开始的交接只使用完整新快照，失败或发布前取消则继续使用原快照

### Requirement: Idle settlement releases capacity without starting a turn

即使当前没有活动 turn、用户输入或压缩，控制所有者 SHALL 响应已完成后台命令的有界通知，在合法写入点收口需持久化的运行，释放名额并推进仍然有效的队列。纯观察只在实例内收口。处理结果不能创建 turn、用户输入、Provider 原生条目或模型请求，不得覆盖当前焦点、草稿或通知计时。前台与空闲接管同一个结果时只允许一个结算方，受保护区间内的结果延后到首个合法位置。不得等待用户下一次输入才归还名额。

#### Scenario: Revoke a completed background result while idle
- **WHEN** 回合结束后最后一条有反馈的后台工作完成，期间没有用户输入，随后用户重置该声明
- **THEN** 待投状态可见、运行名额已释放，空闲重置成功并清除未投正文，模型请求和用户输入计数不变

#### Scenario: Settle once when another turn starts
- **WHEN** 前一回合的完成通知与新输入接纳同时到达
- **THEN** 原任务按真实身份只结算一次，既不丢失通知也不重复提交，新的输入不继承原任务的取消状态
