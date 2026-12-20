## 1. 锁定责任和验证成本

- [x] 1.1 核对 G11 清理栈和 G20 单次终态诊断，按 [D1–D5](design.md) 逐个标注建连、交换、退役、捕获、发布和部分创建的实际持有者。用 `make test-ratio` 记录余量及可复用用例，明确与 G23 共用的只读退出点。
- [x] 1.2 在现有 transport 的 blockedUpgrade 解除阻塞后注入真实关闭故障，复现连接先退役、活动表为空后最终关闭漏报。以对端已正常关闭为对照，核对底层次数和安全哨兵。
- [x] 1.3 在现有 captureFile 与发布测试中区分发布前数据关闭、无需发布、提前退出和发布后归还失败。记录修复前保存状态、发布次数、句柄和宿主结果，确认每个故障有独立断言。

## 2. 连接退役

- [x] 2.1 在 closeSocket 区分单纯已关闭和真实失败，在 finishOnce 依序归并安全结果、通知并摘除。复验 1.2、后续健康连接及跨客户端隔离，不保留原始错误或已关闭连接。
- [x] 2.2 调整 WSClient.Close 的首次关闭与后续等待，检查登记后取消、晚到连接、并发关闭及活动交换。用 TestWSClientCloseUnblocksOriginalWriteOwner 和 TestWSClientActiveCloseAndIdleReuse 验证原 owner 完成、一次物理关闭和相同最终结果。
- [x] 2.3 复核普通、摘要、请求体失败、启动失败、Discard 和重置的同步关闭。保留连接 Close 的直接结果，验证提前退役仍由 Provider.Close 收到且两类 transport 均结算，没有额外生成。
- [x] 2.4 复用 TestWebSocketSummaryUsesSeparateFullConnectionAndResets、TestWebSocketPostCreateErrorDoesNotRetry 及 TestWebSocketDurabilityAndOuterCancellation，核对实际请求数、续写资格、既有握手降级和缓存指纹，未增加清理导致的 HTTP 请求。

## 3. 捕获结算与归还

- [x] 3.1 在 Store 绑定实例级清理结果，覆盖 accounting guard、目录、预留、部分流和初始化失败。注入分步故障，核对未移交对象不外泄、后续资源仍清理、预留最后释放及重复最终关闭一致。
- [x] 3.2 调整 finishStream 的数据同步、关闭、排他发布与目录同步。复验 1.3，验证单流关闭失败不可读、另一流保存不受影响、既有同步和发布失败分类不被覆盖，物理句柄只消费一次。增加 Sync 与归还同时失败的对照，证明首个业务原因和后续独立清理错误均保留。
- [x] 3.3 保留两种捕获 Close 签名，明确调用方等待及所属 Store 归还保证。核实 App 适配返回的具体捕获与最终关闭的是同一 Store。验证直接关闭与最终结果一致、重复调用无重复结算。核对 darwin、linux 和 windows 的对应包构建，区分交叉编译和原生验收。
- [x] 3.4 保留 Exec 原始执行状态、双流排空和退出次序。以 TestCaptureFailureDoesNotStopDraining 及 TestArtifactShutdownRetainsRealLeaseWhileDiskBlocked 验证失败不阻塞排空，最终归还前不释放 lease。
- [x] 3.5 对照 [G23](../2026-12-20-centralize-runtime-failure-decisions/design.md) 的接纳与退出规则核实只读批次，核对配额条款所有原场景及新增借用场景。复用启动投影失败场景，确认该位置没有新预留，已取得的捕获器不早退。用 TestGrepModeMismatchDoesNotPublishCapture 和 TestSearchOwnerRetainsCaptureAcrossCancellationAndBlockedPublication 验证取消、无效材料、阻塞发布时先等 worker，再按真实归属释放，不额外记账。
- [x] 3.6 复用 TestTextCapturePublicationFailuresRemainUnavailable 和既有回读、清理与配额用例。验证 UTF-8 前缀、来源、只读授权、保存后归还失败，以及已提交文件不会因本次清理失败被误删。

## 4. 宿主与交付证据

- [x] 4.1 区分装配回滚和正式 chatShutdown，验证超时升级已消耗 Provider 时仍保留错误。测试真实 outcomeFromHeadless 输入输出后，再用 TestSingleCompletionCleanupDiagnostic 验证终端渲染。复核成功、业务失败和输出不可用的报告优先级。
- [x] 4.2 更新[总体架构](../../../../docs/architecture/overall-architecture.md)、[工具设计](../../../../docs/architecture/tool-system.md)及[路线图](../../../../docs/roadmap/architecture-governance.md)。与 [G24](../2026-12-20-encapsulate-session-recovery-obligations/design.md) 对照接管前候选清理和接管后来源关闭失败，后完成的一方补联测并核对未激活目标没有外部执行。复核实际错误码、所有权、关闭信号与测试路径，记录对默认测试及 race 的实测成本。
- [x] 4.3 核对所有任务，执行 `openspec validate --all --strict`、`make verify`、原生 macOS `make smoke`，说明终端恢复和平台限制。G22–G25 均验收后依路线图组织联合复审，给出是否仍有阻断项的证据，不自动恢复功能开发。
