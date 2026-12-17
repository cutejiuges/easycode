## Context

基线 `5812471`。`internal/provider/provider.go` 的 `cloneReadyCalls` 已检查单次采样内重复。`internal/runtime/runtime.go` 的 `runTurn` 另有 `totalCalls`、`seenInvocationIDs`。`commitCallSample` 先写入，随后 `registerToolCall` 才把来源绑定到本地 invocation。`input_selection.go` 的注册表按本地 ID 索引，无法拦截另一份本地 ID 复用原生配对标识。`internal/session/replay.go` 的 `acceptSampleBatch` 在整轮中保留 Provider 身份，已有两个异步交付位置读取该数量。参见[故障对照](proposal.md)。

## Goals / Non-Goals

**目标**　两条路径使用同一精确身份规则，组内任一冲突都不能接纳本次样本的任何调用。错误分类仍由各自的可信边界决定。

**范围外**　不修改 wire、ID 的合法输入集合、工具声明、并发和审批规则。不改变本地 InvocationID 的生命周期或放宽旧日志验证。不建立跨会话登记表，不修复历史重复调用。

## Decisions

### 1. 共享最小身份集合，不复制事务

在 `internal/tool` 只提供一个针对已验证 `ProviderCallID` 的小型集合，零值可用，仅提供登记并报告重复以及计数的能力。调用者按原始字符串精确比较，使用 `ParseProviderCallID` 已有的 UTF-8 与长度边界。禁止混用 OpenAI item ID、本地 InvocationID 或协议预留字段。两处各有独立实例。

| 持有者 | 建立与释放 | 失败处理 |
|---|---|---|
| 在线 `runTurn` | 进入采样循环之前建立，跨同轮所有采样，回合返回即释放 | 任一冲突立即整轮失败，局部集合不再被读取 |
| 回放 `activeReplayTurn` | 每次合法 `turn_started` 建立，终态后释放 | 在现有每条 ready 校验位置登记，冲突立即退出本次回放，不能产生可用计划 |

两条路径失败后都没有回到同一组继续处理的入口。允许在对应私有集合中按序登记，**原子性约束的是对外接纳和持久化**。无需复制历史集合、设计撤销协议、改变回放为两轮扫描，或把集合挂在长生命周期的 Conversation。若以后引入同一回合内对被拒采样的重试，需重新设计接纳点。

### 2. 明确数量、错误优先级与唯一释放点

1. 保持原生 reducer、`inspectPreparedSample` 和展示身份核验。沿用 `runTurn` 的总量上限及 `commitCallSample` 的 Plan 模式检查。原有单采样重复由上游拒绝。不得为命中重复而改变既有先行错误。
2. 在 `commitCallSample` 的 deferred discard 保护内，于 `prepareSampleBatch`、逐项策略、生成本地 ID 和草稿之前完成整组登记。若末项冲突，前面合法项也不调用这些步骤。返回 `fault.CodeStreamProtocol` 与不含 ID 或参数的稳定英文摘要。禁止调用第二次 discard 或在此写第二个终态。
3. `runTurn` 的数量读取改用同一集合的计数，覆盖总量、steering、异步续轮和工具后交付位置，替换独立 `totalCalls`。超限在登记前检查，下一次读取仅发生于本次提交成功之后。让现有 `maxToolCallsPerTurn` 与 `registerToolCall` 使用同一个 `tool.MaxBudgetCalls` 的 64 次上限，保留“恰好达到上限”和“超过上限”的区别。预算预留与调用计数职责分离。
4. 成功路径仍按原顺序 append、Sync、finalize、登记本地来源与调度。失败交给原 `failTurn`、`releaseFailedContinuation` 和模型观察者。已经展示的增量按未保存样本处理，本次临时聚合不得变成线程 usage。G03 的不确定工具组收尾入口在这里不可用，因为冲突样本没有已接纳工具组。

### 3. 保留独立的回放校验

只替换 `active.providerCallIDs` 的登记与计数读取，包含 `async_context.go` 和续轮上限判断。保留 `seenInvocations`、原生证据、样本与调用索引、顺序和预算验证。相同 ID 复用只能跨真实 turn，不能借工具结果、checkpoint 或反馈交付重置。完整和元数据回放沿用相同顺序拒绝损坏记录。若一份日志既含完整重复记录又有可修复尾行，必须先拒绝该非法前缀，不得 repair。

### 4. 对照与故障边界

复用 `internal/app/tool_loop_e2e_test.go` 的两家本地服务。OpenAI 使用不同 response ID、不同 function call item ID，复用 `call_id`。Anthropic 使用不同 message ID，复用 `tool_use.id`，不虚构另一层 item ID。对照组仅替换第二次调用的配对标识及相应输出引用。至少一组在冲突项前放一个合法新调用。复用 `internal/session/replay_test.go` 构造已保存重复 ID 的损坏前缀。成功路径、拒绝后的下一显式输入分别用相同已确认前缀作规范请求、原生顺序、fingerprint 和 usage 对照。失败后 OpenAI 的瞬态续写资格必须清空，比较相同传输条件下的完整请求，不拿增量请求与恢复后的完整请求直接比较。

## Risks / Trade-offs

- [调用计数提前可见] → 登记后到提交完成之间只允许当前 owner 访问，不向观察者发布，失败直接退出。
- [扩大公共接口] → Tool 只封装 ID 登记和数量，不接受 Runtime、Session、sample 或 callback，不承担各层错误映射。
- [误伤合法重用] → 下一 turn 使用相同 Provider ID 和新的本地 ID 作为正例，两家协议都保留原生配对。

## Migration Plan

独立交付，无磁盘迁移。回退只撤回本次准入调整，不改写已确认终态。旧代码仍可能接纳跨样本重复 ID。
