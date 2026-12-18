## 1. 固定行为与故障边界

- [x] 1.1 在实际 Apply 基线核对 G01、G03、G05 和 G10 的交付状态，按设计 D1 标记临时字段的读写方、退出清理和并发入口。记录 `runTurn`、Runtime 接收者分布、复位点及 `make test-ratio` 结果，列明复用夹具与测试净成本。下列用例作为风险索引，已由质量门覆盖的相同场景不重复跑。
- [x] 1.2 复用 `stop_fault_test.go` 的日志与 Stop 夹具，在 `StopHooksCommitted` 只对已决定阶段返回错误。将 `TestStopCancellationAndSyncLinearization` 对可消费且已开始回合的断言收紧为恰好一次。记录在线终结、continued、离线恢复的修复前结果及决定、输入、终态和请求次数，保留正常业务阻断对照。
- [x] 1.3 在 `runtime_test.go` 或 `agent_loop_test.go` 的相邻回合路径核对可恢复失败后的调用 ID、预算、技能、推理、计量、有效读取及迟到中断。复用 `TestProviderCallIDScopeAcrossSamplesAndTurns`，只为未覆盖的跨轮风险补最小断言。

## 2. 分离会话与操作状态

- [x] 2.1 改造 `startLoopWorker`、手动压缩与普通回合的快照和事件交接，移除会话上的临时 profile 与发布回调。核对普通、仅缓存、压缩安装和瞬态的快照来源及规划次数。用 `TestPlanCompactionSeparatesSummaryFromOrdinaryWindowPolicy`、`TestRuntimeEffortQuestionAndApprovalKeepCapturedPolicy` 验证普通窗口、摘要与后续选择。
- [x] 2.2 将回合身份、初始输入、显式技能、时间和次数额度、ID 集合及用量交给单次回合。对照 `TestSessionStartRetainsActivationOnInputPreflightAndOmitsOverBudgetContext` 和 `TestAsyncContinuationKeepsStopBudgetAndLeavesLateContextQueued`，验证激活消费点与续轮不重置额度。
- [x] 2.3 迁移工具调用证据、通知和票据的在线读写方，给恢复独立的证据范围。保留审批、问题及信任等待的身份校验。对照完整读取激活、失效与会话关闭，分开待激活代次和持久授权。用 `TestReconcileToolTurnClosesCrashPointsWithoutExternalCalls`、`TestHookRecoveryMatrixNeverCallsExternalCapabilities`、`TestParallelToolSchedulerPersistsCallOrderAfterOutOfOrderCompletion` 和 1.3 核对配对、授权及清理。
- [x] 2.4 将请求观察、缓存冻结来源和样本展示移到实际请求范围，独立摘要不得覆盖普通采样。用 `TestCacheObservationOnlyAfterDurableFinalize`、`TestTaskStampIsPreservedByManualAndAutomaticCompactionPlans`、`TestStatusQueryKeepsUsageAndWindowAtOnePublication` 核对提交前后可见性、最近样本与成功回合合计、阻塞期间的快照修订。

## 3. 收敛采样和回合出口

- [x] 3.1 拆出单次请求、流排空、候选校验与所有权交接。用 `TestRunTurnRejectsEventAfterTerminalWithoutFinalizing`、`TestRunTurnCancelsAndDrainsAfterInvalidEvent` 核对异常流的唯一清理。复用 `TestHookObserversUseCommittedAttemptsAndLeaveJournalUntouched` 与 `TestObserverFailureClassAndCancellation` 区分已提交请求后的业务失败和真实流失败。
- [x] 3.2 统一普通、工具、Stop 与联合候选的展示序号及安装、丢弃责任，保留各自写入取消点。对照 `TestAsyncContinuationCancellationAtWriterAdmission` 与 `TestReasoningCancellationDuringAcceptedCommitWaitsForRealResult`，用真实 Sync 故障和 `NativeBatchCommitted` 失败核对三种展示结果。沿用 `TestPreparedFinalizeDiscardCompetition` 验证解决原语，不制造重复安装伪故障。
- [x] 3.3 按设计 D2 整理调用组、工具后输入、异步优先、Stop 决定与普通完成的转换。使用 `TestStopRuntimeContinuesTwiceWithoutCompletingEarly`、`TestAsyncBudgetRejectsExtensionWithoutDiscardingStopCandidate` 核对最后一个合法样本、追加屏障与终态顺序。用 `TestPostCompactPoisonStopsPendingStopDelivery` 验证压缩后无法安全推进时保留待交付义务。沿用 1.2 的复合提交取消用例，另核对工具后没有追加输入才走独立异步交付。
- [x] 3.4 分开持久化义务、Stop 业务结论和宿主交付。修复 1.2 的缺口。用 `NativeCommitted` 失败对照 Stop 投影失败，确认已安装样本保留、失败回合不覆盖成功合计。验证在线只有一次失败、恢复返回真实错误、重开只补缺失事实，已发终态后派发报错不重复。复跑 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 保留 G03 收尾条件。

## 4. 收敛控制面

- [x] 4.1 在 `Run` 就绪前取得 Runtime 控制权，串行化启动前恢复。用同一 Runtime 两个循环及阻塞信号验证失败方不会就绪、挂起、改快照或清理原拥有者的状态。保留唯一消费顺序，拆分命令共同准入与专用分派，显式传递运行 Context。核对 `TestAgentLoopFIFOQueueCapacityDedupeAndDrain`、`TestResumePermitSerializesPreparationAndDirectControls` 的回执、去重与恢复许可。
- [x] 4.2 启动前复制输入值，收拢队列额度、领取、过滤、返还、停止与完成结算。验证启动失败、部分拒绝与未结项兜底均只释放一次，首请求到实际完成时才出账。用 `TestPromptSubmitFiltersClaimWithoutDetachingTurnRequest`、`TestInputCommitCancellationLinearization` 验证首请求归属、队列字节和取消后唯一结果。
- [x] 4.3 核对终态、事件通道关闭、worker 结束及下次启动的先后。用 `TestAgentLoopWaitsForProviderChannelCloseBeforeFollowUp`、`TestAgentLoopShutdownDiscardsQueueAndRetainsCleanupOwner`、`TestPlanReviewRetiresCancelledOrSupersededSample` 验证阻塞、迟到信号和审阅条件。对照排空与运行取消，确认结束等待未完成或已知宿主取消时不启动下一操作，宿主和 headless 失败等待均可退出。

## 5. 联合验收与状态回写

- [x] 5.1 以既有双协议本地服务对照 `TestRuntimeEffortDualProviderToolsRecoveryAndRestart` 和 `TestToolLoopCrashPointsReconcileLocallyForBothProviders`，核对请求 canonical bytes、原生顺序、缓存指纹、计量与无重复执行。复用 `TestStopBothProvidersRealRunnerSameTurnAndRestore` 的前缀验证 G05 只补缺失事实。已含 G10 时按 D5 共用缺能力、恢复交付与再次打开对照。
- [x] 5.2 对变更的交接和取消边界执行定向 race，逐项核对 D1 的七处临时槽已移除，不存在双提交者、回指当前操作或另一集中持有全部状态的对象。对照 1.1 记录结构变化、独立测试风险、耗时和平台限制。
- [x] 5.3 回写架构、路线图、踩坑与简短验收记录，逐项核对本增量与当前主规格。通过 `git diff --check`、`make branch-check`、`openspec validate --all --strict`、`make verify` 与原生 macOS `make smoke`，单独核对 G10 状态，按归档指令同步主规格并归档 G06。
