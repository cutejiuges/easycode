## MODIFIED Requirements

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
