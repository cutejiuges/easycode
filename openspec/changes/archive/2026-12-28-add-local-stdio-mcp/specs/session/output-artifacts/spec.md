## MODIFIED Requirements

### Requirement: Quotas are enforced across processes

每 thread 保存预算 SHALL 为 256 MiB，每存储根为 1 GiB。开始保存前 SHALL 跨进程原子预留 Exec 每 invocation 的 32 MiB、Glob/Grep 每 invocation 的 16 MiB 或 MCP 每 invocation 的 1 MiB，已保存、暂存与未释放的预留均计入有效占用且不重复计费。不足时 MUST 报告 quota_exceeded，不删除既有引用、不以无界内存替代。崩溃后的预留 SHALL 保守对账，不能因 owner 退出忽略仍存在的数据 bytes。

reservation SHALL 使用唯一当前严格来源与额度结构，拒绝旧 shape 和任意额度。搜索复用既有共享配额与安全存储。只读批次提交者 MUST 在相应位置的 started 已持久化且启动投影未失败后按 call index 顺序进行搜索预留，保持捕获器的唯一结算和关闭责任。worker 仅在获派的调用内借用对应流的写入权。提交者等待所有已派发 worker 退出后，才可按序决定是否发布并最终归还。其他进程可影响保存可用性，但本批次 worker 完成顺序不能决定预留顺序。

每次申请 SHALL 在同一个跨进程准入决定中核算根与当前线程的占用，按调用区分仍有效的整笔预留和已经释放后的实际字节。合法活跃捕获计整笔额度一次，转为非活跃后只可使用确认释放之后取得的稳定实占。暂存发布、丢弃和锁释放的合法交错 MUST NOT 导致漏计、同一内容重复计费，或仅因暂存名称改变而使其他线程的保存不可用。仍有效的预留在本次核算中可以保守计足一次，下一次申请必须重新判断。即使其他目录已占满额度，也必须将无法确认占用与已确认额度不足区分开来。无法确认占用时 MUST 拒绝新保存且不得误报为 quota_exceeded。

#### Scenario: Compete for the last reservation
- **WHEN** 两个真实进程在根目录只剩一个预留额度时同时请求保存
- **THEN** 最多一个成功，另一个报告 quota_exceeded，总有效占用不超过根预算

#### Scenario: Recover crashed reservations
- **WHEN** 进程写入暂存后崩溃并释放 OS 所有权
- **THEN** 后续对账保留实际文件占用，无法验证的状态保守拒绝新保存，不超卖预算

#### Scenario: Retain committed output when full
- **WHEN** thread 或根预算耗尽
- **THEN** 历史已引用内容不被回收，新命令继续使用有界预览并报告未保存原因

#### Scenario: Reserve search slots in call order
- **WHEN** 同一批次两个搜索竞争最后一个 16 MiB thread 额度且后一个更快完成
- **THEN** owner 按 call index 分配预留，超额者保留有界预览并报告 unavailable，不删除已引用对象

#### Scenario: Keep the reservation while a search is still writing
- **WHEN** 同一只读批次的一个搜索仍持有流的写入权，另一项提前失败或取消
- **THEN** 不提前关闭或发布在写的流，不重复预留。等待已接纳任务退出后，仅由批次提交者结算有效材料，所有已取得的捕获器各归还一次。若启动已确认但投影失败，仍等待该位置的取消派发，不额外申请额度

#### Scenario: Account for a capture that finishes during another admission
- **WHEN** 跨线程申请遇到另一个捕获追加内容、发布或丢弃暂存，并在对账期间释放预留
- **THEN** 一次核算得到持有期间的完整预留或释放后可验证的全部实占，不得将早先的小文件长度与后来的空闲状态组合，也不得同时收取两笔费用
- **THEN** 结果不受目录顺序影响。额度足以同时容纳两笔完整预留时，合法的发布或丢弃不得导致新申请返回存储不可用

#### Scenario: Bill retained prefixes after release
- **WHEN** 前一捕获的一条流已发布，另一条因发布失败仍有暂存，捕获已退出或进程崩溃
- **THEN** 两者实际字节均计入根和所属线程，预留元数据不计入输出。恰好达到额度可以申请，超出一个字节时返回 quota_exceeded，既有引用和对象不变

#### Scenario: Distinguish exhausted space from an invalid account
- **WHEN** 根或发起线程的剩余容量不足，且本轮还有无法安全验证的对象、超过预留允许范围的流或不可判定的锁状态
- **THEN** 无论枚举顺序如何，新保存均报告存储不可用，不创建新调用目录，不删除原件。仅有容量不足且可完整核算时才报告 quota_exceeded

### Requirement: Durable references authorize immutable output

可访问 descriptor SHALL 绑定不透明 artifact ID、thread、invocation、stream、保存长度、完整性 digest 与 coverage，不包含宿主路径。只有对象内容与发布目录成功 Sync 且对应前台结果或后台执行结算成为 durable fact 后才可授权访问。冻结 preview 和 descriptor 不得因后续文件缺失、预算或显示策略变化而重算；后续 Provider sample SHALL 等待配对 native output 提交。

转入后台的命令 SHALL 维持原预留与每流连续前缀上限。仅执行来源的 `background_exec_finished` 经 Sync 且已安装时授权本线程的已验证输出。同一结算的双流引用须共同通过归属、长度与冲突检查。读取仍需显式调用并校验归属，回执及恢复未知结论均不授权任何对象。

#### Scenario: Crash after publication before result
- **WHEN** 文件已发布但 result 尚未 durable 时进程崩溃
- **THEN** 文件不授予读取权限，恢复按既有 ledger 处理，不依据文件推断执行成功或重执行命令

#### Scenario: Crash after result before native output
- **WHEN** result 已 durable 而 native output 尚未提交
- **THEN** 恢复仅使用冻结结果补齐配对 output，不打开 artifact，预览 bytes 与不中断路径相同

#### Scenario: Reject an uncommitted object
- **WHEN** 调用方提供实际存在但没有当前 thread durable 引用的 artifact ID
- **THEN** 读取返回安全 unauthorized，不能泄漏内容或宿主路径

来源 SHALL 为封闭 stdout/stderr/search_result/mcp_result，前两者仅属于 Exec，search_result 仅属于 Glob/Grep，mcp_result 仅属于 MCP。descriptor 与冻结 result MUST 验证能力、来源、归属、长度和完整性一致。保存错误、取消和 shutdown SHALL 复用唯一 cleanup owner；阻塞操作完成前不释放 reservation、store 或 thread lease。

#### Scenario: Authorize a search object only after result Sync
- **WHEN** 搜索对象已发布而 result Sync 失败或无法确认
- **THEN** 不授权读取，无法确认提交时 poison；孤儿仅在持有 thread lease 且 journal 校验后清理

#### Scenario: Block a mismatched source
- **WHEN** 一个 MCP 引用自称来自 stdout 或 search_result，或其他工具发布 mcp_result
- **THEN** 结果和授权均被拒绝，原有各流配额保持独立

#### Scenario: Authorize output only after confirmed settlement
- **WHEN** 已交接命令发布输出，结算尚未确认或其 Sync 失败
- **THEN** 原回执不能授权读取。失去提交确定性时停止接纳，孤儿按原独占清理规则处理，禁止从文件推断成功

#### Scenario: Keep references in committed order during recovery
- **WHEN** 清理产物前重建引用集合，已有一条合法执行结算和另一条未引用的已发布文件
- **THEN** 保留原线程已结算的合法引用，不授权孤立对象。回放按结算序号授予读取，拒绝更早的成功读取使用后来的引用。冲突或错属在清理、投影或修尾之前拒绝

#### Scenario: Read the actual saved stream
- **WHEN** 执行结算确认并含有合法部分保存引用，本线程与后续分支分别请求读取
- **THEN** 原线程可以按已保存范围读取。分支不继承读取授权，终态和内存预览不随读取而改变

## ADDED Requirements

### Requirement: MCP only publishes complete safe text

只有已确认、允许交付的规范文本或结构化结果超过实际预览额度时，才 SHALL 按调用顺序在暂存前预留 1 MiB，使用 `mcp_result` 单流。完整内联的结果为 `not_needed`，不申请配额。仅完整保存时为 `complete`，原始报文、敏感结果、二进制和未确认结果不得发布。失败时为 `unavailable`，不能发布部分引用。仍须确认清理，未释放的预留与暂存不能脱离统计。当前线程仅在对应结果成功 Sync 后才获得读取权限。

#### Scenario: Publish a verified long result
- **WHEN** 完整、已审查的 100 KiB 文本无法内联且存储空间充足
- **THEN** 仅保存该规范文本一次，结果持久确认后可在本线程读取，归还未占用配额

#### Scenario: Interrupt a publication
- **WHEN** 预留不足、写入失败或结果 Sync 无法确认
- **THEN** 没有可授权的新引用，未确认的清理仍有明确责任方，消费端不得为补齐而重新调用服务
