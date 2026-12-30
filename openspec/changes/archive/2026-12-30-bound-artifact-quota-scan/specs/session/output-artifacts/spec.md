## ADDED Requirements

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
