## MODIFIED Requirements

### Requirement: Patch calls are exclusive and results remain ordered

`fs.patch` SHALL 使用 `exclusive` 调度语义。同一 sample 中按 call index 连续的 `parallel_read` 可以有界并行；每个 Patch 的候选准备与审批只在其前序批次结果durable后开始，获批后独占执行，其后调用必须等待该 Patch terminal result。审批 SHALL 按 Patch call index 串行判定，仅需人工回应的候选呈现审批。单次受托批准只覆盖当前 invocation、最终候选 fingerprint 和完整 diff，不能替代 base evidence 重验。任何 Patch executor 都不得在匹配的 allow fact 和 execution started 分别成功 Sync 前启动。

拒绝、冲突、取消或普通 patch error只占据自己的固定 call slot，除 `abort` 或 poisoned 状态外不得取消独立 sibling。全部 results 与 Provider-native outputs仍按原 call index durable和提交，实际完成时间与用户响应时间不得改变顺序。

#### Scenario: Place a patch between read batches
- **WHEN** 一个sample依次包含Read、Grep、Patch、Read
- **THEN**前两个只读调用可并行，Patch在它们完成后独占执行，最后一个Read在Patch结束后执行
- **THEN**四个results和outputs仍按原call index提交

#### Scenario: Deny one patch without cancelling siblings
- **WHEN** 用户或同步 PermissionRequest 拒绝 sample 中的一个 Patch 且没有中断 turn
- **THEN**该 slot 获得 denied result，其他已允许调用按调度边界继续

#### Scenario: Revalidate each delegated patch
- **WHEN** 同一 sample 的首个 Patch 获得受托单次批准，执行前目标已变化，后续 Patch 仍需独立审批
- **THEN** 首项按原冲突规则收口，不覆盖新内容。后项重新准备完整候选并独立判定，不继承首项批准
