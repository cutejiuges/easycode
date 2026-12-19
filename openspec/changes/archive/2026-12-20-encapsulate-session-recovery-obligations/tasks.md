## 1. 固定合法前缀与宿主差异

- [x] 1.1 核对 [G23](../2026-12-20-centralize-runtime-failure-decisions/design.md) 交付的四类工具前缀及 [G22](../2026-12-20-enforce-thread-invocation-identity/design.md) 的身份生命周期。用 `make test-ratio` 记录实施起点，选定可复用的回放和 App 用例。
- [x] 1.2 在真实手动压缩提交后截取只剩 SessionStart 未收尾的合法前缀。确认无活动回合、无尾修及其他义务，记录修复前完整与元数据判定、预览标记和 journal 原字节。
- [x] 1.3 沿用 TestPreCompactResumeClosesBeforePendingStopContinuation、TestPostCompactRecoverySyncFailureKeepsCommittedCheckpoint 和 TestHookResumeReconcilesEveryBatchBeforeLoadingNewSnapshot，固定多项并存的真实顺序与失败位置。

## 2. 由 Session 交付只读义务

- [x] 2.1 保留 ReplayPlan.TurnRecovery，在成功出口收拢压缩、PostCompact、SessionStart、PromptSubmit 与独立运行。用合法空前缀、仅独立义务及主结论并存的对照验证不丢项，不再对外暴露可写计划集合。
- [x] 2.2 实现有无工作、writer 接管阶段及必要的类型化材料查询。核对仅异步运行保留早期标记，纯 Tool/Stop 延至 Runtime，未启动检查和纯内存反馈不要求补偿。更改取出的副本后再次读取，原有证据和顺序不变。
- [x] 2.3 保持元数据与完整路径共享合法性和取消点。通过 TestReplayCancellationAtBatchAndHandoff 及相同损坏前缀验证失败不交付半成品，元数据不构造补偿草稿。确认 G22 的历史身份仍可用于后续采样。

## 3. 迁移 App 读写边界

- [x] 3.1 按 [D2](design.md) 迁移 sessionService 与 compaction_restore。核实独占先于加载，pendingTurn 早于 bindOnline 的 Stop 预检。验证绑定失败不修复半行，TestSessionServiceOwnershipFailuresReleaseTheCurrentOwner 覆盖原租约连续接管。
- [x] 3.2 逐项迁移 writer 阶段。验证压缩不可用计数仅在提交后更新，PostCompact、SessionStart、PromptSubmit、同步运行及普通中断按既有粒度结算。复用 TestPromptSubmitRecoveryClosesJournalBeforeLoadingHooks 核对两次单条追加的中间切点。确认没有调用方赋值后移除 Runtime.Config.InterruptedTail，普通中断收尾失败不交付 Runtime。
- [x] 3.3 迁移 chat_assembly 的 Tool/Stop 接管及延后异步结算。验证交接前已取消不启动补偿，接管后取消等待工具段确定结果，随后不再开始异步收尾。重开只补缺失项。检查 Stop 未交付与已交付两类切点，正常在线写入不计入恢复报告。
- [x] 3.4 迁移 preview 和 picker_rewind。复验 1.2 的只读标记、原字节和实际收尾后状态，验证历史切点、来源安全和阻塞提示未变化。检索并消除旧字段及 App 重复枚举。
- [x] 3.5 复用 TestCancelledCandidateRetainsTargetArtifactMaintenanceAndSource 和 TestCandidateCleanupDistinguishesPriorPoisonFromFinalFailure。检查接纳前取消、确认后不确定、仅维护、最终清理失败以及启动与聊天内处理差异，分别断言来源可用性与目标提示。复用 [聊天切换用例](../../../../internal/tui/chat_resume_test.go) 检查拒绝候选后本地提示和宿主目标结论同时可见，确认创建公告不受影响。

## 4. 联测与状态回写

- [x] 4.1 复用候选交接与双协议恢复用例，对照 G23 的前缀核实请求规范字节、原生历史、用量和 fingerprint。用现有宿主故障覆盖交接前候选最终清理和接收后源退役失败。与 G25 联测真实连接或捕获器错误由后落地的一方执行，不要求候选发起模型请求。
- [x] 4.2 更新[总体架构](../../../../docs/architecture/overall-architecture.md)、[路线图](../../../../docs/roadmap/architecture-governance.md)及预览说明。核对实际记录名、回放条件、测试路径和任务状态，记录差异与测试成本。
- [x] 4.3 运行 `openspec validate --all --strict`、`make verify`、原生 macOS `make smoke`。回写可复查的耗时、终端恢复及未覆盖环境，不把仅验证过的意图写成已确认目标修改。
