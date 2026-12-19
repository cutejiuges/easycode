## ADDED Requirements

### Requirement: Local invocation identities are unique in the admitted thread history

系统 SHALL 在同一线程可见的全部已提交工具就绪事实之间保证本地 `InvocationID` 唯一，覆盖已配对、拒绝、取消、失败、压缩前及从父线程继承的调用。新的调用批次 MUST 在提交原生采样、用量及任一就绪事实前整体检查本地身份。候选冲突不得通过重抽、改写原调用或只接纳部分调用解决。Provider 调用 ID 的唯一性仍限于同一回合。

#### Scenario: Reject a repeated local identity before the ready batch

- **WHEN** 合法工具采样中任一位置的本地 ID 与组内较早候选或任一历史就绪事实相同
- **THEN** 以既有 `turn_failed` 本地失败分类拒绝整组，保留已提交输入和先前历史，本组没有原生提交、用量记录、就绪事件、工具侧审批、检查及执行。保留真实的模型请求尝试及已产生的临时展示，不能将未提交采样计入累计用量
- **THEN** 写入健康且允许封存时只追加一次回合失败。写入不确定时禁止重试。该次采样的展示不得被解析为已提交

#### Scenario: Keep the two identity domains independent

- **WHEN** 不同回合复用同一 Provider 调用 ID 且本地 ID 不同
- **THEN** 两个合法调用分别按自己的回合、采样与位置完成配对。历史及恢复结果保持可区分
- **WHEN** 同一回合复用 Provider 调用 ID
- **THEN** 保持既有协议拒绝，在为冲突组生成本地身份前失败

#### Scenario: Discard unadmitted identities

- **WHEN** 一个候选 ID 首次出现于整组被拒绝的样本，在可继续的下一回合再次生成，且此前没有任何已提交调用占用该 ID
- **THEN** 不因上次未提交的候选而拒绝。既有已提交调用的占用状态保持不变

#### Scenario: Keep committed identities across a failed installation

- **WHEN** 合法就绪批次已经持久化，但历史安装、来源绑定或展示投影随后失败
- **THEN** 当前实例停止，不重提样本、不执行工具。重开后所有真实就绪身份均已占用。没有注册可选观察者时，冲突仍在持久化前被拒绝
- **WHEN** 原批次的持久化结果无法确认
- **THEN** 不猜测成功或失败，不重抽身份也不再次提交。经重新独占加载后仅根据验证通过的实际前缀判重
