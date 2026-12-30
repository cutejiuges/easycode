## MODIFIED Requirements

### Requirement: Recover foreground delivery only from verified local linkage

父恢复 SHALL 先取得父排他所有权，验证完整已提交前缀。仅对 Agent 已准入且缺失父结果的位置按确切子 ID 定位私有日志，并在任何修复前按父到子的顺序取得所需排他所有权，完成两侧身份、原生、预算和终态核验。同一有效工具组最多有两个已准入但缺结果的委派。按父调用顺序检查全部缺口。已核验的完整凭据、已确认无完整凭据和未检查必须逐项区分，禁止交叉、重复或部分安装。核验覆盖全部缺口后才可将计划用于写入，补偿入口须在首次写前拒绝不完整计划。子租约由宿主持有，成功时一次移交装配，失败时由当前持有者逆序逐个释放。任一缺口核验失败时禁止先行修复或补写任何位置。每份句柄只消费一次，任一关闭错误均需继续收回其余句柄，保留原错误并单独计入恢复清理失败，禁止作为普通忙重试或恢复交互。父子验证须早于父尾修复、独立事实补偿、产物清理及首次追加。保持原句柄至对应耐久确认结束或明确中止。不遍历子目录，不重跑子线程、模型、工具、Hook、审批或用户输入。旧回合按原顺序完成必要配对并只关闭一次，禁止自动继续。

#### Scenario: Cancel a ready-only delegation
- **WHEN** 父记录有 ready 而无 started
- **THEN** 按原位置补 cancelled/session_interrupted_before_execution。不访问或创建子日志

#### Scenario: Redeliver a complete receipt
- **WHEN** 子 subagent_finished 与父实际准入、子终态、采样、投影及额度匹配且已确认文件和目录耐久，父无结果
- **THEN** 安装原执行来源的冻结字节、状态、用量和预算原因，保持原 allowance。禁止降为 recovery、重新计时或再次扣费

#### Scenario: Resolve an unprovable result conservatively
- **WHEN** 父已准入且目标确实不存在，或只有合法子前缀，包括已有子回合终态但没有完整完成凭据
- **THEN** 父按原位置补 recovery 的 outcome_uncertain，安全预览至多 1 KiB。子文件只读取证。忽略符合现有装载规则的未提交尾部，禁止改写子文件。不得重建子成功或人工接管该线程

#### Scenario: Refuse ambiguous I/O and mismatched evidence
- **WHEN** 子线程被占用、打开或持久性确认失败、父子关联错配、已提交中段损坏或终答与冻结凭据不符
- **THEN** 占用且所有清理成功时返回可重试忙，其他失败明确拒绝恢复，不补写父结果，不把错误当作文件缺失。完整性或关联检查未通过时双方不得修复

#### Scenario: Stop at the next missing fact
- **WHEN** 父已有结果、整组输出已配对或补偿期间再次退出
- **THEN** 已有父结果的位置不再读取子日志。其余已准入缺口仍须核验，顺序补齐缺失结果、原生输出及唯一失败终态，保留不确定原因。全部结清再恢复无额外结果、输出、事件、收费或模型请求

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
