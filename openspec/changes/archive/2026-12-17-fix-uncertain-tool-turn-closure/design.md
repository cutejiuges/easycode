## Context

基线 `5812471`。以下是静态路径判断，实施第一步须用完整回合与可控故障核实，不能仅凭 helper 返回值认定缺陷已复现。

| 当前源码 | 现有行为及缺口 |
|---|---|
| `internal/runtime/exclusive.go` 的 `executeExclusive`、`executeApproved` | 不匹配结果被归一为不确定。先禁止新执行，再持久化结果。若之前已由 `preparePostHooks` 冻结计划，提前返回会绕过应有的跳过终态 |
| `tool_scheduler.go` 与 `tool_activity.go` | 未关闭 Post 时调度器直接返回，无法取消余项和配对。`rememberToolResult` 又先于部分安装与观察，`hasResult` 单独无法证明提交链完整 |
| `runtime.go` 的 `runTurn`、`commitToolOutputs`、`failTurn` | 没有悬空 Post 时可能已写好输出。此后正文预算先于调度错误判定，通用失败出口又因 Runtime 被封锁而跳过记账 |
| `internal/session/replay.go` 与 `ReconcileToolTurn` | `acceptToolOutputs` 清空调用。恢复只遍历剩余调用推导原因，已配对组可能退化成 `session_interrupted` |

## Goals / Non-Goals

**目标**　使新执行被禁止后可安全完成的记账动作有明确上限。在同步检查、工具结果、原生输出或终态之间中断，恢复只补缺失事实并保留原有归因。

**范围外**　不改变 JSONL、Provider 编码、headless 协议、工具预算或授权规则。不新增后台 owner、持久化状态或重试。保留普通取消、确定结果、Question 与 TaskProgress 自身的准入和取消语义。独立 `PermissionRequest` 的 `hook_run_*`、异步运行与 Stop 不作为同步 Pre/Post 证据。

## Decisions

### 1. 让当前工具组返回明确的收尾结论

保留 `Runtime.poisoned` 的执行屏障和 journal 自身的写保护。通用 `failTurn` 的保护不变。用当前调度调用的返回值表达“已确认的不确定失败”，仅由下面三个提交成功的出口产生。可用私有强类型失败携带原宿主分类并逐层直接返回，避免给 Runtime 新增持久标志。失败若混有未完成的提交，须丢弃收尾资格，不能从一个包含多种错误的链里找出该标记继续写。

| 依据 | 保留的事实 | 还允许的动作 |
|---|---|---|
| `executeExclusive` 为已准入调用保存 `ResultOutcomeUncertain`，含 `invalid_tool_result` | 对应调用只有一份真实或按现行规则归一的结果。立即封锁新执行，清空 Read 观察 | 仅在持久化、预算与必要通知成功后，处理可能悬空的 Post 计划 |
| `hook_gate.go` 保存 `HookUncertain` 决定与目标取消 | 目标没有 started，保留 `cancelled/hook_outcome_uncertain` | 不补造 Post 计划，不执行目标 |
| `post_hooks.go` 已持久化 `PostHookUncertain` 且完成结算 | 原工具结果和实际选择的成功或失败分支不变 | 复用已有检查终态，禁止再补跳过或第二份工具结果 |

用本组真实 invocation 和已提交的决定、结果、终态核实归属。拒绝仅以 `poisoned`、`hasResult`、错误码或文本认定资格。普通 writer、预算、安装和 observer 故障均无此资格。它们与业务不确定同时出现时，优先停止推进。维持既有清理责任，拒绝新工具、审批、Hook、模型请求和新回合。

### 2. 在独占执行返回调度器之前处理冻结的 Post

`executeApproved` 仅在第一种出口且 writer 健康时处理同调用的未闭合计划。无计划直接返回，已闭合的复用。检查计划尚无启动或完成记录，按 `tool.SelectPostHookRoute(result, call.admission)` 得到 `PostHookRouteNone`。不满足条件则保留前缀，禁止强制改路由。

复用 `runSynchronousPost` 现有的 `none` 分支和 `completePostHooks`，让在线正常路径与此路径共用一次跳过逻辑。保存 `tool_post_hook_completed`，来源 `execution`，处置 `skipped`，原因 `HookToolNotSuccessful`。不生成 Post started、finished、后缀或反馈，不丢弃已冻结的有效 Pre 证据。保留现有提交观察、预算增量与 ticket 关闭顺序。不得在已封锁的实例上放开一般 `runPostHooks`、重读配置、构造脚本输入或派发异步任务。若此处中断，恢复仍按 `post_hook_recovery.go` 的 `recovery` 来源补缺，不能冒充在线完成。

### 3. 唯一提交者在确定边界写一次失败

1. 保持 `scheduleToolCalls` 的独占屏障。只有前序和当前结果、适用检查及预算均确认，才按原调用顺序记录未准入项的取消。后续任何一项提交失败都撤销本次收尾资格，保留已确认记录。每个调用一个结果。缺项或任何必要通知失败立即返回未完成组，禁止继续提交输出。
2. 复用 `commitToolOutputs` 形成有序输出。仅当全部结果齐备、原生提交 Sync、Finalize 和必要的 `NativeCommitted` 观察成功，且 writer 仍健康，才消费当组的收尾资格。已 Sync 后安装失败的字节由下次加载验证，不回滚，也不就地重试。
3. 在 `BodyExhausted`、普通调度错误、`ctx.Err()` 和下一轮输入领取之前处理已确认的不确定失败。复用 `closeReconciledToolTurn` 的失败 draft 与单次 append 逻辑，原 owner 用 `context.WithoutCancel` 写 `turn_failed(code=outcome_uncertain, cancelled=false)`。消息使用安全英文，指明回合结果不确定，避免仅 Hook 不确定时声称目标已执行。
4. 明确分离 journal 原因与宿主事件。成功收尾仍以 `fault.CodeSessionWrite` 向宿主报告一次 `session_write_failed`，并保持实例封锁。`internal/fault/public.go` 的 `Project` 优先匹配 `context.Canceled`，不能把迟到取消拼进主错误链。无需更改全局错误投影。终态构造或提交失败则只报告该失败一次，不再走第二个写入出口。宿主事件不证明落盘。
5. `agent_loop.go` 的 `handleTurnFinished` 依赖 worker 返回错误与实例封锁信号关闭循环。已成功追加失败记录仍须让 worker 返回非空错误，沿用既有排队输入处理和关闭路径。不能把记账成功当成 worker 成功。

未配对、writer 已 poisoned 或失去确认时同样只报告一次失败，重新打开时由合法前缀决定是否缺失终态。普通业务失败、G01 的样本准入失败、真正的取消与预算耗尽沿用各自路径。

### 4. 在释放调用前提取最少的恢复证据

`acceptToolOutputs` 在原有 `callComplete`、输入及 Post 选择、输出证据和 native envelope 校验成功后，在释放 `pendingCalls` 前归纳整组。任一位置存在 `ResultOutcomeUncertain`、`Hooks.Decision.Status == HookUncertain` 或 `PostHooks.Terminal.Disposition == PostHookUncertain` 即为不确定，末尾的取消不能覆盖较早的不确定。完整与元数据回放共用此规则。原生内容的进一步核对仍由 App 与 Provider 在恢复写入前完成。

将原来只表示已配对的布尔值收敛为一份有限状态，沿用原先的已配对判断供调用方读取。只丰富工具配对的事实，不新增整套回合分类。`ToolRecoveryPlan` 的唯一当前构造、`Validate`、`Clone` 和消费者同步修改。

| 工具状态 | 合法的计划形状 | 恢复动作 |
|---|---|---|
| 尚未配对 | 计划必须有非空真实 calls，不能带预设原因 | 保留 `ReconcileToolTurn` 的逐项恢复。已开始无结果的调用补不确定，未开始按原规则取消，`reconcileHookGate` 与 `reconcilePostHooks` 处理开放检查。合并原有和刚补出的证据后仅提交一次缺失输出 |
| 已配对且无不确定证据 | 无 calls | 不再准备输出，原回合补 `session_interrupted` |
| 已配对且有不确定证据 | 无 calls | 不再准备输出，原回合补 `outcome_uncertain` |

未配对的计划在 `Validate` 中仍逐项校验。已配对时没有 calls 可再次证明原因，证据来源必须是 Session 已校验的原组，禁止由 App 或 Runtime 猜测。拒绝非法值和矛盾组合，禁止附加自由原因字符串、保留整组调用或双构造器。App 在 `session_service.go` 与 `app.go` 的交接和复制不能丢失结论。仅有测试直接构造的计划要同步更新，关键验收必须从真实前缀回放，覆盖再次中断。

### 5. 与 G02 共用同一边界

先由 `fix-async-continuation-recovery` 判定 Stop、工具或普通中断，再在工具分支中解释上表。仅 steering、`AsyncAfterTools` 或合法的中间记录不改变配对状态。`acceptSampleBatch` 接受新组或无调用续轮时，原来清除 `toolOutputsCommitted` 的位置同步清除结论。终态结束该作用域。保持 `async_context.go`、`input_commit.go`、`prompt_submit_replay.go` 和 `compaction.go` 对配对事实的判断等价。只对现有合法前缀作解释，不放宽语法或鼓励在线不确定后继续采样。

## Risks / Trade-offs

- [误把仅持久化当成已安装] → 在结果观察、Post 记账、原生 Finalize 和终态提交切点分别利用现有可控故障。检查真实记录、宿主事件、脚本与工具调用次数。
- [掩盖原生错配] → 使用相同已提交前缀的下一显式请求作对照。非法证据在补偿前拒绝。已确认终态永不改写。
- [重复测试] → 完整回合复用 `exec_fault_test.go`，计划与检查补偿复用 `hook_recovery_test.go`、`post_hooks_test.go`，双协议只验证关键恢复路径，避免每个故障都跑完整矩阵。

## Migration Plan

先验明两条在线缺口及恢复归因，再将 Session 计划、App 交接与 Runtime 消费一起交付。无数据迁移、旧 reader 或版本标记。整体回退进程内契约，保留所有已确认记录。回退后未完成的回合仍有漏记或丢失归因风险。
