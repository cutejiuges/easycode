## Why

[近期计划 F12](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件) 面向正在等待测试、构建或诊断的开发者。当前命令审批后只能等它返回或中断整轮，已有沙箱、进程监督、双流捕获与会话回放足以支持用户在原进程上主动结束前台等待。

## What Changes

- 在具备命令执行能力的 macOS 与 Linux amd64、arm64 交互聊天中，命令获单次批准后在前台启动。受限 Shell 就绪满 2 秒且仍可转时，空草稿的普通聊天才提示 `Ctrl+B`。用户主动操作只交接这一条命令，无输出也可操作。保留原目录、隔离、超时、输出和授权范围。
- 首版每个活动会话最多接管一条命令，停止、清理与待保存期间仍占用名额。只允许本组末项且无适用的同步或异步后置检查，无同步前置模型反馈义务，完整回执也能放入已核定额度的命令交接。允许后续对话、只读探索、提问和任务更新。后续写文件、打补丁和执行命令必须等它结算，再重新检查。与后台命令重叠的读取不能作为覆盖授权。进入 Plan 或切换会话须先结清命令。
- 沿用 Claude Code 的运行位置提示、完成通知和逐项控制。通过 Codex 风格的 `/ps` 查看当前命令、近期结果及有界输出，列表和详情均可按 `x`，确认后只请求停止所选命令。停止请求、进程退出、输出排空和结果保存分别显示，真实结论以确认的记录为准。`/tasks` 继续只展示模型报告的计划进度。
- **BREAKING** 扩展进程内控制、Exec 结果与会话的唯一当前契约。原工具调用只交付一次 `backgrounded` 回执，独立的 `background_exec_finished` 保存实际进程结局。恢复不接管进程、不自动重试。只有交接回执随原调用送模，实际退出码、迟到输出和保存引用只在宿主展示。用户可以主动提供结果。完成通知不发起模型请求、不追加第二份工具输出。ReadArtifact 仍需显式调用和本线程已确认的输出引用。
- 保留十项内置工具、Plan 目录、两种 Provider 的命令参数、稳定工具前缀和无交互拒绝规则。排除模型主动后台参数、自动转后台、把进程脱离宿主、PTY、stdin、MCP、Subagent 和跨会话进程管理。

## Capabilities

### New Capabilities

- `tui/background-commands` 规定快捷键、状态提示、列表、实时阅读、停止与完成通知。

### Modified Capabilities

- `tool/command-execution` 规定可转后台的启动证据、唯一执行者和输出所有权。
- `tool/invocation-loop` 限定独占调度的例外和后序修改的等待条件。
- `tool/result-budget` 区分一次性模型回执与本地完成预览。
- `runtime/chat-turn` 区分工具交接与实际完成，隔离并发读取证据。
- `runtime/input-control` 约束目标身份、控制接纳、停止、交接与关闭。
- `runtime/plan-mode` 将未结算的可写命令计入模式切换的忙碌条件。
- `provider/anthropic-messages-text` 固定 Bash 回执与同一 tool_use 的配对。
- `provider/openai-responses-text` 固定 exec_command 的唯一 function_call_output。
- `session/jsonl-store` 核验交接和独立结算的来源、次序与唯一性。
- `session/output-artifacts` 按实际完成事实授权保存输出。
- `session/resume` 处理交接前后中断、结果未知及重复恢复。
- `session/branch` 排除会留下未结命令的历史切点。
- `tui/basic-chat` 更新审批说明、编辑快捷键和工具活动的衔接。
- `tui/input-completion` 将 `/ps` 纳入本地补全与帮助，保留同名技能。
- `tui/tool-transcript` 将进程结果和模型所见回执关联到同一条命令。
- `tui/turn-change-review` 按来源回合展示迟到结论，不改变调用计数。

## Impact

实现涉及 `internal/executor/process`、`internal/tool`、`internal/protocol`、`internal/runtime`、`internal/provider`、`internal/session`、`internal/app` 与 `internal/tui`。不新增依赖或通用任务框架。与 F11 共享少量调度、编解码和宿主装配位置，动态工具注册、MCP 进程与授权均留在另一变更。详见[设计](design.md)与[验收任务](tasks.md)。
