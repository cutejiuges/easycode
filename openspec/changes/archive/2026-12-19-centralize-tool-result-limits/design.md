## Context

以 `62df5c9` 为起点。`internal/tool/result_budget.go` 中 `initializeResultBudget` 与 `(*ResultBudget).Allowance` 两次选择能力上限，Skill 和 Question 都写成 `128 << 10`。`result.go`、`skill.go`、`question_result.go`、`task.go` 和 `result_finalize.go` 另有上限判断。`internal/runtime/result_budget.go` 的 `resultAllowance` 在没有票据和账本时手写一份分支，缺少 Skill，因而会落入 256 KiB。

当前生产代码只有 `turn.go` 和 `tool_recovery.go` 两处构造 `toolTurnState`。前者设置 `NewResultBudget`，`tool_scheduler.go` 先 `BeginSample`，只读段在 worker 退出后按序查询额度。后者没有在线账本，普通补偿走 `freezeResultUsingEvidence`，`hook_gate.go` 的门禁补偿直接用安全额度。两条路径都没有证据表明在线 Skill 获得 256 KiB。测试须区分 `executeReadyFixtureCalls` 自动创建账本和 `artifact_commit_test.go` 直接调用 `persistToolResult` 两种入口。

## Goals / Non-Goals

- 同一能力只有一个静态模型预览上限。动态额度、反馈预留和恢复依据在各自边界消费该规则。在线缺少预算依据时失败关闭。
- 保持 UTF-8 字节口径、原数值、工具特定行为、保存策略、调用顺序及费用归属。不得向 Session 或 Runtime 复制限额表。
- 不改变 G07 的提交点与所有权，不等待 G15 引入新的验证入口。不调整 Provider context window、模型 token 估算、权限、Prompt、工具 schema、artifact 配额或 Session 形状。

## Decisions

### 1. 用 Tool 的一个纯函数映射能力与静态上限

在 `internal/tool/result_budget.go` 以包内、无副作用的 `resultPreviewLimit(capability)` 返回上限及非法能力错误。显式覆盖当前十种能力，未知或未来新增能力没有默认额度。无需 registry、配置注入、跨包策略接口或缓存。只有 Tool 需要按能力取得上限，Runtime 没有单独调用该函数的理由。

| 能力 | 模型预览静态上限及来源 | 仍独立判断的限制 |
|---|---|---|
| Read、ReadArtifact、Patch、Write | 256 KiB，`MaxModelPreviewBytes` | 请求行数、`ArtifactPageBytes` 页长、文件修改摘要与路径省略规则 |
| Exec | 256 KiB，`ExecModelPreviewBytes` 与当前通用上限一致 | stdout/stderr 捕获、落盘阈值、进程和渲染规则。保留候选指纹使用的实际额度 |
| Glob、Grep | 64 KiB，`MaxSearchPreviewBytes` | 条目与扫描上限、可见匹配、截断说明和全文保存 |
| Skill | 128 KiB，`domain.MaxSkillContentBytes` | 解析输入、元数据及附件有效性，不能把任意相同数字的输入限制并入预览策略 |
| Question | 128 KiB，`MaxQuestionPreviewBytes` 沿用 protocol 声明 | 原始问题、选项、回答个数及编码后完整响应的预检 |
| Task | 1 KiB，`MaxTaskPreviewBytes` | 完整更新、任务总量与记录编码上界。`SafetyResultBytes` 数值相同，语义独立 |

- `initializeResultBudget` 使用该上限生成初始 metadata。Glob/Grep 默认 `ArtifactNotNeeded` 仍属于结果初始化，查询函数不得修改保存状态。初始额度只约束结果，不代表已从回合取得可用额度。
- `ResultBudget.Allowance` 仅替换静态选择部分。动态余额、sample、活动票据与调用数约束仍由原账本验证。`Reserve` 和 `Commit` 沿用该入口。不要把查额度改成创建票据，也不要缓存一次查询结果供下一个调用使用。
- 结果初始化、带能力的单条验证和 `FinalizeResult` 使用同一上界。`WithBudget`、改参冻结、G15 的行内规则或现有 `InvocationResult.Validate` 最终接收相同约束。`ResultBudgetMetadata.Validate` 本身没有能力字段，只验证通用上界、`actual <= allowance`、合法原因及 `BudgetRejected`、`BudgetRecovery` 的实际字节不超过安全额度。只有得到真实预览后才能核对 `actual == len(preview)`。不要为通用 metadata 新增能力字段。
- 已经明确能力的预览器可以使用对应命名常量。检查 `exec.go` 的候选及 `exec_output.go` 等入口是否真正约束同一预览语义。不要因数值相同合并分页、捕获、指令体、反馈、编码或磁盘限额。不得改动候选绑定的预算值、摘要或模型输出。
- `internal/tool/model_output.go` 还检查模型输出组合后的真实字节。保留 Pre 与 Post 合计 16 KiB 等独立约束。只有 Patch、Write、Exec 可以携带这些反馈，`internal/domain` 中 `PostHookPlan`、`PostHookBudget` 的封闭格式验证和 `internal/protocol` 的 Question 限制继续独立存在。禁止为消除同值字面量让 domain 或 protocol 导入 Tool，或引入全局限额注册表。

### 2. 在线分配由回合账本和当前调用的票据决定

`turnRun` 创建一个账本，G07 创建的每个在线组只启动一次 sample，当前调用是唯一活动票据的持有者。G16 查询接收已经确定的调用位置或实际 invocation。无预留时查所属回合账本，有预留时只能读该位置的 `BaseAllowance()`。不从 capability 反推身份，不新增跨调用 map、可变全局或复制的票据字段。`ResultBudgetTicket.BaseAllowance` 自身不验证是否仍活动，因此关票和撤销时必须在同一个拥有者处移除引用。重入只能读已冻结结果，不能凭旧引用再次请求额度。

| 现有入口 | 应使用的依据 |
|---|---|
| `readonly_batch.go` | 先收齐材料，再由提交者逐项确定保存、渲染与观察。`ReadonlyMaterial.Finalize` 决定搜索可见项和 ReadArtifact 页，随后统一冻结只确认最终元数据与证据，不再选择窗口、推进页游标、请求新额度或重新保存 |
| `post_hooks.go`、`exclusive.go`、`exec.go` | 计划前查询总额度。预留后用基础额度作 `InputRewriteBodyAllowance` 预检，`WithPreviewAllowance` 绑定实际可展示正文与候选指纹。改参说明不得在同一份额度上重复减除 |
| `user_question.go`、`task_progress.go` | 同一调用的有效额度用于问题最小结果和答案预检，或任务结果预检。不在预检时记账 |
| `hook_gate.go`、`tool_output.go` 与审批拒绝 | 保持 G07 的冻结与写入顺序，已有票据沿用，没有预留时才为实际结果取得票据。写入者不选择静态上限 |
| `tool_recovery.go` | 按已验证的恢复计划使用原额度或补偿规则，不走在线查询。不得为了调用方便创建新账本 |

G07 负责在线组绑定预算、失败时停止准入、票据释放和补偿入口隔离，G16 删除仍存在的静态回退并检查每一处消费者。若 G07 已因收窄入口移除某个分支，核对差异和可达性即可，禁止先恢复旧逻辑再删除。在线缺失必要依据时在新效果前失败，不允许因后续额度错误跳过已确认的执行。直接使用内部提交函数的测试应补齐与真实入口相同的预算与接纳前提，继续保留本来要观察的 Sync 前后事实。

补偿入口只接受 G05 已验证的未完成位置，不能依据空账本或自报的 reason 授予恢复权限。已存正常结果在重开时仍保留 `InputResultExecution`。若发现既非在线也非恢复的真实调用路径需要额度，先修订本方案，禁止重新加入默认分支。

### 3. 固定计算与计费次序

设 `S=1 KiB`，`n` 是当前 sample 剩余调用数（含当前项），`p` 是本回合已结清调用数。预留前先验证输入和计数范围，避免下溢。沿用以下计算。

```text
A = min(本能力静态上限,
        512 KiB - sampleUsed - (n - 1) * S,
        2 MiB - turnUsed - (64 - p - 1) * S)
R = 有同步模型反馈预留时 min(16 KiB, max(0, A - S))，否则为 0
基础额度 = A - R
```

- `A` 小于安全空间是账本不变量错误。预留取两个独立剩余额度的最小值，不能把两份安全空间相加。`BeginSample` 只重置 sample 计量，同回合追加输入和后续 sample 不重置 turn。
- 同步 Pre 与可能选中的 Post 成功、失败分支共用一个 `R`。只按实际选中分支交付。未选中也不能倒回去放大已冻结正文。改参说明在基础额度内。反馈单独随真实提交序号记增量，异步反馈走独立交付约束。 对实际进入执行的改参调用，事先保证完整说明后仍有安全空间。未执行或恢复补偿按现有规则使用短说明。仅当 reason 为 `BudgetRejected` 或 `BudgetRecovery` 时，整条预览含说明仍受 1 KiB 约束。
- G07 唯一一次 `CommitBase` 接收实际 Sync 的基础结果。`CommitFeedback` 只接纳递增序号且在预留内的增量。同批的最后一项与终态增量合并一次。`Close` 释放未用部分并推进计数。Task 接收前取消沿用原位置和票据，未提交候选零计费。明确无持久化事实且允许撤销时才 `AbortReservation`，禁止冲销未知提交。
- `BodyExhausted` 沿用关闭后回合余额与剩余位置安全空间的比较。Task 的固定 1 KiB 或单次搜索触顶均不单独导致全局耗尽。已接纳执行必须完成，后续未执行调用按原约束返回安全错误并配对。 已经耗尽的状态保持到回合结束，后续安全结果较短也不恢复正文额度。

可用一组固定数字核对实现。假设本回合尚有充裕空间，同组前两项共实际使用 488 KiB，还剩 Exec 和 Read。Exec 至多可用 23 KiB，预留 16 KiB 后基础为 7 KiB。若正文和改参说明合计 4 KiB，实际同步反馈 1 KiB，关闭后最后一项 Read 可用 19 KiB。按已分配总额扣账或把预留和实际费用重复计算都会偏离这一结果。

### 4. 回放验证历史用量，恢复只补缺口

区分 `internal/session/replay_tool.go` 与 `post_hooks.go` 使用的临时回放账本、G07 的在线账本和 `internal/runtime/tool_recovery.go` 的补偿。回放可以用原序事实重建本地票据以验证日志，不能给已存结果改价，也不在运行中的回合再次扣费。

| 证据 | 必须核对的关系 |
|---|---|
| 无适用同步预留的单段结果 | 原 metadata 满足静态上限、实际字节与正文匹配。沿用 `acceptResult` 以本地顺序额度和存量 actual、reason 组装只用于核账的 metadata，实际消耗必须可容纳。不把本地额度写回，不对该路径新增一律等额要求 |
| 有同步 Pre 模型槽且没有 Post 计划 | 普通结果按已有 Pre 事实核对唯一预留，即使没有实际反馈正文也不能改走普通路径。基础额度等于 A 减 R。验证 Pre 增量并在结果确认后关闭。`BudgetRecovery` 没有 Post 计划时沿用安全补偿例外 |
| 已有同步 Post 计划 | 验证 `Plan.Allowance` 与历史顺序、`Plan.ModelFeedback()`、真实分支和预留，检查基础额度等于 A 减 R。只按已保存的增量和实际批尾序号累计，terminal 核对余额并关闭一次。无选中分支也需要终态 |
| 合法未完成前缀 | 只承认完整批次。恢复时已存结果原样装入。判断缺口按 G05 位置与确认过的检查事实，不能用缺失在线票据推断缺少结果 |

`ReconcileToolTurn` 中 ready 和 started 补偿当前各调用一次 `FinalizeResult` 并忽略错误，再经 `persistToolResult` 冻结。改为在已知真实来源、目标额度和 `BudgetRecovery` 时统一调用已有的改参冻结规则，明确传递错误。已有 Post 计划就取 `Allowance - Reservation`，否则使用 `SafetyResultBytes`。未完成门禁仍走 `writeHookGateResult` 的原子拒绝批次。三条路径都不得丢失错误、写零值结果、在补偿前启用在线账本或重复添加说明。`BudgetRecovery` 的实际预览最多 1 KiB，不能把所有已规划的基础额度也强制设为 1 KiB。

### 5. 用可观察行为验证策略

- 在 `TestResultBudgetOrderedReservationAndActualCharge` 及已有专用用例中选择差异边界，比较初始化、实际授权和冻结结果。区分有序动态余额、静态上限、单个 UTF-8 字符跨字节边界、短正文但元数据超限、未知能力。用明确的业务数值断言，避免复制生产 switch 或增加十项工具乘各预留分支的矩阵。
- 复用 `TestTaskCapDoesNotExhaustFollowingRead`、`TestPreAndPostShareOneReservationAcrossActualRoute` 及回合耗尽用例。核对小额 Task 后仍能 Read，同能力相邻调用不串票据，反馈仅按实际 delta 计费。用既有 Runtime 屏障覆盖取值顺序，不增加并发压力循环。
- 保留 Skill 超额时完整拒绝且无附件、Question 不接受半份答案、Task 不安装超额候选、Read 无有效观察、搜索截断与 artifact 引用、Exec 尾部与修改类真实终态。用已有测试覆盖相应策略，只在证据缺口处补最小断言。
- 对照双 Provider 原生顺序、规范请求字节、缓存 fingerprint 和恢复后的冻结正文。回放包括普通小额结果、同步反馈与一次缺失结果补偿，验证第二次打开不改变日志。

## Risks / Trade-offs

- 直接把 nil 分支补成另一套静态值会掩盖在线装配错误。通过在线与恢复的入口区分、同能力错票和无账本故障验证防止回归。
- 将所有相同常量收敛会改变其他协议的限制。仅统一按能力选择模型预览上限，逐处检查用途和单位。预算变小不能改变既有审批结果、执行效果或持久化事实。
- G15 同时涉及 `internal/tool/result.go`。如果 G15 已交付，在公共标量验证中接入同一规则。如果 G16 先落地，保留原验证入口，G15 迁移时复用。合并后只保留一处能力映射。

## Migration Plan

G07 验收后，先对照在线和恢复调用链，再统一 Tool 上限，最后删除 Runtime 回退并核对各预检与恢复入口。独立通过全仓门禁后，与 G15 联合验证。可单独回退本项的取值迁移，保留 G07 的组所有权和 G15 的校验分层。无需调整数据、版本、fixture 或现有限额。
