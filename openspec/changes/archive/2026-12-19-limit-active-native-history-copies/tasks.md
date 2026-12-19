## 1. 固定基线与采纳条件

- [x] 1.1 按[测量设计](design.md)记录实际提交、环境、输入和驱动，先跑 `make test-ratio`，核对 Go 比例及脚本预算，确认未改生产代码即可复现两家合法窗口。
- [x] 1.2 复用双协议合法历史与工具证据，分别准备无压缩、固定摘要后缀扩大归档前缀、固定前缀扩大后缀和连续压缩。确认可采样、可压缩和有待配对调用各用合法末态，记录真实来源与修订。
- [x] 1.3 在 `7599be2b` 的现有入口计数基础上，分离普通读取、反复压缩预检、实际压缩和恢复。记录各自归档及活动克隆、时序重验、B/op、allocs/op、ns/op 与常驻内存。确认不把应用总次数当作归档条目数，无前缀相关成本则先修订提案。

## 2. 建立唯一的序列分界

- [x] 2.1 从 `native_sequence.go` 提取可冻结的前驱、位置、资格和身份事实，保留 `observe` 规则和错误顺序。对照完整序列验证跨边界重复 InputID、TurnID、RunID 及非法 Stop、steering、异步位置仍失败。
- [x] 2.2 为三组身份统一前缀和局部查询，覆盖 `acceptInputs`、`acceptSessionStart` 和 `acceptAsyncContext`。核对失败、重复预览及 Discard 不消耗身份，同一个新 ID 可重新合法准备，已归档 ID 仍被拒绝。
- [x] 2.3 在 `native_history.go` 区分完整与活动校验起点。保留 `TestProjectHistoryConcurrentCommitReturnsCompleteSnapshots` 作为完整投影对照，另在既有 checkpoint 样本中捕获旧活动窗口，受控发布后再读取两份。核对绝对分界、相对 Offset、修订公式、溢出、可写值隔离及缺失或错配分界拒绝。

## 3. 在线安装与恢复重建

- [x] 3.1 让两家 `compaction.go` 和 `compaction_workflow.go` 只从 Run 的同一次完整验证产生来源与可移交状态。核对预检无发布、来源变化不打开流、待配对调用不能压缩、仅有补充无法再次压缩。
- [x] 3.2 将安装准备移至返回 prepared 之前，测试侧直接生成 checkpoint 也走同一来源验证。核对 `TestCheckpointWindowAndRestoredRequest` 及 `TestPostCompactRecoverySyncFailureKeepsCommittedCheckpoint`，区分接纳前丢弃、不确定写入、成功 Sync 后迟到取消及后续失败，不重复安装或撤销完成记录。
- [x] 3.3 在 `native_replay.go` 单次正向回放，仅在合法完成记录处移交新增身份，成功后冻结最新前缀。以连续安装、失败来源和后续新增身份核对无重计。复用 `TestIncrementalReplayPreservesNativeValidationPrecedence`、`TestTaskCheckpointFixedSourcesAndReadOnlyPreview`、`TestTaskCheckpointForgeryRejectsBeforeRepairAndNetwork` 验证首错、取消、完整预览及坏前缀拒绝。

## 4. 迁移两家日常读路径

- [x] 4.1 让两家 `samplingHistory` 向 `openSamplingPlan` 一次交付已验证窗口和真实前驱。复用 `TestSessionStartNativeContextRetainsToolContinuationAndCache`，覆盖空后缀、仅补充、合法续采样与非法重复采样。
- [x] 4.2 将 `NativeInputPreparation` 的验证入口改为携带分界的窗口。输入与 Stop 只复制活动范围，以 `TestSteeringInputsPreviewCommitRestoreAndRequestEquivalence` 和 `TestStopNativeContinuationCommitsBothSourcesAndRestoresExactly` 核对体量修订与请求预览前后一致。
- [x] 4.3 迁移激活、压缩补充和异步扩展，核对相邻输入、补充来源、组合顺序与唯一 resolution。复用 `TestAutomaticCompactionRealProvidersAndResume` 和 `TestSessionStartCompactPrecedesFrozenStopContinuation` 检查旧候选先丢弃、只领取一次、按原字节重建、补充的两种预览互相独立、超限按原约定归还或交付。
- [x] 4.4 在两家真实 `PrepareToolOutputPreflight` 与 `PrepareToolOutputs` 入口验证读写准入。复用 `TestTaskNativeResultsRestoreExactly` 及既有问卷用例，在分界后同组调用中核对预检独立、错误 ID 或错序拒绝、失败后按原序可提交。不能仅调用内部条目构造函数。
- [x] 4.5 核查剩余 `Snapshot`、`Entries`、`EntriesFrom` 与 `ActiveSnapshot` 调用者，逐一解释完整查询、历史样本和压缩的保留理由，清理无消费者的辅助入口，确认 `ProjectContextWindow` 不引入第二次捕获。

## 5. 独立验收与联合交接

- [x] 5.1 核对两家恢复、推理与任务缓存用例和 `TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests`。比较同历史完整逻辑请求、原生顺序、opaque 字段、摘要和普通 usage、fingerprint。另核对失败压缩后 WebSocket 全量发送、恢复重置原因与 Anthropic TTL。
- [x] 5.2 运行 `TestPlannerBudgetBoundaryAndOverLimit`、`TestPlannerCacheFingerprintIgnoresVolatileInputAndSecrets` 及 `TestInChatResumePreservesCanonicalProviderContinuation`，确认摘要只计一次，窗口体量、估算、预算决策与恢复语义一致。
- [x] 5.3 用相同驱动完成主路径五对比较，按[增量规格](specs/provider/native-history-persistence/spec.md)核对零归档复制与重验、分配下降。计入预检次数、常驻表、重建和压缩摊销，按设计记录采纳或撤回依据，未满足的要求不得勾选。
- [x] 5.4 完成必要的并发验证、`make branch-check`、`make verify`、`make smoke`、`openspec validate --all --strict` 与 `git diff --check`，核对架构、治理路线图、产品状态与踩坑记录。只保留简短验收和未覆盖范围，交付历史、分包、基线与预期。若 G17 已先完成，按[阶段约定](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)执行并记录两项联合回归。
