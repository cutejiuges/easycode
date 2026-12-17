## Why

一轮先完成工具组，再将无调用样本、用量和异步反馈同批保存，进程在下一请求提交样本前退出。两种 Provider 的本地实验均在恢复时报 `session_corruption`，正常完成对照组可恢复。

## What Changes

- 在回放末尾依据仍待完成的工作选择恢复计划，明确已配对工具之后异步续轮的合法中断边界。
- 让完整与元数据回放共享 Session 语法判断。离线预览仍单独验证原生证据。仅在线恢复可在连续租约下补一次 `turn_failed`，晚于该终态的独立运行记录不得重新打开回合。
- 区分工具后独立交付和无调用样本触发的续轮，保留原生增量、真实计量和交付凭据。保留未配对工具、Stop、开放 Hook、残批和损坏记录的校验及补偿顺序。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session/resume` 明确先有已闭合工具组、后有异步续轮时的恢复分类、入口一致性和幂等性。

## Impact

主要涉及 `internal/session/replay.go` 的尾部分类，以及 App 恢复与预览验证。沿用现有 `InterruptedTail`、`ToolRecovery`、`StopRecovery` 和持久化结构。无新事件、恢复请求或外部依赖。与调用 ID 修复无硬依赖，建议先于不确定结果收口合入，以固定工具输出已配对处的分类。
