## ADDED Requirements

### Requirement: Replay preserves the local invocation scope of the committed prefix

完整与元数据回放 SHALL 对相同已提交前缀执行相同的本地身份唯一性校验。恢复后继续调用 MUST 继承所有已验证的就绪身份，包括缺少结果、随后被本地补偿以及处于非活动历史窗口的调用。身份只由就绪事实建立，后续结果和补偿不得再次登记为新调用。

#### Scenario: Continue after restoring an unfinished call

- **WHEN** 已有 `tool_call_ready` 而结果或输出尚不完整，恢复完成必要补偿后新采样生成相同本地 ID
- **THEN** 该调用仍受历史约束。重复打开线程不追加重复结果，不因补偿改变调用身份或授权

#### Scenario: Preserve inherited identities through branching

- **WHEN** 历史分支包含父线程的一段已提交历史
- **THEN** 只继承该段及其祖先实际包含的调用，不能重用继承段中的 ID。未复制的父线程后缀和其他独立线程不参与判重

#### Scenario: Bind activation to the target before the first online sample

- **WHEN** 已验证的分支第一次激活，尚未关闭重开，其继承部分包含已压缩或先前被拒绝的工具调用
- **THEN** 首次在线采样和随后重开使用相同身份范围。目标不能将继承的同名调用当作新调用，也不能凭继承的身份取得来源线程的输出访问权
- **WHEN** 分支准备在接管前取消，来源继续使用，或用户新建独立根
- **THEN** 来源保有原有全部占用，已准备的目标不能改变来源。新根没有来自来源的身份占用

#### Scenario: Reject a duplicate committed prefix consistently

- **WHEN** 日志的两个完整就绪批次复用同一本地 ID，或同一完整批次内复用
- **THEN** 两类回放都拒绝为损坏，不进入修复、写入或工具执行。只有未提交的可修复尾部不构成身份占用。被取消的回放不能交付部分身份集合
