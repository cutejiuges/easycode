## MODIFIED Requirements

### Requirement: Tool preview budgets have explicit units and deterministic allocation

系统 SHALL 计量最终模型 preview 的 UTF-8 bytes，包含行号、结果说明、省略提示和 artifact 引用。Read/Exec/ReadArtifact 单次上限为 256 KiB、Glob/Grep/MCP 为 64 KiB、Skill 为 128 KiB、Agent 为 32 KiB，每 sample 总上限 512 KiB、每 turn 总上限 2 MiB。Patch/Write 返回紧凑摘要且服从累计额度。task.progress 的成功 preview SHALL 仅为固定英文计数确认，最多 1 KiB，不回显任务正文、activeForm 或 explanation，沿同一每 call 1 KiB 安全预留及累计额度分配，不建立额外正文预算。计数不是 token window 或完整网络请求大小；实际序列化膨胀 MUST 仍经过 Provider 编译及既有请求检查。

分配 SHALL 按 call index 与已冻结结果计费，为当前 sample 后续 calls 和本 turn 剩余 64-call 上限位置各保留每项 1 KiB 安全结果空间；两者分别约束 sample/turn 剩余额度，不重复扣费。当前 allowance 为单次上限、sample 扣除后续预留的余额、turn 扣除后续预留的余额中的最小值。加减 MUST 检测溢出/下溢；并行完成时间不能改变分配。预算只处理新结果，同轮追加不重置，已 durable 结果不能重新裁剪。

#### Scenario: Bound parallel aggregate output
- **WHEN** 多个只读调用完成顺序不同且各自原始结果都接近单次上限
- **THEN** 相同输入与保存可用性得到同一预算结果，最终 sample previews 合计不超过 512 KiB且按原 call index 提交

#### Scenario: Count the entire preview
- **WHEN** 正文恰好占满 allowance 而还需加入 artifact 引用与省略提示
- **THEN** 正文让出提示空间，最终 bytes 不超限，不能只计正文

#### Scenario: Keep steering in the same budget
- **WHEN** 同 turn 安全点提交两条追加输入后继续工具 sample
- **THEN** 原工具累计使用量保留，不因输入或 UI 操作重新获得 2 MiB

#### Scenario: Count a task confirmation in the existing ledger
- **WHEN** 任务更新与其他工具在同一 sample/turn 生成结果
- **THEN** 固定英文确认计入原 sample 512 KiB、turn 2 MiB 和原 call index 分配，任务状态或 UI 折叠不会重新获得额度



Task 的最多 1 KiB SHALL 仅为该能力最终模型 preview 的单次 cap，不是完整规范 metadata 的大小，也不表示 sample/turn 的全局正文额度已经耗尽。额度查询、初始结果预算、reserve/freeze/finalize、恢复验证 SHALL 使用同一能力 cap 和安全结果预留口径；完整规范 TaskUpdate 仍单独受 64 KiB 及实际 record/native 编码上限限制，不按 1 KiB 裁剪 metadata。全局正文耗尽只由累计池和后续安全预留判断，MUST NOT 因当前 Task 局部 allowance 恰好等于 1 KiB 而提前终止仍有正文额度的 turn 或拒绝后续 Read。

#### Scenario: Do not mistake a small task cap for global exhaustion
- **WHEN** 健康预算中 Task 的局部 allowance 因单次 cap 为 1 KiB，而 sample/turn 累计池仍有充足正文，随后同组包含 Read
- **THEN** 任务成功确认完整计费且只推进一次调用，BodyExhausted 为 false，后续 Read 仍取得按其自身 cap 与原累计池分配的正文额度，不提前结束 turn

#### Scenario: Validate a frozen task budget with the same cap everywhere
- **WHEN** 相同成功或失败任务结果分别经过初始预算、reserve、freeze/finalize、持久化和离线恢复
- **THEN** 所有阶段认定同一 1 KiB preview cap、原 allowance/actual bytes 及唯一扣账事实；错误恢复 allowance 或以完整 metadata bytes 冒充 preview 用量必须拒绝

### Requirement: A capability has one preview ceiling across result boundaries

每项当前工具的模型预览静态上限 SHALL 对初始化、在线分配、最终冻结和已保存结果校验一致。按 UTF-8 bytes 计，Read、ReadArtifact、Patch、Write、Exec 上限为 256 KiB，Glob、Grep、MCP 为 64 KiB，Skill、Question 为 128 KiB，Agent 为 32 KiB，Task 为 1 KiB。更小的动态额度和工具语义约束仍然有效。未知能力、超静态上限的冻结额度或超出额度的实际字节 MUST 被拒绝，不得使用通用额度掩盖冲突。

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

#### Scenario: Share the budget with a long service result
- **WHEN** MCP 前有已冻结的调用，后面还有未执行调用，本次剩余分配低于 64 KiB
- **THEN** 按后续每次 1 KiB 预留后使用较小额度，实际预览、说明和引用都计费，仍受 sample 512 KiB 和 turn 2 MiB 约束

## ADDED Requirements

### Requirement: An agent result consumes its original parent allowance once

委派 SHALL 在父原位置冻结动态额度与原始字节数。超额的成功正文必须为 LF 和 `[truncated]` 留位后取最大完整 UTF-8 前缀。标记计入预览，状态为 shortened。未超额正文逐字保留。子工具使用独立账本，不借用父额度。完整子凭据的结果沿用原额度和预算原因，缺证据的安全补偿遵循 recovery 约束。

#### Scenario: Clip a multibyte answer fairly
- **WHEN** 动态额度小于 32 KiB 且截点落在汉字中间
- **THEN** 返回合法 UTF-8 及单个截断提示，不超过 allowance，不侵占后续安全空间，不回传可读子 artifact

#### Scenario: Reinstall a receipt
- **WHEN** 子成功预览已冻结，父结果尚未落盘
- **THEN** 原字节、原因、额度和分项统计全部保持，只对父最终预览记一次实际字节，禁止用恢复额度再次裁剪

#### Scenario: Refuse exhausted parent preview before launch
- **WHEN** 轮到委派位置时父预览正文额度已耗尽，只有安全终态空间
- **THEN** 原位置为 `result_budget_exceeded`，不创建子身份或产生额外采样。禁止把局部预览上限误判为全局耗尽
