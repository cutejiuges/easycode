## Context

基线 `f8e66ef8`。参见[提案](proposal.md)、[恢复要求](specs/session/resume/spec.md)及[预览要求](specs/session/preview/spec.md)。G05 已把主回合收敛为一个 TurnRecovery。G08 明确回放取消与交付边界。剩余分歧出现在主回合以外。

- [replayCursor](../../../../internal/session/replay.go) 在 EOF 调用 classifyTurn，完整投影另由 collectIndependentRecovery 设置四个可选字段与 pendingHookRuns。[独立运行](../../../../internal/session/hook_runs.go)还能区分同步和异步。当前只有 App 知道如何组合这些字段。
- [sessionService.resume](../../../../internal/app/session_service.go) 在 writer 接管后用六项并列条件设置启动保守标记。[preview](../../../../internal/app/session_preview.go) 少列 SessionStart 和 PromptSubmit。[历史选择](../../../../internal/app/picker_rewind.go)又有自己的集合。PromptSubmit 依附活动回合，缺少单列并不能证明存在漏判。
- [SessionStart 的回放规则](../../../../internal/session/session_start_replay.go)允许在已安装的手动压缩后打开来源为 compact 的检查。此时可以没有活动回合、待修复尾部、未完成压缩、PostCompact 或独立运行。此合法前缀是预览的首要反例。实施时用真实草稿及现有恢复链先确认，不能预先宣称已跑通。

## Goals / Non-Goals

Session 一处解释某个合法前缀还欠哪些工作、哪些阶段可能产生写入。App 沿用原有租约、writer 和恢复执行者，分别记录实际修改和最终清理。只读界面在同一输入下看到同一未完成结论。保留 G23 区分的各类工具前缀。

不改变 Compaction、Hook 与回合语法，不能新增记录或恢复时就地改写。无自动重跑、后台补偿器、跨层回调、统一事件队列或动态处理器注册。Catalog 元数据不承担可执行恢复，预览不参与候选许可。

## Decisions

### D1　保留主结论，只封装独立义务

继续使用 `ReplayPlan.TurnRecovery()` 和 G05 现有封闭联合。只把公开的四个独立中断字段和 pendingHookRuns 收进 ReplayPlan 的私有值。由 ReplayPlan 给出以下查询，调用方不能写回字段。主结论已经有只读入口，额外导出的 RecoveryObligations 再包一层会迫使所有主回合消费者迁移，还容易保留两份主结论。独立工作不建立枚举组合、通用步骤列表或面向 App 的错误决策对象。

| 可问的问题 | 答案及用途 |
|---|---|
| 有无未完成工作 | 由 `ReplayPlan.HasRecoveryWork()` 聚合主结论非空或存在独立义务。供预览和当前来源是否完全收尾使用。不包括 Loader 尾修、仅待投的反馈、过往普通失败或可能出现的未来检查 |
| writer 接管后是否进入可能修改的阶段 | App 使用 `plan.HasIndependentRecovery()` 与已选出的普通 InterruptedTail 组合。独立项是否存在只在 Session 内定义，两项查询复用同一判断。保留只有异步项时的保守标记，因为在移交前已开始准备结算。纯 Tool/Stop 留在后面的接管点 |
| 当前具体需要哪些事实 | 中断压缩仅返回还原和收尾实际消费的起始证据及存在性。PostCompact、SessionStart、PromptSubmit 保留已有具体计划的值与存在性，复用其关闭草稿构造。同步及异步运行沿用原顺序、按需分别取出。主结论只分派一次，Tool/Stop 只转交对应值 |

归并在 [EOF](../../../../internal/session/replay.go) 既有判定成功后完成，沿用相同取消点、语法校验与错误分类。元数据路径仍执行相同合法性判定，无须构建草稿、复制用户历史或导出半个计划。冻结后的集合不再向外暴露可变指针和底层切片，按需生成现有草稿或给出只读计划。未成功交付不暴露部分结果。G22 的历史身份集合具有更长寿命，不能随义务消费而释放。

[orderedRestoreRecords](../../../../internal/app/compaction_restore.go) 在预览和恢复两条路径都要插入中断压缩来源，保持原 StartedSequence 排序以及相同的 Scope、ID 与 Source。不能把一个包含内部指针的 ReplayedCompaction 原样导出。所有可变返回材料必须隔离，重复查询和另一消费者看到的证据不受调用方改动影响。已关闭压缩的完整列表及其任务快照仍走原路径。

### D2　阶段顺序与唯一写入者

保持 [sessionService](../../../../internal/app/session_service.go) 负责接管前半段，[chat_assembly](../../../../internal/app/chat_assembly.go) 负责余下阶段。可抽出一个有明确输入输出的 writer 前置收尾函数，避免在两个宿主分别编排。不能让 Session 操纵 App 资源，也不能让义务值持有 writer、Runtime 或 Context。

| 阶段 | 进入和执行顺序 | 失败边界 |
|---|---|---|
| 只读验证 | 先独占 Open，再 load 和 restore，验证线程、Provider、原生历史、[压缩](../../../../internal/app/compaction_restore.go)及主结论。普通中断仅交 writer，Tool/Stop 先存入 pendingTurn，使 [bindOnline](../../../../internal/app/provider_binding.go) 能在修复前执行 CheckStopRecovery，然后确认根或分支持久性 | 未通过不修复、不接管。lease 由当前持有人释放。未知主类型按损坏处理 |
| 尾修和接管 | Loader 的 NeedsRepair 独立决定。调用前标记可能修改，之后用 repair 报告和具体错误记账。检查取消，在同一租约内启动 writer | 保留 writer 实际移交标志和失败清理。禁止释放再打开。义务为空也不能跳过必要修复 |
| writer 前置 | 按 D1 标记，依次处理实际存在的中断压缩、PostCompact、SessionStart、PromptSubmit。这里表示优先关系，受保护的计划不允许任意同时出现。维持每个现有结算的粒度，压缩中断在确认后才更新不可用计数 | 已安装的 checkpoint 保留。前一项失败，后续一律停止。先前的已确认修改不消失 |
| 运行与普通中断 | 沿用先准备延后异步草稿、再逐条提交同步运行终态的顺序。仅 InterruptedTail 在此写一次 `turn_failed`，原因为 `session_interrupted`。核实接管和取消 | 独立运行仍使用 `origin=recovery` 及原有不确定状态。不得批量合并而改变部分成功的前缀。仅将尚需处理的值移交 |
| Runtime 接管 | 打开并维护 artifact、装配查询与工具、绑定 Runtime。只有 Tool/Stop 在调用各自 Reconcile 前标记可能修改，成功后更新历史投影 | 复用 [G23](../2026-12-20-centralize-runtime-failure-decisions/design.md) 的实际前缀，不重建审批、不重跑工具或模型。未配对与已配对未封存分别处理 |
| 延后收尾 | 主工作成功后逐个提交剩余异步终态。即使无主回合也要完成。最后 finishJournalRecovery 解除观察，再进入正常在线生命周期 | 取消或失败后由原清理栈退出。重开只依据磁盘实际前缀，不能复用上次剩余列表 |

**接管前后按真实取消语义处理。** [Tool 补偿](../../../../internal/runtime/tool_recovery.go) 成功进入 beginRecovery 后使用 context.WithoutCancel。App 在将工作交给 Runtime 前最后一次检查 ctx，观察到取消就停止，不能在早已取消时仍启动整段补偿。检查通过并开始交接后取消可能与接管竞争，按实际提交返回。已经接管的工具段由原执行者完成到终态或首个失败，取消不能制造一个可撤销的假回执。返回后在延后异步结算和交付前检查取消。若此时还有异步项，下一次重开只补它们。不能把整个装配过程改为 WithoutCancel。

[Stop 补偿](../../../../internal/runtime/stop_recovery.go) 仍使用现有逐次提交条件。缺决定时按冻结前缀处理，已有决定且 PendingFeedback 时只交付缺失的原生批次，已交付不再传送。投影失败时先前确认的提交仍须报告。[提示提交](../../../../internal/session/prompt_submit_replay.go) 可能先结算 started 再另写关闭，这两个批次之间可以再次中断。不可把这些动作强行统一为一批或一种取消策略。

[Runtime.Config.InterruptedTail](../../../../internal/runtime/runtime.go) 当前没有真实赋值，不能用一个默认 false 的标志证明前缀已收尾。由 sessionService 确认普通中断成功后才交付 writer。移除无消费者的字段及构造分支，保留 session.InterruptedTail 类型、Runtime 原有独占和 beginRecovery 健康检查。分支 stage 及 fresh 不走 resume 补偿流程，仍保持 G22 的独立身份交接。

### D3　意图、事实和宿主决策分离

- [recoveryAttempt](../../../../internal/app/recovery_attempt.go) 继续归单次宿主持有。startupMutation 只表明进入可能修改的阶段，不能推出 committed。repair 以 Repaired 为准，AppendBatch 成功后才累计 committed，只有 Session 的不确定标记累计 uncertain。两个事实可同时为真，后续失败或取消均不得覆盖先前事实。
- artifact 维护只用真实 CleanupReport，最终关闭只累计 cleanupErr。[恢复执行](../../../../internal/app/picker_executor.go)与[候选所有者](../../../../internal/app/picker_owner.go)保留来源许可、候选取消、实际保留和状态不明提示。候选清理不安全或来源已失效时不宣称能继续。初次启动仍以进入修改阶段、已修改、结果不明或清理失败为保守失败判据。
- writer 移交前由服务负责关闭，之后由原装配栈负责。复用 CloseResult 区分之前的写入失败和最终清理。等待超时后仍等待原持有人。与 [G25](../2026-12-20-complete-resource-close-reporting/design.md) 共用此清理出口，不将连接或捕获器的清理错误标成 journal 变更。

区分以下出口，不能将三者归并为一个“恢复失败”值。

| 发生位置 | 真实判断依据 |
|---|---|
| 启动选择器与直接启动 | 启动恢复进入修改阶段后失败不能自动换线程。保留明确取消并清理成功的退出分类。无 recoveryAttempt 的直接路径照常传递写入和关闭结果，不构造虚假报告 |
| 交接接收前 | [returnToSource](../../../../internal/app/picker_owner.go) 仅在候选清理完成、来源仍活跃并归还许可后恢复来源。committed 或 artifacts.Durable 表示有已确认保留，uncertain 和 Changed 且非 Durable 独立提示。先前 poison 与最终清理错误不混淆。新建和分支使用 publication，不套用恢复提示 |
| 交接接收后 | 已接受即不能再回来源。源最终关闭失败或超时须等待同一个 owner，目标不得挂载，保留已有创建结果。G25 验证真实已激活来源的清理失败。G26 只消费宿主结果。未激活的候选没有在线模型或工具操作 |

**把恢复事实核对到显示出口。** [chat_shell](../../../../internal/tui/chat_shell.go) 在 PickerPrepared 拒绝候选时会写 cancelNotice。收到 PickerCancelled 后若直接用它替换 result.Error，会覆盖 returnToSource 附上的保留或不确定说明。仅在本次匹配的非创建类目标恢复返回来源时合并两者，已有安全宿主结论优先保留，在 [returnFromHandoff](../../../../internal/tui/chat_resume.go) 的显示上限内展示局部拒绝理由。空消息沿用原有默认处理。不要解析消息文本、增加新回执或在 TUI 自行推断写入结果。保留目录不匹配、创建公告与迟到消息过滤。这一小处展示责任随 G24 交付，不能依赖可延期的 G26。

### D4　只读消费者与回归证据

预览使用 `loaded.NeedsRepair() || plan.HasRecoveryWork()`，成功时只投影，保留取消、损坏、路径与租约处理。历史选择用 HasRecoveryWork 检查当前来源是否已闭合，另行校验 identity、来源写入者安全状态、历史切点与 HasBlockedHookCuts，不能把过去合法切点与当前未闭合状态混为一谈。[压缩还原](../../../../internal/app/compaction_restore.go)仍能验证中断操作的实际来源，不能只取一个布尔值。

优先复用[回放](../../../../internal/session/replay_test.go)、[激活](../../../../internal/session/session_start_test.go)、[预览](../../../../internal/app/session_preview_test.go)、[压缩前](../../../../internal/app/pre_compact_resume_test.go)、[压缩后](../../../../internal/app/post_compact_recovery_test.go)、[多批 Hook 恢复](../../../../internal/app/hook_resume_test.go)、[候选取消](../../../../internal/app/in_chat_recovery_test.go)及[交接](../../../../internal/app/picker_handoff_test.go)。选真实前缀，比较完整与元数据合法性、预览前后原字节、每次追加的 kind/seq、真实执行次数、两次独占重开及许可释放。重点覆盖独立 SessionStart、仅异步运行、同步与主回合并存、部分成功后不确定及候选退出。TestSessionStartCompactFixturePrecedesPendingStop 自带主回合，不能单独证明预览修复。须另取手动压缩场景，用 [真实激活用例](../../../../internal/app/session_start_e2e_darwin_test.go) 或等价的现有测试材料截取已安装 checkpoint 后、独立计划未关闭的合法前缀，并核对 [选择器显示](../../../../internal/tui/session_picker_view.go)。

## Risks / Trade-offs

- [过早标记] 用 HasRecoveryWork 统一设置启动 fatal 会把纯 Tool/Stop 提前 → 单独保留阶段判断并验证接管前失败。
- [遗漏] 用主回合是否存在近似全部工作会漏掉合法独立义务 → 清掉 App 中重复的条件清单。不得为构造组合放宽原回放规则。
- [开销] 把所有工作预编译成草稿可能给只读查询带来复制和新错误 → 只保存既有证明，写入前再按原步骤生成草稿。

## Migration Plan

先固定前缀和候选失败对照，再收拢 Session 表达，按 writer、Runtime、预览和历史选择迁移所有生产与测试消费者。同一变更移除旧可写字段和重复查询，保留 [G22](../2026-12-20-enforce-thread-invocation-identity/design.md) 的身份交接。无格式迁移。回退按 Session 与 App 一起撤回，已写入日志照原语法读取，禁止删改补偿前缀。
