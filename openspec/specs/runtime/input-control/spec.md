# runtime/input-control Specification

## Purpose

定义会话级 Runtime 在同一进程中持续接收输入、顺序执行多个 durable turn、定向中断并安全关闭的控制契约，同时保持 Provider 原生历史单 writer 和明确的 admission 线性化语义。

## Requirements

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

### Requirement: Admission is bounded and has a linearization point

follow-up queue SHALL 同时限制为最多 64 条和 16 MiB UTF-8 正文字节，queued 与未解决 claim 共用预算，且每条输入仍受 4 MiB 上限约束。超过任一队列上限的 submit MUST 以稳定英文 `input_queue_full` 拒绝，不得阻塞 reader、分配 turn ID、写 Session 或调用 Provider。

提交操作的 context 只控制等待 owner admission 的过程：在 owner 接受前取消 MUST 无副作用失败；owner 一旦返回 `starting` 或 `queued`，控制器 SHALL 接管该输入的最终处理，调用方随后取消不得隐式撤回输入。排队状态是同一进程内的非 durable obligation；`turn_started` 成功 Sync 只表示生命周期开始，输入正文只有配对的输入提交 batch 成功 Sync 才 durable，进程重启不得从 Session 推测或重放尚未开始的排队输入。

#### Scenario: Cancel before admission

- **WHEN** submit context 在 owner 接受命令前取消
- **THEN** submit 返回可识别的取消结果，队列、Session 和 Provider 保持不变

#### Scenario: Retain ownership after admission

- **WHEN** owner 已返回 `queued` 后原调用方停止等待或取消其 context
- **THEN** 输入仍由控制器按 FIFO 启动，除非显式撤回、交互停止或 shutdown 按相应契约终止该输入

#### Scenario: Reject queue overflow

- **WHEN** 新输入会使消息数或总字节数超过配置上限
- **THEN** owner 返回 `input_queue_full`，既有队列内容和顺序保持不变

### Requirement: Durable terminal precedes the next turn

owner SHALL 复用既有 Runtime 单 turn durable 生命周期。当前 turn 只有在 Provider 输出 channel 已关闭、生产者清理路径退出，并且 Runtime 发布唯一 `turn_completed` 或 `turn_failed` 后，owner 才能从 follow-up queue 启动下一输入；下一次 `turn_started` MUST 晚于前一 turn 的 durable terminal 和 stream cleanup completion。单个 turn 失败只影响该输入；如果 Runtime 和 Session 仍可继续，owner SHALL 继续处理 FIFO 中的后续输入，poisoned 或 durability 不确定状态则 MUST 拒绝全部尚未启动输入并停止 Provider 副作用。

#### Scenario: Start a follow-up after durable completion

- **WHEN** 活动 turn 成功完成、Provider stream 已关闭且队列中存在 follow-up
- **THEN** 前一 `turn_completed` 已 durable、按序发布且生产者清理完成后，owner 才为 follow-up 分配并 durable 写入新的 `turn_started`

#### Scenario: Continue after an isolated turn failure

- **WHEN** 当前 turn 以普通 Provider failure durable 收口、stream 清理完成且 Session 未 poisoned
- **THEN** owner 保留该失败终态，并继续启动 FIFO 中的下一输入

#### Scenario: Stop after an uncertain durable failure

- **WHEN** 当前 turn 的 append 或 Sync 失败使 Session 进入 poisoned 状态
- **THEN** owner 不再启动 Provider stream，并以稳定 session 错误拒绝全部尚未启动输入

#### Scenario: Isolate a protocol failure from the next turn

- **WHEN** 当前 turn 因非法 stream event 取消 Provider 并排空输出 channel
- **THEN** owner 在生产者退出前不启动排队输入
- **THEN** 前一 stream 的 goroutine、事件和 active 状态不会进入或阻塞下一 turn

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

### Requirement: Request identity prevents outstanding duplicate execution

控制器 SHALL 拒绝与当前正在 admission、排队、执行或等待终态的命令重复的 request identity，并且不得为重复 submit 创建第二个输入 obligation。已完成 identity 的保留可以有界，且本变更不承诺跨进程或进程重启去重；任何有界淘汰策略 MUST 是实例状态，不得使用可变包级 registry。

#### Scenario: Repeat an outstanding submit identity

- **WHEN** 相同 request identity 的 submit 在原输入仍排队或执行时再次到达
- **THEN** owner 返回稳定 `duplicate_request` 且只执行原输入一次

#### Scenario: Restart does not replay a queued identity

- **WHEN** 进程在一个输入仍仅位于内存队列时终止并随后恢复 Session
- **THEN** 恢复只依据已有 Session records，且不推测、执行或确认该排队输入

### Requirement: Approval response admission is correlated and race-safe

owner SHALL只在expected turn仍活动、request仍pending且invocation/fingerprint完全匹配时接受`resolve_tool_approval`，并返回`resolving` disposition。不存在活动approval SHALL返回`no_active_approval`；turn已替换 SHALL返回`turn_mismatch`；request或fingerprint过期 SHALL返回`stale_approval`。所有拒绝都不得改变grant、Session、队列或文件。

同一response request identity与同一approval的重复resolution MUST被去重。resolution一旦被owner接受，调用方context后续取消不得撤回decision；owner负责返回确定的durable decision/result或失败终态。interrupt/shutdown与resolution竞态必须由同一owner排序，不能误批准随后turn的request。

#### Scenario: Reject a response for an old turn
- **WHEN** approval response指向已结束turn而另一turn当前活跃
- **THEN** owner返回`turn_mismatch`且不解决当前request

#### Scenario: Deduplicate an approval response
- **WHEN** 相同response request identity被并发或重复提交
- **THEN** owner至多接受一次，且只产生一个durable approval outcome

#### Scenario: Caller cancellation follows accepted resolution
- **WHEN** owner已返回`resolving`后调用方context取消
- **THEN** owner继续完成decision的durable结果，调用方取消不能造成未知approval状态

### Requirement: Every chat host shares the current control lifecycle

TUI、一次性文本/JSON headless 和 stream-json SHALL 通过同一控制生命周期执行输入接收、定向中断、turn 调度和关闭。宿主 adapter MUST NOT 持有另一套直接启动 turn 的执行状态机。每个活动 thread 只有一个实际控制 owner 和一个有序输出消费者；应用 MUST 等待实际运行的 owner，而非另一个空闲 facade，才可释放其依赖资源。

宿主现有外部行为 SHALL 保持：一次性模式只提交一个输入且保留输出格式/退出码；TUI 普通活动状态支持自动输入，审批与详情保持焦点隔离；stream-json 保持 FIFO、request identity 和独立外部 version。

#### Scenario: Run each host through one owner
- **WHEN** 相同文本分别通过 TUI、一次性 headless 和 stream-json 执行
- **THEN** 每个会话只有一个执行 owner，副作用与 durable terminal 都只发生一次
- **THEN** 一次性宿主与严格 input.submit 仍产生原有格式的输出，自动输入宿主投影显式新增状态，不泄漏其他宿主的控制事件

### Requirement: Host detachment preserves cleanup ownership

宿主退出或输出失败后，事件分发 SHALL 能解除宿主发送背压并继续排空内核输出。正常消费时 MUST 保留事件顺序和 terminal；停止向已退出宿主投递不得省略 Session durable 收口。启动取消、输出分发和运行 owner SHALL 各有唯一清理责任与可等待的最终完成结果。

关闭等待超时 MUST NOT 释放仍被活动 turn 使用的 journal lease、workspace 或 repository。应用 SHALL 保留失败结果，执行明确的活动 stream 取消/强制清理路径，等待 worker、owner 与分发器退出，再按生命周期释放资源。重复关闭 SHALL 观察同一最终结果，不新建无 owner 的等待任务。

#### Scenario: Exit with a full host event buffer
- **WHEN** TUI 停止读取且事件 buffer 已满，随后请求关闭
- **THEN** 分发不再阻塞于已退出宿主，活动 turn 取消并完成唯一 durable terminal
- **THEN** worker、控制 owner 和分发器最终完成后，才关闭 writer 并释放 lease

#### Scenario: Cancel during startup
- **WHEN** 控制 owner 已启动而宿主启动 context 取消
- **THEN** 启动路径取消并等待已创建任务清理后返回，不能遗留孤立 owner

#### Scenario: Escalate a shutdown timeout
- **WHEN** 确定性注入使活动 stream 清理超出首次 shutdown 等待期限
- **THEN** timeout 被保留，应用请求解除真实 stream 阻塞并继续等待固定完成信号
- **THEN** 清理完成前其他进程仍不能取得活动 journal lease，完成后可以取得

#### Scenario: Repeat shutdown while cleanup is pending
- **WHEN** 多次关闭与 terminal 发布并发发生
- **THEN** 通道只由唯一 owner 关闭，不发生重复关闭、send-after-close 或第二次副作用
- **THEN** 所有关闭调用观察一致的最终清理结果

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

### Requirement: Structured answer admission is correlated and exactly once

控制面 SHALL 为提问回答提供独立强类型 resolve 命令、constructor、strict decoder 和 validator，包含 RequestID、expected TurnID、question request ID、invocation ID、question fingerprint 与完整有序回答。该命令不进入输入 FIFO、不创建 InputID/新 turn、不解释为 approval 或 steering。不存在活动提问、旧 turn、旧请求、指纹错配和重复回答分别以稳定英文 `no_active_question`、`turn_mismatch`、`question_mismatch` 或 `duplicate_request` 拒绝；拒绝无 Session、队列、授权或工具副作用。

同一 owner SHALL 对 response、stop、shutdown 排序。接收前观察到取消则零接收；回答一旦接收，由 turn owner 持有直到确定 result 提交或失败，即使调用者取消或随后 stop，也不得丢弃已接收回答、自动重试或因关闭提前释放 lease。最多一个活动提问，无独立无界队列、轮询或每次等待创建的 helper goroutine。

#### Scenario: Receive an answer for an old request
- **WHEN** 问卷 A 已结束，问卷 B 活动时收到 A 的回答
- **THEN** 拒绝旧响应，B、聊天 FIFO 和 Session 不变

#### Scenario: Serialize answer and stop
- **WHEN** 回答和 stop 竞争
- **THEN** stop 先接收则拒绝后到回答；回答先接收则先取得其确定持久化结果，再按 stop 关闭当前 turn

#### Scenario: Retain ownership after a submitter timeout
- **WHEN** 回答接收后调用者 context 到期或宿主断开
- **THEN** 唯一 owner 继续完成 result/outputs/terminal 和清理，不能释放仍在使用的 writer 或 lease

### Requirement: Question events separate waiting acceptance and commitment

系统 SHALL 提供强类型 user_question_requested 与 user_question_resolved 瞬态事件，携带匹配 session/thread/turn、request、invocation 和 fingerprint；每个当前 kind 有专属构造、strict decoder 和 validator。requested 仅在 started Sync 后发布；resolved 仅在实际已发布 requested 且 result Sync 后发布，并准确区分 answered、skipped 或 cancelled；无交互拒绝不发布问卷事件。命令的 accepted/resolving 与 result durable 是不同事实；UI 事件不进入 JSONL，也不代替恢复依据。

#### Scenario: Resolve after durability
- **WHEN** 回答 command accepted 后 result 尚未 Sync
- **THEN** 只能观察提交中；成功 Sync 才发布 resolved，Sync 不确定不得发布成功

### Requirement: Stop continuation claims resolve with atomic native delivery

Stop 的本地反馈交付 SHALL 独立于真实用户输入的 admission。无真实追加时只保存 native hook_feedback；有合法 claimed 输入时必须以 [native hook_feedback, turn_inputs_committed(steering), native user_inputs] 同批 Sync/finalize 后，才报告真实输入 committed。反馈在前、真实纠正在后，真实用户输入不会变成 Hook 数据或批准响应。

复合交付接收前取消、确定本地拒绝或预检超限 SHALL 返还 claim，不能因反馈已接受而用不可取消 context 强制提交用户原文；反馈义务另以 FeedbackOnly 本地收口。复合交付接收后 Sync 成功则用户输入已保存，不返还/重发；durability 不确定必须 uncertain/poison，禁止再次交付或采样。owner 保留唯一 claim resolution、预算和清理完成信号，无法确认前不得放行下一 turn。

#### Scenario: Cancel before the compound batch is admitted
- **WHEN** 用户取消发生在复合交付 writer admission 前
- **THEN** 用户 claim 确定返还，零该用户正文写入；已接收反馈单独交付后关闭旧 turn，零新网络

#### Scenario: Cancel after successful compound admission
- **WHEN** 复合交付已接收并 Sync 成功，期间发生取消
- **THEN** 反馈及用户原文都保留，用户输入 committed 且只解析一次，不返还或重发，不开始下一请求

#### Scenario: Poison an uncertain compound batch
- **WHEN** 复合交付 Sync 结果不确定
- **THEN** 不把用户输入返还或再提交，不追加替代反馈，保留 ownership；恢复按实际完整 batch 校验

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

### Requirement: Host assembly retains ownership until successful transfer

宿主 SHALL 在交付会话前持有本次装配中新取得且尚未移交的每项资源。准备、恢复或启动失败时 MUST 停止已启动的工作，等待其完成并按依赖关系释放所持资源。交付完成后只有接管方负责最终关闭。系统 MUST 同时保留初始失败和清理结果，不撤销已经发生的持久化事实，不把既有写入故障当成本次清理失败。

#### Scenario: Assembly fails after the writer and private sources are acquired

- **WHEN** 已取得独占 writer 的会话在输入源启动后、宿主交付前失败
- **THEN** 该尝试停止输入源并等待其退出，所有自有依赖只释放一次，清理结束后同一线程可重新取得租约
- **THEN** 已确认的修复、恢复写入和维护结果继续可见，失败不触发补偿性改写或重放

#### Scenario: Host startup and final cleanup both fail

- **WHEN** 已转交资源的宿主启动失败，随后最终关闭也报告错误
- **THEN** 宿主保留启动原因和最终清理失败，清理取消不覆盖先发生的启动错误，不遗留运行任务，不重复写出用户可见的终态或泄露底层细节

### Requirement: Terminal resources outlive every borrowing session

终端已持有的共享资源 SHALL 由源、候选和只读操作按需借用。共享资源尚未取得时，只读操作 SHALL 负责释放其临时取得的资源，不得为浏览而启动会话。候选失败、撤销或源退役 MUST NOT 关闭其他使用者仍依赖的共享资源。终端 SHALL 等待全部借用者退还资源后才完成最终释放。无共享终端的宿主 SHALL 在自身清理中完成同类资源的释放。

#### Scenario: Browse before the first session is created

- **WHEN** 启动选择器在没有活动会话及共享工作区时只列出或预览线程
- **THEN** 临时打开的目录、索引和读取租约由本次操作释放，不构造在线控制或持有写入权
- **THEN** 已有共享仓库时同类操作只归还借用，不关闭共享仓库

#### Scenario: A prepared target is abandoned before acceptance

- **WHEN** 已有源的切换在目标启动后、接管前整体取消，或当前候选失活且可以安全清理
- **THEN** 候选的私有任务、writer 和租约先完成清理，再向仍健康的源归还匹配的许可
- **THEN** 源继续使用原工作区及扩展快照，无须重新发现扩展，已确认的目标发布结果仍可见

#### Scenario: A stale operation cannot release another handoff

- **WHEN** 同一选择流程只取消列表或预览，或者旧代次的准备结果在当前请求生效后才返回
- **THEN** 仅处理旧操作的自有资源，不归还仍属当前流程的许可，不发布旧候选，也不把旧结果应用到同线程的新实例

#### Scenario: Publication is uncertain before candidate startup

- **WHEN** 新根或分支取得发布接纳，持久化结果不确定
- **THEN** 保留原请求绑定的真实目标身份和不确定结论，不把该目标作为可接管候选，不重新发布
- **THEN** 只有确认本次清理完成且源仍健康时才可返回源，源不安全或实际清理失败则结束宿主

#### Scenario: The terminal exits after acceptance while the source is retiring

- **WHEN** 宿主已接受交接，源仍在清理，此时宿主退出或源清理失败
- **THEN** 不重开源输入，不激活目标，等待两侧私有资源和全部借用操作退出后才关闭共享资源
- **THEN** 各侧的最终关闭结果和真实发布结论均可追溯，不重复执行退役动作

### Requirement: Host termination can escalate before a runner returns

宿主 SHALL 为每个会话从首次观察到终止请求起提供一次有界等待，覆盖交互实例退役、单次输出中断、流式控制确认接纳关闭及输入输出故障引发的停止。停止已发出时 MUST 能取消仍在进行的输入准备并推动活动操作结束，不依赖输入输出关闭先返回。运行器仍在等待内核收口时，宿主 MUST 能在等待超时后主动关闭该会话的 Provider，保留超时并继续等待原运行器及其清理完成。升级和正常释放 SHALL 共享同一次 Provider 关闭的最终结果。超时 MUST NOT 提前释放运行中的依赖、跳过已接纳的写入或制造另一份终态。

运行器持有的输入或输出描述符关闭失败 SHALL 作为独立清理失败保留。仅有清理失败时宿主返回失败，已有终止错误时不得覆盖主因或重复报告。

#### Scenario: One shot output fails during active sampling

- **WHEN** 单次 JSON 输出在交付增量时失败并发出中断，宿主仍在等待活动流结束，首次关停等待到期
- **THEN** 即使调用者没有取消也会触发升级，实际读取退出并完成内核收口前仍保有工作区和 writer 租约
- **THEN** 等待结束后关闭所有私有资源，不向已损坏的输出追加错误

#### Scenario: Stream control stops while its parent remains live

- **WHEN** 流式宿主已接纳 `session.shutdown` 或因协议错误请求停止，父上下文仍有效且活动操作未在等待期限内结束
- **THEN** 升级无需等到流式运行器返回，保留原有响应、排队输入处置及终态顺序，最终清理错误与等待超时均不丢失

#### Scenario: Broken stream output overlaps input preparation

- **WHEN** 流式宿主发现输出已损坏，另一条输入仍在准备附件，关闭输入描述符也暂时受阻
- **THEN** 停止和取消准备均可独立推进，关停等待不会被描述符关闭阻塞，未被接纳的输入不进入新回合
- **THEN** 在准备栈、控制循环及输入输出清理实际退出前不释放仍被使用的工作区或租约，不重复关闭输入输出

#### Scenario: Normal draining and individual controls do not retire the host

- **WHEN** 仅输入到达 EOF、一次关闭命令被拒绝，或仅指定回合被中断
- **THEN** 不因这些事件启动整会话的强制关闭，已接纳工作仍遵循各自的排空或取消契约
- **THEN** EOF 正常排空后如果输入关闭失败，宿主仍返回清理失败，保留已提交的回合终态

#### Scenario: A reported failure is followed by a cleanup error

- **WHEN** 单次 JSON 已交付失败终态或流式宿主已输出结束机器流的错误，此后资源释放也失败
- **THEN** 仍返回失败并在内部保留清理证据，机器流不追加第二份错误，已交付的终态不变
- **THEN** 仅有一次普通回合失败且流式控制进程仍健康时，不把该回合的终态等同于整条机器流已经结束

#### Scenario: Multiple stop signals race with completion

- **WHEN** 宿主取消与内部停止重叠，或正常关闭与超时升级先后到达
- **THEN** 不延长首次等待期限，不重复关闭 Provider，真实控制已结束且仅剩输出收尾时，不因运行器尚未返回而误判为活动采样超时
- **THEN** 所有关闭者在同一最终结果发布后返回，既有输出已报告或不可用的分类保持不变

### Requirement: A source can generate one summary under its own branch reservation

仅当前交互宿主在有效分支许可内、确认目标且确无覆盖当前对话的 checkpoint、用户已明确允许此次源调用后，SHALL 可向唯一控制 owner 提交一次独立生成。请求必须匹配源激活、线程、许可、准备身份、已验证的完整源切点和冻结的目标选择。控制 owner 重新检查运行健康、互斥、取消和捕获的有效窗口，在有界接收点决定接纳。拒绝不得产生本次生成事实、检查或模型调用。许可不隐含生成，接纳后本次资格作废，失败需重新选择。没有通用控制命令、headless 或通过普通手动压缩借用此许可的入口。 计费确认后、开始记录接收前须复核同一 writer 的已确认尾部、前缀及窗口。许可申请即使最终未成功，也不撤销原先后台工作的真实结算。

独立生成 MUST 由源的控制循环拥有至操作最终结束。使用独立 CompactionID，按此次选择捕获源当前 effort，切换到默认模式的摘要采样来源，保留真实普通模式与设置。仅允许与该次操作对应的前置检查和模型请求观察，不打开新的信任响应通道。原许可持续排除输入准备、排队、模式/设置变化、普通压缩、其他交接、后台通知与无关运行。允许现有只读查询和宿主退出。不得撤销待审计划、清空未交付反馈或改变自动压缩失败状态。

本次生成 SHALL 占据实际前台活动位置直至终态和关联后台工作结清。收到异步完成通知不能抢先写入结果。只有操作所有者可按持久顺序结算。不得由空闲路径和操作路径竞争消费同一次完成。私有进度允许合并，最终结果必须唯一且不以 TUI 的读取进度为前提。前置检查、请求观察或取消尚未进入上层调用时，不得显示正在生成。

取消 MUST 绑定本次准备和已接纳的操作，不能停止其他操作。取消或退出后停止新准入。仅用户取消时允许按 `extension/model-request-hooks` 收尾已进入的请求观察。等待已接收写入、进程和流清理、已开始操作的唯一终态以及本次异步工作结算。接纳前取消不得写入本次事实，接纳后交付确定结果，已确认的终态优先于迟到取消。无法确定持久性或清理时停止源接纳，唯一所有者持有资源直至确认清理，超时不放弃所有权。生成完成或失败期间保持许可，禁止提前发布、接管或释放。仅在收口并重新验证源后才可交付供审阅的结果。宿主不再接收时丢弃候选，清理不依赖消费端读取正文。关闭路径必须能在等待交接工作退出前升级取消阻塞的流，不能以收到生成结果为开始关闭的条件。

#### Scenario: Close without a picker consumer

- **WHEN** 用户退出，结果无人读取，已取消的流只能由 Provider 关闭解除阻塞
- **THEN** 唯一关闭者在期限到达后升级，等待流、运行、writer 及租约确实关闭。无循环等待、重复关闭、未授权持久正文或目标发布

#### Scenario: No direct request can consume the branch reservation

- **WHEN** 审阅准备期间源收到普通压缩、重载、信任响应、过期生成请求或另一交接申请
- **THEN** 全部拒绝，不改变原许可或设置。持有者明确提交的本次生成最多接纳一次，允许只读状态观察

#### Scenario: Wait through a blocked cancellation

- **WHEN** 生成流或对应检查进程清理被确定性阻塞，用户取消后立即重开或关闭宿主
- **THEN** 不接受新操作、不提前让源可写，等待同一 owner 完成清理、必要结算和许可释放。即使旧通知迟到也不展示旧摘要

#### Scenario: Quiesce twice without transferring late feedback

- **WHEN** 源已有活动后台命令，本次生成又接纳了一条独立异步 PreCompact
- **THEN** 先结清旧工作再核对源，后者在本次终态后按原身份结清，最终切点含实际尾部。取消返回不重启命令，已可交付的旧内容只留给健康源

#### Scenario: Keep an early background completion under the foreground owner

- **WHEN** 本次异步检查在模型请求前已完成，生成终态的 Sync 被暂停，同时收到许可释放、接受接管和退出信号
- **THEN** 空闲循环不代写异步结果，不提前释放或接管。终态确认后仅由生成所有者结算一次，关闭可取消阻塞工作并等到同一清理结果

#### Scenario: Recheck the billed source before recording an attempt

- **WHEN** 用户停留在计费页期间已确认的源前缀被替换或当前窗口与选定来源不符
- **THEN** 在写入生成开始、派发检查或请求之前停止，区分源损坏和过期选择，不重新绑定到新内容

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

### Requirement: Only the current interactive host can request one foreground stop

交互宿主 SHALL 通过唯一有序控制入口提交 `stop_foreground_subagent`。每条命令具有独立请求 ID 和封闭的强类型目标，目标恰好包含会话、直接父线程、父回合、父工具调用的本地身份和子线程。工具调用使用 EasyCode 分配的调用 ID，不允许使用服务端调用 ID、任务名称、显示序号或列表位置寻址。构造、解读与校验 MUST 拒绝无效身份、父子相同、无关字段及其他类型夹带的停止目标。当前交互实例的控制资格由宿主绑定，不能由调用者传入文字声明。外部 headless、模型工具、Hook、普通用户文本和历史读取均无提交权限。

当前控制所有者 SHALL 沿用原请求去重、关闭和交接顺序。仅当宿主仍有效、直接父回合仍活动、未进入中断或封锁且本项已准入并可取消时，允许接纳一次。最后核对提交者与宿主的撤销信号后决定是否接纳。接纳前取消无控制效果，接纳后提交者取消不撤回决定。命令不进入输入队列，不分配新输入或回合，不授予权限，不写命令记录。

成功时 SHALL 在发出本项取消信号后返回同一请求的 `accepted` 和 `stopping`，只证明已请求取消。沿用有序输出的背压，宿主正常消费时不得等待子流、存储或清理结束才应答。方法返回与控制流中的同一决定不得被当成两次动作。新拒绝码 `subagent_mismatch` 及固定英文提示 `foreground subagent is no longer available to stop` MUST 只用于本命令，不能借任何外部命令的回执输出。

#### Scenario: Stop a child through its live parent
- **WHEN** 交互实例对本轮已准入的 Explore 提交有效请求，子连接的关闭被阻塞
- **THEN** 宿主仍能取得关联的停止回执。此时没有已停止的结论，查询、同伴的控制和父回合中断仍可处理

#### Scenario: Reject inactive and mismatched work
- **WHEN** 没有活动回合且收到有效形状的目标，或当前会话、直接父线程、父回合与目标不符
- **THEN** 前者拒绝为 `no_active_turn`，后者拒绝为 `turn_mismatch`。禁止寻找名称相同的替代项、加载历史子线程或取消当前父回合

#### Scenario: Reject a stale child or a repeated request
- **WHEN** 仍在处理或近期去重范围内的请求 ID 重复，或以新请求 ID 指向当前回合内不匹配的调用与子身份、未准入项、已请求停止项、已失效项或正在等待交付的项
- **THEN** 重复请求沿用 `duplicate_request`。父仍可执行时，无可停止的匹配项返回 `subagent_mismatch` 和固定英文提示。即使旧请求 ID 已被淘汰，也不得对已受理的目标重新执行取消。无输入变化或子任务重启

#### Scenario: Order against caller cancellation and retirement
- **WHEN** 提交者在接纳前撤销请求，或在接纳后放弃等待，或原实例已开始关闭、交接或被替换
- **THEN** 提交在接纳检查时已撤销，沿用提交取消错误并清理本次登记，不发布控制回执或触及目标。接纳后原实例仍完成一次确定的接纳决定与清理。退役后不得重新接纳或转发到新实例

#### Scenario: Keep the action private to interactive chat
- **WHEN** 非交互调用者直接提交内部命令，或 stream-json 输入试图使用该操作，或提交混合其他类型载荷的目标
- **THEN** 在执行前拒绝，沿用相应入口的无效请求处理。外部协议及一次性输出均不新增事件、字段或操作。内部命令的回执不可投影为外部事件，现有命令的拒绝回执及 `input.discarded` 夹带该拒绝码也不能通过编码校验

#### Scenario: Resolve a stop against a retiring parent
- **WHEN** 父已处理整轮中断但还在清理，或本项停止先获接纳之后宿主关闭
- **THEN** 前者在父未封锁且会话仍开放时拒绝为 `no_active_turn`。后者保留确定的提交结果，关闭可以停止向已退出界面转发，但仍须排空控制输出、等待资源释放。不能因回执不可见重发或推断子结论

#### Scenario: Recheck an unavailable target at admission
- **WHEN** 合法请求到达仍在执行的同一父回合，但当前没有可用的委派执行树，或核对期间目标进入清理、宿主已停止或批次封锁
- **THEN** 无可匹配目标时拒绝为 `subagent_mismatch`。观察到宿主关闭或执行封锁时分别按 `session_closing` 或 `session_failed` 拒绝。不得为匹配目标创建执行树、打开连接、加载子日志或递交父停止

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
