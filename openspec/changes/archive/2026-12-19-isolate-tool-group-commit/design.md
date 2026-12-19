## Context

基线为第二阶段合入后的 `62df5c9`。`internal/runtime/turn.go` 中一次 `turnRun` 可以跨多个 sample。`sample_commit.go` 已经在一个批次中提交原生 sample、用量和有序 ready，`input_selection.go` 的 `toolTurnState` 却跨 sample 持有全部 `toolExecutionCall` 及四个当前票据字段。`tool_scheduler.go` 与 `tool_recovery.go` 又各自维护一份结果切片。`executeCalls` 检查数量，`commitToolOutputs` 才逐项检查证据和 Post 终态。由此难以区分已经保存、仍需执行以及能否发布整组输出。

还有一个需用故障注入确认的分支。`registerExecutionAdmission` 先保存 admission，再调用 `ToolStarted`。投影失败使 `admitToolExecution` 返回未接纳和错误。只读批次尚未标记该位置，独占路径也直接返回。这与 `tool/invocation-loop` 对已确认 started 的一次执行义务存在冲突。当前证据来自控制流，尚未复现实例。

## Goals / Non-Goals

- 每个工具 sample 交给唯一的回合提交者推进，直至输出安装完成或报告明确故障。样本归属、执行义务、安装、计费、配对均由现有事实证明，禁止另建一套与 Session 并行的可变回放状态机。
- 沿用 G05 恢复计划、G06 的回合控制和 G10 的当前 Provider 绑定。保留 G01 的跨 sample 去重、G02 的续轮边界和 G03 的不确定结果规则。
- 不新增包、调度线程、持久化状态机、恢复格式或 Provider 接口。不重新实现权限判定、Tool 结果校验、限额计算或 Session 回放。后两项治理分别由 G15、G16 处理。

## Decisions

### 1. 用按原调用顺序固定的组接替跨组状态

| 持有方 | 写入范围与交接 |
|---|---|
| `turnRun` | 跨组保留 `TurnCallIDs`、本地 invocation 去重和 64 次总量、回合 `ResultBudget`、显式 Skill 附件。`input_commit.go` 与 `stop_delivery.go` 继续更新回合附件。样本计量、追加输入、Stop、异步续轮和回合终态不下放 |
| 当前工具组 | 将 `toolTurnState` 的组内职责收窄为私有 `toolGroup`。固定 turn、sample、只分配一次的有序调用切片与只供定位的 ID 索引，持有待激活的读取观察。借用本次操作的会话依赖、事件出口、回合账本和只读附件快照 |
| 每个调用 | 复用 `toolExecutionCall` 持有克隆的原始调用、`ToolCallOrigin`、来源摘要、门禁选择、审批所需材料、执行接纳、同步检查进度、票据、冻结结果、摘要和真实结果序号。只允许当前推进位置持有活动票据 |
| 会话与宿主 | 保留 writer、已生效的读取证据、会话授权、Task 状态、artifact 引用、历史及异步 Hook。迟到的异步检查只读独立冻结的原始身份与结果，不能捕获组或当前回合 |

`commitCallSample` 保留 Plan 模式、跨样本身份检查、ID 分配和策略拒绝的次序。`commitSampleBatch` 负责 sample 的 Sync 与 finalize，成功返回后仍由 `commitCallSample` 调用 `publishCacheSnapshot`。再用现有 origin 与真实回执构建组，历史入口沿用 `records[0]` 与 `records[i+2]`，投影成功才交给 `sampleTools` 分支。该分支传递本组，去掉并行维护的可变 calls/results 列表。在线组只调用一次 `BeginSample`，在派发前按序通知每个 ready 一次。零调用样本不建组。交接失败不得回滚已提交 sample。

组只按固定切片迭代，不按 map、完成时间或返回结果的 ID 重排。保留 `session.SelectToolInput`、`ExecutionAdmission`、`InputResultEvidence`、摘要重验与 `cachedResult`。相同调用重入只读已确认结果，运行中重入或换参、换来源、换结果一律拒绝。不在 Runtime 挂活动组，不再用全回合调用表模拟迟到事件的存储。

来源复核、准入登记和冻结结果读取只操作一个 `toolExecutionCall`。执行策略接收已选调用、候选和所需依赖。组只编排调用顺序、结果确认和输出提交。固定切片后再生成索引或交给 Question 持有调用地址，防止扩容后写到旧副本。工作协程不能访问整组可变状态。回合和恢复入口各自显式构造本组，避免再通过 `resultBudget == nil` 猜测恢复资格。

`executeApproved`、`executeTaskCall` 和 `executeExclusiveCall` 的 Question 分支目前分别处理重入。把同一位置的来源核对与运行中拒绝放在共有的独占入口，保留各策略的候选、审批、交互与结果核验。仅已完成安装和必要同步收尾的调用允许读取缓存。缓存本身不能启动新一轮调度、重新发起提问、重开票据或再提交输出。不要把同组重入与下一 sample 的身份冲突合并处理。

### 2. 将接纳事实与失败原因分开

在 append 前检查当前组、已选输入、唯一准入和适用的批准事实。`commitApprovalDecision` 当前忽略返回的 records。应当只在允许决定的真实回执有效后安装会话授权、记录受托审批及通知 UI，禁止用批准本身代替 started。`JournalWriter.AppendBatch` 在入队前可取消，入队后等待真实结果。成功 Sync 后从该调用的单条回执取得有效 started 序号，先登记 `ExecutionAdmission` 再通知 `ToolStarted` 和 UI。

以已登记的 admission 表示派发义务，返回的错误独立表示能否继续。只读循环需先登记本次已接纳位置，再因投影失败停发。独占路径按同一条件处理，不能因 `err != nil` 跳过已接纳位置。没有有效回执或无法归属时禁止执行。只读段中的 started 按模型顺序全部先于本段结果，保持 `session.validateReadStartOrder` 的约束。

| 边界 | 执行、持久化与清理 |
|---|---|
| 接收前取消，writer 健康 | 未接纳位置不进入执行器，按现有原因提交有界取消结果。已接纳位置保留一次执行 |
| 后续 started 确定失败或写入不确定 | 立即停发后缀，该位置不执行。此前已接纳位置各派发一次并等待。确定未写且 writer、投影仍可信时只按原序处理已接纳前缀。写入不确定或投影失效时不再 Finish 发布、提交或激活任何待处理结果，所有 capture 仍须关闭 |
| 有效 started 已确认，`ToolStarted` 失败 | 将会话置为不可继续，停止新增准入。对已接纳且待派发的位置使用从当前操作派生并已取消的 context 调用匹配执行器一次，等待清理。禁止重新审批、重试或发布未确认结果。保留原故障与日志，由恢复识别 started |
| 已确认后用户取消 | 继续使用当前可取消 context 调用已接纳执行器一次，等待真实结果。禁止用取消覆盖已经确认的效果或另起后台执行 |

`internal/app/transcript_owner.go` 的 `ToolStarted` 会因来源不符、视图关闭或已失效返回错误。`internal/tool/builtin` 的 Patch、Write 和 `process_execution.go` 在修改或启动前检查取消，`questionResponder.Answer` 在生成请求前检查取消。投影失败时显式取消后才派发已接纳位置，跳过新 capture 和进度通知，执行后丢弃材料，等原 owner 关闭资源。不得通过 `context.WithoutCancel` 启动执行器。此处只处理目标工具，不接管 Hook runner 的独立准入。实施时对照生产执行器和故障替身，验证收到取消、没有新外部效果、等待结束且报告原错。

### 3. 只读批次交回材料，独占调用保留策略

- `readonly_batch.go` 按最长连续 Read、Glob、Grep、ReadArtifact、Skill 区间顺序提交 started。最多 8 个 worker，区间长度可更大。worker 只用冻结输入、对应 capture 和只读依赖，向独占的位置返回 `ReadonlyMaterial`。派发方关 jobs、等待全部退出、逐个关闭 capture，包括后续准入失败和提前退出。按原序完成保存、预览、观察暂存、结果提交。以只读工作的实际完成顺序扣费会改变后续调用额度。

`read_observations.go` 的 `current/order` 是跨组可用证据，保留在会话。`pending/generations` 只属于当前在线组，由当前组按序暂存和失效，退出即释放。将 `beginGroup` 与 `clearTurnObservations` 中只为复用这两项而做的重置移到组的创建和退出，保留会话失败清理。`write.go` 只查已生效证据，Write 准备冲突、Write 或 Patch 的修改尝试均沿用现有失效点，立即删除旧证据并推进该路径的代次。完整 Read 只在输出安装且历史投影成功、会话与 writer 健康时按代次激活。无可信路径的失败 Read 仍清空证据。禁止同组读后直接覆盖、重新激活被后续修改淘汰的观察或从重开结果恢复文件授权。

- `exclusive.go` 的 Patch、Write、Exec 保持 Pre 门禁、有效选参、Post 预案、候选和 PermissionRequest、普通审批、started、结果、适用 Post 的顺序。保留候选复核、Exec 逐次批准、共享检查时间额度、成功与失败路由互斥和未选中分支的收尾。拒绝或中止不会启动目标执行器，异步检查不阻塞整组等待其最终完成。 允许后、started 前取消只保存对应未执行取消结果。普通 deny 允许同组后续调用继续，用户 abort 以 `user_aborted` 补未执行后缀，不能把两者统一成早退。
- `user_question.go` 与 `task_progress.go` 继续经过独占屏障，均不套用文件工具的 Hook 和审批。Question 保留非交互拒绝、答案预检和已接收答案的关闭责任。Task 仅计算候选，完整结果与 Provider 输出预检通过后才能请求成功提交。仅 Task 成功结果使用可取消写入。writer 健康且接收前明确取消时，同一位置和票据一次性转为取消结果，不递归重试。接收后等真实提交结论。 保留 `acceptQuestionAnswer` 在锁外预检、重新加锁校验请求身份和父操作取消的顺序，已收到回答时等待确定结果，结束后关闭 pending。Task 已确认的状态不随后续原生输出失败撤销。

### 4. 三种结果写入共享确认后的处理

| 写入者 | 必须保持的原子单元 | 回执用途 |
|---|---|---|
| `tool_output.go` 的 `persistToolResult` | 独立 `tool_call_result`，含未执行结果与恢复补偿 | 写前检查引用及页面来源。写后才允许授权已保存的 artifact |
| `exclusive.go` 的 `commitApprovalDenial` | `tool_approval_decided` 与 `tool_call_result` | 保留 deny 或 abort 的审批事件与后缀处理区别 |
| `hook_gate.go` 与 `pre_hook_commit.go` | 按实际路径保留结束事实、`tool_hook_gate_decided` 与拒绝结果的同批关系 | 门禁决定和结果分别取各自的真实序号，禁止推算相邻 seq |

各路径保留自己的冻结、draft 和 append。回执按已有批次内的位置核对数量、非零和先后次序，事件语义来自冻结 draft，实际序号来自 writer。移除 `task_progress.go` 中仅取批尾的 `resultRecordSequence` 作为通用结果定位规则。不假定跨批次 seq 连续。`session.acceptToolFact` 还支持结果与 `tool_post_hook_completed` 同批的合法回放形状，恢复读取 `ResultSequence` 和终态各自的位置，不把回放形状强加给在线写入。

`pre_hook_commit.go` 可能在 `PreHooksCommitted` 前已经拿到结果序号，`tool_activity.go` 的 `rememberToolResult` 也早于 Task 安装和 `ToolResult`。因此禁止用 `resultSequence != 0` 或 `hasResult` 独自断言已安装。先在本次提交局部持有回执与冻结结果。门禁快照用决定序号投影，审批拒绝仍在结果通知后发 resolved。按现有顺序完成适用的 artifact 授权、预算确认、证据校验、Task 安装、历史和活动通知。全部成功才向本组安装可消费的结果及摘要，未结束的 Post 继续阻止配对。失败立即停止，不能撤销已发生的授权、Task 或费用，也不能在当前操作重试。已提交证据由重新加载的 Session 负责还原，禁止并行维护另一套“已落盘但待重试”队列。

票据只放在已核对的当前调用。`preparePostHooks` 可能在有 Pre 模型反馈且无 Post 计划时预留，此时结果提交即关闭。其余无预留路径在冻结时取得票据。以真实 Post 计划决定是否等待终态，删除跨调用的票据 ID、能力、Post 标志与手动重置。若预留后构造分支、计划、draft 失败，或 writer 明确未接收计划，必须在交回失败处理前释放临时预留。随后若仍需写未执行结果，按实际存在的 Pre 事实重新取得合法额度。计划已经确认或提交不确定时禁止撤销和再申请。计划成功但信任拒绝、无适用分支也须完成唯一终态。

G07 决定何时接纳、记账和关闭。`CommitBase` 之后用结果序号提交实际 Pre 增量。独立 Post finished 按真实序号记一次，最后 finished 与 terminal 同批时按批尾序号记入该批合计增量，不能再单独收取最后一段。恢复补偿不触碰在线账本。G16 接手能力上限和查询逻辑，不能重排上述提交点。

### 5. 一次配对，回合决定后续

配对前逐项确认同一组的来源、已安装的唯一冻结结果、真实结果序号按调用顺序递增、适用门禁与 Post 终态、在线票据结清。复用 `NewModelOutput` 与 `NewPostModelOutput` 按序构建一次临时 `[]tool.ModelOutput`。去掉组级可写结果数组和 `len(results)` 完成判断。组出口显式区分未配对、配对完成、配对完成且具备特殊收尾资格，错误保留原因。不要增加可任意组合的多个状态标志。

| 结果 | 组与回合的动作 |
|---|---|
| 缺失证据或不可继续的提交故障 | 保留现场，清除待激活观察，只向宿主报告一次失败。禁止追加普通 `turn_failed` 掩盖未配对组 |
| 完整可配对 | `PrepareToolOutputs` 成功后只有一个解决方。envelope、draft 或追加失败只 discard 一次，写入不确定时本地释放候选并交给重开核实。写入确认只 finalize 一次。当前 `tool_output.go` 在 `NativeCommitted` 与通知处直接使用 `records[0]`，须先确认有唯一非零输出序号。缺失回执、安装或投影失败都禁止重提、重复解决或激活观察 |
| 已配对且确认存在不确定结果 | 只接受原有直接返回的 `confirmedToolUncertainty`。在检查已闭合、能安全写入时为未开始后缀补取消并配对。原生输出安装成功且 journal 健康，才由回合调用一次 `appendFailedToolTurn`。补写、合并错误、安装或投影失败均撤销这项资格 |
| 已配对的其他结局 | 依次保留正文耗尽、执行错误、用户取消的优先级。仅正常完成返回 `turnRun` 的 `afterTools` 与后续采样控制，不在组内消费追加输入或启动续轮 |

不得把 Runtime 禁止新副作用与 journal 不可写混为同一个条件。目标执行已确认不确定且有 Post 预案时，沿用 `exclusive.go` 的特殊路径，只有路由为 none、未启动检查、没有已完成项时才记录跳过终态，禁止准备常规 Hook 输入或派发后台任务。所有失败路径清理本组资源。不得把错误包装后再以 `errors.As` 恢复 G03 的特殊写入资格。

### 6. 恢复仅共用证据和配对出口

`ReconcileToolTurn` 保留 `plan.Validate`、恢复互斥、清理及无取消的已接纳收口。已 `ToolOutputsPaired` 或 `ToolOutputsPairedUncertain` 仅按计划补失败终态。未配对时按 `plan.Calls()` 装入原始来源、门禁、接纳、已存结果及 `ResultSequence`，依据 `BudgetRecovery` 区分结果来源。恢复既有事实采用只读装载，不重发事件、计费或安装已投影状态。 `session_service.go` 已根据完整回放准备 Task、artifact 和工具历史，`internal/app/app.go` 先绑定历史，再按 G05 的决定调用 Runtime。未完成 Pre 尚无最终选参，必须先补门禁决定，不能提前对全部位置调用 `ResultInvocation`。已存结果的来源与本次是否在恢复中是两个维度，不能把普通已存结果改为 `InputResultRecovery`。

缺失部分继续交给 `reconcileHookGate`、ready 的未执行取消、started 的 `outcome_uncertain` 和 `reconcilePostHooks`。补偿只写缺失事实，再走同一有序输出出口。禁止在线 `BeginSample`、发新票据、读取当前 Hook 配置来推翻原计划、重新审批或调用外部服务。中间再次中断可从新前缀继续。 保留 `app` 对独立 PermissionRequest、异步 Hook 的既有收尾顺序。已经配对后存在的续轮或 Stop 义务由 G05 决定，组不从 journal 末行推断。

## Risks / Trade-offs

- 组缩短生命期可能丢失跨组身份或迟到检查。用 `TestProviderCallIDScopeAcrossSamplesAndTurns` 与 `TestLateAsyncToolChecksUseOriginalTurnAndResult` 对照，验证旧组释放后原证据仍有效。
- 共享确认路径可能打散批次或改变终态优先级。扩展 `exec_fault_test.go` 的 observer 和现有 read batch 屏障，在 started、结果、Post、原生输出及安装点注入明确故障，检查执行计数、记录次序、票据和单次终态。
- 结构收缩会触及 Go 行数硬门。基线 `2P-3T=9`，先合并重复准备和同风险断言，保留独立失败检查，不增加脚本预算、不通过填充实现抵消删除。

## Migration Plan

1. 固定现有在线、重开和双 Provider 恢复行为，先证明投影故障路径。按组交接、接纳、结果确认、配对和恢复逐步替换，逐步删除旧持有者，禁止双提交。
2. 以独立全仓门禁和双 Provider 断点回归作为 G15、G16 的入口。交付真实输入来源、结果序号和活动票据归属，不要求下游提前修改 Tool 或 Session。
3. 撤回时先撤依赖本组交接的后续改动，再整体回退组内所有权变更。禁止回写 Session 或重跑工具。涉及已确认故障的修复须保留回归并单独评估，不能恢复已知错误。
