## Why

[近期计划 F07](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件) 补齐编码过程中最早的一段等待。当前用户可以在审批时检查完整差异，之后用 `/changes` 和 `/diff` 审阅结果，但模型生成较长的修改参数时还看不到目标、进度和拟议改动。

## What Changes

- 对普通聊天实际声明的单文件 Patch，按模型实际交付的增量，先显示带临时序号的 `Draft` 和已接收字节数，再显示确认的相对路径与增删片段。多份草稿按序号区分，同一路径不合并。Anthropic `Edit` 与 OpenAI 自由文本 `apply_patch` 使用一致的交互。
- 服务或代理可能缓冲参数。收到整段时直接展示最新状态，快速完成时可能直接进入正式流程。保留现有请求参数与缓存策略，不要求特定端点支持细粒度流。
- 新增一个有界的进程内语义事件 `patch_draft_updated`，按采样和临时序号替换快照。复用现有有序流、取消和终态。每个调用的开始、撤下和收齐均不受普通更新节流限制。采样提交、失败、停止或切换来源时撤下草稿。无法可靠解释时只报进度。
- 展示不读文件、不进入工具调度。完整原生调用仍经严格解码和整组持久提交，PreToolUse 可改写参数，现有审批只审阅依据真实文件生成的最终完整候选。草稿不提供操作入口，不改变已授权的执行路径。
- 草稿独立于助手正文。取消时保留已有输入和未完成正文的既有处理，不把草稿加入历史详情、回合审阅、工作区差异、恢复、外部输出或诊断。保留输入、滚动及审批焦点。排除 Write、多文件修改、历史 diff、自动授权、额外模型请求和 F09 的分支转移。

## Capabilities

### New Capabilities

- `provider/patch-display` — 规定两家原生增量的可展示范围、分片归并、资源限制及与完整解码的隔离。

### Modified Capabilities

- `runtime/chat-turn` — 绑定、校验和结束临时 Patch 展示，保持高频事件与提交、执行、上下文及缓存隔离。
- `tui/tool-transcript` — 在实时主线显示可撤下的草稿，约束布局、焦点、过期消息与正式项交接。
- `headless/text-output` — 三种无终端模式均校验后消费内部草稿，保留现有外部协议和错误边界。

## Impact

涉及 `internal/provider` 及两家归并器、`internal/protocol`、`internal/runtime`、`internal/tui` 和 `internal/headless`。在 `internal/tool` 复用冻结目录的精确匹配，在 `internal/codec` 复用扫描器提供有界严格解码。同步补充关键回归、使用说明、架构和路线图。复用现有 `tool/file-patch` 及两家原生协议对 draft 的限制，沿用四类 StreamEvent，不修改工具定义、请求、原生提交、Session 记录、缓存规则和外部 JSONL 词汇。无新增依赖、配置开关、后台任务或脚本预算。
