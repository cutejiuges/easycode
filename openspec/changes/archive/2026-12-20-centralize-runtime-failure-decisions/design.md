## Context

基线 `f8e66ef8`。见[提案](proposal.md)、[新增要求](specs/runtime/chat-turn/spec.md)、现行 [G03](../../../specs/runtime/chat-turn/spec.md#requirement-a-blocked-tool-turn-can-still-seal-a-confirmed-failure) 和 [G07](../../../specs/tool/invocation-loop/spec.md#requirement-a-tool-group-pairs-only-proven-results-in-ready-order)。目前 G03 的成功收口已经存在，风险在于后续维护时容易改变收口条件。未把静态分散性当成已复现的重复执行。

- 生产 Runtime 内 `poisoned.Store(true)` 114 处。它被入口、后台及提交者共享，既可能来自持久性不明，也可能来自必须禁止新执行的确定事实。writer 有自己的 Poisoned，不能合并为一个“全部失败”原因。
- [独占调用](../../../../internal/runtime/exclusive.go)处理结果不确定后的 Post 跳过，[调度](../../../../internal/runtime/tool_scheduler.go)的 scheduleToolCalls 和 run 各自重判同一组能否继续记账，三个位置依赖直接的 confirmedToolUncertainty 类型断言。[turnRun.executeCalls](../../../../internal/runtime/turn.go)再解释 groupPhase、writer、预算及取消。groupPhase 同时表达内部进度和返回给上层的结论。
- [组状态](../../../../internal/runtime/input_selection.go)已有顺序、执行准入、票据、结果序号和摘要。[输出提交](../../../../internal/runtime/tool_output.go)在 Finalize 和观察成功后才配对。[补偿](../../../../internal/runtime/tool_recovery.go)另有已配对、未配对两个入口。这些事实和唯一执行者应保留。

## Goals / Non-Goals

目标是让“可否新执行”“可否再记一项”“可否封存回合”各有明确决定点。只在现有 Runtime 包内重整。保持首个失败、实际提交与显示语义。排除重写整个 AgentLoop、变更日志、统一其他协议状态机、把全部错误塞进一个策略对象。G22 的本地 ID 拒绝仍发生于入组前。G25 的资源归还是独立清理信号。

## Decisions

### D1　只保留一个单向执行封锁入口

把 Runtime 私有原子位的写入集中到语义明确的禁止新执行方法。只做一次单向内存变更，不在此发事件、清理文件状态、回调、等待或写 journal。没有解锁路径。按以下分类迁移真实调用方，不能把 114 个写点机械替换后宣布治理完成。

| 使用域 | 需要的判断 | 保留的责任 |
|---|---|---|
| [启动](../../../../internal/runtime/runtime_ownership.go)、[循环结束](../../../../internal/runtime/agent_loop_worker.go)、[移交](../../../../internal/runtime/resume_permit.go)及 effort、work mode、标题等直接控制 | 只要封锁或 journal 已失信就拒绝新执行 | 原 owner 结束控制、退还队列并等待工作。主回合与独立压缩保持各自入口 |
| [输入](../../../../internal/runtime/input_commit.go)、[样本](../../../../internal/runtime/sample_commit.go)、Stop、SessionStart、检查提交、安装与观察 | 接收前可撤销、提交已确认、写入不确定和安装失败必须分开 | 保留原有选择点、预检拒绝、候选 Discard 或 Finalize、样本展示状态及返回顺序 |
| [后台](../../../../internal/runtime/hook_background.go)、审批、已 started 的调用 | 不能用普通新执行检查丢弃已接纳的清理 | 失去执行资格不启动新工具、检查、审批或模型。已有工作按原协议取消并等待，不能由后台取得回合写权 |
| 原提交者继续记账 | 只在明确的局部证据下向前走，逐个保留写入失败停止点 | 只读当前 writer 状态，不缓存“健康”作为以后可以写的承诺。每次提交结果仍具最终性 |

通用入口可以共用“执行已禁止或 writer 不健康”的只读判断，原来只问其中一项的调用必须逐处判定。禁止把该组合谓词套到所有收尾。只读控制查询继续沿用 [移交期许可](../../../../internal/runtime/resume_permit.go) 的白名单，已接纳任务的取消、退出和等待不能被通用判断提前截断。保留并发读写的原子性，不引入可变全局、锁内 I/O 或一份 Runtime 级的“允许补写”标志。

应逐类核实封锁的起因。独占结果、同步 Pre、同步 Post 是 G03 的三个本地来源。[PermissionRequest](../../../../internal/runtime/permission_hooks.go) 和 [非观察类后台检查](../../../../internal/runtime/hook_background.go) 即使也报告 HookUncertain，都不能据此跳过 Post、合成同组取消或取得专用封存资格。纯观察命令另有 [cleanupUncertain](../../../../internal/runtime/hook_observers.go)，不扩大为整个 Runtime 的 journal 故障。区分工具自身产生的 `process_cleanup_uncertain` 与 [G25](../2026-12-20-complete-resource-close-reporting/design.md) 数据保存或资源归还失败。

### D2　分开本位置的收尾资格和整个位置的完成证明

- 保持 [installResult](../../../../internal/runtime/input_selection.go) 的先后关系。先核对回执、来源和授权，完成适用的预算结算、证据验证及观察，最后 rememberToolResult。只有 resultSequence 非零、running 已退、ticket 已归还、必需 Post 有终态时才能把该位置算作完成。计数、返回 result 及单独的 Sync 成功均不充分。
- 三种不确定事实分别来自经校验的目标结果、[Pre 决定](../../../../internal/runtime/hook_gate.go)和[同步 Post 终态](../../../../internal/runtime/post_hooks.go)。在原业务点立即封锁新执行。把“已确认且可以继续必要记账”的依据放在当前调用已安装的事实中，按原始位置和该来源适用的输入证据核对。不能等到整个组返回才禁止执行。
- 目标不确定、存在冻结 Post 计划且尚未启动时，仅当已安装该结果、实际路由为 none、无 started/finished、writer 健康，才按现有 [skipUnselectedPost](../../../../internal/runtime/post_hooks.go) 安装唯一跳过。不执行普通 Post 或异步检查。Pre 不确定保留未执行和取消，Post 不确定保留目标原结果及实际检查终态。未关闭的检查不等同于跳过。
- 唯一结算入口位于 scheduleToolCalls 取得 executeExclusiveCall 的直接返回后。此时 defer 已清除 running。executeApproved 仍负责正常 Post，遇到执行封锁直接上交，不再自行解读错误。深层保留私有直接标识，作为本次返回没有叠加其他错误的必要条件。只有此入口解读一次，不透过 errors.As、Join、错误码或取消分类推导权限。其他调用、同一错误类型的包装值或不相符的安装事实一律不能获得例外。
- **先完成当前调用的必要动作。** 复用当前有序位置已核验的原始身份、输入选择和已安装结果。同步 Pre 不确定时，[writeHookGateResult](../../../../internal/runtime/hook_gate.go) 使用拒绝的输入选择，按 [ResultInvocation](../../../../internal/tool/input_selection.go) 关联原调用的取消结果，此时没有 EffectiveInvocation 和执行准入。不能为满足统一判据补造它们，也不能要求所有不确定来源都有可执行输入。若原因为目标不确定且仅缺 `none` 路由的跳过，使用真实 admission 和已冻结结果执行上一步的唯一例外。根据 [commitResultBudget](../../../../internal/runtime/result_budget.go)，有同步 Post 时基础额度已扣但 ticket 必须仍在，不能在这里先要求 call.complete()。根据 [completePostHooks](../../../../internal/runtime/post_hooks.go) 和 [appendPostFacts](../../../../internal/runtime/post_hook_commit.go)，确认持久化与观察，再结清反馈和票据，最后安装 terminal。此过程任何错误直接停止，禁止在其他出口再次跳过。
- **再判断能否继续组内记账。** 此时才检查完整性。没有冻结计划时不创建计划。同步 Pre 读取已安装的 Decision，Post 读取已安装的 Terminal，禁止从目标状态反推检查结论。将本次返回和位置证据归并为局部处置，后续调度只传处置及首要原因。位置已完成但不具有特例时只能走普通路径或停止。不要在调用上另存永久授权位。
- 额外提交、安装、投影或回执失败立即废止局部许可。可以为诊断保留复合原因，向外仍按已有安全错误投影。不可把有未闭合义务的失败变成正常组完成。无须让所有工具策略、Hook 和观察者都认识组状态。

### D3　区分组内进度与交给回合的结论

内部 phase 只守护 ready → executing → submitting → paired 或失败退出，禁止二次执行/提交。移除仅作返回值的混合阶段。组调度在所有已接纳调用退出后返回单一私有结论值，包含下表中一个动作与适用的原因。零值不能等同于成功。不把阶段、安装标志、预算和多个布尔值分别交给回合。

| 前提，按优先级 | 结论 | 允许动作 |
|---|---|---|
| writer 失信，必要结果、同步检查、证据、配对或观察未确认，或存在附加失败导致许可失效 | 保留前缀 | 封锁，发送一次失败，清理后等待重开。不通过普通 failTurn 猜测可否补写 |
| 独占调用确认不确定，所有未启动兄弟的取消结果已按序安装，全组原生输出确认、Finalize 与观察均成功 | 封存不确定 | 在最终写入边界核对 writer，唯一提交者执行一次专用失败终态。取消与预算不覆盖它 |
| 普通组已配对且允许正常结束，但正文预算耗尽、已有失败或取消 | 普通失败 | 按现有先预算、再执行错误、再上下文取消的顺序交给普通失败路径，保留有序结果。不得开始新请求 |
| 普通配对成功且仍允许继续 | 可继续 | 才可回到既有采样上限、追加输入与自动压缩检查。不得再次调用工具组或二次激活读观察 |

保留 [commitToolOutputs](../../../../internal/runtime/tool_output.go) 内读观察的激活点。原生配对安装和通知成功后，仅在线、未封锁且 writer 健康时激活，其余路径清空。此时普通组仍可能因取消或额度耗尽而结束。能否继续回合不改变已经发生的安装，也不能把观察激活当作继续许可。

对独占调用，保留主动中止审批与普通取消的差异。仅已完整结算且允许收尾的调用可以按原顺序取消未启动的兄弟，保留 `user_aborted` 和 `cancelled` 的区分。已返回错误时不凭中止标志覆盖原始失败。

[只读段](../../../../internal/runtime/readonly_batch.go)保持 started 顺序准入、并发执行、等待全部退出、按 Ready 顺序安装。这里的“已接纳”必须区分两个位置。若 [admitToolExecution](../../../../internal/runtime/input_selection.go) 没取得有效回执或无法构造 admission，不能凭猜测派发该位置。若已安装 admission 后 ToolStarted 投影失败，则该位置已负有派发义务。对该次及已接纳前缀以已取消的上下文派发一次并等待。依照原顺序，此次失败早于搜索预留。该位置没有捕获器仍负有取消派发义务，不再新建预留，已有捕获器不能提前释放。明确未写且不损害健康的后继准入失败，最多允许证据完整的连续前缀，不跨缺口。已封锁或写入不明确时禁止继续追加。保留 Task 成功候选仅在 writer 明确接收前取消且健康时改成一次取消事实的例外。取消兄弟时每次检查实际安装，发生首个新失败立即停。不得重开 ticket 或修改已有审批/拒绝同批原子性。

不需要给所有工具再造一套状态机。继续用 groupPhase 限制内部单向推进，只有 run 对在线回合给出结论。普通配对后若出现独立执行封锁，不能凭“配对成功”覆盖它。没有本组不确定证据时不启用专用封存，保留实际失败并走无再次追加的通知路径。恢复的 commitToolOutputs 只共用提交原语，不返回在线动作。

### D4　回合只消费动作，恢复只消费事实

[turn.go](../../../../internal/runtime/turn.go) 的 executeCalls 只分派 D3 的动作。在 run 返回可继续后、实际领取输入或发起请求之前，沿用真实操作边界的取消与封锁判定。G22 的判重拒绝、Sync 未确认、Finalize 失败及后置投影失败均在创建可执行组之前，由原样本路径结算展示与错误。保留前缀走无追加失败通知。普通失败复用 [failTurn](../../../../internal/runtime/runtime.go)，不确定失败复用专用提交语义。二者均不得在终态提交失败后递归调用另一条路径。仅在已确认组内不确定且配对成功时以 `outcome_uncertain` 作为持久化的回合失败原因，`cancelled=false`，宿主原 `session_write_failed` 不变。对已提交后观察失败的样本继续报告真实 durable 位置，对未确认写不虚构位置。

[ReconcileToolTurn](../../../../internal/runtime/tool_recovery.go) 仍根据 Session 的验证计划判断已配对不确定、已配对普通中断及待补齐组。只复用有序输出和失败草稿的实际提交动作，不复用在线调度、预算或执行开关。禁止用上一实例错误或处理顺序推断磁盘内容。向 [G24](../2026-12-20-encapsulate-session-recovery-obligations/design.md) 交接 Ready 未配对、结果已提交待 Post、已配对但未封存、已有终态四类前缀，普通中断保留 `session_interrupted`。

交接时以 [ReplayedToolCall.OutcomeUncertain](../../../../internal/session/tool_recovery.go) 和 [acceptToolOutputs](../../../../internal/session/replay_tool.go) 的证据核对在线归因。已配对普通组与已配对不确定组都只补缺失终态，分别保留 `session_interrupted` 与 `outcome_uncertain`。未配对时，已有结果待 Post 先补必要检查，缺结果时区分未准入的取消和已 started 的不确定补偿。已有终态时主回合为空，仍可能有独立义务。此处只提供可复验的 journal 切点，不向 G24 传输进程内结论或旧错误。

### D5　验证边界

复用 [Write 不确定](../../../../internal/runtime/write_test.go)、[Exec 故障注入](../../../../internal/runtime/exec_fault_test.go)、[门禁](../../../../internal/runtime/hook_fault_test.go)、[只读准入与恢复](../../../../internal/runtime/runtime_test.go)、[后台检查](../../../../internal/runtime/hook_background_test.go)及[实际双协议](../../../../internal/app/tool_loop_e2e_test.go)。最小差异用例为已确认不确定后兄弟写入失败、输出 Sync 后安装失败、终态 Sync 未确认。以已安装位置、持久化批次数与最后序号、唯一展示失败、后续请求/执行次数和重开后缺口判定。现有测试已覆盖则复用。统计直接封锁写点和三处分散判断的实际去向，不以方法数、行数或新增接口数量作为完成条件。

## Risks / Trade-offs

- [过度集中] 一个总决策器需要知道所有工具和 Hook → 只集中权限判断，调用保留证据，组负责推进，回合负责唯一终态。
- [竞态] 后台可以在结论返回后封锁执行 → 不用返回值恢复执行资格，保留实际派发和写入边界的检查，按原控制 owner 等待。
- [共同文件] [G25](../2026-12-20-complete-resource-close-reporting/design.md) 仅改捕获归还，建议本项先落定 readonly_batch 的提前返回和等待路径。两个变更不能各自添加一套退出逻辑。

## Migration Plan

先复验 G22 和 G03，再按准入、调用、组输出、回合、恢复分步迁移，逐步移除旧决定点。无格式升级。回退时成组恢复调用处置、组返回和消费方，保留 G22 的前置检查。任一合法前缀不能恢复时阻断交付。
