## Why

[F14a](../2026-12-30-parallelize-foreground-subagents/verification.md) 已让 Explore 和 Review 同时工作。发现其中一项走错方向时，用户目前只能等它自行结束或中断整个父回合，正在产出有效证据的同伴也会被取消。

## What Changes

- 将[实施计划 F14](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件) 中的单项控制拆为 F14b。交互聊天用 Ctrl+O 选中一项前台委派，在列表或详情按 `x` 核对目标。用本轮序号、角色和现有安全摘要辨认目标，详情可核对完整任务。默认继续运行，按右方向键选中停止，看到选择生效后按回车只提交一次。单项和双项共用入口。
- 停止请求只对本次交互实例、当前父回合和所选调用的子线程生效。已过期、重复、已结算或属于其他实例的选择均不能影响正在运行的任务。丢失进度时仍可凭可靠启动请求停止。已知等待交付或确知目标失效后不再提供操作。
- 先显示请求状态，按父调用已确认的结果显示最终结论。取消胜出时沿用 `subagent_cancelled`。已经接收的子终答须等待写入结果，成功时保留真实回答。同伴和健康父回合继续。即使两项分别被停止，仍按原序交付各自结论，后续调用须等待原屏障并逐项核验权限。
- Ctrl+C 继续按原规则中断父回合，Esc 在确认中返回，主线仍优先处理编辑与队列。沿用父侧原序交付、子线程独立清理、致命故障封锁和离线恢复规则。
- 本次不开放跨回合驻留、后台完成通知、消息投递、子线程接管或模型主动停止工具。保留 Ctrl+B、`/ps` 和 `/tasks` 的现有用途。

## Capabilities

### New Capabilities

无。沿用前台委派与转录详情。

### Modified Capabilities

- [`runtime/input-control`](specs/runtime/input-control/spec.md) 新增仅供交互宿主提交的 `stop_foreground_subagent`，定义身份核对、接纳、拒绝码边界及有序回执。
- [`runtime/foreground-subagent`](specs/runtime/foreground-subagent/spec.md) 限定单项取消的有效期、终态竞争、额度、启停观察和关闭责任。
- [`runtime/chat-turn`](specs/runtime/chat-turn/spec.md) 区分停止单项与中断父回合，规定混合工具组的继续条件、进度与排队输入的归属。
- [`tui/tool-transcript`](specs/tui/tool-transcript/spec.md) 定义列表和详情中的停止确认、实际显示帧核对、相似摘要的区分、过期按键处理与终态更新。

## Impact

基于 `7fdf0a17`。控制链路涉及 `internal/protocol`、`internal/runtime`、`internal/subagent` 和 `internal/tui`。在 `internal/headless` 核验拒绝码边界，在 `internal/app` 保留焦点报告与后续按键的读取边界，并验证端到端行为。新增一条进程内命令，沿用有序控制回执与现有启动、进度、终态事件。新拒绝码 `subagent_mismatch` 只允许关联本次内部命令，外部流式协议不能借已有命令发送该码。两家模型的工具目录、入参、结果结构、原生历史和缓存规则保持不变。Session、Catalog、Hook 输入和外部 headless 协议不变，无新增依赖或格式迁移。

停止只针对当前一次调用。已经发出的请求可能计费，父模型仍可按剩余额度发起新的独立委派。参考依据、取舍与验收边界见[设计](design.md)和[实施任务](tasks.md)。
