## ADDED Requirements

### Requirement: An interrupted MCP call closes from confirmed local facts

恢复 MUST 先持有现有独占租约，只从已确认批次决定缺口。禁止读取 MCP 声明、准备缓存及服务目录，不能下载、连接、重发、重问、恢复启动信任、工具选择或共享资格。无决定的 ready 以 `session_interrupted_before_approval` 取消。已允许而未 started 以 `session_interrupted_before_execution` 取消。started 未有结果一律 `outcome_uncertain`。已有结果保留冻结字节、预算和保存引用，按原顺序补齐仅缺失的配对。已配对只补缺失的失败终态，保留既有不确定性。确认过的未执行组不产生可重试工作。拒绝或中止与结果缺少同批配对必须视为损坏。

#### Scenario: Recover before possible execution
- **WHEN** 在询问前或本次允许后、执行接纳前发生中断
- **THEN** 分别保存对应阶段的取消结果，补齐配对和失败终态，重复恢复不再追加

#### Scenario: Preserve uncertainty through the output boundary
- **WHEN** 一个调用已 started 却无结果，另一个同组结果已确认
- **THEN** 仅补偿缺失结果，复用已有结果，一次性配对并保留不确定失败，任何服务都不会收到请求

#### Scenario: Restore a closed batch without service configuration
- **WHEN** 原生配对已保存，来源文件和原服务均不存在
- **THEN** 只按证据核验或补未关闭的回合，不改写历史，当前实例从未连接、未授权开始

#### Scenario: Ignore progress and later selections during recovery
- **WHEN** 服务已报告进度等于总量，只有 started 已确认而没有结果，恢复时同名包或脚本已更换
- **THEN** 仍结算一次 outcome_uncertain，不能从进度或新版本推断成功。连续两次恢复无重发、无额外记录，也不触发新的准备或共享
