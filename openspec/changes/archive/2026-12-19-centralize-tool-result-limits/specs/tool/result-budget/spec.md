## ADDED Requirements

### Requirement: A capability has one preview ceiling across result boundaries

每项当前工具的模型预览静态上限 SHALL 对初始化、在线分配、最终冻结和已保存结果校验一致。按 UTF-8 bytes 计，Read、ReadArtifact、Patch、Write、Exec 上限为 256 KiB，Glob、Grep 为 64 KiB，Skill、Question 为 128 KiB，Task 为 1 KiB。更小的动态额度和工具语义约束仍然有效。未知能力、超静态上限的冻结额度或超出额度的实际字节 MUST 被拒绝，不得使用通用额度掩盖冲突。

#### Scenario: Identical byte counts serve different purposes
- **WHEN** ReadArtifact 受单页读取限制，或工具还有执行捕获、保存和显示限制
- **THEN** 这些限制仍按各自的单位和语义生效，不替代该能力的模型预览上限，也不扩大允许读取或展示的内容

#### Scenario: A locally capped result leaves room for the next call
- **WHEN** Task 或搜索结果先达到本工具的上限，样本和回合仍有正文空间
- **THEN** 只按已确认的实际字节计费，后续 Read 依照其自身上限和剩余额度分配，不因前一个工具达到局部上限而判定全局耗尽

#### Scenario: A frozen allowance exceeds the capability ceiling
- **WHEN** Skill 结果正文很短，但冻结的基础额度超过 128 KiB，或所声明能力未知
- **THEN** 拒绝该结果，不接受通用上限内的越界元数据，不静默裁剪或重写

#### Scenario: A larger capture limit does not expand the approved command result
- **WHEN** Exec 已预留同步反馈空间，选中输入还需要完整改参说明
- **THEN** 候选及其审批指纹绑定扣除预留和说明后的实际正文额度。完整说明与正文合计不超过基础额度，捕获上限、未使用的反馈额度均不能扩大已冻结预览

### Requirement: Live allocations and recovery use distinct budget evidence

在线工具组 SHALL 由本回合账本按原调用顺序给出可用额度。已有预留的调用只使用自身票据的基础额度，禁止重复分配、跨调用借用或因缺失账本退回静态值。回放 SHALL 使用已提交的实际字节核对累计约束及适用的计划，不修改已存额度、正文与反馈。恢复只为真正缺失的事实生成有界补偿，不取得新的在线额度。

#### Scenario: A live call lacks a valid allocation
- **WHEN** 在线组缺失本回合预算，或活动票据属于另一个调用，即使二者能力相同
- **THEN** 阻止依赖该额度的新执行、交互或结果写入，不以静态上限继续，也不消费其他调用的预留。若已有确定 started，保留该次执行及清理义务，不借预算故障回滚接纳

#### Scenario: Feedback and cancellation reuse the original allocation
- **WHEN** 已为同一调用预留反馈空间，或 Task 成功结果在 writer 接收前因取消改为取消结果
- **THEN** 复用原调用的额度，正文和各已确认反馈增量各计一次，未提交的候选不计费，未用预留不转成实际消耗

#### Scenario: Reopening a group with a committed result prefix
- **WHEN** 同组前几项结果已完整提交，记录使用较小的合法冻结额度或恢复补偿额度，后续调用缺少结果
- **THEN** 校验已保存额度及实际字节，保留正文、反馈和保存决定，按已记录事实重放累计使用量，只对缺失位置应用适用的恢复约束

#### Scenario: A synchronous feedback plan binds replay to the original reservation
- **WHEN** 已提交同步 Post 计划或存在适用的同步 Pre 预留，正文大小合法但冻结的基础额度与原序推导出的总额度减预留不一致
- **THEN** 拒绝冲突事实，不能改用普通单段记账。只有 Pre 预留时随结果结清，存在 Post 预案时要等终态，未选中的分支不计费

#### Scenario: Compensating a missing result preserves its planned base
- **WHEN** 中断时已保存 Post 计划但原结果缺失
- **THEN** 补偿沿用计划基础额度，实际预览含必要说明仍不超过 1 KiB。不得重新选择反馈、扩大额度或以当前配置重建计划。再次打开不会重复追加或扣费
