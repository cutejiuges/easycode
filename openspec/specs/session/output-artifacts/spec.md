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

系统 SHALL 从 Exec 首个输出字节分别暂存 stdout/stderr 原始内容，每流保存连续前缀最多 16 MiB，每 invocation 最多 32 MiB。内存头尾和模型预览预算保持独立。两个流均确认 EOF 且可在本次已冻结实际模型 allowance 内完整表示时，结果为 not_needed。已取得捕获器时，两流共用本次是否需要保存的判断，逐流按结束状态和观察字节数结算。需要保存时尝试发布有可保存前缀的流，已确认 EOF 且未观察到字节的流仍为 not_needed。每流 SHALL 返回 not_needed、complete、partial 或 unavailable。只有完整观察到 EOF 且保存所有 bytes 才能声明 complete。partial MUST 明确 observed/saved bytes 与原因，unavailable MUST 无可读引用。未确认 EOF 且没有可发布非空前缀时 SHALL 为 unavailable。即使保存预留失败，只要两个流都确认 EOF 且能整体完整内联，仍 SHALL 为 not_needed。整体需要保存且申请失败时，两流沿用申请失败原因，不单独重判空流。

系统 SHALL 对 Glob/Grep 以独立 search_result 来源增量暂存本次选中结果的确定性文本，保存位置在预览单行/总预算裁剪之前，单调用最多 16 MiB，UTF-8 对象在完整字符边界结束。既有扫描/遍历/输入 limit 保持不变，不为保存扩展搜索范围。采集覆盖与保存完整性 MUST 分开表达。complete 仅表示采集文本全部保存，不代表查询空间完整。Read、ReadArtifact、Patch、Write MUST NOT 自动产生保存对象。

Exec 与 Glob/Grep 对已确认无需发布的流 SHALL 在写入者退出后，清除本次捕获仍能证明归属的暂存数据。丢弃前 MUST 以仍持有的句柄核对存储根、线程目录、调用目录、活动预留和该流原暂存的对应关系。未取得捕获或未进入结算时不得按名称推测删除。原名缺失、归属不明、删除或归还失败时 MUST 向所属宿主报告独立清理失败，不得删除无法确认的对象或重试删除。结论为 not_needed 的流保持该状态且无可读引用。其他流及剩余资源 SHALL 继续各自结算，持有预留至所有流归还，重复关闭不产生新操作。不得用预留、目录或暂存的存在代替已确认结果和读取授权。不得因为清理失败改变执行状态、冻结预览、已提交的用量或原生配对，不得重复执行。

需要保存的流 SHALL 在发布前和目录同步后分别核对当前目录链及所持预留，并对照数据关闭前取得的原件身份、私有属性和长度验证暂存与成品。发现归属失效时 MUST 停止后续发布步骤，返回 unavailable，不产生候选描述符。不得因一条流的独立清理失败而拒绝仍能确认的其他流。

#### Scenario: Save content omitted from memory
- **WHEN** 命令产生超过内存预算但低于保存预算的输出并正常关闭流
- **THEN** artifact 包含该流全部原始 bytes，模型预览仍有界并可引用 complete 对象

#### Scenario: Stop saving at the stream limit
- **WHEN** stdout 超过 16 MiB 且持续输出
- **THEN** 磁盘只保存前 16 MiB，持续排空和统计，状态为 partial，内存和磁盘均不超限

#### Scenario: Keep small output inline
- **WHEN** 两个流均确认 EOF 且可在本次不超过 256 KiB 的实际总模型预览额度内完整表示，暂存清理成功
- **THEN** 结果为 not_needed，清除本次无需保存的暂存数据，不产生读取授权

#### Scenario: Fail saving without stopping draining
- **WHEN** 需要保存的流在采集时写入失败，或在发布前 Sync 失败
- **THEN** 采集期间继续排空，能可靠发布的前缀为 partial，否则 unavailable。进程结果不因保存失败被伪造

#### Scenario: Save a limited search completely
- **WHEN** Grep 命中调用 limit 且全部选中内容成功保存但预览被缩短
- **THEN** 保存状态为 complete，同时明确查询覆盖受 limit 限制，不能声称搜索全部完成

#### Scenario: Retain capture until final budget is known
- **WHEN** Exec 原输出小于 256 KiB 但超出本次实际 allowance
- **THEN** 不得提前删除暂存，结果引用按最终预算判断必要的保存内容

#### Scenario: Preserve decisions without a capture or confirmed completion
- **WHEN** Exec 预留失败且整体需要保存，或已取得捕获的流尚未确认 EOF，或搜索材料在调用结算前被拒绝
- **THEN** 未取得捕获器的 Exec 两流沿用原有不可用原因，不单独推导空流的清理义务。未确认结束的流不得走内联丢弃。未进入结算的搜索只归还已取得的资源，不代为发布或按名删除

#### Scenario: Report an inline search discard failure on the current command
- **WHEN** Glob 或 Grep 选中内容可完整内联且暂存非空，删除本次暂存失败，随后数据文件关闭成功，单次命令正常交付成功结果
- **THEN** 该流仍为 not_needed，工具结果和回合终态各提交一次。当前命令退出 1，已交付文本或 JSON 成功终态保持不变，只向可用且独立的 stderr 报告安全清理错误，不泄漏路径和正文

#### Scenario: Keep the saved peer when an empty stream cannot be discarded
- **WHEN** 命令的一个已结束空流无法清除暂存，另一流需要且成功完成保存
- **THEN** 空流为 not_needed，没有引用。另一流继续结算，发布仅产生候选，未确认结果提交和本线程授权前不可读，确认后可正常读取。关闭失败与清除失败并存也要完成剩余归还，重复关闭观察相同的安全失败，不再删除或发布

#### Scenario: Reject a saved candidate after losing its owner
- **WHEN** 输出需要保存，但流结算时共享根、线程、调用或锁定的预留已经脱离，或待发布暂存、已发布对象与被同步的原件身份、私有属性或长度不符
- **THEN** 该流为 unavailable，无候选描述符。已发现归属失效时不得发布，发布期间才发现变化时不得追删、重试或补授权。仅清理失败且归属有效的其他流仍按自身事实结算

#### Scenario: Refuse to discard an unverified stage
- **WHEN** 捕获者准备丢弃已内联的暂存时，发现原名缺失、同名文件被替换、锁定的预留与当前目录项不符，或上级目录已脱离原存储位置
- **THEN** 不追踪移走的对象，不清除替换项，不扩大读取权限。本次清理失败可见，已有执行或交付错误仍为主因，不新增业务失败或机器终态

#### Scenario: Account for remnants and recover without replaying a tool
- **WHEN** 已提交内联结果，删除失败留下可验证的无引用暂存，另一线程申请保存，原线程随后恢复
- **THEN** 活动期按整笔预留计一次，确认释放后按可验证的残留实占计一次，其他线程不擅自清除也不继承本次清理错误。原线程取得租约并验证日志后才可维护。对无需其他修复的完整回合，持续删除失败时恢复不追加记录、不发起采样。故障解除后可回收残留并沿原前缀续写，不重做工具或影响已授权对象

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

### Requirement: Storage is private and verified on opened handles

目录和文件 SHALL 分别使用 0700/0600 私有权限，并在实际打开的每级目录/文件句柄上验证权限、类型和 containment；不得跟随 symlink、接受非普通对象或外来硬链接。保存对象 SHALL 不覆盖已有对象。读取 SHALL 在同一 FD 上验证长度与完整 digest 后才返回正文，禁止单独 Lstat 后按不可信路径 Open。缺失返回 unavailable，内容不匹配返回 corrupt；诊断、错误与 fixture MUST 不含真实输出或配置凭据。

模型和宿主每次向存储请求新窗口 SHALL 先依据当前线程已提交的引用授权。读取正文之前和交付窗口之前 MUST 分别确认当前 Session 存储路径指向原私有存储根，产物根和线程目录仍对应所持句柄，本次打开的调用目录与单链接普通文件仍对应各自父目录下的同名项。校验涵盖实际句柄及不跟随链接的目录项的类型、属主、权限和身份。不得追踪移走的目录、重试替换项、补建或修复。已交付窗口的内存渲染和冻结结果的回放不触发新读取。

已授权后，在交付前的安全点观察到取消 SHALL 保留取消语义。未取消时，若无法确认归属或必要元数据，或发生读取 I/O 错误，MUST 返回 unavailable。只有能确认归属且保存长度或完整摘要不符时才返回 corrupt。存储读取失败 MUST 返回零值窗口。读取路径直接取得的临时句柄 SHALL 各归还一次，独立关闭失败交由所属 Store 最终报告，不改变读取结论、既有授权和历史事实。

#### Scenario: Reject a swapped path
- **WHEN** 故障注入在目录遍历期间将组件替换为 symlink 或非普通文件
- **THEN** 操作拒绝或继续使用已持有的安全句柄，根外文件不被读取或修改
- **THEN** 对新增读取，即使仍持有可读句柄，无法确认当前归属时也不得交付正文

#### Scenario: Detect modified content
- **WHEN** 保存对象内容被更改但长度相同
- **THEN** 回读返回 corrupt 且不返回任意正文，原 journal 与 native history 不变

#### Scenario: Resolve authority before probing storage
- **WHEN** 产物根已不再私有，未取消的有效模型请求引用未知或其他线程的对象，或宿主请求试图读取其他线程的结果
- **THEN** 返回统一的 unauthorized，不探查对象、不暴露路径、存在性或正文。宿主合法结果本身没有已保存描述符时，沿用 unavailable，不触发文件读取

#### Scenario: Refuse a detached or nonprivate directory before reading
- **WHEN** 同一已授权对象曾正常返回指定范围，随后 Session 存储根、产物根、线程目录或调用目录不再私有，或持有的产物根或线程目录已被移走并在原名放入安全空目录
- **THEN** 模型与宿主的新读取均在读取正文前拒绝，返回 unavailable。旧对象、替换目录和既有引用保持原状。恢复原件及安全属性后，可按同一授权重新请求

#### Scenario: Withhold a verified window when ownership changes
- **WHEN** 已开始读取且原文件仍有正确长度和 digest，但交付前发现调用目录或对象已被同名项替换、权限放宽、链接数失效或上层归属丢失
- **THEN** 即使请求的是空 EOF 页或替换项内容相同，也返回 unavailable，丢弃本次候选窗口，不返回部分正文或新游标，不重新查找另一个对象

#### Scenario: Distinguish lost evidence from corrupt content
- **WHEN** 读取中已发现长度或摘要不符，随后在交付前重新确认归属和元数据
- **THEN** 未取消时，若已失去归属或取不到必要的元数据，返回 unavailable。若归属和元数据均可确认，返回 corrupt。两者都不能留有可渲染的窗口

#### Scenario: Keep valid ranges and cancellation distinct
- **WHEN** 私有目录和已授权对象保持稳定，读取命令流或搜索结果，或在交付前观察到取消
- **THEN** 正常页仍按实际消费字节推进，保留 UTF-8 边界、保存末尾、采集覆盖和预算语义。保存长度正确时，超出末尾的 offset 仍返回 invalid_range，等于末尾仍须完成完整性和归属校验。已观察到取消按原取消语义结束且不交付正文

#### Scenario: Report release separately from the read decision
- **WHEN** 读取完成，或打开后校验拒绝，归还本次临时句柄时发生独立关闭失败
- **THEN** 保留原读取结论，继续归还其余资源。最终宿主取得稳定的安全关闭错误，不重试关闭或读取，不把普通读取失败记作关闭错误

#### Scenario: Separate frozen output from a fresh read after restart
- **WHEN** 已持久化读取结果，随后移走根并创建同名空目录，当前进程和成功恢复的进程分别发起新的读取
- **THEN** 在原对象缺失且引用仍有效的条件下，两次独立新读取都返回 unavailable。历史结果和需要补齐的原生输出仍使用已冻结字节，不重读对象、不重跑工具、不改写原日志前缀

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

### Requirement: Concurrent threads can initialize a verified shared artifact root

同一已验证的 Session 存储根下，各自持有不同线程独占权的参与者 SHALL 能够并发建立和打开唯一的私有 `artifacts` 目录。仅当首次打开确认该目录缺失时才可尝试创建一次。仅在创建成功或该次创建明确报告同名冲突后，才可在原父目录下重新打开一次。该规则只适用于共享根。每个成功参与者 MUST 独立确认所用父目录、共享根与实际目录项的归属、私有权限和父目录同步，即使首次已可见，也须在进入线程目录步骤前对 Session 存储父目录完成一次同步并复核根身份。交接前 SHALL 再核对原存储路径、共享根与本线程目录仍然对应所持句柄。无法确认时 MUST 拒绝本次交接，不得降级运行、修复外来对象或撤销其他参与者的资源。线程租约由调用方持有。成功取得存储不等于已完成维护、取得预留或获得引用授权。

#### Scenario: Accept a safe concurrent winner
- **WHEN** 两个不同线程都观察到共享根缺失，其中一方先成功创建，另一方创建时发现同名项已经存在，目录稳定且双方校验和同步均成功
- **THEN** 两方均能使用同一共享根和各自的线程目录，并受同一根额度约束。关闭一方不会释放另一方的资源，既有目录及内容不被重建或截断

#### Scenario: Observe a visible directory before another opener finishes
- **WHEN** 创建者建立目录后尚未完成父目录同步，另一方首次打开就已看到有效目录，或创建者随后同步失败
- **THEN** 每一方依据自己的验证与同步结果决定能否交接。同步失败的一方不得交付存储，不回滚共享目录。已完成独立确认的另一方可以继续使用。失败方不得进入本线程目录创建或维护

#### Scenario: Refuse unsafe or unstable winners
- **WHEN** 竞争后同名项消失、成为链接或非目录、权限或属主不合法，或实际 FD 检查后同一 inode 的目录项已不再私有，或在确认期间发现共享根或其父目录身份变化
- **THEN** 本次打开失败，不跟随、不改权限、不按名称删除或循环重建。未交接的资源由本方归还，保留原始失败及独立关闭失败，不泄漏路径

#### Scenario: Stop before handoff and return only owned handles
- **WHEN** 取得根后观察到取消、线程目录打开失败，或取得线程目录后最终复核发现目录已脱离，且可能另有关闭错误
- **THEN** 本次不交付 Store，不再发起下一步创建，不进入产物维护或捕获。只归还本方已取得的资源各一次，保留主因和独立关闭失败。调用方仍负责 Layout 与租约，不撤销先前的会话事实或共享目录

#### Scenario: Separate a successful open from later maintenance
- **WHEN** 共享根及线程目录验证通过并已交接，但随后原线程的孤儿维护失败
- **THEN** 沿用维护失败和实际修改、同步的报告，由宿主归还已接收的 Store。不得改判为建根冲突、已取得工具捕获或另一线程的关闭错误

#### Scenario: Restrict conflict handling to the shared root
- **WHEN** 共享根创建遇到同名冲突以外的错误，或线程目录在观察到缺失后创建遇到同名冲突，或参与者未取得目标线程独占权，或已有同名调用目录
- **THEN** 创建错误不得转换为成功或余额不足。线程目录冲突不得套用共享根重开规则。未获线程独占权的宿主不得进入本线程维护。同名调用仍不能重复预留、写入或获得执行权，其他线程和现有引用保持不变

### Requirement: MCP only publishes complete safe text

只有已确认、允许交付的规范文本或结构化结果超过实际预览额度时，才 SHALL 按调用顺序在暂存前预留 1 MiB，使用 `mcp_result` 单流。完整内联的结果为 `not_needed`，不申请配额。仅完整保存时为 `complete`，原始报文、敏感结果、二进制和未确认结果不得发布。失败时为 `unavailable`，不能发布部分引用。仍须确认清理，未释放的预留与暂存不能脱离统计。当前线程仅在对应结果成功 Sync 后才获得读取权限。

#### Scenario: Publish a verified long result
- **WHEN** 完整、已审查的 100 KiB 文本无法内联且存储空间充足
- **THEN** 仅保存该规范文本一次，结果持久确认后可在本线程读取，归还未占用配额

#### Scenario: Interrupt a publication
- **WHEN** 预留不足、写入失败或结果 Sync 无法确认
- **THEN** 没有可授权的新引用，未确认的清理仍有明确责任方，消费端不得为补齐而重新调用服务

### Requirement: Quota scans bound retained names without truncating the account

输出保存的配额核算 SHALL 对根、线程和单次调用各层设置与历史规模无关的待检目录名和同时持有的临时句柄上限。每次申请 MUST 从头核算，在同一次跨进程独占期间覆盖全部计费对象、复核本线程及对账锁归属并决定预留。批次边界、目录顺序和前面已出现的额度不足均不得截断校验。未能确认完整遍历、本线程身份或锁归属时 MUST 拒绝保存并丢弃部分统计。

#### Scenario: Consume short batches and a final nonempty batch
- **WHEN** 某批比请求的数量少，后面还有条目，或最后一批同时带有名称和正常结束信号
- **THEN** 继续到明确的正常结束，末批计入一次。空目录、恰好整批和多批均无漏计或重计。前一次中断不得影响下一次扫描的起点

#### Scenario: Count the final entry across multiple batches
- **WHEN** 根有多批线程，其中一个线程有多批调用，最后一批的有效输出使本次申请恰好达到上限或多出一个字节
- **THEN** 其余条件满足时前者可取得预留，后者报告 `quota_exceeded`。分别达到根或本线程上限均按相同规则判断，其他线程的输出只占根额度

#### Scenario: Reject a late failure despite an exhausted budget
- **WHEN** 已确认前面若干批的占用足以耗尽额度，后续遇到无法验证的调用、失去归属的对象或目录读取失败
- **THEN** 本次保存报告存储不可用，不创建调用目录，不改动历史或清理其他线程。读取同时返回部分名称和失败也不得判定扫描成功

#### Scenario: Keep the same admission authority through the final decision
- **WHEN** 扫描尚未结束且另一申请竞争同一份余额，或本次复核时发现对账锁、产物根、本线程目录已被同名对象替换
- **THEN** 不在批间交出准入权。正常竞争者取得锁后重新核算。失去归属的一方拒绝保存，不创建调用目录，不修改原件或替换项

### Requirement: Bounded invocation inspection preserves reservation evidence

每次检查单个调用 SHALL 区分正式预留、未发布准备材料和无预留三种情况。活动捕获的短暂名称交替只允许在原有次数上限内重新核实。枚举所容纳的名称数 MUST NOT 放宽可接受的流数、实占字节或对象身份要求。核算不读输出正文，不得据此删除对象或授予读取权限。

#### Scenario: Limit excess names before opening more outputs
- **WHEN** 单次调用有大量额外名称、独立输出多于获准流数，或准备材料与正式预留同时存在
- **THEN** 有界拒绝该申请，不打开超出流数的独立输出，不忽略批尾异常，不将任何对象授权或移除

#### Scenario: Recheck a changing stage from the beginning
- **WHEN** 活动流的暂存名消失，或枚举中同时观察到同一流的暂存名和成品名
- **THEN** 归还本次尝试的临时资源，再从同一调用目录开头复核。合法发布或丢弃按原活动预留计一次。重查耗尽、已释放调用仍有冲突或正式对象无法确认时拒绝保存

#### Scenario: Use a single lock observation for each invocation
- **WHEN** 生产者在本次探测到活动预留之后完成追加并释放，下一次申请可独占该预留
- **THEN** 本次仍按整笔预留计一次。下次只使用确认释放后在原件上核实的实际字节，不沿用释放前的短长度或上次扫描结论

#### Scenario: Preserve the distinction between accounting and maintenance
- **WHEN** 扫描遇到合法空目录、仅有合法且未持锁的准备前缀、无预留但留有数据的调用，或有权维护方在删除数据并同步后重新检查预留
- **THEN** 前两者计零且保留原状，第三种阻止新预留。仅已取得对应租约并验证日志的维护方能按既有规则回收安全孤儿。复查时若还有新对象或枚举失败，不得删除最后的预留或报告已完成持久化

### Requirement: Pending output reservations observe cancellation within a thread

保存申请 SHALL 在等待和取得对账锁时、根与线程的批次读取前及成功返回后、处理各线程与调用前、开始和重查输出时、决定余额和创建调用目录前识别取消和期限到达。接收前观察到取消或超时 MUST 停止扩大扫描，向存储调用方保留对应上下文错误，不使用部分统计。已确定的检验失败不得被迟到取消改写。正在执行的底层操作仍由原持有者等到返回，独立归还错误须可观察。独占创建调用目录成功后 SHALL 沿用已接收预留的唯一交付与失败处理规则。

#### Scenario: Cancel while waiting for another owner
- **WHEN** 其他进程仍持有对账锁，等待方收到取消或期限到达
- **THEN** 等待方无须等到持有者释放即可结束等待，只归还自己打开的资源，不进入扫描、不创建调用目录、不影响现有捕获

#### Scenario: Retain ownership until a blocked read returns
- **WHEN** 已取得对账锁，读取根或线程目录的一个批次期间中断操作，底层读取仍未返回
- **THEN** 读取返回前保留锁和必要句柄，不提前报告清理完成。读取成功返回时即使已到目录末尾也须检查取消，不能采纳本批名称、启动下一项或交付统计

#### Scenario: Interrupt a long thread before the next invocation
- **WHEN** 扫描同一线程时，第一笔调用核算期间收到取消，后面还有同批或后续批次的调用
- **THEN** 当前有界步骤结束后不再检查下一次调用或读取下一批。申请返回取消，不产生新调用资源。其他申请可在本次释放对账锁后重新核算

#### Scenario: Respect a deadline at the end of the scan
- **WHEN** 最后一批或最后一次调用完成时已观察到期限到达，尚未作出预留决定，此时累计值已超过预算
- **THEN** 申请返回超时，不误报额度不足，不授予捕获或读取权限。已持有的临时资源只归还一次，独立关闭失败仍向所属宿主报告

#### Scenario: Keep a confirmed failure when cancellation arrives during release
- **WHEN** 核算已确认目录读取或对象验证失败，随后在归还资源时收到取消，或归还本身也失败
- **THEN** 保留存储不可用结论，另行报告独立的归还失败，继续归还其余资源。不暴露宿主路径或正文，不重试关闭，不继承部分计量

#### Scenario: Cancel before a stage recheck
- **WHEN** 第一次尝试发现可重查的活动暂存变化，重查前已观察到取消
- **THEN** 以取消结束，不启动新尝试，不因暂存变化误报损坏。原捕获者仍持有自己的资源

#### Scenario: Finish accepted preparation with one owner
- **WHEN** 已独占创建新调用目录，在准备预留或打开输出流时收到取消
- **THEN** 仍交付唯一捕获者或确定失败，未确认预留不得写入输出。工具已开始的事实仍按原规则结算，不能凭预留成功放行已取消的用户命令或再次执行工具
