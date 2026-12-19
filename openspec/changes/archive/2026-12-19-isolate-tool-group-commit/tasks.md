## 1. 锁定前置与故障边界

- [x] 1.1 核对 G05、G06、G10 已归档的契约与当前代码，列出从 `commitCallSample` 到 `ReconcileToolTurn` 的写入方、准入点和清理方。执行 `make test-ratio` 并记录本次起点和已覆盖的故障场景。
- [x] 1.2 复用 `exec_fault_test.go` 的历史 observer 和 `TestStartedAppendFailureWaitsAcceptedCallsAndStopsLaterCalls` 的屏障，分别区分 started 未确认与确认后投影失败。记录原行为、执行次数、后缀准入数、journal 前缀及清理完成信号，禁止依靠 sleep。
- [x] 1.3 检查只读和独占执行器在已取消入口的行为，以代表性调用证明投影失败后派发不会新发交互、文件写入或进程。发现与安全约束不一致时先修订设计并复核。

## 2. 收拢本组证据

- [x] 2.1 将跨 sample 去重、总量、显式附件和账本留在回合。核对 `input_commit.go` 与 `stop_delivery.go` 的追加路径，用 `TestProviderCallIDScopeAcrossSamplesAndTurns` 与 `TestLocalSkillToolAndExplicitInputRestoreBothProviders` 证明连续组不串状态。
- [x] 2.2 将 `toolTurnState` 收窄为单组，在 sample 确认和投影成功后交接有序调用及真实序号。以 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 核对失败时零派发，成功时只启动一次 sample 预算并按序通知 ready。 迁移 `input_selection_helpers_test.go` 中按旧 map 推算 sample 的准备逻辑，保留真实的序号、去重和重入断言，测试辅助函数不再维持第二份生产状态。
- [x] 2.3 将来源摘要、有效选参、准入、结果与票据绑定到本组调用位置。用 `TestPostCachedFactsRejectChangedInputAndForgedResult` 和 `TestLateAsyncToolChecksUseOriginalTurnAndResult` 核对重入、跨组复用及迟到异步检查。 核对 Question、Task 和文件调用均先验证来源，运行中或安装失败不能取得缓存。

## 3. 调度、接纳和资源清理

- [x] 3.1 在 append 前完成可判定的来源与输入检查，明确区分接纳回执和投影故障。使 1.2 的注入场景通过，复核 `TestRunTurnCancellationUsesStartedAcceptanceAsExecutorBoundary` 和 `TestWriteAcceptedStartedCallsExecutorOnceEvenAfterCancellation` 的执行次数。
- [x] 3.2 让只读 worker 仅向指定下标返回材料，提交者按序完成保存、观察暂存与清理。以 `TestParallelToolSchedulerBoundsConcurrency`、`TestParallelToolSchedulerPersistsCallOrderAfterOutOfOrderCompletion` 和 `TestArtifactSchedulerBoundsWorkersAndPreservesResultOrder` 核对上限、顺序及失败退出。 用 `TestSearchOwnerRetainsCaptureAcrossCancellationAndBlockedPublication` 核对取消与停止发布后 capture 的唯一关闭。
- [x] 3.3 迁移独占调度，保留 Pre、PermissionRequest、审批、Post 与用户中止的区别。用 `TestPatchCreatesExclusiveBarrierBetweenReadBatches` 和 `TestPreRewriteDurableInstallAndSyncFailuresPoisonBeforeOrdinaryEffects` 核对屏障、零重复副作用和失败优先级。 用 `TestAcceptedExecApprovalSurvivesCancellationBeforeStart` 验证允许后取消不会制造 started，区分 deny 后继续和 abort 后仅补取消。
- [x] 3.4 保留 Question 与 Task 的独立交互和预检路径，明确 Task 成功写入接收前取消仅转换一次。用 `TestQuestionAcceptedAnswerRetainsShutdownOwnerUntilSync`、`TestTaskResultAdmissionCancellationAndSyncProjection` 核对等待、取消和安装时点。
- [x] 3.5 让本组独占待激活观察及路径代次。复用 `TestWriteEndToEndCreateReadOverwriteAndVerify`、`TestWriteRecoveryNeverCallsPreparerOrExecutor`，验证同组读取不能授权覆盖、后续修改使旧观察失效，重开或原生安装失败不激活观察。

## 4. 统一结果确认与有序配对

- [x] 4.1 保持普通结果、审批拒绝和门禁拒绝三种批次，集中核对真实结果回执并完成授权、计费、安装和通知。检查三条路径的实际事件序列、结果序号、无 started 的拒绝及失败时零重复发布。 扩展现有 observer 故障位置，证明 gate 已取序号、结果已记忆而投影失败时仍禁止配对与缓存重入。
- [x] 4.2 让同一调用的 Pre、基础结果与实际 Post 路由共用一次票据生命周期。用 `TestPreAndPostShareOneReservationAcrossActualRoute` 和 `TestPostEverySyncFailurePreservesRealResultAndStops` 核对计费、撤销与唯一关闭，不改额度选择。 对照未写入计划与已确认计划两条退出路径，覆盖仅 Pre、无选中路由、末段与终态同批的实际增量。
- [x] 4.3 用组内证据替代结果切片长度判断，统一准备、提交、finalize 或 discard 与观察激活。验证等长但错位、缺同步终态、输出写失败和安装失败均不能继续，`TestTaskSuccessRemainsAppliedAfterNativeOutputSyncFailure` 仍通过。 在读取原生输出回执前核对数量及序号，断言候选只解决一次且无越界访问。
- [x] 4.4 将配对结论交回 `turnRun`，保留直接确认的不确定结果、正文耗尽、执行错误和取消的优先级。用 `TestWriteUncertainStopsSiblingsButPersistsFrozenOutput` 与后缀提交失败注入核对合法补偿、一次宿主终态及禁止误封存。
- [x] 4.5 核对 `TestArtifactAuthorizationFollowsDurableResult` 与只读材料失败路径，验证 artifact 引用只有对应结果确认后才可见，之后投影失败不会重写引用或重复通知。

## 5. 恢复、独立验收与交接

- [x] 5.1 让 `ReconcileToolTurn` 从 G05 计划装载原序结果和检查证据，只为缺口补偿。以 `TestReconcileToolTurnClosesCrashPointsWithoutExternalCalls` 和 `TestReplayPlannerReportsToolRecoveryStates` 证明已配对路径不重提、未配对路径无外部调用且重开幂等。 复核未决定的 Pre、缺失 Post 终态、合法同批结果与 Post、已配对后仍有独立 Hook 义务的恢复顺序。
- [x] 5.2 对照 `TestToolLoopCrashPointsReconcileLocallyForBothProviders`、`TestRestoreAsyncContinuationAfterTools` 和缓存恢复用例，核对双 Provider 的请求规范字节、原生 item 顺序、调用配对、指纹及回合终态。确认旧结果数组、跨组可变索引和票据重置分支已清除。
- [x] 5.3 执行 `make branch-check`、`openspec validate --all --strict`、`make verify` 和原生 macOS `make smoke`。核对关键并发路径的 race 覆盖、实际 PTY 恢复、耗时、行数与脚本预算，记录未覆盖范围，不重复已有矩阵。
- [x] 5.4 回写简短验收、架构、治理路线图与适用的踩坑记录。列明交给 G15 的真实来源和 G16 的预算归属，确认两个后续 change 均无需替本项补齐执行或配对逻辑。
