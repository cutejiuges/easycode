## 1. 固定可观察的回放边界

- [x] 1.1 对照已合入的 G01–G03 和当前 G08 状态，逐一核实 `ReplayPlan` 三个主字段、`assembledSession` 和只读调用点。检索带平台约束的文件、`internal/runtime/hook_input_rewrite_recovery_test.go` 与两个计划的 `Clone` 消费者。用 `rg` 查明每个读写点的职责，在验收记录中列出实际迁移范围和需保留的 `runtime.Config.InterruptedTail`。运行 `make test-ratio` 记录余量。
- [x] 1.2 复用 `TestReplayPlannerReportsToolRecoveryStates`、`TestReplayContinuationAfterPairedTools` 与 `TestPromptSubmitReplayBindsSessionStartAndStopInput` 固定对照。按现有覆盖补最少缺口，比较同一日志在结果齐备、配对、工具后输入、残缺与完整续轮、下一工具组、Stop 交付前后的主结论、原生顺序、用量和元数据接受性。确认基线先通过。
- [x] 1.3 复用现有残批、分支与工具损坏用例，分别破坏后续关联、已提交输出顺序或段归属。验证两种回放均拒绝损坏，合法未提交前缀不消费凭据。无新增固定 fixture 或重复全矩阵，除非有现有输入不能检出的独立风险。覆盖仅剩激活交付首行且摘要错配的残批、携带异步前缀的相同校验边界和首行回合错配的 Stop 纠正残批。

## 2. 把校验、回合迁移与投影分开

- [x] 2.1 从 `replay` 提取初始元数据与线程段校验、单次回放分派和结束步骤，保持全量切批先于语义校验。固定 `runs`、artifact 与任务引用的持有位置。用 `TestBranchLineageKeepsCanonicalRecordsAndRepairsOnlyCurrentTail` 和 `TestBranchReplayRetainsAncestorArtifactError` 验证换段后去重与运行凭据的保留范围、祖先错误和当前尾部。保留已有取消检查。
- [x] 2.2 将 `hookRunLedger`、PromptSubmit、压缩与 PostCompact、异步前缀和 SessionStart 的准入顺序显式分开，保留同批余段及真实尾序号。覆盖手动压缩后只开放 compact 激活检查的前缀，验证只结算检查且没有回合终态。用 `TestAsyncContextRejectsReplayAndRepairsOnlyUncommittedPrefix`、`TestSessionStartCompactFixturePrecedesPendingStop` 验证前缀不可越过、凭据只消费一次。
- [x] 2.3 由活动回合的位置持有当前调用、配对结论或 Stop。整组接纳后才替换位置，保留跨样本调用 ID、结果预算和不确定归因。用 `TestReplayPlannerRejectsParallelCompletionOrderPersistence` 核对只读调用的顺序准入和结果屏障。验证 1.2 的工具与续轮边界，以及 `TestPermissionReplayRequiresMatchingCompletedDelegation`、`TestLateAsyncToolChecksUseOriginalTurnAndResult`。
- [x] 2.4 迁移输入、自动压缩、Stop 及残批验证的状态读取。从位置推导初始输入和可采样条件，删除被证明冗余的历史标志，保留输入占位、采样序号与次数限制。第 16 个样本仍允许工具配对和恢复，拒绝无剩余额度的下一输入或无调用成功样本。用 `TestPreCompactReplayKeepsStopRecoveryAtEachBoundary`、`TestPostCompactReplayPreservesCheckpointAndStopAcrossRecovery` 验证交付后至下一采样前仍为 Stop，复合输入不提前覆盖主结论。与待交反馈并存的提示检查中断后，只准补欠交的 Stop 反馈并失败收尾，不能放行新采样。
- [x] 2.5 隔离历史收集和必需校验，保证同一组调用槽能收到后续实际结果且不被下一组复用。通过 `TestTaskProgressUsesActualResultPrefixAcrossReplacementsAndFailedTurns`、`TestHistoricalBranchKeepsExactCutAndFullSourceWitness` 和双工具组前缀验证历史、任务及切点。检查元数据模式仍核对调用关联、模型输出证据、修订号和 EOF 合法性且不生成展示历史。

## 3. 一次替换跨包交接契约

- [x] 3.1 将 EOF 判定集中到 Session 内部，复用原有工具与 Stop 构造校验，暂按现有出口交接单个结果。用 1.2 和 1.3 的前缀核实普通分支保留起始序号、非法载荷不会退化成普通中断，独立工作可同时存在。此步不追加第二份存储。
- [x] 3.2 在同一个可编译修改中以只读的 `TurnRecovery()` 替换三个公开字段，同时迁移 Session、App、Runtime 测试和平台限定调用点。`restore` 不提前复制可执行计划，`resume` 在既有时机处理普通中断，`assembledSession` 只交接尚需 Runtime 处理的一个决定。删除重复深拷贝和失去消费者的计划复制方法。用引用检索、编译和 `TestPreRewriteRecoveryFromFixedCrashCutsNeverRerunsAndPreservesFrozenBytes` 验证空值与非指针分支、嵌套数据隔离及无旧字段。
- [x] 3.3 核对 `app.go` 的唯一分派、历史刷新和异步结算。确认同步审批先于主补偿，预先生成的异步草稿只在主补偿成功后写入。区分 `mutating`、真实已提交和结果未确认三个状态。复用 `TestSessionServiceInterruptedCompensationFailureDoesNotBecomeUsable` 和 `TestSessionServiceOwnershipFailuresReleaseTheCurrentOwner`，确认失败不推进、不丢失租约归属。
- [x] 3.4 核对预览、目录、`session_branch.go` 与 `picker_rewind.go` 的只读消费。通过 `TestRestoreAsyncContinuationAfterTools`、`TestSessionServiceInChatRevalidatesBeforeRepair` 和 `TestRewindPickerTransfersOrReleasesItsSourcePermit`验证各自的额外限制、错误前无写入、只读流程不补偿。G08 已落地时同时核对取消、快照和租约回归。

## 4. 跨层验收与状态回写

- [x] 4.1 复用 `TestPromptSubmitRecoveryClosesStartedRunOnce` 和 `TestRestoreAsyncContinuationAfterTools`，用同一激活实例先前已准入的异步运行覆盖合法并存。核对前置检查写入未确认时不推进 Stop，以及主终态提交后再中断只补缺失运行。再次恢复无重复终态、反馈、Hook 或工具执行。
- [x] 4.2 用 `TestToolLoopCrashPointsReconcileLocallyForBothProviders`、`TestProviderCallIDScopeAcrossSamplesAndTurns` 及既有请求对照验证两协议原生条目、下一请求 canonical bytes、缓存指纹和用量等价。核对 G03 输出前后故障、Sync 未知及跨回合 ID 重用。记录实际执行与仅复用已有证据的边界。
- [x] 4.3 核对状态写入点、测试成本及文档，回写架构、治理路线图和必要的踩坑记录。运行 `make branch-check`、`make verify`、原生 macOS `make smoke` 和 `openspec validate --all --strict`，记录通过范围、耗时与未验风险。验收后按归档流程核对 `session/resume` 增量、链接和真实记录名，保持 G08 的独立状态。
