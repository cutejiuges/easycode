## MODIFIED Requirements

### Requirement: Interrupted and failed turns cannot become fabricated history

resume SHALL 只把 durable 且经语义校验的原生事实恢复为 Provider 历史，包括 `provider_native_commit` 的 subagent_result_context、async_hook_context 及已应用 SessionStart 关闭中的原生增量。仅含 `turn_started`、`turn_failed`、未完成 batch 或部分流式文本的 turn MUST NOT 被补全为成功提交；当前文本切片不要求重放失败 turn 的完整 transcript。尾部修复结果 SHALL 可诊断地报告，但不得把修复内容或原生 payload 输出到 TUI 错误中。

若当前回合的最后业务状态为已提交的 `turn_started`、含真实 initial 输入的批次、已闭合工具组后的异步上下文或 steering 批次、已投递的独立委派结果上下文或无 calls sample 与异步上下文的完整续轮批次，且没有 terminal，即使其后已有独立运行记录，应用 SHALL 在完成全量 load/repair、配置兼容检查和事务式 Provider 恢复之后、向 TUI 暴露可用 Session 或接受新 turn 之前，使用原 turn identity durable 追加唯一的 required `turn_failed`，其机器可读 code 为 `session_interrupted`。该补偿记录只收口 lifecycle，不得加入 native history、重放旧输入或调用 Provider；append/Sync 失败 MUST 使 resume 失败并阻止后续副作用。配置不匹配或其他恢复校验失败时不得写入该补偿记录。

#### Scenario: Resume after a cancelled turn

- **WHEN** 最后一个 turn 在任何用户输入或 sample native commit 前被取消或失败
- **THEN** 恢复后的 native history 与该 turn 开始前相同
- **THEN** 下一次请求不包含失败 turn 的用户输入或部分 assistant 文本

#### Scenario: Resume after repairing a tail

- **WHEN** loader 修复了最后一个未完成 batch
- **THEN** 应用只恢复此前 committed records，并以安全摘要报告 Session 已修复

#### Scenario: Close a committed interrupted turn before reuse

- **WHEN** 合法 journal 的最后状态是只有 `turn_started` 的 interrupted tail
- **THEN** 应用恢复此前 committed native history并在网络请求前 durable 追加 `turn_failed(code=session_interrupted)`
- **THEN** 新 turn 只能在该失败边界 Sync 成功后开始，旧用户输入不会被自动重发

#### Scenario: Fail while closing an interrupted turn

- **WHEN** interrupted-tail 补偿记录无法 append 或 Sync
- **THEN** resume 返回安全英文 session 错误且不进入可交互状态、不调用 Provider

恢复 SHALL 保留失败 turn 中已 durable 的用户输入和成功 sample，并以真实 turn 归属投影。内存 queued/claimed、草稿和返还托盘不属于恢复事实，不自动重放；input-only tail 在新输入前按原 turn identity 追加唯一 session_interrupted 失败终态。

#### Scenario: Resume committed steering without issuing a request
- **WHEN** steering 输入 Sync 后进程退出且没有下一 sample
- **THEN** 恢复保留用户文本，本地收口旧 turn，零 Provider/工具调用；用户之后提交的新任务携带完整原生历史

### Requirement: Recover foreground delivery only from verified local linkage

父恢复 SHALL 先取得父排他所有权，验证完整已提交前缀。对前台已准入且缺失原调用结果的位置，以及按后台交接契约须补独立结算的位置，按确切子 ID 定位私有日志，并在任何修复前按父到子的顺序取得所需排他所有权，完成两侧身份、原生、预算和终态核验。同一有效工具组最多有两个已准入但缺结果的委派。按父调用顺序检查全部缺口。已核验的完整凭据、已确认无完整凭据和未检查必须逐项区分，禁止交叉、重复或部分安装。核验覆盖全部缺口后才可将计划用于写入，补偿入口须在首次写前拒绝不完整计划。子租约由宿主持有，成功时一次移交装配，失败时由当前持有者逆序逐个释放。任一缺口核验失败时禁止先行修复或补写任何位置。每份句柄只消费一次，任一关闭错误均需继续收回其余句柄，保留原错误并单独计入恢复清理失败，禁止作为普通忙重试或恢复交互。父子验证须早于父尾修复、独立事实补偿、产物清理及首次追加。保持原句柄至对应耐久确认结束或明确中止。不遍历子目录，不重跑子线程、模型、工具、Hook、审批或用户输入。旧回合按原顺序完成必要配对并只关闭一次，禁止自动继续。

#### Scenario: Cancel a ready-only delegation
- **WHEN** 父记录有 ready 而无 started
- **THEN** 按原位置补 cancelled/session_interrupted_before_execution。不访问或创建子日志

#### Scenario: Redeliver a complete receipt
- **WHEN** 子 subagent_finished 与父实际准入、子终态、采样、投影及额度匹配且已确认文件和目录耐久，父无结果
- **THEN** 安装原执行来源的冻结字节、状态、用量和预算原因，保持原 allowance。禁止降为 recovery、重新计时或再次扣费

#### Scenario: Resolve an unprovable result conservatively
- **WHEN** 父已准入且目标确实不存在，或只有合法子前缀，包括已有子回合终态但没有完整完成凭据
- **THEN** 未交接时父按原位置补 recovery 的 outcome_uncertain，安全预览至多 1 KiB。子文件只读取证。忽略符合现有装载规则的未提交尾部，禁止改写子文件。不得重建子成功或人工接管该线程

#### Scenario: Refuse ambiguous I/O and mismatched evidence
- **WHEN** 子线程被占用、打开或持久性确认失败、父子关联错配、已提交中段损坏或终答与冻结凭据不符
- **THEN** 占用且所有清理成功时返回可重试忙，其他失败明确拒绝恢复，不补写父结果，不把错误当作文件缺失。完整性或关联检查未通过时双方不得修复

#### Scenario: Stop at the next missing fact
- **WHEN** 父已有结果、整组输出已配对或补偿期间再次退出
- **THEN** 已有前台实际结果或后台独立结算的位置不再读取子日志。其余已准入缺口仍须核验，顺序补齐缺失结果、原生输出及唯一失败终态，保留不确定原因。全部结清再恢复无额外结果、输出、事件、收费或模型请求

#### Scenario: Validate before touching a repairable parent
- **WHEN** 父尾有可修复半行，但关联子日志被占用、为空、仅有半个起点、损坏或属于另一调用
- **THEN** 不截断父尾、不先补偿其他待处理事实、不清理产物或改写任一日志。释放本次取得的所有权，确认不存在与打开失败不得混淆

#### Scenario: Respect ownership when reconciliation is interrupted
- **WHEN** 父补交已经 Sync，后续内存投影、启动清理或整组原生配对中止
- **THEN** 下一次只按父持久前缀补缺，不重启子操作、不重扣额度、不再读已交付项的子文件。已有父结果保持原执行或恢复来源，严禁相互改写

#### Scenario: Validate the second child before repairing anything
- **WHEN** 父日志有半行，第一项凭据完整，第二项日志忙、损坏或属于另一调用
- **THEN** 全部租约归还成功时，占用报告可重试忙，损坏或错配拒绝恢复。父尾和两份子日志字节均不变，第一项未补交

#### Scenario: Reconcile unequal evidence
- **WHEN** 第一项已准入且确认没有完整凭据，第二项凭据完整
- **THEN** 前项按安全额度补不确定，后项按原额度安装实际结论。整组按序配对，旧回合保留不确定原因。不得通过前项缺证丢弃后项

#### Scenario: Reopen between two parent results
- **WHEN** 第一项父结果已 Sync 后再次中断，第一份私有日志已不可用
- **THEN** 仅第二个缺口需要核验。完成后再次重开不补写任何记录，不访问私有日志也不产生模型请求

#### Scenario: Distinguish an unchecked slot from missing evidence
- **WHEN** 两项都缺结果，但仅核验了 A，或计划拿 A 的证据重复填充、错位绑定 B
- **THEN** 在修复和首次追加前拒绝。直接将不完整计划交给补偿入口也不能写入首项，更不能将未核验的 B 推断为缺证

#### Scenario: Escalate failed release even when the peer is busy
- **WHEN** 第二项忙，回滚时第一份租约 Close 报错，或移交后补偿中止、主动释放失败
- **THEN** 每个已取得句柄只关闭一次，继续清理其余项，原错误和清理错误分别保留。选择器不得继续交互或把组合故障报告为可重试忙。已经确认的写入保留真实前缀

#### Scenario: Seal the recovered turn after a second interruption
- **WHEN** 旧回合的有序输出已补齐但失败终态尚未写入，或者两个缺口均凭完整凭据补交
- **THEN** 离线恢复仅追加缺失的唯一失败终态。本组任一结果或同步检查不确定时采用 outcome_uncertain，否则采用 session_interrupted。已有配对不能重编，不自动重跑或继续采样

## ADDED Requirements

### Requirement: Recovery distinguishes handoff pairing from missing background settlement

取得父独占租约后，恢复 SHALL 在任何修复、补偿或清理写入前验证父完整前缀和所有实际缺口。即使活动回合已经结束、切换到后续回合、仅缺原生输出或没有前台工具恢复任务，存在已确认交接但缺独立结算时仍须按真实关联取得该子租约，按前台相同规则核验整个私有前缀、原生证据、额度、终态与目录耐久性。所有验证完成前禁止修改父子日志。遇忙、损坏、关联不符和清理失败沿用严格拒绝与租约回收规则。

若没有已确认交接回执，MUST 沿用普通前台补偿，不按控制消息或私有日志推断交接。已有回执时，缺输出只补原回执，结清其他未决义务与适用的旧回合失败终态，再单独补一份缺失结算。完整有效子凭据使用真实执行结论。只有确认目标缺失或合法未完成前缀才使用后台不确定结论。禁止修改已结束回合、启动子操作、重新收费、触发观察、弹旧提示、恢复控制权或自动采样。父已有结算时只由父日志判定待交付或已交付，不再打开私有文件。

父侧已交接但未结算的义务 SHALL 与当前前台回合分别核验。即使本次只有独立恢复，或活动回合只有初始输入、待配对读取、Stop、压缩或检查的未决尾部，均须先验证后台缺口。能确认的子完成凭据始终按执行来源冻结。已确认结算且只待交付时不构成恢复写入，恢复期间新补写的结算与已有结算均作为挂载前历史。未核验不得用空结果表示确认缺证。

#### Scenario: Crash after receipt and again after pairing
- **WHEN** 完整子凭据已存在，首次恢复仅确认原回执的配对就被打断，第二次恢复仍缺独立结算
- **THEN** 分别在写入前完成证据验证。第二次不重复配对，只关闭仍未结束的旧回合并补唯一真实结算。下一次恢复即使子文件已不可用仍可读取

#### Scenario: Reconcile after the original turn has ended
- **WHEN** 来源回合已成功，子日志是合法未完成前缀，父没有任何活动工具组
- **THEN** 原成功保留。只补后台不确定结算，待真实采样时交付。若日志忙或损坏，拒绝并保留包括可修复尾部在内的父字节

#### Scenario: Reconcile a later interrupted turn before settling an older receipt
- **WHEN** A 的交接已配对且 A 已成功，B 的读取组或自动压缩未收尾，父尾另有可修复半行
- **THEN** 先核验 A 的子证据，忙、关联冲突或损坏均不能先动父尾或补偿 B。通过后仅按 B 自己的事实收尾，再补 A 的结算。A 缺证不会将 B 的失败码改为不确定，B 的补偿也不消费 A 的结论

#### Scenario: Recover a lost installation acknowledgement
- **WHEN** 结算或投递的同步结果未能在内存安装时确认，随后在恢复补偿过程中再次退出
- **THEN** 以每次实际完整合法前缀逐项判定。已有结算不再检查私有文件，已有投递不再补交。尚无结算仍须核验原调用对应的子日志。若恢复补写结算，重开时可读但不得重放完成提示

#### Scenario: Restore exactly one pending report
- **WHEN** 结算提交后进程退出，或结果上下文已经同步但下次模型调用前退出
- **THEN** 前者恢复一份本线程待交付值，后者只恢复原生历史并收口仍未完成的回合。交互或无头显式恢复均不得重复注入或自动请求服务
