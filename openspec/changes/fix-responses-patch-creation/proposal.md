## Why

同一段“查目录、读文件、新建源文件”的对话，最后一步有时进入创建审批，有时只显示 `Responses custom ready call is invalid`。本机对照确认两种不同原因会得到同一句错误，换模型或只改一句工具提示都无法保证下一次选对工具。

同一套目录还把六个含可省略参数的 Responses 函数标成 `strict:true`。校验严格的端点可以在生成前拒绝整份请求。即使请求已通过，两种协议的搜索在显式指定根目录 `.` 时仍会失败，且很难和正则、参数冲突等错误区分。需要同时检查声明、解码、执行和结果配对。

## What Changes

- 核对全部十项能力。让服务端声明与可省略字段一致，保留客户端严格校验。Glob/Grep 的目录参数明确支持单个 `.` 代表工作区根。对所有已识别的完整工具调用提供安全的参数诊断，保持实际协议错误和权限拒绝的边界。
- 按已声明的协议形态和文件操作语义处理请求。保留两家的 `Write`。对 Responses 单文件 `Add File` 和 Messages 明确的空旧串新建，保留各自原生身份，进入同一只允许创建的写入流程。展示完整内容和目录，逐次人审，已有目标绝不覆盖。
- 区分流损坏、已闭合但可纠正的文件调用和正常工具执行失败。仅当 Write、Edit 或 apply_patch 的完整响应满足封闭条件，才给模型按原调用一一配对的安全反馈。整批零执行，同一轮至多一次纠错机会。修正后的调用重新验证、授权，可能多一次计费请求。
- **BREAKING** 调整当前工具声明与指纹、创建来源和审批约束，引入整批未执行的强类型事实与原生配对提交边界。固定模板说明错误和下一步，界面不把纠错显示为用户拒绝或工具执行。
- 不按厂商、模型、URL 或自然语言关键词分支。不支持删除、移动、多文件补丁、命令代写、模糊匹配、自动改参或失败请求重放。不增加鉴权、持久授权、旧格式读取或迁移。

## Capabilities

### New Capabilities

无。继续使用当前文件工具和两种 Provider 协议。

### Modified Capabilities

- `tool/search-files` — 明确两种协议的搜索根目录表示，保留模式与路径边界。
- `tool/task-progress` — 保留 update_plan 原策略，其他入口改为按各自 schema 校验服务端模式。
- `tool/file-patch` — 区分原生单文件新建、已有文件更新和不可执行的输入。
- `tool/file-write` — 独立保存只创建语义，复用完整展示和原子排他发布。
- `tool/invocation-loop` — 定义全目录声明一致性、安全诊断、整批拒绝和纠错优先级。
- `tool/approval` — 创建来源强制一次人工确认，保留正常写入权限边界。
- `tool/result-budget` — 将纠错反馈计入既有调用和结果额度。
- `provider/openai-responses-text` — 统一 HTTP 和 WebSocket 的服务端约束、补丁输入、原生输出和错误分类。
- `provider/anthropic-messages-text` — 定义 Edit 新建语义及有序失败结果。
- `provider/native-history-persistence` — 按真实调用核对来源、形态、结果和纠错证据。
- `provider/patch-display` — 区分创建与更新的临时预览及撤回。
- `provider/transcript-projection` — 为未执行的调用提供独立、可恢复的展示依据。
- `runtime/chat-turn` — 控制一次纠错的生命周期、预算、取消和交互。
- `session/jsonl-store` — 约束创建分支和整批拒绝的原子提交。
- `session/resume` — 恢复时校验配对，不重做纠错、授权或工具操作。
- `extension/pre-tool-use-input-rewrite` — 创建调用按实际写入能力检查，改写保留来源与只创建约束。
- `tui/tool-transcript` — 显示未执行原因、后续状态和真实审批结果。

## Impact

涉及 `internal/tool`、两家 Provider、Runtime、Session、Hook 与主线/详情的只读投影。更新受影响的声明 golden、当前契约测试和使用说明。无新运行依赖。原生调用保持原协议，普通写入和已有文件更新不改变语义。完整复现证据、参考工程差异与验收清单见 [设计](design.md) 和 [任务](tasks.md)。
