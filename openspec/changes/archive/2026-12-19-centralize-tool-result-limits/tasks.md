## 1. 证明预算入口与限额语义

- [x] 1.1 在 G07 验收后对照 `turn.go`、`tool_recovery.go` 及 `input_selection_helpers_test.go`、`artifact_commit_test.go`，列明真实账本、票据和无账本补偿路径，核对 Skill 空分支的可达性。执行 `make test-ratio` 并记录余量。
- [x] 1.2 复用 `TestResultBudgetOrderedReservationAndActualCharge` 及专用结果用例，以明确业务数值固定静态上限、动态缩小、UTF-8 实际字节和未知能力拒绝。区分 Skill 静态分支遗漏与真实可达故障。

## 2. 统一 Tool 静态规则

- [x] 2.1 在 `internal/tool/result_budget.go` 引入单一纯函数，覆盖十项当前能力并拒绝未知能力。让初始化与 `Allowance` 共用该规则，核对 Skill 和 Question 各自的常量来源及 Glob、Grep 默认保存状态。
- [x] 2.2 迁移 `InvocationResult.Validate`、`FinalizeResult` 和适用的专用校验，核对短正文配过大额度被拒绝。复查通用 metadata 校验、实际字节与上限的关系，确认没有第二份按能力分派的上限表。 验证 `BudgetRecovery` 与 `BudgetRejected` 的 1 KiB 是实际字节上限，保持无能力 metadata 的独立通用约束。
- [x] 2.3 检查 `ReadArtifact` 分页、搜索全文保存、Exec 候选指纹和反馈渲染的独立限制。用已有工具与 artifact 用例比较边界预览、截断说明、引用和候选，确认没有因统一上限而改变输入或存储规则。 核对 `model_output.go` 的组合上限及 domain 的 Post 计划验证仍在原边界，无反向依赖。

## 3. 收窄 Runtime 和恢复路径

- [x] 3.1 在 G07 的实际交接处移除仍存在的重复取值分支。以 `TestArtifactAuthorizationFollowsDurableResult` 等保留独立 Sync 证据，核对无账本在线组、同能力错票和已关闭票据不能发起新效果，恢复不会创建在线账本。
- [x] 3.2 复核只读、候选、问题与 Task 预检和三条结果路径。以 `TestTaskOutputPreflightRejectionPairsBudgetFailureAndKeepsPriorState`、`TestTaskResultAdmissionCancellationAndSyncProjection` 与 `TestQuestionAcceptedAnswerRetainsShutdownOwnerUntilSync` 核对候选零扣费、取消不换票和完整答案。
- [x] 3.3 用 `TestPreAndPostShareOneReservationAcrossActualRoute` 与 `TestPostEverySyncFailurePreservesRealResultAndStops` 验证改参说明、Pre 增量和选中 Post 共用原额度，重入及失败不重复计费、关闭或重开票据。 用设计中的固定数值或等价已有场景核对释放后的下一项额度，验证仅 Pre 与无匹配 Post 的关闭差异。
- [x] 3.4 用 `TestTaskCapDoesNotExhaustFollowingRead` 和 `TestTaskTurnBudgetExhaustionPairsFailureWithoutApplyingOrExecuting` 区分局部上限与全局耗尽，核对同轮跨 sample 余额和已接纳执行的配对。
- [x] 3.5 分别对照 `replay_tool.go` 的单段核账、仅 Pre、`post_hooks.go` 的有效计划。核对普通较小冻结额度保持原值、伪造的分段基础额度会被拒绝，末段与终态同批不重复计入。
- [x] 3.6 收敛 `tool_recovery.go` 两处忽略冻结错误的补偿，核对普通补偿与已有 Post 计划的不同基础额度。复用 `TestPreRewriteRecoveryFromFixedCrashCutsNeverRerunsAndPreservesFrozenBytes` 和 `TestReconcileToolTurnClosesCrashPointsWithoutExternalCalls`，验证含说明的安全结果上界、失败不提交、再次重开无新增结果。

## 4. 独立验收与交接

- [x] 4.1 复用 `TestFailureBothProvidersRealHookSandboxAndFrozenRestore`、`TestCachedProvidersSameThreadLiveAndRestoredCanonicalRequests` 核对双 Provider 恢复后的规范请求、原生顺序和缓存指纹。确认当前结果校验入口消费同一上限，无需 G15 提前提供接口，未增加反向依赖。
- [x] 4.2 执行 `make branch-check`、`openspec validate --all --strict`、`make verify` 与原生 macOS `make smoke`。核对实际 PTY 恢复、耗时、业务与测试净行数、脚本预算及未验证范围。
- [x] 4.3 回写简短验收、架构、治理路线图和适用的踩坑记录，注明 Skill 路径证据。若 G15 已验收，按第三阶段路线图完成三项联合回归，记录覆盖、故障次数、计费、恢复与回退结论。
