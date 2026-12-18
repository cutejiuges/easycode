## Why

G01–G03 修复了具体故障，但 Session 仍用 `active.stop`、`pendingCalls` 和 `outputs` 等字段的组合选择恢复路径。跨包交接时 `ReplayPlan` 允许同时填入三个互斥的指针，App 又在多个入口自行判定，新增一种合法中断位置很容易导致不同消费者理解不一。

## What Changes

- 将批次边界检查、受保护前缀的分派、活动回合迁移、历史收集与日志末尾的计划生成拆开。Session 只保留一套语义回放，完整与元数据入口按相同事实判定合法性。
- **BREAKING** 以 Session 生成、消费者只读的单一强类型回合恢复决定替换 `ReplayPlan.InterruptedTail`、`ToolRecovery`、`StopRecovery` 三个可独立赋值的字段。区分无活动回合、普通中断、当前工具组及 Stop，合法独立收尾义务可与主决策并存。保留现有普通、工具、Stop 三种结果类型，取消 App 装配和分派时对整个计划的重复复制。生产及所有平台的测试消费者在同一变更内迁移。
- 固定工具已配对、无调用异步续轮、Stop 反馈交付、分支与再次中断处的边界。没有活动回合时仍可有手动压缩后的激活检查或异步运行要结算。保留单 writer、当前补偿顺序和工具不确定性归因，不引入新的执行者。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/resume` 规定回放成功后 Session 对外提供互斥且带类型的回合恢复结论，区分并存的独立义务。所有调用方消费同一结论，元数据核对与完整回放共享主决策的合法性验证。

## Impact

基于 `1025697`。主要涉及 `internal/session/replay.go` 及输入、Stop、压缩、工具、分支回放的相邻文件，`internal/app/session_service.go`、`app.go`、`session_preview.go` 与 `picker_rewind.go`。同时核对 `session_branch.go` 的只读装配边界和 `internal/runtime` 的测试消费者。继续使用既有 Runtime 补偿入口。`session/jsonl-store` 的记录语法、`session/preview` 的显示与只读规则、Provider 请求和外部接口不变。无迁移、无新依赖。G08 独立负责上下文与取消检查，优先实施 G08 可固定重构的取消对照。
