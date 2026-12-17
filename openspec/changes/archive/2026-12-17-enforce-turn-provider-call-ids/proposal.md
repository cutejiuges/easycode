## Why

同一 turn 的第二次采样可以复用第一次的 Provider 调用 ID。两家本地服务实验都出现两次 Read 成功、写入 `turn_completed` 后下次恢复报 `session_corruption` 的结果，在线准入比回放宽松。

## What Changes

- 按真实 turn 保存 Provider 调用 ID，工具输出、压缩和续轮均不重置。对已经通过单次采样验证的调用，先检查整组身份，再生成本地 InvocationID 和 ready 事实。
- 对已通过现有数量和模式门禁的冲突组，丢弃整次采样并走现有协议失败路径。保留先前确认的调用、结果和用量，不发布该采样的成功缓存观测。
- 让另一 turn 使用相同 Provider ID 仍可合法执行。对既有重复记录继续严格拒绝，不修改历史。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/invocation-loop` 明确跨采样唯一性的作用域、原子拒绝和跨回合重置。

## Impact

涉及 Runtime 的回合及工具采样准入、Tool 的身份规则、Session 回放对照和双 Provider 集成测试。沿用当前工具声明、错误码、账本、原生顺序、缓存策略与磁盘结构。无新增外部依赖。可独立实施，和不确定结果收口共享 Runtime 文件，建议先合入本修复。
