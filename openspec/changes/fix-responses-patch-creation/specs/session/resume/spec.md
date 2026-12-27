## ADDED Requirements

### Requirement: Recovery honors nonexecuted batches and exclusive creation

所有恢复入口 SHALL 从同一已校验前缀重建只创建调用归属、原生配对、样本顺序、当轮已占用调用 ID、未执行组计数和实际用量。检查点、压缩、分支和中断不能把已配对的未执行组变为待执行调用或待纠错新请求。恢复只按已有中断规则在本地闭合未结束的 turn，保留已确认的原生条目。仅新的用户请求可继续，不能从旧历史恢复审批授权或完整 Read 证据。

对已接纳的只创建调用，MUST 复用现有 Write 的批准前、执行前、结果不确定和结果已保存等恢复语义，并按真实调用类型补齐唯一缺失的 output。不检查磁盘推断是否创建，不重放 Hook、审批或写入。有效前缀上存在身份、输入、来源、计数、反馈或结果不一致时，在任何修改前拒绝。

#### Scenario: Crash after pairing and before the correction
- **WHEN** 首次或第二次整批未执行事实已完整提交，尚无后续请求或终态时进程退出
- **THEN** 恢复不主动发请求或产生工具结果，不把这批显示为成功或用户拒绝，多次恢复只闭合中断一次

#### Scenario: Preserve uncertainty and the original output kind
- **WHEN** 只创建执行已接受但结果缺失，或结果已确认但对应的原生 output 尚未提交
- **THEN** 前者按不确定状态配对，后者只补原冻结结果，两者都匹配原生调用且不触碰目标文件
