## 1. 固定故障与成本

- [x] 1.1 记录实施 SHA、`make test-ratio` 及 [race 清单](../../../../scripts/race_policy.json)内现有进程用例。对照[设计 D5](design.md)，列出可复用的回滚、捕获失败与维护断言，明确净增成本和未覆盖平台。
- [x] 1.2 在[现有存储回归](../../../../internal/session/artifact/store_unix_test.go)固定 A 独占建目录后中断、B 用不同身份申请搜索保存。对照合法已释放预留，记录旧版 B 失败、A 现场未变。复用已有临时根，避免启动重复子进程。
- [x] 1.3 按 D5 用同进程独立 Store 和确定性操作固定探测前追加并释放、探测后暂存改名或丢弃。经真实申请验证 3 → 6 字节临界对照，标明原实现实际能复现的后果。不得用无锁 `usage`、自然目录顺序、sleep 或只等退出的子进程替代交错。

## 2. 预留发布和中断识别

- [x] 2.1 按 D1 在 [Store](../../../../internal/session/artifact/store_unix.go) 复用两平台不覆盖改名和同 FD 锁。验证临时写入、同步、改名及目录同步的失败均不提前开放数据写入，成功后正式正文逐字节不变且跨进程仍可观察预留。
- [x] 2.2 明确接收前取消和接收后部分失败的归还方。扩充 TestReservationRollbackKeepsUnrelatedAllocationsAvailable，区分创建者回滚与只读对账，核对父目录与自有 FD、改名冲突和目标替换时不误删，部分流关闭错误仍由 Store 报告。
- [x] 2.3 按 D2 限定空目录与单一合法准备项的零占用。复测 1.2 和同一调用 ID 二次创建的拒绝。沿用 TestReservationRejectsOldAndAlteredShapesWithoutRepair，补充损坏正式项、准备项超长或仍在持有、未知混合项和不安全 FD，验证拒绝后原始内容不变。

## 3. 稳定计量和有权维护

- [x] 3.1 按 D3 先探测正式预留锁，再选择整笔活跃额度或锁定后重新读取的实占。用 1.3 和 TestTextCapturePublicationFailuresRemainUnavailable 证明合法改名、内联删除和释放均不漏计、重复计费或误拒，检查活动重查有界、稳定双名和超额对象失败关闭，超额与坏目录共存时仍报告存储不可用。
- [x] 3.2 扩充 TestQuotaCoordinatesRealProcessAndCrash，保留 Exec 和搜索的真实竞争、崩溃及残留长度。持有期明确断言 `ArtifactQuotaExceeded` 且没有 B 目录。按 D5 在隔离预算核对根与线程恰好足额、差一字节及无关线程只影响总额，验证汇总与比较不溢出。
- [x] 3.3 按 D4 调整 [cleanInvocation](../../../../internal/session/artifact/cleanup_unix.go) 的身份核对、加锁、删除与同步次序。复用 TestCleanupPreservesCommittedReferencesAndRejectsActiveCapture，检查准备残留、数据删除中断和最后预留删除后的重开，区分无预留孤儿阻止新申请与本线程维护可回收，不触碰活跃、仍有引用和其他线程的对象。
- [x] 3.4 在目录同步或清理失败处确定性注入故障，核对无修改、已修改未确认和已确认三组报告。检查拒绝、重查和取消时探测锁与 FD 各归还一次，独立关闭失败可见。复用 TestCancelledCandidateRetainsTargetArtifactMaintenanceAndSource 和 TestCaptureCleanupSurvivesReturn 验证目标与来源的责任保持。

## 4. 联合验收和回写

- [x] 4.1 复用 TestArtifactSchedulerBoundsWorkersAndPreservesResultOrder、TestArtifactBlockingIOPreservesProcessCleanupOwner 和 TestArtifactShutdownRetainsRealLeaseWhileDiskBlocked，核对顺序、排空、取消、关闭超时与唯一归还。检查额度不足、保存不可用、正常内联三类输出，不得重复执行。
- [x] 4.2 复用 TestArtifactAuthorizationFollowsDurableResult 和 TestArtifactResumeKeepsNativeRequestAndReadOnlyHistory 验证授权、日志损坏保留暂存、校验后删除、缺失正文仍可恢复以及双协议续写。确认 journal、固定样本及 Provider wire 无变化，记录 Darwin、Linux 真实文件系统验证及任何未覆盖项。
- [x] 4.3 更新[工具架构](../../../../docs/architecture/tool-system.md)、[踩坑记录](../../../../docs/roadmap/pitfall-log.md)及[路线图](../../../../docs/roadmap/architecture-governance.md)。运行 `openspec validate --all --strict`、`make verify` 与本地原生 `make smoke`，记录用时、净成本、故障证据与风险。复用同版本已完成的验证，提交时仍遵循完整钩子。
- [x] 4.4 记录独立验收版本和实际包依赖，G27 不等待 [G28](../../../../docs/roadmap/architecture-governance.md#g27g34-治理计划) 或托管调权。后完成的一项在包含双方的同一版本复核 `make verify` 中的架构门与支持平台上的跨进程用例，注明普通和 race 实际执行结果及缺口。归档后按变更名从路线图追踪。
