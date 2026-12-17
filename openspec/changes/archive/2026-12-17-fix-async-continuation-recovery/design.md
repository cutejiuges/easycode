## Context

基线 `5812471`。`internal/runtime/async_delivery.go` 已原子保存样本、计量和异步原生增量。`internal/session/replay.go` 中，配对输出清空 `pendingCalls`，无调用样本续轮又清除 `toolOutputsCommitted`，EOF 却根据历史标记 `hadToolSample` 构造空调用、无输出的工具恢复计划。合法前缀由此被严格构造器拒绝。

## Goals / Non-Goals

**目标**　仅修正 EOF 的回合分类，保留完整与元数据回放对相同 Session 语法的共同判断。明确原生核对、只读投影、持久补偿各自的边界。

**范围外**　不改运行时异步调度、交付语法、样本限额、残批算法和协议。不重写整套回放状态机，不给 Catalog 增加 Provider 依赖。

## Decisions

### 1. 用现有的未完成义务分流

`replay` 完成身份、批次、最后序号与可见残批关联校验后，按下表自上而下选择。使用既有 `stop`、`pendingCalls` 和 `toolOutputsCommitted`，无需增加一个可漂移的状态枚举。

| 按顺序检查 | 回合计划 | 保留的条件 |
|---|---|---|
| 无活动回合 | 无 | 独立运行可在终态后结算 |
| `stop != nil` | `StopRecovery` | 包括已决定但待交付、已交付但未提交后续样本的 Stop。由现有 Stop 构造器校验 |
| `pendingCalls != nil` 或 `toolOutputsCommitted` | `ToolRecovery` | 仍用现有严格构造器。未配对必须有真实调用，已配对必须没有待处理调用。非法组合不能降级为普通中断 |
| 其余合法活动前缀 | `InterruptedTail` | 原回合身份和起始序号不变，覆盖异步续轮完整提交后未收到新样本的状态 |

构造器失败仍返回损坏。`hadToolSample` 不再决定 EOF，保留 `compaction.go` 用于自动压缩的既有条件。`asyncContinued` 仍只用于限制续轮次数。它在之后的工具组仍为真，不能据此提前返回。`inputAtSample` 在几种输入与交付位置都可为真，也不能单独用于分流。G01 的整轮 ID 作用域在此保持不变。

### 2. 固定三种容易混淆的边界

- `AsyncAfterTools` 的独立提交或与 steering 的共同提交经过 `validateAsyncPrefix`，本身没有 sample usage，仍保留已配对工具边界。沿用已提交输出计划，仅做本地收口。普通工具后 steering 同理。
- `AsyncContinuation` 由 `acceptSampleBatch` 接纳完整三记录批次，`toolOutputsCommitted` 已清除。此时不再有旧组的配对或终态义务，普通中断由 App 收口。G03 的当组结论不得跨该边界传递。
- 后续有新 ready 组或新 Stop 时使用新的实际义务。若三记录批次仅剩合法未完成前缀，保持此前已完成边界，沿现有尾部修复规则处理。禁止将残缺的样本加到历史、重复消费或重送反馈。

### 3. 读取和恢复的各自权限

`PlanContext` 和 `PlanMetadata` 共享上述分流。元数据路径不物化完整工具展示、用量或原生历史，目录可收录不代表原生验证已经完成。`app/session_preview.go` 另行核对计量、原生历史和压缩证据，只读展示未完成状态。验证非法凭据与原生错配时分别在其所属边界拒绝。

在线恢复的顺序以 `app/session_service.go` 和 `app/app.go` 为准。

1. 持续持有 thread lease，先完成回放、配置兼容、计量与事务式 Provider 恢复，再做允许的 repair 并把租约交给 writer。
2. 按已有保护顺序关闭压缩、PostCompact、SessionStart、PromptSubmit 等适用前缀。`InterruptedHookRuns(false)` 生成的同步审批检查结算先于回合收口。
3. `InterruptedTail` 由 Session 服务追加原回合 `session_interrupted`。真正的工具或 Stop 计划仍由装配后的 Runtime 收尾。一个回合只进入其中一条路径。
4. `InterruptedHookRuns(true)` 生成的独立异步结算随装配结果交接，由 `app.go` 在回合补偿之后追加，再完成恢复。已消费反馈的来源必已结束，此处的开放运行必须是另一个身份。最后一行可能是独立运行记录，不能据此再次生成终态。

任一步无法确认时拒绝开放会话，重新加载实际前缀。配置不匹配或原生验证失败时，禁止提前修复、补写或执行脚本。

### 4. 复现与对照

复用 `internal/session/session_start_test.go` 的交付凭据和 `replay_test.go` 的工具前缀。App 层参考 `prompt_submit_recovery_test.go` 的预览及召回断言和 `tool_loop_e2e_test.go` 的前缀工具。固定 fixture 必须保留，现有 `async_context.jsonl` 单独无法证明工具后续轮组合。通过提交观察或下一请求到达作为屏障，在隔离副本验证完整前缀，不在测试中强杀真实会话或按 sleep 猜测。

双协议均核对归属、工具配对、真实 usage、恢复时零请求以及再次恢复幂等性。比较双方都具有相同已确认原生前缀、相同配置和下一显式输入的完整请求。正常多提交一份样本的对照只证明完成路径可恢复，不能与中断前缀直接比字节。

## Risks / Trade-offs

- [掩盖非法状态] → 新分流只在已有验证之后运行，不放宽工具与 Stop 构造器、交付凭据、残批及最后序号规则。
- [组合测试过重] → 两家协议覆盖主故障。延迟结算、再次中断和位置差异用最小前缀验证，不扩充整套 PTY 矩阵。

## Migration Plan

无新增记录或迁移。旧版合法中断前缀可重新按当前语法读取。回退不删除已提交的终态，未收口的组合仍可能被旧版拒绝。
