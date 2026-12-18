## 1. 固定现有行为和失效证据

- [x] 1.1 用 `rg` 清点 `NewReplayPlanner`、`PlanContext`、`PlanMetadata`、`planMetadata` 和方法值。核对在线恢复、创建及分支暂存已传 Context，目录与预览两处丢失 Context。检查 `loadSessionCatalog` 和 `pickerDiscovery.list` 对协调内部租约关闭错误的现有处理，以及 `picker_executor.go` 自有和借用两条路径。记录现有检查位置、`make test-ratio` 余量及 G05 状态。
- [x] 1.2 将 `TestPreviewCancellationDuringNativeValidationReleasesLease` 的屏障移到真实原生样本校验之间。只向 `previewDependencies` 引入按 family 和 wire 取得 `StoredHistoryReader` 的离线解析函数，转发真实校验，复用两份 `question_*_complete.jsonl`，确认首个样本校验完成、释放前租约忙且调用未返回、取消后无后续样本、能重取租约且日志未变。先在原回放签名下验证，去除加载后按第几次 `Err()` 触发的旧定位方式。
- [x] 1.3 为预览回放构造可区分的对照。真实加载后才启用测试 Context，并在内存副本较晚的合法物理批次放入非法语义关联。确认未取消时能拒绝该关联，基线即使请求已取消仍进入错误批次。核对不向真实日志写入故障输入。记录能检出上下文丢失的失败，再开始签名迁移。

## 2. 统一入口并补全检查点

- [x] 2.1 同步修改 `Plan(ctx, loaded)`、`PlanMetadata(ctx, loaded)`、`sessionService.plan` 方法值、目录与预览调用和所有测试。`lifecycle.go`、`branch_stage.go` 也使用同一元数据入口，移除同签名的 `planMetadata` 转发、无 Context 入口与 `PlanContext`。通过全仓编译和引用检索确认没有后台替换、旧签名及重复实现，1.3 转为可识别的取消错误。
- [x] 2.2 保留入口、切批和逐批检查，补齐初始元数据、EOF 与共同成功出口。用完整及元数据入口验证预取消、批次间取消、最终返回前到期均无可用结果，`errors.Is` 区分取消与截止时间。区分物理与语义错误。用等长、相邻批次分别损坏的对照定位语义检查，用仅元数据的合法日志检查最终返回。已返回的损坏错误不得被迟到取消覆盖。
- [x] 2.3 为 `projectToolHistory` 传入本次 Context，在工具样本间检查。复用多组调用，在第二组开始前注入超时，验证无部分工具、用量或补偿计划，正常路径保持原生与结果次序，元数据模式不生成历史。

## 3. 验证真实持有者的退出顺序

- [x] 3.1 梳理 `catalog.Reconcile` 单份日志的加载、回放、投影、关闭与分类。取消时停止投影，先关闭一次再中止，不计坏行或忙碌。用 `*catalog.JournalCloseError` 标识本轮租约关闭失败，验证 `errors.As` 可识别清理失败、`errors.Is` 同时保留操作原因，清理失败不继续处理或发布。
- [x] 3.2 在包内协调主体传入真实 `PlanMetadata` 方法值，测试仅在其调用边界控制取消。沿用 `TestCatalogTitleSnapshotUpdatesListAndLatestCompatible` 的 `createCatalogJournal` 和 `appendCatalogTitle`，在三份日志中按实际枚举顺序变更首行、在第二份多批次日志回放时取消。核实回放返回取消，未执行后续回放，报告不可用，查询结果和快照字节不变，当前租约可重取。首次构建超时无新快照，journal 不变。
- [x] 3.3 在 `loadSessionCatalog` 将可识别的租约关闭失败并入 `cleanupFailed`。通过已有 `sessionListDependencies.newCatalog` 注入组合错误，确认不调用查询、不装入缓存，`PickerResult.Fatal` 在取消或过期时仍生效。仅取消且成功清理不升级。核对列表和继续会话路径不使用半成品，CLI 输出不暴露内部错误。
- [x] 3.4 在 `previewSession` 补上回放成功后的取消检查，保留两层清理。扩充 1.3 确认未解析离线读取器、未投影且结果全空。自有仓库先关租约再关仓库，借用时目标租约可重取、原仓库和源 writer 仍可用。合并取消与关闭失败，验证 `cleanupFailed`、两类错误和日志字节。在已生成预览或列表后由关闭路径触发取消和清理错误，验证两个原因可识别且不交付结果。
- [x] 3.5 复用 `TestSessionServiceInChatRevalidatesBeforeRepair` 和 `TestBranchCopySeparatesTargetFailureAndUnsafeSource`，对缺口补最小取消断言。核实 `resumeValidationError` 区分取消和超时，语义回放中止不触发 repair 或 writer 接管。覆盖暂存副本、分支完整还原和回退源验证，取消不触发 `MarkBranchSourceUnsafe`，真实损坏仍被拒绝。正式恢复必须重读事实。

## 4. 交付自检与回写

- [x] 4.1 复用 `TestCatalogCanceledPublicationKeepsPreviousSnapshot`、`TestReconcilePreservesBusyRowsAndRejectsBusyUnindexed` 和 `TestCatalogRebuildsUnusableSnapshot` 核对未取消的发布、占用与损坏规则。对新增或调整的确定性屏障定向执行 `go test -race`，核实失败路径释放屏障并等待唯一 worker，无真实网络、睡眠或全局替换。对比测试与脚本成本，记录独立覆盖的风险、实际耗时和剩余余量，不扩大默认矩阵。
- [x] 4.2 核对架构与治理路线图、必要的踩坑记录和 G05 接手的检查点。执行 `make branch-check`、`make verify`、原生 macOS `make smoke` 和 `openspec validate --all --strict`，记录结果与未验范围。验收后按归档流程核对三份规格增量（含预览的两条完整修改要求）、原预览场景和链接，单独回写 G08 状态。
