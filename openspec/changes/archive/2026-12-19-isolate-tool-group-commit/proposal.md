## Why

G06 已把采样和收尾交给 `turnRun`，工具处理仍把回合级索引、当前调用的票据、调度结果切片和恢复结果分散维护。`executeCalls` 用结果数量判断能否配对，`admitToolExecution` 在 started 已确认后还可能因投影失败返回未接纳，难以从一个位置确认哪些执行和提交仍有义务完成。

## What Changes

- 以一个已提交的工具 sample 为单位保存有序调用、选参、准入、结果、同步检查与输出进度。跨组去重、回合预算和已生效的读取证据保持原有生命周期，本组待激活的观察只在输出安装成功后发布。
- 将确定接纳和后续投影失败分开处理。保留只读并发上限、独占屏障和已接纳执行的清理义务，阻止后续准入和重复执行。
- 保留普通结果、审批拒绝、PreToolUse 拒绝的独立批次，区分真实提交序号、本地安装与可配对状态。处理拒绝、已接纳执行、未执行后缀及输出安装失败，防止重复通知、计费、执行或提交。
- 在线和恢复共用有序配对条件。恢复仅消费 G05 的计划，回合终态、继续采样和不确定结果的安全收口仍由 G06 控制。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tool/invocation-loop` 明确已确认准入后的执行义务、逐项配对证据、读取证据生效时点、提交后故障及重开边界。

## Impact

- 依赖已归档的 G05、G06、G10。主要涉及 `internal/runtime` 的采样交接、调度、输入选择、Hook、结果提交和恢复。复用现有 Tool 证据、Session 单 writer 与 G10 的 Provider 操作绑定。
- 沿用 `tool/approval`、`tool/file-write`、`runtime/chat-turn` 和 `session/resume` 的契约。G07 独立完成在线组装配、票据归属和关闭。G15 管结果合法性，G16 管静态上限与额度查询。保持工具 schema、权限、记录词汇、批次边界、预算算法及 Provider wire。
