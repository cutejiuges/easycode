## Why

[复审 R03](../../../../docs/roadmap/architecture-governance.md#复审后的治理计划) 发现在线 [turnRun](../../../../internal/runtime/turn.go) 每轮重置本地调用集合，[回放](../../../../internal/session/replay_turn.go)却在整个已继承前缀上去重。尚未观察到随机碰撞，但重复 ID 能先进入不可改写的 Ready 批次，随后使投影或恢复失败。

## What Changes

- 将本地 `InvocationID` 的占用范围定为目标线程已接受的完整 Ready 历史，覆盖普通续轮、失败回合、恢复、压缩前缀和分支继承段。保留 G01 的同轮 Provider 调用身份。
- 在采样批次接纳前一次检查继承的完整前缀、激活以来所有轮次的已提交增量和同组候选。重复则拒绝整组，沿用本地身份失败分类。不给未提交候选保留身份，不重抽、不执行工具。
- 完整回放提供只读身份依据。恢复和暂存分支都从各自目标取得身份，元数据回放仍做同样的合法性校验。通过固定生成器与真实日志前缀验证，避免用概率说明正确性。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/invocation-loop` 明确本地身份的作用域、整组拒绝和持久化边界。
- `session/jsonl-store` 明确回放在继承、修复、补偿和重新装配时保留的本地身份。

## Impact

修改 Session 只读回放结果、App 装配、Runtime 本地身份记账。只使用现有 Ready 记录，不改 JSONL、Provider wire、工具 schema、审批或缓存。本项独立保留现行采样失败出口。G23 后续调整失败判断时复验这条路径。G24 的收尾义务与历史身份互相独立。
