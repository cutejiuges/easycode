## 1. 前置与装配

- [x] 1.1 对照 [设计](design.md) 与 [增量规格](specs/runtime/input-control/spec.md) 检查 G09 的独立验收和已归档的 G10 能力绑定。确认 Provider 关闭不等待 Runtime，`TestMissingProjectionPreventsPublication` 仍能阻止缺失能力的发布。执行 `make test-ratio` 记录当前预算。
- [x] 1.2 从 `internal/app/app.go` 分离只读加载、纯绑定、根资源取得与目标选择。收敛 `selectContinueThread` 的 Catalog 关闭，覆盖查询失败与关闭失败并存。Open 失败沿用 Catalog 内部收回部分资源的语义，选中后关闭失败不得交付 ID。用 `TestContinueRevalidatesSelectedWorkspaceBeforeRepair` 验证选中目标后仍在真实目录校验前禁止修复。
- [x] 1.3 保留 `sessionService` 对新建、恢复和暂存发布的分派与持有权。用 `TestSessionServiceOwnershipFailuresReleaseTheCurrentOwner`、`TestSessionServiceInChatRevalidatesBeforeRepair` 和 `TestSessionServiceRecoveryRecordsOnlyConfirmedRepair` 验证 lease、writer 移交和确认过的修复证据。
- [x] 1.4 分离 artifact 维护、工具及上下文绑定与 Runtime 构造。查询创建后立即登记清理。复用 `TestCancelledCandidateRetainsTargetArtifactMaintenanceAndSource` 及既有恢复断言，确认维护在独占期内，失败先停查询再关存储，不重复执行工具或脚本。
- [x] 1.5 固定 Runtime 恢复、延后 Hook 收尾、输入启动及扩展安装次序。以受控的安装失败验证已启动文件源退出、未移交插件源关闭、旧 Hook 不重放、已确认写入保留。核对 `TestCandidateCleanupDistinguishesPriorPoisonFromFinalFailure`，分开核对服务移交前与装配回滚后的记账，同一清理错误只登记一次，所有动作共享本次回滚预算。
- [x] 1.6 显式传递操作和会话生命周期，交付时移交唯一取消责任。区分终端持有与单次私有资源。用 `TestInChatResumeFreezesSourcesAndRejectsReplacementRoots` 和 `TestSourceCloseWaitsForPreadmissionPluginPreparation` 验证借用不重开或提前关闭工作区与扩展。
- [x] 1.7 分别检查启动选择器尚无共享根和聊天内已有共享根的列表、预览。复用 `TestPreviewCancellationDuringNativeValidationReleasesLease` 与选择器用例，确认临时句柄释放、借用仓库不被关闭、无额外在线会话。

## 2. 宿主启动、升级与关闭

- [x] 2.1 按实际宿主建立唯一控制路径，删除流式模式创建后丢弃 `ChatSession` 的分支。核对启动失败和首屏失败均由当前持有者清理，`Run` 不再丢弃 `Start` 失败后的关闭错误，未启动时不会死等完成信号。
- [x] 2.2 用同一会话清理方串行持有升级和最终关闭，移除 `forceCloseProvider` 和 `providerClosed` 的分散状态。复用 `TestChatResourcesShutdownTimeoutEscalatesAndClosesDependencies` 与 `TestStreamEscalationClosesProviderBeforeLoopAndJournal`，让替身在真实控制路径上阻塞关闭和最终写入，验证正常和升级路径只关闭一次、并发等待一致、超时及最终错误均保留。
- [x] 2.3 修正 `internal/headless/stream_runner.go` 的内部停止顺序。让故障取消未接纳的准备并发起控制停止，不等同步描述符关闭。扩展 `TestStreamRunnerBrokenOutputStopsWithoutAppendingError`，阻塞 Close 的同时验证停止已被观察、输出仍被排空、已接纳命令取得确定回执。
- [x] 2.4 核对 `ownTransport` 是唯一读写关闭者，退出与关闭通知重叠时不得丢请求或重复释放。复用 `TestStreamRunnerCancellationUnblocksFinalError`、`TestStreamRunnerHandlesLoopFailureBeforeReady`，结合准备屏障验证 loop 先退出也能取消 reader，内部取消不覆盖原故障。
- [x] 2.5 在单次和流式入口复用有界等待。以应用内的中断、停止和已接纳关闭通知覆盖父上下文仍有效的路径。用受控运行器证明输出失败或 `session.shutdown` 后无需先返回就能升级，多个通知不重置首次期限。通过控制已退出但运行器还在交付的反例，证明没有误升级。
- [x] 2.6 核对普通 EOF 排空、被拒绝的关闭、单回合中断和压缩取消均不触发整会话升级。复用 `TestRunCancellationUsesRuntimeTerminalAndInterruptsOnce`、`TestRunCompletionWinsCancellationRace` 和 `TestStreamRunnerCleanEOFAndShutdownExitSuccessfully`，确保原有响应、队列处置与终态顺序不变。
- [x] 2.7 按控制、输入与扩展、查询与存储、Provider、writer、私有根的依赖顺序完成关闭。以 `TestFilePreparationShutdownKeepsWorkspaceWriterAndRealLeaseUntilDone`、`TestHostShutdownRetainsRealLeaseUntilTerminalCleanup`、`TestTitleHostCloseWaitsForWriterAfterDeadline` 及 macOS 的 `TestArtifactShutdownRetainsRealLeaseWhileDiskBlocked` 验证阻塞期间子进程不能接管，确认最终完成后才可再次取得 lease。
- [x] 2.8 核对 `Outcome` 保留已报告和输出不可用状态。复用 `TestHeadlessJSONBrokenPipeCancelsAndReleasesLease`、`TestStreamJSONBrokenOutputCancelsAgentLoopAndReleasesLease` 与 `TestStreamRunnerCancellationUnblocksInitialOutputAndStdin`，确认断管后停止写入。另对照单次 JSON 已报告失败再发生清理错误、启动失败叠加清理取消，检查 `renderOutcome` 不重复报告，主要错误码不漂移。

## 3. 候选与终端交接

- [x] 3.1 区分 `CancelPending`、`CancelResume` 和过期结果。复用 `TestPickerOwnerResourceHandoffAndLateSuccess` 核对旧代次不能释放新许可。用 `TestInChatResumeOwnerKeepsSourceUntilCandidateIsAccepted`、`TestInChatResumeOwnerHandlesControllerExitBeforeAccept` 及 `TestRewindPickerTransfersOrReleasesItsSourcePermit` 验证仅在候选关闭且源健康时归还匹配许可。
- [x] 3.2 分开存储发布接纳和交接接受。用 `TestBranchTerminalCancellationPreservesAdmittedOutcome`、`TestFreshPublicationSurvivesMismatchedCandidate` 核对实际身份、未发布、已发布与不确定的结果，分支保留 SessionID，新根更换两个 ID，只有已发布且匹配的目标可准备接管。启动与聊天内失败按各自的 fatal 条件处理。
- [x] 3.3 核对接受后源退役、目标激活和终端退出路径。复用 `TestFreshAcceptanceAndExitChooseOneRetirement`、`TestTerminalOutputFailureDuringHandoffWaitsForOwnedLeases` 和 `TestHookHostRetainsWorkspaceAndCrossProcessLeaseDuringCleanup`。确认源只退役一次，失败不回切，全部借用者退出后才关闭共享资源。

## 4. 独立验收与第四阶段联合回归

- [x] 4.1 复核每个资源的取得、回滚、交付、释放和错误归属，确认未增加跨层依赖、无消费者接口、重复恢复或新协议。审计现有重点 race 是否覆盖停机与准备重叠的新增风险，优先扩展既有清单中的用例。执行 `make branch-check`、`make verify`、`make smoke`、`openspec validate --all --strict` 并记录 G11 独立结论。
- [x] 4.2 联合 G09 以本地 HTTP 阻塞服务和真实租约核对取消、请求退出、唯一内核终态和最终释放。用可控替身独立验证升级时序。用 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 比较双协议连续运行与重开后的规范请求，用 `TestInChatResumePreservesCanonicalProviderContinuation` 比较交互切换与独立恢复的原生顺序、请求字节和缓存指纹。确认恢复本身无额外请求或工具副作用。
- [x] 4.3 记录独立与联合验证的故障对照、耗时、预算、原生终端恢复及未验证范围。复核架构、路线图、踩坑记录、测试路径和实际 record 名称，回写两份变更状态与简短验收结论。已在单独确认后同步主规格并归档。

## 5. 实现复核

- [x] 5.1 让输入和输出关闭独立推进。用最终错误帧与输入关闭同时阻塞的场景证明父取消仍可解阻，等待两个关闭动作完成。复核已接纳命令回执后的读取取消。
- [x] 5.2 限定 CancelPending 只能取消浏览操作。目标身份不符或已发布候选撤销时，取消回执也应完整保留发布时确认的 SessionID 和 ThreadID。
- [x] 5.3 收回流式描述符关闭错误。健康 EOF 后单独的清理故障须失败退出，已报告协议错误与关闭失败并存时保留主因和清理证据，不增加错误帧。
- [x] 5.4 终端在安装输入源后退出时，交接前同时复核准备与会话生命周期，取消后收回 writer 并禁止发布尚未移交的扩展。选择器直接核对父取消。
- [x] 5.5 复查装配回滚、切换、关停和错误归属。完成全仓门禁、完整 race 及与 G09 的联合回归，回写验证边界。
