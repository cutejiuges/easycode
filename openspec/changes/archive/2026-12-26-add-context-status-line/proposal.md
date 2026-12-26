## Why

长会话中，用户必须打开 `/status` 或 `/context` 才能判断当前回合使用哪种推理设置、下次选择是否已生效，以及普通输入还受多少窗口预算约束。按[功能实施计划 F05a](../../../../docs/roadmap/feature-development-plan.md)，现有模式行、已提交窗口、effort 捕获和任务进度已经能提供这些事实，适合在同一行持续展示并验证长会话成本。

## What Changes

- 当前交互聊天挂载后登记一次内部 `watch_status`，由同一控制 owner 接纳并交付首份 `status_updated`，之后只在相关事实变化时交付完整替换值。限制慢终端下的待发送状态，保留原有命令、审批、取消及终态的交付顺序。
- 在现有模式行整合模式、Provider、受限模型名、当前操作捕获和下次选定的 effort、普通已提交上下文压力。按实际列宽让操作优先，任务区因高度消失时才考虑补充已有任务摘要。
- 使用扣除普通输出预留和安全余量后的有效输入上限计算已用比例。区分加载、未配置、估算未知、已知零、达到或超过上限和观测失败。`/status`、`/context` 显式展示有效输入上限，自动压缩仍由现有策略判断。
- 保持 `/status` 和 `/usage` 的打开时快照，隔离挂载、面板、操作和观察身份。压缩后的后续上下文提交、取消清理、会话交接都以当前 owner 的已发布事实为准。

## Capabilities

### New Capabilities

无。扩展现有的交互状态能力。

### Modified Capabilities

- `runtime/session-status` — 增加交互观察的准入、生命周期、严格事件、发布时机及有界交付要求。
- `tui/session-status` — 增加常驻行的挂载、活动状态、降级布局和面板隔离，补充 Status 的有效输入预算。
- `tui/context-commands` — 统一窗口数值和已用比例语义，明确自动压缩阈值与 effort 命令反馈的时点。
- `tui/plan-mode` — 约束可执行提示、只读模式和审阅入口在共享状态行中的优先级。
- `tui/task-progress` — 补充任务区与状态行互斥展示及恢复规则。

## Impact

涉及 `internal/protocol`、`internal/runtime`、交互宿主装配及 `internal/tui`，复用现有控制流、工作模式确认、任务投影与布局。新增进程内命令和事件，仅当前交互宿主可用。复用 `runtime/input-control`、`runtime/effort-control`、`context/planning` 和 `context/auto-compaction`，不改变调度、预算、压缩或计量策略。

不增加第三方依赖、脚本配置、外部命令、额外常驻行或后台执行者。Provider 请求、缓存、Session、Catalog 和外部 headless 协议保持原契约。实施时先测历史长度、分片和慢消费者基线，再以现有双协议续写、终端场景和质量门验收。本次不涉及 G29、F05b、模型切换、Git 状态及费用估算。
