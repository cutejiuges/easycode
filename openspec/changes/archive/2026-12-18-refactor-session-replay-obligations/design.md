## Context

基线 `1025697`，对应治理第一阶段 G05。外部约束见 [恢复交接增量](specs/session/resume/spec.md) 和现行 [日志语法](../../../specs/session/jsonl-store/spec.md)。G01–G03 已固定调用 ID、异步续轮和不确定输出的正确行为。本次用这些前缀约束结构调整。

| 当前实现 | 对重构的约束 |
|---|---|
| `internal/session/replay.go` 的 `replay`（432–788 行） | 先用 `replayBatches` 校验所有完整批次，再做按顺序的语义迁移、残批检查和 EOF 归类。两个入口共享校验，`projectHistory` 控制历史物化 |
| `activeReplayTurn` 与 `acceptSampleBatch` | 24 个字段中混合回合级事实、当前采样位置和临时调用。已配对后再接 Stop 时旧 `outputs` 仍可能保留，当前依靠 Stop 分支优先取得正确结论 |
| `ReplayPlan` 和 `app/session_service.go` | 三个可空主计划从 Session 传出。`restore` 在只读重建阶段复制两个运行时计划，`resume` 在 writer 接管后处理普通尾部，`app.go` 再用两个独立条件执行工具或 Stop 补偿 |
| `app/session_preview.go` 与 `app/picker_rewind.go` | 都枚举主计划，另有不同的只读判断。预览标记未完成、回退拒绝开放源、在线恢复记录开始修改的时机有各自用途 |

## Goals / Non-Goals

**目标**　每个完整批次只有一个对外可观察的结论。批次内部可以依次验证多个事实，但每条记录只被接纳一次。Session 独占主恢复结论的选择权。新增一种中断位置时，在 Session 内能确定被谁接纳、能否继续采样、EOF 时由谁补偿。读取方无需重新解释内部状态。

**范围外**　不改动 JSONL、Catalog 快照、原生条目或状态码，不改 Hook 执行与信任策略，不改变 writer 数量、提交顺序、工具预算或 G03 的失败语义。不将在线 Runtime 与处理不可信磁盘数据的回放器合成一套状态机。不修改 G08 的取消契约，不开始 G06/G07 的 Runtime 拆分。

## Decisions

### 1. 复用一次回放，将四项职责分开

| 责任 | 输入与唯一可写状态 | 产物和边界 |
|---|---|---|
| 批次和线程段校验 | `Loader` 的 `LoadResult`、`replayBatches`、初始元数据和当前段身份 | 保留现有物理批次、首批、父子身份校验和先后次序。只让合法的 `thread_forked` 进入换段规则 |
| 顺序分派与迁移 | 一次调用内的分派逻辑串联线程段、活动回合和已有专项账本。每份事实只保留一个持有者。活动回合的迁移方法独占其当前位置 | 入口只组织初始化、按批次接受和结束。每个分支明确已消费、将同一批的合法余段交给下一步或拒绝。拒绝立即丢弃本次结果 |
| 已验证事实的收集 | 沿用 `replayAccumulator` 的 `recordNative`、`recordStop`、`recordClosedTurn` 等具体方法，隔离历史专属集合 | 完整入口收集原生顺序、用量、工具、任务和切点。元数据仍推进校验所需的 native revision、输入存在性、身份和额度。收集方不选择恢复路径 |
| EOF 决策 | 只读消费最终位置和已经校验的独立事实 | 两种入口都验证相同的主结论，只有完整入口交出可供执行的计划。无 I/O、无追加、无 Provider 调用 |

保留 `replayAccumulator` 作为一次回放中收集事实的对象。`Identity`、`hasCommittedInput`、`nativeRevision`、`runs`、提示检查占用的输入 ID 以及压缩来源校验只有一份。当前线程段身份从已接纳事实读取，初始 session 身份用于校验换段。循环可用一个私有结构组织跨批次的活动回合、压缩和 SessionStart 等局部状态，禁止再复制一份累计器、历史或账本。专用校验器只取得所需状态，入口保留 Context 和阶段编排，不设事件注册表、每个状态一个接口或另一套元数据解析器。

`replay.go` 的 `turn_started` 会保存指向 `plan.runs`、artifact 校验状态和可选任务状态的引用。完成绑定后按原地址推进，避免按值返回或复制含这些引用的回放状态，否则可能继续写旧账本。`toolSamples` 与可展示的任务、历史切点仅归完整模式。`recordNative` 在两种模式都推进修订号和已提交输入事实。`acceptToolOutputs` 在元数据模式仍校验执行准入、有效输入、Post 反馈选择和模型输出，只有历史列表的留存受 `projectHistory` 控制。分派、EOF 归类不得查阅展示列表推断当前状态。

### 2. 一个位置表达当前回合的后继关系

活动回合不存在即空闲，不能再并列保存一个“空闲”状态。有活动回合时使用一个包内位置值，区分五种位置，仅携带本位置需要的调用槽、已配对结论或 Stop。开始回合时显式建立初始位置。位置形状由迁移入口一次构成，只有本位置的校验器能推进其载荷。禁止另外写阶段号后逐个清旧字段。内部位置描述后继准入，不能直接当作跨包的恢复结论。

| 当前位置 | 到达条件及允许的后继 | 日志在此结束时的主结论 |
|---|---|---|
| 等待初始输入 | 合法 `turn_started`。依照现有规则允许首次提示检查、自动压缩与 SessionStart，真实 initial 输入批次才能进入待采样。允许既有失败收口 | 普通中断，保留原 TurnID 和起始 seq |
| 普通待采样 | initial 已提交，或无调用样本、`sample_usage` 与 `AsyncContinuation` 同批完成。新样本可进入工具组、Stop、合法续轮或直接完成 | 普通中断。不得重新打开历史组 |
| 工具未配对 | 调用样本整批通过，携带非空、有序的当前 calls。同一只读段按序记录 started，再按调用顺序提交结果。保持独占调用、审批和 Pre/Post 屏障。即使结果齐备仍须等待应有的 Post 和原生输出 | 工具恢复，含真实 calls 和 `ToolOutputsPending`，不得提前 `turn_failed` |
| 工具已配对 | 所有调用闭合且原生输出通过。只带本组确定或不确定结论。合法 `AsyncAfterTools`、steering 及其同批组合只改变当前输入位置，下一完整样本才替换本组 | 工具恢复，无 calls。已配对输出不得再编码，只保留 `session_interrupted` 或 `outcome_uncertain` 的既有归因 |
| Stop | 样本与用量及 Stop 计划同批通过，替换旧工具位置。沿用 `ReplayedStop` 区分运行、待反馈和已交付。已交付允许下一样本或失败收口，未采样时仍属 Stop | 只交付 Stop 恢复。已交付不重送，不能回落到旧配对组 |
| 空闲 | 样本完成批次、Stop 终结批次或合法 `turn_failed` 已关闭活动回合 | 无主回合动作，独立义务仍可能存在 |

**状态取舍**

- 将 `pendingCalls`、`outputs` 和 `stop` 收入当前位置。只有对应分支能读写相应载荷，进入新位置即丢弃原位置的主恢复资格。保留 `ToolOutputState` 在 `ToolRecoveryPlan` 上的校验、复制和不确定性判定。`ToolOutputsPending` 是零值，不能用它区分无工具和未配对。`firstPendingTool() == nil` 仅说明找不到未闭合调用，不能据此推断已提交原生输出。
- 从位置派生 `initialInputs` 和 `nextSampleReady`。初始输入已提交等价于离开等待初始输入。普通待采样、已配对或已交付的 Stop 只提供采样的必要位置条件。无调用成功样本也必须通过当前采样目标校验。工具配对后的 steering、自动压缩和异步输入沿用在线的样本及调用余量限制。调用数已满不影响额度内的纯文本采样或 Stop 自身的反馈规则。还要通过 `promptSubmit.allowsFollowing`、激活、压缩和批次检查。尤其是中断的 PromptSubmit 可因欠交付而只接纳一次独立 Stop 反馈，此后只准失败收口，不能凭反馈已交付再接纳下一样本。交付后先验证合法的新样本形状，再把旧 Stop 记入历史并由同一批继续处理新样本。期间不得出现可观察的临时空闲或双重消费。
- `inputAtSample` 仍表示本采样点的输入位置已被占用，单独的工具后异步反馈也会占位。`acceptBoundInputBatch` 只在 initial 时建立普通待采样位置。steering 保留配对结论。Stop 反馈与用户输入同批时由外层一次完成交付，内层不能提前覆盖 Stop 或再次推进采样序号。`autoCompactedSample`、`sessionStartChecked`、`asyncContinued` 及 Stop 计数各有独立时间范围。只在相应业务迁移处更新。`asyncContinued` 是回合级一次性额度，仅无调用采样同批提交的 `AsyncContinuation` 占用，`AsyncAfterTools` 不占用。
- `hadToolSample` 只在自动压缩前置条件使用。对已输入且无 Stop 的分支，用“当前已配对”即可证明已有工具样本，删除冗余历史位前以初始输入前、配对后、续轮后和 Stop 待反馈四个边界核对等价性。`providerCallIDs`、本轮结果预算及调用去重不随位置替换而清空。跨回合的本地 invocation 与输入去重仍归整次回放。

### 3. 保持批次分派顺序和投影隔离

1. 先校验当前段身份与事件范围。独立 `hook_run_started` / `hook_run_finished` 使用 `hookRunLedger` 的准入规则，不能打断受保护的 PromptSubmit、SessionStart、PostCompact 前缀。`allowsIndependentRun` 和 `allowsRunAtTool` 仍分别限制 Stop 反馈前的自动压缩准入、同步审批及检查期间的穿插。允许同一激活实例的旧回合异步结果迟到，按原身份记账，同时更新当前实际尾序号，不能改写工具或 Stop 的决定。
2. 先处理开放提示检查及其后继限制，再处理压缩与紧邻的后置检查。保留 `compaction.go` 对 scope、目标 sample、已占用输入和重复压缩的检查。SessionStart 的紧邻准入和回合外的手动压缩仍由原账本掌握。
3. 保留 `async_context.go` 对独立工具后投递和复合前缀的识别。遇到 `provider_native_commit` 时先区分含 `sample_usage` 的采样批次，避免把续轮误当普通前缀。对带前导异步上下文的输入批次，原批次记录位置不可改写，余段继续验证激活关闭与输入关联。`input_commit.go`、`session_start_replay.go`、`prompt_submit_replay.go` 和 `stop_hooks.go` 共用位置判定，仍各自验证真实关联。
4. 工具组内部沿用 `hooks.go`、`permission_hooks.go`、`post_hooks.go` 等已有准入与结果顺序检查。原 `toolSamples` 保存的是随后会补充结果的同一批调用槽。将这一关系限定在单次回放内，接纳后不得复制未完成快照、替换或复用被历史引用的底层数组。按原 native sequence 收集各组，在校验成功后通过 `projectToolHistory` 投影。保留未配对组的真实部分进度。恢复计划与历史视图之间不共享可变调用数据。
5. `thread_forked` 必须通过 `runs.fork()` 和作用域闭合、父身份及已有输入检查。新段保留已见激活与回合身份、调用和输入去重、原生修订及历史，清掉上一段运行目标与可消费凭据，再切换段身份、标题和 artifact 归属。不得清掉祖先段已记录的 artifact 错误，不得丢失历史切点的开放 Hook 证据。历史任务状态仍按实际成功结果推进，保留压缩开始时的任务快照。元数据入口跳过历史物化，不能跳过调用校验、异步凭据消费和最终计划合法性。
6. EOF 先核对最终身份、`loaded.repair` 中已读完整行的合法前缀和活动尾 seq。复用 `validateTornPromptInputAssociations`、`validateTornAsync` 等只验证路径，未提交批次不得消费凭据或推进位置。`collectTornInputAssociations` 仅保留相关输入、激活交付和异步前缀。只要完整读到激活交付的关闭记录，就须按与完整批次相同的计划、执行前缀和 Provider 归属校验，即使尚未读到输入行，或这条关闭记录前有异步上下文。对已经可见的输入关联沿用完整批次的身份及安全点规则。Stop 纠正输入必须连同前导反馈核对回合，不能只保留输入行。`AsyncContinuation` 位于三行批次末行，缺末行时不能把已读的 sample 和 usage 当作独立异步交付，也不能要求 Loader 恢复不存在的凭据。校验或投影失败返回空结果。未通过原生、压缩证据及配置校验前，线上仍不得 repair。

### 4. 用单个只读结果跨包交接

`ReplayPlan` 用私有字段保存主结论，通过只读方法 `TurnRecovery()` 交付。选用只有包内标记方法的窄接口 `session.TurnRecovery` 表达封闭选择。只有 Session 的 EOF 分类器可安装结果，不提供公开 setter 或接收任意实现的构造器。约定如下。

- 只有在完整回放成功后，`TurnRecovery` 接口值 `nil` 才表示空闲。活动回合仅存放已有的 `InterruptedTail`、`ToolRecoveryPlan`、`StopRecoveryPlan` 三种**非指针值**之一。禁止把带类型的空指针装入接口。普通中断保留回合身份和起始序号。其余分支分别复用 `NewToolRecoveryPlan`、`NewStopRecoveryPlan` 的验证，不允许直接拼装原因。
- 非法位置、缺失必需载荷或校验失败均返回错误和空计划，不能用 `nil` 代表错误。消费者先判断错误，再对已验证的值做类型分派。不另设一份种类枚举、三个可空访问器、通用执行接口或第二个恢复队列。内部五种位置保留不同后继语法，跨包只有三种实际收尾动作。
- 构造器已复制调用槽和 Stop 状态，`Calls()` 与 `State()` 返回独立副本。`session_service.go` 的 `restore` 与 `app.go` 的分派无需再各深拷贝一次。只读转交值，保留 `cloneReplayedToolCalls`、`ReplayedStop.Clone` 和历史所需的隔离。迁移后若两种计划的 `Clone` 已无消费者，随本次移除。测试修改取出的嵌套检查或结果不能影响再读和展示。

### 5. 区分回合结论、独立收尾和执行权限

`InterruptedCompaction`、`InterruptedPostCompact`、`InterruptedSessionStart`、`InterruptedPromptSubmit` 与独立运行继续分别保存。它们有各自的准入规则和写入顺序。空闲时的手动压缩可留下未结束的 `SessionStart(compact)`，同一激活实例上一次回合也可遗留异步运行。`TurnRecovery() == nil` 不能替代完整的关闭检查。

| 消费点 | 责任与失败边界 |
|---|---|
| `sessionService.restore` | 在持有的源快照或目标租约下验证身份、配置、用量、原生历史、检查点及任务，返回已还原的会话数据和回放计划，不装配补偿任务。`session_branch.go` 的候选和 `picker_rewind.go` 的源验证不能取得执行权 |
| `sessionService.resume` | 先核对计划分支再进入可能改写日志的步骤。保留 `ConfirmJournalDurability` 的既有条件、必要 repair、取消检查和 writer 接管。普通中断由这里使用原回合身份写一次 `turn_failed`。只有工具或 Stop 值进入 `assembledSession` 唯一的待处理字段，普通分支和空分支不得转交 |
| `openChatResourcesWithSnapshot` | Runtime 装配后一次类型分派，空值跳过，工具或 Stop 只调用对应的 `ReconcileToolTurn` 或 `ReconcileStopTurn`。意外类型拒绝激活。成功补偿后更新会话历史，再写缺失的异步结束记录，最后调用 `finishJournalRecovery` |
| 预览与回退 | 只将原来三个空值判断换为一次主结论存在性判断。预览另查 `NeedsRepair`、开放独立运行、压缩及 PostCompact。回退还核对源身份、开放激活与历史切点。手动压缩后单独开放的 SessionStart 不会因这次调整改变预览的 `Incomplete` 定义。不能用一个宽泛的 `HasPendingWork` 代替这些规则 |

补偿顺序按下列边界核对，跳过不存在的义务，不构造不可能同时存在的前缀。

1. 沿用 `session_service.go` 的前置顺序，先处理压缩及后置检查，再处理 SessionStart、PromptSubmit。`CloseDrafts` 可能返回多个单记录批次。逐条成功后再继续，重开由已提交前缀决定缺哪些。未确认补写不计入用量。
2. `InterruptedHookRuns(true)` 提前生成的只是异步草稿，仍然在最后提交。`InterruptedHookRuns(false)` 的独立同步审批需要先提交。工具组中的 Pre/Post 与 Stop 自身的检查继续由对应 Runtime 收尾，不能被当成独立运行再次结束。
3. 维持 `recoveryAttempt` 的现有观察时机。`mutating` 标记操作进入可能写入的阶段，不代表已提交。普通中断、独立任务和修复沿原标记，只有工具或 Stop 时仍在 Runtime 分派前标记。`recoveryJournal` 依据真实追加结果记录已确认和不确定，不能因存在主计划就提前标记写入。失败保持原 owner 清理及启动、聊天内切换的不同失败语义。
4. 任一必要步骤失败就停止后续处理，不能交付半恢复会话。主终态已确认而异步运行结算失败时，下一次只补未结束的运行。`runtime.Config.InterruptedTail` 是独立配置约束，保持不变。

### 6. 与 G08 的交界

| 共享位置 | G08 负责 | G05 负责 |
|---|---|---|
| `replay.go` 与 `tool_history.go` | 显式 Context、批次与样本之间和最终出口的取消检查、失败零值 | 调整批次分派和 EOF 分类，保持物理切批先于语义校验。Context 沿调用栈传入，不能保存在游标内，也不在复合批次中间返回半份结果 |
| `session_service.go` 和 `session_preview.go` | 装配方法值、预览回放调用、取消及资源清理 | 只在回放成功后读取主结论，沿用已有完整性与写入权限判断 |
| 测试和规格 | 证明取消进入实际回放、原生验证独立可取消，更新日志、目录及预览要求 | 用相同检查边界复验，迁移恢复断言，更新 `session/resume`。取消后的零值不能触发“空闲可用”分支 |

建议先验收 G08。G05 若先行则保留现有签名与检查，G08 合入时按职责定位检查点。两个 change 均不保留双入口或双字段。归档时分别核对主规格和链接。

## Risks / Trade-offs

- [误把合法共存状态压成单一枚举] → 用 Stop 等待反馈叠加压缩、激活及提示检查，另用已结束回合加未关闭异步运行作对照。
- [共享调用槽过早冻结或过晚复用] → 核对两个工具样本、先前结果、Pre/Post 证据、未配对尾部及再次恢复时的原生输出顺序。元数据入口不构造工具历史。
- [仅凭正例通过就放宽日志验证] → 在已有合法前缀上单独破坏身份、顺序、投递凭据或残批关联，完整及元数据均应拒绝。原生专有错误仍由原生读取方拒绝。
- [重排使异常路径新增写入] → 复用终态 Sync 故障和两次中断。比较实际 journal 前缀及工具、Hook、请求次数，不能只看宿主事件。

## Migration Plan

先在当前实现固定有限前缀对照，再把顺序分派、位置迁移和历史收集依次分开。先在 Session 内集中 EOF 分类并保持既有对外交接，再在同一个可构建修改中替换主结论与所有消费者，包含 Runtime 测试和平台限定文件。不得同时安装新旧两份结论。G08 已落地时复跑其取消用例。无数据迁移，回退按整体还原该进程内契约和消费者，保留 G01–G04 及已合入的 G08，不改写任何日志。
