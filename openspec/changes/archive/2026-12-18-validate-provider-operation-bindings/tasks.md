## 1. 记录基线和拒绝证据

- [x] 1.1 按设计 D3 对照两个正式工厂、实际会话和十个消费者，记录现行 Default 与 Plan 视图指纹、启用路径、既有窄替身和 G06 状态。用 `make test-ratio` 确认全树余量，列明复用的测试与可合并的重复装配。
- [x] 1.2 在现有 Runtime 装配和 App 会话夹具中分别移除输入编码、工具输出准备或一项必需操作，记录最早返回错误的位置及写入、网络、审批和执行次数。保留能够成功的同配置对照，验证不存在其他条件更早拒绝。

## 2. 建立唯一可执行绑定

- [x] 2.1 复用 `FacadeCapability` 的枚举、`facadeWireKind` 与 `PlanModeAllows` 提供只读需求，闭合 `Facade.validate` 对传输类型的校验。保留 `tool.NewBinding` 签名和唯一目录来源。对照两家 Default、Plan 真实视图的逐项映射、声明字节、顺序和指纹，缺少组件仍拒绝。
- [x] 2.2 在 `runtime/provider_operations.go` 集中解析十项接口并创建绑定值。验证实际流式能力、输入编码及准备、结构化与自由格式、补丁声明、同一输出接口的预检和提交。正反对照结构化补丁与自由格式补丁，保持本地并行独立。用 1.2 及声明不符反例证明首次副作用前拒绝，禁止无声裁剪目录。
- [x] 2.3 将已解析的缓存与自动压缩策略绑定至同一实际会话。对照有效阈值缺内核、无有效阈值与手动压缩拒绝。验证启用续写缺清理器时拒绝、未启用不误拒及缺方案投影时无审阅邀请。
- [x] 2.4 让 `runtime.New` 只消费完成的绑定和实际工具目录，迁移 Config、App 和所有直接调用方。移除重复策略来源，保留恢复后同实例历史刷新。核对零值拒绝、无第二条构造路径，受控流及无关可选能力不被迫扩大。用 `TestChatResourcesShutdownTimeoutEscalatesAndClosesDependencies` 与 `TestAgentLoopTargetedInterruptIsRaceSafe` 确认原阻塞及取消点仍能到达。

## 3. 在 App 接管及恢复前验证

- [x] 3.1 贯通 `openChatResourcesWithSnapshot` 与在线创建检查，首次投影前确认会话身份，提前绑定同一实例的展示投影。用工厂可用而会话缺操作、缺宿主投影及正常对照，验证根日志未创建、无二次创建且已取得资源可释放。
- [x] 3.2 在 `createStaged` 的验证后、同步与发布前执行检查。对照 `TestBranchInvalidProviderEvidenceClosesSourceWritesBeforePublication` 与 `TestRewindProjectionMismatchKeepsSourceWritable`，证明真实来源损坏与目标配置错误归因不同，临时目标清理且无错误发布。
- [x] 3.3 在 `resume` 还原及 G05 决策之后、确认与修复之前验证在线需求和残留义务。复用 `TestSessionServiceInChatRevalidatesBeforeRepair` 的可修复尾部，注入缺少待交付 Stop 准备器的配置。核对原日志字节、可重取租约、未进入写入阶段、零补写与真实错误优先级。
- [x] 3.4 直接恢复入口复用绑定保证。对照未配对与两种已配对、未决定与已交付。复用 3.3 的待交付前缀，恢复准备器但不装编码器和新 Hook，证明只交付一次，重开不重复。区分准备器缺失与真实内容非法。用 `TestToolLoopCrashPointsReconcileLocallyForBothProviders`、`TestHookResumeReconcilesEveryBatchBeforeLoadingNewSnapshot` 和 `stop_hook_resume_test.go` 的既有窗口验证不依赖新配置、不重跑外部动作。
- [x] 3.5 核对离线读取、预览和只读回退点不引入在线校验或额外凭据。用 `TestPreviewCancellationDuringNativeValidationReleasesLease`、`TestRewindPickerTransfersOrReleasesItsSourcePermit` 验证取消、资源与原生证据职责不变。

## 4. 接纳后续启用路径

- [x] 4.1 在 `InstallHookCatalog` 与 `InstallSessionStartSource` 加入有效声明的需求检查。对照两种安装顺序、未消费来源与手动 compact、同步 Stop 编码和交付及独立异步增量。核对拒绝不写来源、不交接半就绪宿主，关闭反馈、未匹配和无交互时保持原行为。
- [x] 4.2 在 `ManageHooks` 许可内预检拟生效集合，保留控制 owner 的提交复核。复用 `TestHookReloadKeepsFrozenPluginsAndPublishesOnAdoption`、`TestHookReviewSeparatesDelegationFromTrust` 与许可用例，区分原修订停用、同名变更、启用、过期和取消。缺操作返回配置错误，旧目录、代次、授权和反馈不变，许可可重取，撤权仍可进行。
- [x] 4.3 移除已保证路径上把缺操作当作输入、预算或日志错误的延迟分支。用 `TestTaskOutputPreflightRejectionPairsBudgetFailureAndKeepsPriorState`、`TestQuestionAcceptedAnswerRetainsShutdownOwnerUntilSync` 确认真实数据预检、Sync 失败和业务拒绝仍在原边界处理。对照联合候选与独立增量，缺扩展不能被当作预算拒绝或用独立准备器改写。

## 5. 联合验收与状态回写

- [x] 5.1 运行 `TestProviderFlowDependsOnBoundStrategies` 和 `TestProviderFlowCheckDistinguishesIdentityAndDispatch`，核对十项绑定无分散探测、厂商分派或新增豁免。与 G06 合用时验证同一绑定跨轮复用，未共享回合状态。
- [x] 5.2 执行两家请求 golden、`TestSteeringInputsPreviewCommitRestoreAndRequestEquivalence`、`TestStopHookNativeRequestCacheAndCheckpointGoldens`、`TestRestoreAsyncContinuationAfterTools` 及 `TestWebSocketSummaryUsesSeparateFullConnectionAndResets`，核对声明及缓存指纹、原生顺序、计量、canonical bytes 和回退后无额外请求。
- [x] 5.3 对变更的控制交接与恢复路径定向跑 race，核对新增验证的独立风险、净成本和耗时。回写架构、路线图、踩坑与简短验收，执行 `git diff --check`、`make branch-check`、`openspec validate --all --strict`、`make verify` 与原生 macOS `make smoke`，单独核对 G06 状态，按归档指令同步主规格并归档 G10。
