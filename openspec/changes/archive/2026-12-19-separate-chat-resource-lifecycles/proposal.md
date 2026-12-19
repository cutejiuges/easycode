## Why

第四阶段 G11 解决宿主取得、转交和清理会话资源时责任分散的问题。`openChatResourcesWithSnapshot` 串联了配置、持久化、恢复、扩展和宿主装配，流式运行器还会在通知控制循环停止前同步等待输入输出关闭，导致启动失败、候选取消和超时后谁还持有资源难以验证。

## What Changes

- 按真实的所有权转移拆分应用装配，分别处理只读解析与纯绑定、取得会话及依赖、完成恢复、启动资源、向具体宿主交付。取得即登记回滚，借用终端共享资源有明确归还边界。
- 明确普通启动、已发布的新根或分支、准备中的候选、已接受的交接分别能撤销什么。保留已确认的持久化事实、发布不确定性和真实清理失败。
- 让每个会话只挂载实际运行的控制路径。每个实例由一个清理方负责升级和最终关闭。流式宿主先停止接纳和准备、发起控制停止，再等待输入输出释放。保留原运行器的排空责任和 writer 租约。
- 区分等待超时、内核运行失败和对外报告。单次 JSON 已报告失败或输出已损坏时，后续清理不得追加第二份错误。单独的清理失败仍须保留。
- 复用真实租约、故障注入及现有交互切换回归，覆盖候选在接管两侧失败、共享资源复用和终止期间的关闭顺序。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `runtime/input-control` — 补充宿主装配失败的资源归属、共享资源存活期和不同宿主终止路径的升级与完成条件。

## Impact

- 主要涉及 `internal/app/app.go`、`chat_environment.go`、`session_service.go`、`picker_executor.go`、`picker_owner.go`、`skills.go`、`internal/headless/stream_runner.go` 及现有宿主测试。只调整宿主内部停止顺序和等待关系，沿用 Runtime 控制、Session 存储、Hook 和 headless 输出协议，不引入通用容器、额外协议或持久化格式。
- 实施依赖 [G09](../2026-12-19-bound-stream-opening-and-close/proposal.md) 的传输关闭保证及已归档的 G10 能力绑定。应用只通过 Provider 既有关闭接口升级，不接管底层请求、计时或连接池。
- `session/resume`、`session/branch`、`session/fresh-session` 和交互选择器的接管语义保持不变。TUI 子模型和通用 UI 操作生命周期留在第五阶段。
