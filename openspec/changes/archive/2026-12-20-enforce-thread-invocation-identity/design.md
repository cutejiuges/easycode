## Context

以 `f8e66ef8` 为基线。参见[提案](proposal.md)、[调用规格](specs/tool/invocation-loop/spec.md)和[回放规格](specs/session/jsonl-store/spec.md)。问题来自三个不同检查时点。

| 位置 | 当前事实 | 影响 |
|---|---|---|
| [turn.go](../../../../internal/runtime/turn.go) 与 [sample_commit.go](../../../../internal/runtime/sample_commit.go) | 每次 runTurn 新建 invocations。先检查总量、Plan 能力和本轮 Provider ID，再逐项检查策略、生成本地 ID、构造 Ready，最后统一落盘 | 已能拒绝同批与同轮重复。跨轮丢失占用，在循环中直接写入长寿命集合还会污染后续候选 |
| [transcript_projection.go](../../../../internal/app/transcript_projection.go) | NativeCommitted 在采样批次确认并安装后按本地 ID 检查 q.tools，且观察者可省略 | 此时拒绝已晚。不能把 UI 查询索引当持久化前的授权者 |
| [replay.go](../../../../internal/session/replay.go)、[replay_turn.go](../../../../internal/session/replay_turn.go)、[replay_batch.go](../../../../internal/session/replay_batch.go) | replayCursor 持有 seenInvocations。acceptToolSample 在 Ready 时登记，acceptFork 调整线程和 artifact 范围，未清空调用集合 | 完整和元数据回放已经按继承前缀拒绝。本次沿用该范围 |

## Goals / Non-Goals

- 让可以成功提交的调用在下次合法回放中仍可区分。判重单位为目标 journal 中实际保留的调用，禁止依赖当前上下文窗口、工具结果是否存在或调用方是否开启历史展示。
- 不更换随机生成算法，不跨无关线程建全局表，不修改旧日志或给 Catalog 增索引。G01 的 Provider ID 规则、真实输入绑定与 G07 的当前组配对保持独立。

## Decisions

### D1　把已验证的集合只读交给本次激活

完整回放在尾部校验、历史投影成功后把 cursor 已构建的集合封装为 Session 的只读值，拟称 `InvocationHistory`。私有集合只开放按 `tool.InvocationID` 精确查询。回放结束后不再写入，不交出可变 map。零值对应空历史。元数据路径只做既有检查并丢弃集合，不向 Catalog 提供查询能力。任何损坏、取消或返回前失败都不交付半成品。

**交接发生在 [sessionService.restore](../../../../internal/app/session_service.go) 成功返回之前。** 从完整计划取得只读值放到 assembledSession，由 [bindRuntime](../../../../internal/app/chat_binding.go) 经 Config 传入 Runtime，早于 [recoverChatRuntime](../../../../internal/app/chat_assembly.go)。不能只在 resume 赋值。[createStaged](../../../../internal/app/session_branch.go) 的分支路径调用 restore 后明确丢弃第二个返回值，若在 resume 填充，新分支首次激活会漏检，关掉重开才恢复约束。

| 入口 | 实际来源与生命周期 |
|---|---|
| 直接恢复、continue、启动选择器与聊天切换 | 选定目标后在其租约内取完整回放结果。历史身份不来自 Catalog、当前上下文窗口或来源聊天 |
| 普通分支、历史切点分支 | 用 stage 实际写入的目标前缀，包含祖先，排除未复制后缀。首次激活和再次打开必须相同 |
| 新根、独立 fresh | 从 emptySession 的空历史开始。不能从 ParentThreadID、RestoredCacheBaseline 或是否装配观察者推断 |
| 预览、rewind 列表、被撤销候选 | 即使共用 restore 也只消费本次只读值，未接管对象不能修改来源集合或取得其后续写入权 |

复用既有回放集合，避免再扫描完整 Tools 或在构造器内做不可中断的长循环。现有 [projectToolHistory](../../../../internal/session/tool_history.go) 生成的是展示材料，截取窗口、缺失观察者和补偿均不能影响接纳。无需引入独立身份服务、可替换策略或向 Runtime 开放 Session 集合的写权限。不要保存整份 ReplayPlan 或带闭包的索引。与 G24 同改 ReplayPlan 时保留两个正交字段，未完成义务清零不释放身份。

### D2　运行期只记成功批次的增量

Runtime 增加实例私有的已提交增量集合，初始化一次，随该线程激活结束释放。由同一在线回合提交者串行更新，沿用 [运行所有权](../../../../internal/runtime/runtime_ownership.go) 和 active 互斥。后台 Hook、工具 worker、查询者、控制循环不读写该集合。删除 turnRun.invocations，保留 turnRun.identities 及按轮的数量预算。

| 顺序 | 动作 | 拒绝边界 |
|---|---|---|
| 1 | 保留 sampleOnce 的总量检查、Plan 检查、整组 ProviderCallID.Register，继续使用已解码的原值 | 超限与协议失败先于本地生成。不得为了比较 ID 改变既有调用顺序、大小写或 G01 错误分类 |
| 2 | 沿用每项策略与生成器顺序。检查生成错误、Valid、历史、在线增量和本批临时集合。可复用已经准备的 invocation 列表或有界局部集合 | 本地重复沿用 `fault.CodeTurnFailed`，不包含原始 ID。只允许在内存生成候选草稿，不执行 AppendBatch 或发布 |
| 3 | 全组通过才提交 `provider_native_commit`、`sample_usage` 及连续 `tool_call_ready`。复用 commitSampleBatch 的接纳、Sync、回执和 Finalize | 未提交时丢弃候选。提交不确定或已提交而安装失败时封锁实例，重开按真实前缀重建，禁止重试 |
| 4 | commitSampleBatch 正常返回后立即合入全部 ID，早于缓存快照、组装和 NativeCommitted 通知 | 后置观察失败不回滚已确认身份，按现有路径停止。该次使用已提交的序号构造 origin 与详情 |

沿用 invocations 已构建的前缀做小范围检查即可，若使用局部集合则只活到本次 commitCallSample 返回。保留 transcriptQueries 对自身投影重复项的拒绝，不另建可回调的在线检查接口。本批临时状态不能越过失败分支。逐项直接污染 Runtime 的做法会让一个本来可复用的 ID 被未接纳的组占住。依赖重抽会掩盖生成器故障且改变调用次数。沿用 [sampleOnce](../../../../internal/runtime/turn.go) 对 PreparedSample 的唯一释放与展示结算。保留已提交输入、真实请求次数和先前成功采样。不得创建本批的工具活动、Hook、审批、artifact 或任务更新。

### D3　恢复与分支的身份边界

- [工具恢复](../../../../internal/runtime/tool_recovery.go) 在组内重新注册位置是消费已有调用。即使只有 Ready 或执行已开始，D1 已登记该 ID。禁止对补偿再执行在线判重。补完结果及原生输出后仍占用。
- [分支回放](../../../../internal/session/replay_batch.go) 使用切点以前的真实 Ready，包括祖先线程。原 origin 用于解释历史，不能因 thread 字段不同而跳过。独立根、未继承后缀可复用。保留[当前线程 artifact 授权](../../../../internal/app/chat_assembly.go)的独立过滤。
- 压缩、Stop 续轮、异步续轮、追加输入、工具拒绝、回合失败均不重置本地已提交集合。尾部半行与不完整批次仍由 Loader 处理，不能把未确认候选纳入恢复集合。既有非法完整记录继续报告损坏。

### D4　最小验证及交接

沿用 [Runtime 测试](../../../../internal/runtime/runtime_test.go) 的生成器配置与可控 journal，选择一个真实工具组，使第二轮后一个位置与第一轮冲突，再让第三轮复用本次未接纳的首个 ID。检查提交批次、工具执行次数、用量、事件和错误，不能仅断言返回失败。固定发生冲突的生成器仅放入测试，不新增 App 的可执行配置。

在已有恢复测试中从真实 ReplayPlan 经生产装配到下一次采样，验证前缀占用及未完成组补偿。当前唯一生产构造点 chatPlan.bindRuntime 直接把 Config 字面量传给 Runtime.New。若需注入生成器，将这段纯配置组装提取为该入口实际调用的私有函数，在 App 测试中使用同一函数的结果，仅替换 GenerateInvocationID，再交给真实 Runtime.New。不增加可注入的宿主字段。沿用 [双协议入口](../../../../internal/app/tool_loop_e2e_test.go) 的 TestProviderCallIDScopeAcrossSamplesAndTurns 与 TestToolLoopCrashPointsReconcileLocallyForBothProviders、[分支](../../../../internal/app/session_branch_e2e_test.go)和[缓存](../../../../internal/app/cache_e2e_test.go)。核对连续与恢复后的规范请求、原生顺序和 fingerprint。其中 TestProviderCallIDScopeAcrossSamplesAndTurns 只能证明 Provider 身份的规则，不能替代本地生成器反例。分支对照应在同一个目标首次装配和重开后分别观察，复用 TestBranchArtifactHistoryKeepsOutputAuthorityWithItsProducer 验证授权不变。把 Ready 前拒绝、Sync 未确认、Sync 已确认但 Finalize 失败、Finalize 后观察失败四种停点交给 [G23](../2026-12-20-centralize-runtime-failure-decisions/design.md)。

不等待 G23 实施。拒绝发生在组创建之前，仍由 sampleOnce 的请求结算、PreparedSample 的唯一释放和 turnRun.fail 收口。保留 G01 冲突的协议错误优先级。提交后失败不把已经确认的 durable 采样降回临时候选，写入未知不虚构序号。两种情况都不在当前 Runtime 再次尝试。G23 的组结论不接管此分支。

## Risks / Trade-offs

- [常驻成本] 按已接受调用线性增长 → 完整回放复用原判重键，在线仅增量，组内临时集合不保留。用长历史检验不重复全表拷贝，不持有 payload 或原日志。
- [门槛] 当前余量只够约 33 行纯测试 → 先测差值、扩展现有场景，不复制双协议矩阵。参考[治理计划](../../../../docs/roadmap/architecture-governance.md#复审后的治理计划)。
- [依赖] G23 也修改采样失败出口 → 先独立验收本项。G24 不得从恢复义务反推已用身份。

## Migration Plan

先固定反例与主规格的原有对照，再做 Session → App → Runtime 交接，最后移除按轮本地集合并验收。无数据迁移。需要撤回时成组撤回进程内交接，保留回放拒绝及实测证据。撤回会重新暴露在线缺口，不能据此解除功能暂停。
