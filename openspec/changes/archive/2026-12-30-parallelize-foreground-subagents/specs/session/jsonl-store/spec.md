## ADDED Requirements

### Requirement: Distinct child journals can initialize shared directories concurrently

两个子日志共享的日期目录 SHALL 支持并发首次建目录。每级从已核验的父句柄打开。若目录缺失且创建时同伴已建成，须与自己建成或原有目录一样，以不跟随链接的目录句柄重新核验实际类型、所有者、私有权限和目录项身份。发布者须确认所依赖父目录项耐久。仅对共享目录组件处理这种竞争。保留暂存独占、正式目标禁止覆盖、文件和目录同步、原句柄租约及路径复核。检查和恢复不得建目录。

#### Scenario: Race on the first shared path
- **WHEN** 两项使用不同子身份，在同一缺失的日期目录创建时相遇，其中一方已经建好但尚未同步父目录
- **THEN** 另一方遇到 EEXIST 后复开并验证，独立确认父目录项耐久。条件满足时两份日志各发布一次，分别持有自己的租约

#### Scenario: Never trust a colliding entry
- **WHEN** 竞争后目标为链接、普通文件、权限不符或已被替换，父目录 Sync 失败，或正式日志目标已存在
- **THEN** 禁止继续发布或覆盖。能确认尚未发布且回滚成功的普通目录错误仅导致本项启动失败。正式目标冲突、发布不明或回收失败须先通知封锁再等待剩余清理，禁止宣称成功

### Requirement: Adjacent foreground admissions have a bounded replay order

父日志的调度校验 SHALL 只允许同一父采样相邻两个 Agent 在同一独占屏障内重叠准入。前序屏障及需要等待的后台命令已经结清，两项分别以原调用顺序写入独立的 `tool_execution_started`。第二项启动早于前项结果时，两项的绑定额度均必须为完整 32 KiB，且当时符合两项完整预览的累计预算。单项仍使用本位置原有动态额度。不得重用子身份、重复准入、跨其他调用或在上一对尚未结清时开始下一对。全部 `tool_call_result` 仍按原索引逐项提交，最后只允许一组匹配的原生 outputs。完整回放、元数据检查与活动尾部须共享按原位置和序号识别重叠的约束。主回放与元数据在第二项 started 当时验证跨采样预算和命令状态，尾部计划复核组内结构与绑定，不得以末尾余额或后来已出现的结果追认启动。禁止使用计时、进度或新格式字段决定顺序。

#### Scenario: Recognize a pair from its admitted positions
- **WHEN** 两个相邻 Agent 都有合法 started，随后日志结束，或只有前项有结果
- **THEN** 保持所有已提交的原始身份、额度和次序，分别返回两个或一个待核验位置。两项均有结果但整组原生配对缺失时只需按原序补配对并结束旧回合

#### Scenario: Refuse a sliding window
- **WHEN** 三项委派包含三个连续 started，或前两项 started 后只有第一项结果就出现第三项 started
- **THEN** 一律拒绝该日志，第二项不可同时属于两个批次。即便首项的结果已确认，第二项在首项结果前已准入的事实仍可通过原序号核对

#### Scenario: Reject crossed barriers and forged headroom
- **WHEN** 相邻启动跨未结清的普通读取、独占操作、同步检查或后台命令，后项先交父结果，或者两项绑定额度无法同时容纳
- **THEN** 在任何补偿和修复前拒绝，禁止以只读、预览最终较短或缺失文件解释非法次序

#### Scenario: Start a new batch only after a normal boundary
- **WHEN** 以 S 表示 started、R 表示结果，除次序外所有约束满足，且均为普通执行
- **THEN** S0 R0 S1 S2 和 S0 S1 R0 R1 S2 均合法。S0 S1 R0 S2 即使后来出现 R1、R2 仍非法

### Requirement: Explicit reconciliation facts cannot authorize another execution

含委派的工具组 SHALL 从首个可见的恢复结果（预算原因为 `BudgetRecovery`）起只按序收尾。不确定结论也禁止后续新执行。禁止新的准备、审批或 started，只允许已有事实要求的后续结果、检查收口及一次整组输出。已在补偿前准入的同伴可交付匹配的真实凭据或按缺证补偿，未准入后缀只能按恢复规则取消。其他工具在线不确定时的既有取消路径保持有效。以上限制须跨原生配对继续有效，禁止同轮插入输入、异步续轮、自动压缩、新采样或成功关闭。存在本组结果或同步检查不确定时只接受 `turn_failed(outcome_uncertain)`。只有明确恢复补偿且无不确定时只接受 `turn_failed(session_interrupted)`。已存在的后台命令和其他独立运行事件仍按原契约收口。

#### Scenario: Finish an already started peer after uncertainty
- **WHEN** A 和 B 已准入，A 因缺少完整凭据补不确定，B 有完整凭据，C 只存在 ready
- **THEN** 允许 B 的原执行结果和 C 的恢复取消，拒绝 B 无凭据的普通启动失败、C 的新 started 或伪造的普通执行。输出后仅允许按不确定原因失败关闭旧回合

#### Scenario: Refuse execution after compensation on either side of outputs
- **WHEN** 已补未准入 Agent 的恢复取消，或曾为已准入项补不确定，随后出现新准备、批准、启动、配对后同轮追加、自动压缩、再次采样、成功终态或错误的失败原因
- **THEN** 主回放和元数据检查拒绝非法前缀，活动尾部也不能把已补偿项当成普通执行屏障的解除。整组输出后再中断仍能判定正确的唯一失败原因

#### Scenario: Do not infer recovery from valid execution results
- **WHEN** 两份结果均为有据可验的正常执行结果，日志没有显式补偿或不确定事实
- **THEN** 按普通配对规则允许合法续写，不能以相邻启动、完成时间或子文件现状推测发生过恢复
