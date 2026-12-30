## Why

[近期计划 F14](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件) 把并行、完成通知和后台协作列为下一步。F13 已能隔离单个子线程，但模型在一次回复中分别要求 Explore 追踪配置入口、Review 审阅恢复逻辑时，第二项仍要等第一项全部交付才能开始。

## What Changes

- 先交付 F14 中可独立使用的并行能力。交互、单次 headless 和 stream-json 中，父模型可在同一次采样连续给出两项自足的只读任务。满足额度和执行条件时两项同时运行，第三项等前两项结清，单项和跨工具调用保持原有次序。
- 两项共用原有父回合的四次准入与 262144 token 上限。两份 32 KiB 预览和各自已知的首轮请求成本都能容纳才并行，否则先处理单项。两项按固定份额申请，实际用量补差会影响尚未接纳的采样，已接纳的请求和合法终答保留。
- 聊天中相邻展示角色、任务和各自进度。后项先完成时尝试显示等待交付，短暂拥塞后可再次显示。Ctrl+O 仍按原调用查看。Esc 中断父回合及所有活动子任务。用户输入留在父队列。
- 两项可并发初始化私有日志。单项超时或普通失败不影响同伴。发布、持久化或清理状态不明时立即停止新工作并中断同伴，等已接收的写入和清理返回真实结果。
- 父线程按调用顺序交付，前项可以先显示。每个完整工具组只配对一次原生输出。中断后先核验全部缺口，再修复和补交。确认缺证时原位补不确定结果。恢复只收尾旧回合，清理失败须终止交互，禁止重跑任务。
- **BREAKING** 调整前台只允许一项存活的调度约束，父日志允许两个相邻委派均已启动但还没有结果。原先只接受单项的程序不能承诺读取该前缀。沿用唯一当前记录结构，直接更新检查与工具说明，不引入版本字段或迁移。
- 本次不开放后台驻留、消息投递、任务管理、继续子对话、递归、写入或跨服务委派。Ctrl+B、/ps、/tasks、Plan 和 G29 配额扫描保持原行为。

## Capabilities

### New Capabilities

无。复用 F13 的两种角色、调用及持久化事实。

### Modified Capabilities

- [`tool/foreground-subagent`](specs/tool/foreground-subagent/spec.md) 指导父模型一次发出相邻的独立任务，保留三个必填字段与单次交付。
- [`tool/invocation-loop`](specs/tool/invocation-loop/spec.md) 定义分组、屏障、固定结果的原序交付和取消后缀。
- [`tool/result-budget`](specs/tool/result-budget/spec.md) 规定并行前的两份预览检查和串行分配条件。
- [`runtime/foreground-subagent`](specs/runtime/foreground-subagent/spec.md) 约束名额、首轮估算、两级结算、故障传播和清理归属。
- [`runtime/chat-turn`](specs/runtime/chat-turn/spec.md) 按调用合并进度，允许重试展示同一份等待快照。
- [`session/jsonl-store`](specs/session/jsonl-store/spec.md) 保证共享目录并发初始化，约束重叠启动和恢复补偿后的合法次序。
- [`session/resume`](specs/session/resume/spec.md) 要求修复前核验全部缺口，区分目标忙与租约清理失败。
- [`tui/tool-transcript`](specs/tui/tool-transcript/spec.md) 呈现同时活动的两项委派，保留各自的详情、折叠和阅读位置。

## Impact

基线为 `db352750`。涉及 `internal/subagent`、`context`、`tool`、`runtime`、`protocol`、`session`、`app` 和 `tui`。在现有 AgentHost 发布与打开路径接通本次委派的故障通知，日志和资源关闭仍由原所有者负责。工具说明会改变普通父请求的目录指纹及对应的双协议 golden。Messages 与 Responses 的参数、原生输出、子工具目录及 headless 外部协议不变。最多两条子连接，每项沿用最多 8 路只读执行，两个子读批合计峰值为 16 路。无新增依赖。详见[设计](design.md)及[验收任务](tasks.md)。
