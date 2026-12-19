## 1. 固定删除范围和成本

- [x] 1.1 按[设计](design.md)核对受控及新增 Go 文件、平台与 build tag、隐式接口、构造与装配。记录全工作树检索和三组 `go list -deps -test ./...` 证据。确认旧策略仅有任务测试消费者、其余入口没有调用者，发现新增生产用途则先修订方案。
- [x] 1.2 核对 `ApprovalPolicy.Decide`、`CapabilityID.Valid`、`Exclusive`、`RequiresApproval` 和双协议真实目录。记录 `make test-ratio` 起点、预计净成本及 `f96e6bc7` 的两家默认和 Plan 请求，确认独立通过条件。

## 2. 在删除前迁移权限断言

- [x] 2.1 精简 `taskTestInvocation` 的未用分支。复用任务详情表覆盖非空无说明输入。运行 `TestTaskFacadeInputsStrictAndBounded`、`TestTaskDetailsPreserveFacadeAndFrozenResult`、`TestTaskCapDoesNotExhaustFollowingRead`，确认两家原始输入、中文详情、失败内容隔离、无说明省略及预算断言完整。
- [x] 2.2 在 `TestTaskResultsAreCompleteBoundedAndRequireAdmission` 验证生产默认允许、Plan 准入和无效调用拒绝。保留独占、无需批准、拒绝普通只读执行、调用身份、成功确认与失败无更新断言。确认不再调用旧策略。
- [x] 2.3 将原拒绝测试替身收窄为只覆盖一个指定的 Provider call ID 及分类，其余走生产默认策略。保留 `TestPlanModeRejectsPreparedMutationBeforeAnyCallIsRecorded` 原有授权条件和全套断言，加入默认模式先允许 Read 再拒绝 Write 的同输入对照。核对故障码、整组丢弃、无部分日志、无执行或伪造输出。
- [x] 2.4 保留已就绪任务直接拒绝和内容标记断言。在 `TestTaskIsExclusiveWithoutApprovalHookOrGrantAuthority` 走完整 Runtime 回合，验证同组两项就绪、首项成功、次项 `PolicyAsk` 在执行入口转为 `denied / permission_denied`。核对一次有序输出提交、两项身份、仅首项执行与通知、状态和来源不变、无 Hook 或批准。区分预算与预检失败。
- [x] 2.5 在 `TestTaskReplayEnforcesExclusiveNoApprovalAndNoHookGrammar` 覆盖开始前拒绝的合法结果。在 `TestTaskProgressUsesActualResultPrefixAcrossReplacementsAndFailedTurns` 增补拒绝后已配对的投影和来源序号对照，保留预算失败断言。用 `TestTaskRecoveryUsesCommittedResultAndNeverRepeatsCompensation` 检查重复恢复。记录各自实际覆盖范围并复测净行数。

## 3. 删除 API 并校准说明

- [x] 3.1 移除 `ReadOnlyPolicy`、`NewReadOnlyPolicy`、附属方法、`ParseCapabilityID`、`CapabilityMismatchError` 和无用导入。用全工作树 Go 检索验证四个标识符零引用，逐项对照第 1 节的在用逻辑没有改动。
- [x] 3.2 以实际增减核对独立比例和 `make test-ratio`。运行三组平台包图检查，在独立临时目录交叉编译 Linux、Windows 的 tool、runtime、session 和 app 测试包，明确区分编译通过与原生执行。
- [x] 3.3 更正默认策略注释和工具系统 5.5、5.7、13.1 节。对照七项默认允许、三项候选批准、五项独占以及拒绝分界，确认正式审批不前移、无效配置不放行，历史归档不修改。

## 4. 独立验收和阶段交接

- [x] 4.1 运行授权、交互、双协议任务采样和 `TestExecNativeResultsRestoreExactly`。核对默认十项与 Plan 七项、历史变更调用仍可恢复、当次模式限制、完整规范请求、配对、指纹及拒绝输出。保留所有 golden 和当前 Session fixture。
- [x] 4.2 执行 `openspec validate --all --strict`、`git diff --check`、`make branch-check`、`make verify` 和原生 macOS `make smoke`。记录成本、平台、终端恢复和独立验收，回写两份路线图并核对踩坑与测试引用。若 G18 已完成则汇总路线图的联合回归，否则交接权限与配对证据，保留阶段待验状态。
