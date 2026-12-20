## Why

[复审 R04](../../../../docs/roadmap/architecture-governance.md#复审后的治理计划) 中，[恢复服务](../../../../internal/app/session_service.go)逐项判断何时可能修改目标，[预览](../../../../internal/app/session_preview.go)和[历史分支](../../../../internal/app/picker_rewind.go)又各自列举不同子集。单独未结束的 SessionStart 在预览表达式中没有对应项，补偿意图与实际写入也必须分开处理。

## What Changes

- 保留唯一的 TurnRecovery 主结论，将独立收尾证据收进 ReplayPlan 私有状态。集中判断还有无工作及接管时应准备的事项。完整与元数据回放共享合法性判定。
- App 在具体接纳点调度工作，保持连续租约、Stop 预检、repair、候选移交、资源安装和最终清理顺序。明确进入工具补偿前和接管后取消的差异。启动失败判据、实际修改、提交不确定、artifact 维护和清理错误分开累计。
- 预览以同一义务判断未完成状态，历史选择仍独立验证切点和来源安全。聊天内取消回源时保留宿主报告，避免被本地候选拒绝提示覆盖。验证无主回合的独立义务与多次重开。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/resume` 明确主结论之外的独立工作、分阶段接管及实际修改报告。
- `session/preview` 对已验证但仍须独立收尾的前缀标记未完成，保持只读。

## Impact

G23 确定工具组前缀后实施，沿用 G05 的主结论与 G08 的取消约束。**BREAKING** 移除 ReplayPlan 公开可写的独立中断字段，迁移现有读者。删除无生产赋值的 Runtime.Config.InterruptedTail 冗余开关，保留 Session 的同名结论。只在现有 TUI 交接出口保留已有的恢复提示，不变更 Session 记录、Catalog、Provider、宿主许可或 TUI 消息结构。
