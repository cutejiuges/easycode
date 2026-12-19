## Why

生产装配使用 `ApprovalPolicy`，旧 `ReadOnlyPolicy` 只被一个测试引用，且会拒绝 Plan 实际支持的问答和任务更新。工具包还暴露两个没有调用方的能力辅助入口，现有说明容易把目录可见性、默认权限和独占调度混为一谈。

## What Changes

- **BREAKING** 删除 `internal/tool` 的 `ReadOnlyPolicy`、`NewReadOnlyPolicy`、`ParseCapabilityID`、`CapabilityMismatchError` 及仅服务这些入口的实现。保留强类型能力校验、实际装配的策略接口和可注入的拒绝路径。
- 明确 Plan 声明与采样限制、默认策略分类、候选审批、独占执行各自的判断依据。采样预检只拦截明确拒绝，不能凭内部分类触发审批。保持两家十项完整目录、七项 Plan 目录及原生恢复契约。
- 任务用例验证真实默认策略和模式准入。区分 Plan 过滤、后项明确拒绝导致整批不提交，以及任务已就绪但未获允许时的有序配对和投影。用真实回合路径验证两项任务中仅首项生效，沿用本地模拟会话。
- 纠正工具系统文档和默认策略注释，删除前后检查各平台引用、接口实现、装配和测试规模。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/invocation-loop` 明确应用默认绑定的调用分类、模式筛选与独占调度的独立性，以及任务调用在采样前置检查和持久化后被拒绝时各自的结果。

## Impact

- 路线图 G19 依赖已归档的 G10。生产改动限于 `internal/tool/tool.go` 中的上述导出入口及相关注释。调整 `internal/tool` 的任务测试、`internal/runtime` 的模式拒绝及任务用例、`internal/session` 的任务回放断言和[工具系统说明](../../../../docs/architecture/tool-system.md)。按实际用例成本核算全仓比例。
- 对照 [Plan 模式](../../../specs/runtime/plan-mode/spec.md)、[工具审批](../../../specs/tool/approval/spec.md)和[任务进度](../../../specs/tool/task-progress/spec.md)。不改策略决策、工具 schema、调用记录、预算、Hook 或 Provider 绑定。
- 与 G18 共用阶段起点的双协议固定样本，各自独立验证。G19 不迁移指令、改变声明内容或接管 Hook 的能力集合。
