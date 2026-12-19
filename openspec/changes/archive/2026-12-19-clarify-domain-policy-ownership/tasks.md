## 1. 固定入口和对照

- [x] 1.1 根据[设计](design.md)核对全平台调用点与依赖图，记录 `go list -deps -test ./...`、`make test-ratio` 和架构门禁基线。确认没有变更 G19 的目录、权限及任务拒绝用例。
- [x] 1.2 在切换前记录乱序混合声明和同来源工具别名样本的规范顺序、revision、指纹与命中。按设计核对模式原文、316 的模式估算及六份原有请求的长度、SHA-256 和声明顺序，禁止用改后结果刷新对照。

## 2. Hook 声明、身份和执行

- [x] 2.1 将外部匹配拼写收口到声明加载入口，复用固定事件顺序与领域范围校验。迁移旧解析调用及六处压缩别名测试，确认 `ParseHookMatcher`、`ParseHookScope`、`ParsePreCompactHookScope` 在生产与测试中均无引用。以 `TestConfigNormalizesModeAndEnd` 等用例验证严格字段、默认值、等价别名、重复拒绝及身份不漂移。
- [x] 2.2 分别验证进程内信任请求、工具计划、压缩和启动来源。用实际信任载荷确认数值工具范围、观察者过滤、目标与本地委托资格的边界。用 `TestPermissionReplayRequiresMatchingCompletedDelegation` 及现有恢复数据确认工具日志没有新增声明或范围，压缩和启动的 matcher 校验保持。
- [x] 2.3 沿用 `TestPluginCaptureKeepsBindingsAndSourceEligibility`、`TestHookReloadKeepsFrozenPluginsAndPublishesOnAdoption` 和 `TestHookBindingRejectsUnusableSelection`。核对插件隔离、用户和项目诊断、文件资格、停用过滤与失败重载不发布，不改变可达性判断。
- [x] 2.4 将同包声明、快照选择与执行事实按不变量整理。在 `TestAsyncHookAdmissionAndShutdown` 的超额样本中核对全异步配置下同步查询为空、交互派发诊断和混合超额时无部分执行。用真实进程、委托和非交互用例验证实际作用范围、信任及批准顺序。
- [x] 2.5 将计划内阻断摘要收口到 Runtime，双协议样本独立固定预览。运行 `TestHookGateKeepsTrustSeparateAndCachesDurableDenial`、`TestHookRecoveryMatrixNeverCallsExternalCapabilities` 和 `TestHookResumeReconcilesEveryBatchBeforeLoadingNewSnapshot`，比对阻断引用、补偿状态与码、原子写入、冻结结果复用和再次恢复无重跑。
- [x] 2.6 分组、筛选、进入和返回使用可比较的规范范围，标题和详情只负责展示。用 `TestNarrowReviewAndLateRunStayBoundToTheDeclaration`、插件与信任用例核对多范围刷新、行消失、无条件事件、窄屏文案和按引用执行操作。

## 3. Plan 指令与稳定来源

- [x] 3.1 同步切换领域模式、上下文、公共采样来源和两家适配器及其旧测试调用。通过检索和 `go list` 核对唯一原文、单向依赖、无可单独设置的采样文案或额外历史读取，确认压缩关注点接口未动。
- [x] 3.2 通过 `TestPlanModeStableSourcesAndCatalog`、`TestCacheSourceChangeMatrix` 和 `TestPlanModeHostDiagnostics` 对照独立摘要、估算、默认字段省略、profile revision、目录证据及项目和技能顺序。比较返回默认模式后稳定来源。
- [x] 3.3 用两家 `TestExecNativeResultsRestoreExactly` 和现有 WebSocket 用例对照完整请求、原生项配对、工具顺序、marker、TTL 与 thread key。分别验证连接复用后缀、重连全量和摘要重置行为，保留六份固定请求。
- [x] 3.4 验证 Stop 与同一 Plan 操作的压缩续轮、批准后新 default 操作及恢复后显式重选三条路径。沿用 `TestPlanModeCompactionAndRestore` 和 `TestPlanCompactionSeparatesSummaryFromOrdinaryWindowPolicy`。在 `TestAutomaticCompactionRealProvidersAndResume` 补一条 Anthropic Plan 输入触发自动摘要后仍按 Plan 采样的对照，核对已提交的压缩记录和窗口替换。

## 4. 独立验收与交接

- [x] 4.1 回写总体架构的中间层依赖、Hook 语法与稳定来源，核对踩坑记录、两份路线图、测试路径与实际 record 名称。将 G18 净行数代入独立门槛，确认 G19 负责的工具 API 与增量规格未变化。
- [x] 4.2 执行 `openspec validate --all --strict`、`git diff --check`、`make branch-check`、`make test-ratio`、`make verify` 和原生 macOS `make smoke`。记录终端恢复、测试增量成本和未覆盖边界。若 G19 已完成则汇总路线图的联合回归，否则交接六份固定请求与 Hook 证据，保留阶段待验状态。
