## 1. 固定拒绝边界

- [x] 1.1 在 G05、G07 验收后核对真实结果交接和 `session/jsonl-store`，记录 `make test-ratio`。沿 `validationInvocation` 和各输入构造器核对十项能力的隐含约束，每项标明独立字段或真实证据的归属。
- [x] 1.2 复用 `TestInvalidTaskResultWithValidChecksumFailsBeforeTailRepair`、`TestLoaderRepairsWholeTrailingIncompleteBatch` 和 `TestLoadSemanticFailureWithTornTailDoesNotMutate`，分别核对非法完整行无修尾、合法残批按批修复和已提交关联损坏不变更 journal。
- [x] 1.3 用正确 checksum、合法不同模式和空匹配的 Grep 结果做最小正反对照。确认现有拒绝位置或复现错配，记录独立解码、完整回放、元数据回放和实际修尾的不同预期。

## 2. 将完整行验证从调用构造中分离

- [x] 2.1 集中校验当前 payload 的强类型联合、wire、公共标量、预算与 Pre 段。用 `TestTaskPayloadsRejectUnknownMissingNullAndMixedUnions` 和 `TestCurrentFixtureRejectsUnsupportedShapeReadOnly` 核对严格解码，不引入不完整的 `InvocationResult`。 直接传入未经解码的冲突 payload 验证 `Domain` 不会绕过联合和输入检查，检查没有引入逐工具注册表或反向依赖。
- [x] 2.2 拆出 Read 区间与搜索类 metadata 的纯转换，并共用冻结可见性和搜索保存检查。先验证 Grep 的 `content` 携带非零 `count` 时是否被静默归零，再确保这种冲突、区间越界、隐藏匹配或描述符错流在完整行被拒绝，合法单行无需 ready 可解码。
- [x] 2.3 迁移 Patch、Write 与 Exec 的路径、数量、状态、退出信息和双流保存校验。以合法双 wire Patch 和损坏的完整记录核对原有拒绝条件及 thread、invocation 归属，确保不创建占位文件或命令输入。
- [x] 2.4 拆分 Skill、ReadArtifact 的行内输入、附件和页面约束，保留引用授权检查。用 `TestLocalSkillToolAndExplicitInputRestoreBothProviders` 和 `TestArtifactResumeKeepsNativeRequestAndReadOnlyHistory` 核对只读恢复、附件及引用内容。
- [x] 2.5 让 Task 直接验证行内输入、更新和固定确认，复用 Question 形状检查，保留完整记录预检。用 `TestTaskResultMetadataRemainsCompleteBeyondConfirmationCap`、`TestQuestionRecoveryNeverReasksAndRetainsFrozenAnswers` 核对无截断及非成功无已应用状态。

## 3. 统一真实调用的关联检查

- [x] 3.1 让 `Domain` 和在线冻结复用真实输入规则。核对 Read 区间、Grep 模式、Skill 和 ReadArtifact 输入、Question 指纹、Task profile 与更新、Patch 替换数、Write 路径与成功计数、Exec 目录。删除重复 Write 判断，确认 1.3 的错配只在真实关联层失败。
- [x] 3.2 按原始或已选输入保留 `InputResultEvidence` 的门禁、执行和恢复检查。用 `TestInputRewriteBothProvidersRealEffectsAndOfflineRestore`、`TestPreRewriteRecoveryFromFixedCrashCutsNeverRerunsAndPreservesFrozenBytes` 验证拒绝、改参及中断均不串用输入、重问或重做。
- [x] 3.3 删除 `validationInvocation`、Task 的回流及各类伪造参数。检索生产代码确认无 `payload-validation`、`validation-old` 或等价占位构造，复查真实 draft、摘要和直接构造 payload 的校验没有绕过或重复业务判断。
- [x] 3.4 复用 `TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 的 invalid-result 分支与只读路径的实际材料，验证原调用可信但候选错配时分别保留不确定结果和有界错误，错误引用不授权、不发布覆盖证据，落盘坏记录不能借此通过。

## 4. 独立验收与交接

- [x] 4.1 以 `TestCurrentFixtureCanonicalBytesStayStable`、`TestTaskRecoveryUsesCommittedResultAndNeverRepeatsCompensation` 与双 Provider 恢复入口对照合法字节、原生顺序及指纹。核对关联损坏先于投影与修尾失败，完整和元数据入口给出相同结论。 复核 `TestFileCurrentFixturesRejectBeforeRepairAndNeverReadSources` 及 `TestPostCachedFactsRejectChangedInputAndForgedResult`，确认恢复不访问来源，缓存重入仍校验摘要。
- [x] 4.2 执行 `make branch-check`、`openspec validate --all --strict`、`make verify` 与原生 macOS `make smoke`，复核架构边界、PTY 恢复、耗时及预算。确认未改 fixture、脚本预算和动态计费规则。
- [x] 4.3 回写简短验收、架构、路线图与适用的踩坑记录，标明实际拒绝边界和 G16 共用的 Tool 入口。若 G16 已验收，按第三阶段路线图一并完成联合回归，记录实际覆盖和未验证范围。
