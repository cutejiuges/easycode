## Why

Session 在解码一条完整 `tool_call_result` 时，用 `payload-validation` 及拼装的工具输入调用依赖真实调用的校验，Task 也经过这条路径。结果本身可判定的错误与只能用真实 ready 证明的错误混在一起，静态检查还发现 Grep 的结果模式可能与实际请求不符。

## What Changes

- 让完整行的严格解码、结果自身语义、artifact 归属独立成立，保留损坏完整行先于尾部修复被拒绝的行为。逐项替代虚构调用隐式承担的检查，防止 Grep 字段在构造领域值时被静默丢弃。
- 用 G07 的在线调用和 G05 的回放证据分别核对关联。分清在线候选失配和已落盘记录损坏，保留只读失败、独占执行结果不确定、拒绝、改参和恢复补偿各自的处理。
- 直接复用 Tool 的类型化 metadata 与冻结结果规则，删除 `validationInvocation`、占位 Provider ID、伪造参数和重复的 Write 判断。控制新增导出接口，保留有效 draft、当前 fixture 与重建请求的字节。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/jsonl-store` 明确完整结果行与真实调用关联两道校验各自的拒绝时点，以及缺少关联证据时允许的操作。

## Impact

- 依赖 G05 的批次与回放边界，以及 G07 的工具组交接。涉及 `internal/session` 的 payload、draft、回放、Task 与 Question，`internal/tool` 的结果和输入校验，及 `internal/runtime` 使用现有只读、独占策略核对执行器返回值的入口。
- 不改变当前持久化形状，不增加迁移、旧格式读取或新的调用来源。已存的自相矛盾证据应明确拒绝。静态阈值沿用现有规则或已验收的 G16，动态扣费及提交时机保持不变。
