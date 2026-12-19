## ADDED Requirements

### Requirement: Output capture distinguishes saving failure from owner cleanup

搜索和命令输出捕获 SHALL 分开结算每条流的保存结果与宿主持有的资源关闭结果。准备保存的内容只有在写入前缀可靠、所需同步和数据流关闭成功、发布及目录同步成功后才可产生候选描述符。只有对应结果确认提交并完成当前线程授权后才可读取。无法确认的数据 MUST NOT 获得可读引用。资源清理失败不得伪装为工具执行失败、结果不确定或重新执行的许可。

#### Scenario: Degrade only the stream whose data could not be sealed

- **WHEN** 命令的一条需保存的流或搜索文本在发布前发生数据文件关闭错误
- **THEN** 对应流以既有安全的不可用状态结算，不授予引用。另一条流按自身事实结算，保留实际退出状态、预览、截断及搜索结果。关闭失败使原本可保存的部分前缀同样不可发布。已有确定的不可用原因时保留该原因，另行结算剩余资源的关闭错误

#### Scenario: Retain post-publication cleanup failures separately

- **WHEN** 已确认保存后目录或预留资源关闭失败，或某次无需发布的捕获在释放时失败
- **THEN** 已确认的保存事实保持原状，只有已成功提交并授权的引用可读。宿主最终关闭收到安全失败，不能生成第二个工具结果、撤销提交或要求重试

#### Scenario: Release partially acquired and unfinished captures

- **WHEN** 捕获初始化中止、进程启动失败、任务取消、材料无效或只读批次提前返回
- **THEN** 已接纳的写入者退出后，未移交的资源由创建方、已移交的资源由调用方分别结算一次。无需为未完成捕获伪造发布。一个关闭失败不阻止其他释放，清理结果不得丢失
- **THEN** 仍遵循线程独占和已验证引用规则，不在失败路径主动删除可能已提交的对象

#### Scenario: Preserve two different failures without double accounting

- **WHEN** 数据同步已经失败，随后同一条流在清理时关闭失败，或另一条流已确认内联但清理失败
- **THEN** 保持原同步失败或无需保存的状态，最终清理可见一次独立失败。相反，若数据关闭失败本身已作为保存不可用结算，不因同一错误再次判定宿主清理失败
- **THEN** 已确认的进程状态、实际保存的其他流、结果顺序和工具执行次数均不改变

## MODIFIED Requirements

### Requirement: Quotas are enforced across processes

每 thread 保存预算 SHALL 为 256 MiB，每存储根为 1 GiB。开始保存前 SHALL 跨进程原子预留 Exec 每 invocation 的 32 MiB 或 Glob/Grep 每 invocation 的 16 MiB，已保存、暂存与未释放的预留均计入有效占用且不重复计费。不足时 MUST 报告 quota_exceeded，不删除既有引用、不以无界内存替代。崩溃后的预留 SHALL 保守对账，不能因 owner 退出忽略仍存在的数据 bytes。

reservation SHALL 使用唯一当前严格来源与额度结构，拒绝旧 shape 和任意额度。搜索复用既有共享配额与安全存储。只读批次提交者 MUST 在相应位置的 started 已持久化且启动投影未失败后按 call index 顺序进行搜索预留，保持捕获器的唯一结算和关闭责任。worker 仅在获派的调用内借用对应流的写入权。提交者等待所有已派发 worker 退出后，才可按序决定是否发布并最终归还。其他进程可影响保存可用性，但本批次 worker 完成顺序不能决定预留顺序。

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
