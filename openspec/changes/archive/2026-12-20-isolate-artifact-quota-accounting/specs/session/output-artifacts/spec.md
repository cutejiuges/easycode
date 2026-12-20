## MODIFIED Requirements

### Requirement: Quotas are enforced across processes

每 thread 保存预算 SHALL 为 256 MiB，每存储根为 1 GiB。开始保存前 SHALL 跨进程原子预留 Exec 每 invocation 的 32 MiB 或 Glob/Grep 每 invocation 的 16 MiB，已保存、暂存与未释放的预留均计入有效占用且不重复计费。不足时 MUST 报告 quota_exceeded，不删除既有引用、不以无界内存替代。崩溃后的预留 SHALL 保守对账，不能因 owner 退出忽略仍存在的数据 bytes。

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

## ADDED Requirements

### Requirement: Interrupted reservation preparation cannot disable unrelated captures

系统 SHALL 在允许输出写入前完整、独占地发布唯一合法预留。对账方仅在确认没有活动写入者、没有数据、没有已发布预留且目录安全可验证时，才可将空调用目录或仅含可识别的未发布预留准备材料的目录按零输出字节处理。准备材料必须是当前合法预留正文的有界前缀（允许空或完整），与正式项互斥且已确认无人持有。对账 MUST NOT 获得删除、修复、重用调用身份或读取输出正文的许可。已发布预留即使没有数据也必须通过现行格式检查。

#### Scenario: Admit another thread after an empty interruption
- **WHEN** A 在独占创建调用目录后、发布预留前中断，B 有充足配额且 A 从未重新打开
- **THEN** B 的合法保存可立即取得额度，A 的目录和准备材料原样保留。任何调用都不能把该遗留目录当成新建成功

#### Scenario: Reject ambiguous or unsafe remnants
- **WHEN** 缺失正式预留却有输出或未知条目，或出现非法预留、冲突的准备材料、不可验证的目录项或底层读取失败
- **THEN** 拒绝新保存，不按空占用放行，不修复或删除现场，不将损坏误报为额度不足，也不暴露路径、正文或可读引用

#### Scenario: Stop before or after reservation acceptance
- **WHEN** 在独占创建调用目录的最后检查已观察到取消，或成功创建后发生取消、同步失败或部分流创建失败
- **THEN** 前者不留下新调用资源。后者交付唯一捕获者或确定失败，未确认预留不得写入数据，已取得的资源各归还一次，独立的清理失败仍可观察

### Requirement: Artifact maintenance preserves evidence across interruption

只有持有对应线程独占权并完成日志校验和必要尾部修复的维护方，才可依该线程已确认的引用集合回收安全孤儿。由合法状态开始，维护 SHALL 在确认无引用数据的删除已持久化之后才能移除其最后的正式预留。存在已提交引用、活跃捕获或无法确认身份时 MUST NOT 删除其依赖的预留或数据。维护结果 SHALL 分别反映实际修改与持久化确认。

#### Scenario: Crash during orphan cleanup
- **WHEN** 有权维护带合法预留的无引用调用，删除部分数据或最后一项预留后中断
- **THEN** 有剩余数据时仍可按实际字节对账，已证实没有数据的空目录不阻塞其他线程。再次在合法维护条件下打开可完成剩余清理，不重复工具执行

#### Scenario: Protect committed objects and ownership
- **WHEN** 同一存储根有已引用对象、仍在写入的调用及其他线程的准备材料
- **THEN** 当前线程的维护不得将上述对象当成可清理的空目录，不提前释放捕获锁或线程独占权，不能改变已提交的输出授权

#### Scenario: Recover an orphan that cannot be admitted for accounting
- **WHEN** 调用缺少预留且存在安全的无引用暂存，另一个线程请求保存，或当前线程尚未验证日志
- **THEN** 拒绝新保存并保留暂存。日志损坏不得视为没有引用
- **THEN** 本线程持有独占权且成功验证完整引用后可清理该孤儿，不要求先通过全根配额检查。若仍有缺少预留的输出则继续拒绝新保存

#### Scenario: Preserve a reference when its body is missing
- **WHEN** 已提交的正文丢失，日志与已提交预览有效
- **THEN** 正常恢复不因正文缺失而中断，保留已提交引用、预览和仍存在的对应预留。读取缺失正文返回 unavailable，不授予新的读取权

#### Scenario: Report partial cleanup faithfully
- **WHEN** 已移除一个或多个无引用对象，随后遇到删除失败或目录同步未确认
- **THEN** 报告已修改且未确认持久化，保留失败和独立关闭结果。全部同步成功后才可确认本次修改持久化，无修改的重入不得声称进行了持久维护
