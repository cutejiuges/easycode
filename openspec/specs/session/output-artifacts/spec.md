# session/output-artifacts Specification

## Purpose

定义命令输出在私有会话存储中的保存、发布、配额、完整性与清理契约，使用户和模型能按需访问已提交结果，同时避免大输出破坏内存边界、会话恢复和跨进程所有权。

## Requirements

### Requirement: Storage layout is isolated from tool access

应用 SHALL 在启动和每次 Exec 启动前，以实际打开的目录身份核对存储根、workspace 与实际 sandbox 读写范围。存储根与 workspace 相同或互为祖先、存储根位于其他 sandbox 可读或可写目录内、目录身份无法确认或复核改变时 MUST 以 `unsafe_storage_layout` 失败关闭，不静默禁用保存或启动命令。权限位与字符串前缀不能替代该校验。

#### Scenario: Reject a home workspace
- **WHEN** workspace 为 home，存储位于 home 下
- **THEN** 启动失败且不接受 turn，不允许命令直接访问内部输出

#### Scenario: Recognize real directory aliases
- **WHEN** 不同路径通过系统别名指向相同或有祖先关系的目录
- **THEN** 校验依据实际句柄识别重叠，相似字符串前缀的独立目录不误拒绝

#### Scenario: Recheck before process start
- **WHEN** 启动后存储或 workspace 被替换而复核失败
- **THEN** Exec 不启动子进程，不扩大 sandbox，不泄漏底层路径

#### Scenario: Reject a sandbox readable storage root
- **WHEN** 存储位于实际 sandbox 可读系统目录内
- **THEN** 启动被拒绝，0700/0600 不被视为足够的隔离证据

### Requirement: Output saving preserves bounded stream prefixes

系统 SHALL 从 Exec 首个输出字节分别暂存 stdout/stderr 原始内容，每流保存连续前缀最多 16 MiB、每 invocation 最多 32 MiB。内存头尾和模型预览预算保持独立；只有两个流均确认 EOF 且可在本次已冻结实际模型 allowance内完整表示时才清除暂存而报告 not_needed，否则发布非空流的保存内容。每流 SHALL 返回 not_needed、complete、partial 或 unavailable；只有完整观察到 EOF 且保存所有 bytes 才能声明 complete。partial MUST 明确 observed/saved bytes 与原因，unavailable MUST 无可读引用。未确认 EOF 且没有可发布非空前缀时 SHALL 为 unavailable；已经确认 EOF 且可完整内联的小输出，即使保存预留失败，仍 SHALL 为 not_needed。

#### Scenario: Save content omitted from memory
- **WHEN** 命令产生超过内存预算但低于保存预算的输出并正常关闭流
- **THEN** artifact 包含该流全部原始 bytes，模型预览仍有界并可引用 complete 对象

#### Scenario: Stop saving at the stream limit
- **WHEN** stdout 超过 16 MiB 且持续输出
- **THEN** 磁盘只保存前 16 MiB，持续排空和统计，状态为 partial，内存和磁盘均不超限

#### Scenario: Keep small output inline
- **WHEN** 两个流均确认 EOF 且可在 本次不超过 256 KiB 的实际总模型预览额度内完整表示
- **THEN** 暂存被清理，结果为 not_needed，不留下无用对象

#### Scenario: Fail saving without stopping draining
- **WHEN** 写入或 Sync 发生确定性故障而命令继续输出
- **THEN** 系统继续排空，能可靠发布的前缀为 partial，否则 unavailable；进程结果不因保存失败被伪造

系统 SHALL 对 Glob/Grep 以独立 search_result 来源增量暂存本次选中结果的确定性文本，保存位置在预览单行/总预算裁剪之前，单调用最多 16 MiB，UTF-8 对象在完整字符边界结束。既有扫描/遍历/输入 limit 保持不变，不为保存扩展搜索范围。采集覆盖与保存完整性 MUST 分开表达；complete 仅表示采集文本全部保存，不代表查询空间完整。Read、ReadArtifact、Patch、Write MUST NOT 自动产生保存对象。

#### Scenario: Save a limited search completely
- **WHEN** Grep 命中调用 limit 且全部选中内容成功保存但预览被缩短
- **THEN** 保存状态为 complete，同时明确查询覆盖受 limit 限制，不能声称搜索全部完成

#### Scenario: Retain capture until final budget is known
- **WHEN** Exec 原输出小于 256 KiB 但超出本次实际 allowance
- **THEN** 不得提前删除暂存，结果引用按最终预算判断必要的保存内容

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

### Requirement: Durable references authorize immutable output

可访问 descriptor SHALL 绑定不透明 artifact ID、thread、invocation、stream、保存长度、完整性 digest 与 coverage，不包含宿主路径。只有对象内容与发布目录成功 Sync 且对应 result 成为 durable fact 后才可授权访问。冻结 preview 和 descriptor 不得因后续文件缺失、预算或显示策略变化而重算；后续 Provider sample SHALL 等待配对 native output 提交。

#### Scenario: Crash after publication before result
- **WHEN** 文件已发布但 result 尚未 durable 时进程崩溃
- **THEN** 文件不授予读取权限，恢复按既有 ledger 处理，不依据文件推断执行成功或重执行命令

#### Scenario: Crash after result before native output
- **WHEN** result 已 durable 而 native output 尚未提交
- **THEN** 恢复仅使用冻结结果补齐配对 output，不打开 artifact，预览 bytes 与不中断路径相同

#### Scenario: Reject an uncommitted object
- **WHEN** 调用方提供实际存在但没有当前 thread durable 引用的 artifact ID
- **THEN** 读取返回安全 unauthorized，不能泄漏内容或宿主路径

来源 SHALL 为封闭 stdout/stderr/search_result，前两者仅属于 Exec，后者仅属于 Glob/Grep。descriptor 与冻结 result MUST 验证能力、来源、归属、长度和完整性一致。保存错误、取消和 shutdown SHALL 复用唯一 cleanup owner；阻塞操作完成前不释放 reservation、store 或 thread lease。

#### Scenario: Authorize a search object only after result Sync
- **WHEN** 搜索对象已发布而 result Sync 失败或无法确认
- **THEN** 不授权读取，无法确认提交时 poison；孤儿仅在持有 thread lease 且 journal 校验后清理

### Requirement: Storage is private and verified on opened handles

目录和文件 SHALL 分别使用 0700/0600 私有权限，并在实际打开的每级目录/文件句柄上验证权限、类型和 containment；不得跟随 symlink、接受非普通对象或外来硬链接。保存对象 SHALL 不覆盖已有对象。读取 SHALL 在同一 FD 上验证长度与完整 digest 后才返回正文，禁止单独 Lstat 后按不可信路径 Open。缺失返回 unavailable，内容不匹配返回 corrupt；诊断、错误与 fixture MUST 不含真实输出或配置凭据。

#### Scenario: Reject a swapped path
- **WHEN** 故障注入在目录遍历期间将组件替换为 symlink 或非普通文件
- **THEN** 操作拒绝或继续使用已持有的安全句柄，根外文件不被读取或修改

#### Scenario: Detect modified content
- **WHEN** 保存对象内容被更改但长度相同
- **THEN** 回读返回 corrupt 且不返回任意正文，原 journal 与 native history 不变

### Requirement: Cleanup requires thread ownership and validated facts

已引用对象 SHALL 随 Session 保留，不自动过期。只有持有对应 thread 独占 lease 且 journal 全量校验/必要尾部修复完成后，才允许清理该 thread 无 durable 引用的暂存或孤儿；不得跨 thread 删除或把损坏 journal 当成无引用。未完成保存清理前 MUST 保留资源所有权；超时不是 done。

#### Scenario: Leave another thread untouched
- **WHEN** 恢复 thread A 并发现 thread B 有旧暂存
- **THEN** 只处理 A 的安全孤儿，B 文件 bytes 保持不变

#### Scenario: Reject cleanup without ownership
- **WHEN** 另一个真实进程占有 thread lease 或 journal 校验失败
- **THEN** 本次启动不读取后修复或清理 artifact，既有 bytes 不变

#### Scenario: Wait for blocked storage cleanup
- **WHEN** 写入阻塞且 shutdown 达到期限
- **THEN** owner 保留句柄、reservation 与 lease；阻塞解除后完成唯一清理并发出最终 done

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
