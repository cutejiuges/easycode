## Why

交互宿主已经区分会话寿命与切换操作，但 `tui.Model` 仍长期保存 `submitContext`，审批、信任和部分历史读取还会绕过宿主取消。切换只过滤迟到消息，无法阻止尚未运行的命令访问旧会话，接纳前撤销与接纳后定向停止也缺乏一致的归属。

## What Changes

- **BREAKING**　替换内部 `tui.NewModel` 的长期 Context 参数。由 `internal/app` 只在命令实际执行期间借出短操作范围，并在调用返回时完成登记清理。UI 只能请求撤销，不能宣告已退出。所有调用点一次迁移。
- 以控制器回执区分接纳前失败、starting、queued 与显式取回。区分有序控制流、Hook 管理的直接回执和定向停止，处理提交已接纳但尚未展示、停止与自动压缩重叠等情况。
- 面板查询分开接纳与快照，处理两者之间关闭、替换和迟到错误。将无 Context 的中断及 Hook 通知纳入执行前存活检查，保持各自的控制器语义。
- 统一首读、提交、压缩与详情替换的取消和收尾。修正旧补读占用加载状态、旧序号误拒压缩页及刷新失败后画面无法交接的风险。候选预载保留独立的准备期限。
- 接入 G11 的回滚和最终关闭顺序。控制消费者、文件索引、定时器与终端等待保留原有退出协议，不计入短操作。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `tui/basic-chat` 约束宿主交互操作的接纳、撤销、定向停止、迟到交付与关闭顺序。
- `tui/tool-transcript` 约束同一挂载内不同读请求的撤销、替换、重绑和失败恢复。

## Impact

- 基于 `3261c7c`。涉及 `internal/app` 的聊天装配、候选交接和清理，`internal/tui` 的命令创建、操作身份与回执处理，以及对应测试。无新增依赖或外部配置。
- 按 [运行时提交](../../../specs/runtime/chat-turn/spec.md)和[输入控制](../../../specs/runtime/input-control/spec.md)已有语义实施。保持 Runtime API、Provider、Session 记录、headless、按键和展示契约。
- 本项可单独验收。[G14](../2026-12-19-separate-tui-interaction-models/proposal.md) 在其后搬迁状态。交接以实际调用、取消与可观察的结算结果为准。G13 只修正相关生命周期和请求身份，G14 负责页面内容失效、缓存取舍与交互路由。
