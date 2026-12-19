## Why

Tool 初始化结果与动态分配各自选择单调用上限，Runtime 的空账本分支还遗漏了 Skill。正常在线回合创建账本，恢复按已验证证据补缺，此次收敛按能力选值的入口，并固定两条路径各自的校验口径。

## What Changes

- 为十项当前工具定义唯一的模型预览静态上限来源，统一结果初始化、单条合法性检查、最终冻结与动态分配的上界。未知能力不能获得通用额度。
- 使用 G07 交接的真实调用、账本与唯一活动票据，移除 Runtime 重复的静态回退。缺少预算依据时拒绝新的在线操作，保留已接纳执行的清理义务。
- 明确普通回放、按反馈计划回放与未完成调用补偿的不同计量依据。保留实际字节、改参说明、工具特定渲染及独立的分页和存储限制。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/result-budget` 规定跨入口一致的静态约束、在线分配所需依据及恢复时禁止重新分配已冻结结果的边界。

## Impact

- 依赖 G07 的票据归属和提交边界。主改动集中在 `internal/tool` 与 `internal/runtime`。复核 `internal/session` 对历史计量的验证，不要求 G15 先引入校验入口。沿用 domain 的 Post 计划和 protocol 的问题限制，禁止由下层反向依赖 Tool。
- 保持现有数值、计量单位、工具特定降级行为、artifact 保存、Session 格式和双 Provider 原生输出。不给 Runtime 增加限额表或另一个账本。
