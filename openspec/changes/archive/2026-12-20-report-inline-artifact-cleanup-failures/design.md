## Context

设计基线为 `main@a25eba76`，证据见[提案](proposal.md)和[原始故障摘要](../../../../docs/roadmap/pitfall-log.md#内联暂存清理失败)。[主规格](../../../specs/session/output-artifacts/spec.md)的 Keep small output inline 只描述清理成功，另一要求 Output capture distinguishes saving failure from owner cleanup 已规定清理失败要独立结算。[增量](specs/session/output-artifacts/spec.md)保留原有六个场景，将位于场景之间的搜索约束归入要求正文，完整修订前一条，沿用后一条和[单次输出](../../../specs/headless/text-output/spec.md)的既有语义。

| 入口 | 何时具备丢弃资格 | 归还责任 |
|---|---|---|
| [Exec](../../../../internal/tool/builtin/process_execution.go) | 排空后按实际 allowance、排空超时和读错误计算一个 `needsSaving`，分别传入两流的 EOF。只有取得捕获器才进入逐流结算 | 执行方取得双流捕获器后登记一次 Close |
| [只读批次](../../../../internal/runtime/readonly_batch.go) | 等待已派发 worker 退出，验证材料，按序用[搜索材料](../../../../internal/tool/readonly_material.go)的 `SearchComplete()` 和 `SearchSavingNeeded(allowance)` 结算 [TextCapture](../../../../internal/session/artifact/text_capture_unix.go)。采集完成不表示遍历无截断 | 提交者持有捕获器，worker 只写。提前退出仍归还，不伪造 Finish |
| [共同出口](../../../../internal/session/artifact/capture_unix.go) | `finishStream` 的实际条件为该流已确认结束，并且满足“本次无需保存”或“该流为空”之一 | 原实现记录 closeFile 的结果，但直接丢弃 Unlinkat 错误，退出时 Store 可能误报清理成功 |

## Goals / Non-Goals

**目标**　让同一条流的业务结论、可读引用和清理结论分别可判定。宿主在本次生命周期结束时就能观察到失败，安全的后续恢复仍能处理遗留数据。

**范围外**　不重做执行、发布或持久化机制，不改变预留格式和额度，不给清理错误增加工具状态、事件或变体。不处理普通回读关闭错误、G36 共享根初始化、G29 遍历成本或远端门禁。

## Decisions

### D1　只有当前持有的无需发布流可以丢弃

保留 `finished` 一次性结算。保存决策保持原样。`finishStream` 只在已确认结束且满足“本次无需保存”或“本流观察字节为零”时丢弃暂存。依据 `observed`，不能用写入失败后恰为零的 `saved` 替代。Exec 一空一保存要求空流确认 EOF、另一流非空且整体需要保存。两条非空流不能分别选择内联和保存。未确认结束的流照常尝试保存前缀，无可发布前缀则不可用。

未取得捕获器时维持调用方决策。Exec 整体需要保存且申请失败时，两个位置都沿用 `quota_exceeded` 或 `storage_unavailable`，不单独重判空流。可完整内联则维持 `not_needed`。搜索使用自己的材料和申请结果。初始化中断、材料无效或提前返回且未调用 Finish 时，只关闭已取得的资源，禁止补做删除或发布。

在丢弃分支，生产者已经退出，调用目录、预留及原始流 FD 仍由当前捕获器持有。在关闭数据 FD **之前**验证并删除。这样能用仍存活的原件判断同名项归属，避免关闭后重开把替换项当成原件。只删除当前流 ID 的 `.stage`，入口不枚举目录、不删除预留或成品、不获取根对账锁。检查或删除失败也必须消费一次数据关闭。同步执行期间保持原预留锁，禁止将删除交给后台任务。

- 先复用 [Store.attached](../../../../internal/session/artifact/store_unix.go) 核对存储路径、共享根与线程。再用 [sameEntry](../../../../internal/session/artifact/reservation_unix.go) 逐项核对线程目录下的 invocation 与 `c.directory`、调用目录下的 `reservation` 与仍持锁的 `c.reservation`。只核对此次丢弃所需的归属，不再申请锁、解析预留或扫描目录。仅核对最后两级无法发现整棵目录被移走，锁仍在手也不保证同名预留仍是原件。
- 最后用同一 `checkEntry` 对照打开的原暂存与调用目录中的原名，遵循不跟随链接、设备号和 inode 一致、私有普通文件且单链接。沿用已验证的原始流 FD，把实际文件已有的 `Fd()` 加到内部 `captureFile`，只收窄 `checkEntry` 的待比对参数到读取 FD 所需的方法。父目录、`sameEntry`、`removeOwned` 保留原有具体句柄契约，复用已有的 `failingCaptureFile` 嵌入。不得为了测试复制 FD、引入文件系统接口或关闭后按名重开。
- 全部通过才在原调用目录 FD 下对这个 `.stage` 执行一次 `Unlinkat`。无论结果如何都消费原数据关闭。其他流独立结算，不因一条流检查失败就为另一条流假定成功。保留原有无覆盖发布、同步顺序和维护责任，按 D2 验证保存候选。
- 只在丢弃当前已取得的暂存时，原名消失也报告失败。合法写入者只有一个，维护方不能在预留持有期间先行删除。对账方为处理已知发布交错而容许的暂存消失不适用于清理者。新建和使用均受原目录、线程租约及私有访问约束。检查和相对删除是分开的系统调用，不能声称两者提供对任意外部并发改名的原子保证。

### D2　将删除结果送回同一宿主

检查或删除的结果和数据关闭的结果分别送入 `Capture.recordClose`。保留首个安全错误并置位 [Store 的失败标记](../../../../internal/session/artifact/store_unix.go)，不保存原始系统错误、路径或正文。不能因第一次失败短路其他流的结算。重复 Close 只观察原有结论，释放次序仍是数据流、调用目录、预留最后。已按保存失败报告的数据关闭错误不重复计入独立清理结果。若数据同步已失败，随后归还时又出现关闭错误，则保留两类结论。若只是 `attached` 复核期间临时目录句柄归还失败，沿用 `Store.release` 记入所属 Store，不能据此伪造某条流的失败。每个实例自身的关闭结论稳定，不要求同一 Store 中所有捕获器返回相同结论。

| 事实 | 工具与日志 | 最终宿主 |
|---|---|---|
| 正常内联或已结束空流，丢弃与关闭均成功 | `not_needed`，没有该流的 descriptor | 本流不增加错误 |
| 丢弃分支归属不明、删除失败或本流关闭失败，含多项同时发生 | 仍为 `not_needed`，另一流按自身情况结算。保留工具结果、用量和配对 | 该 Capture 与所属 Store 均保留安全失败，宿主只结算一次 |
| 回合已失败、取消或输出失效 | 保留原主因及已交付状态 | 清理结论仍在唯一关闭结果中，不向失效输出补写 |
| 需要保存的内容无法确认发布 | 沿用 unavailable 或已确定的保存原因，不授予引用 | 另有独立清理失败才记入归还结果 |

**复审核对的共同归属。** 仅 stdout 删除失败不妨碍 stderr 保存。但根被移走或预留被换时，两流共用的归属已无法确认。丢弃和发布各自在操作时核对完整 Store、调用与预留，不能从另一条流的关闭错误推导失败，也不能直接复用打开阶段的成功结论。

保存仍按数据 Sync、关闭、无覆盖发布、目录 Sync 的顺序执行。数据同步后在原 FD 上取得设备号、inode、类型、权限、链接数及长度，只保留本次结算所需的值。关闭前确认原件，关闭后在发布前核对暂存名，在目录同步成功后核对成品名。目录项的当前私有属性与长度也须符合要求。失败时沿用现有不可用原因，不交付 descriptor，不触发补偿删除。数据关闭失败自身不重复计入清理。该检查不替代回读时对内容摘要的校验，也不承诺对任意外部改名提供原子性。

丢弃发生在 [冻结与提交结果](../../../../internal/runtime/tool_output.go) 之前。另一流即使已完整发布，也须由 [installResult](../../../../internal/runtime/input_selection.go) 在唯一持久化回执后调用 `AuthorizeCommitted`，再由 [宿主读取边界](../../../../internal/app/artifact_boundary.go) 查当前线程引用。包内 `Store.Read` 只能证明内容可以回读，不能证明用户获权。若结果提交失败，沿用既有停止执行与恢复规则，禁止依据磁盘产物补授权。

[App 关闭](../../../../internal/app/chat_shutdown.go)等待使用者退出后收取 Store.Close，再处理其他资源和 writer。[Headless](../../../../internal/app/chat_headless.go) 已区分成功交付后清理失败与已有失败。前者单次命令退出 1，仅通过可用的独立 stderr 给出安全英文诊断。合并流时不得污染 stdout。仅文本与单次 JSON 使用 `ReportDiagnosticOnly`，流式排空沿用原分支。交互会话在 Store 退役时收取结论。[切换会话](../../../../internal/app/picker_owner.go) 的 `activate` 已开始关闭源会话时，源关闭失败会终止交接并归还候选，不能发布激活成功，也不能声称已关闭的源还可继续使用。不新增会话切换状态，不在工具批次中额外发终态，不把清理失败转换成 writer poisoned 或工具重试许可。

### D3　遗留数据由原维护流程处置

删除成功仅确认本次操作返回，不额外承诺目录项在断电后永不重现。此处无需发布新引用，也不移除最后计量依据，不增加每条流的目录 Sync。删除失败后不尝试补发、截断或重写预留。[G27 对账](../../../../internal/session/artifact/quota_unix.go)在持锁期计整笔，释放后只计可验证残留与成品实际字节，无法确认仍拒绝。跨线程计量不授予回收权。

[装配](../../../../internal/app/chat_assembly.go)根据已验证的完整日志生成引用集合。[维护](../../../../internal/session/artifact/cleanup_unix.go)在本线程租约内只清安全孤儿，数据删除并同步后才可撤走无引用预留，保留已提交兄弟流及其计量依据。维护失败沿用实际修改和持久化报告，与原捕获的关闭结果分开。本次丢弃失败不写入下次的 `CleanupReport`。下次 `Changed` 和 `Durable` 只描述当次维护，打不开 Store 时尚未开始维护。对“恢复失败时日志未变”的断言限定在完整回合且无需其他修复的样例。[Session 恢复](../../../../internal/app/session_service.go) 可能先行修尾或补齐已接受义务，不能为产物故障撤销这些事实。

### D4　用单一故障区分漏报与已有关闭错误

1. 优先扩充 [TestCaptureCleanupSurvivesReturn](../../../../internal/session/artifact/store_unix_test.go)。现有 inline 会同时注入文件关闭失败，无法检出忽略删除返回值。使用干净 Store，只在当前 Capture 上替换相对删除操作，生产路径由 `Store.start` 绑定真实 `Unlinkat`，校验与关闭都走真实路径。Exec 场景用已结束的空 stdout 和需保存的非空 stderr，核对只尝试删除一次、空流无引用、另一流候选与内容完整、重复关闭稳定。另在 Finish 前真实替换同名暂存，断言未调用删除，替换项与移走的原件都未受损。核对原名消失、上级脱离和预留被替换均触发相同的拒绝规则，不扩展全排列。
2. 独立复核**真实删除系统调用**失败。复用上一轮隔离 macOS CLI、临时 HOME、受限测试目录和本地 Responses 样例，只限制该目录中暂存的删除，验证限制实际命中。使用非空搜索文本，避免零字节空流掩盖计量错误。正常对照应无残留并退出 0。故障下检查已正确内联、暂存实际存在、当次退出 1、独立诊断及日志单终态。维持限制恢复应在新请求前失败，日志字节不变。解除后恢复应清除孤儿、保持原前缀和调用配对且只追加新回合。若平台不能注入，明示缺少的证据，不以关闭错误代替删除故障。
3. 复用 [TestQuotaAtPublication](../../../../internal/session/artifact/store_unix_test.go)、[维护回归](../../../../internal/session/artifact/cleanup_unix_test.go)、[App 收口](../../../../internal/app/app_test.go)和 [TestSingleCompletionCleanupDiagnostic](../../../../cmd/easycode/main_test.go)。利用已有双 Store 对照，在同根只有 A 释放预留后的 N 字节残留且 N 大于零、B 线程预算充足时，把根额度设为 B 新申请加 N 应允许，少一字节应拒绝。先测拒绝再测允许，避免前一次成功申请改变对照条件。B 不得清理 A 的暂存，B 的独立关闭应成功。另核对同一 Store 的后续成功操作不清空早前失败。复用既有宿主用例检验已交付、已有失败与失效输出分支。另核对交互切换路径，不能把取消候选的成功回归当作源关闭失败的证据。无需扩展双协议、全工具矩阵或外部 API。

## Risks / Trade-offs

- **仅验证身份异常可能漏掉系统调用返回值** → 独立执行上面的真实拒绝对照。包内对照让删除操作明确返回失败，其他操作仍用真实文件。注入只在实例上生效，默认路径真实执行，禁止可变全局或通用文件系统替身。
- **调整关闭前顺序可能干扰并发计量** → 保留 G27 活跃锁、暂存消失重查和持有 FD 的验证，检查发布、丢弃、释放三种既有交错。`TestQuotaAtPublication` 会在另一方持根锁扫描时同步触发 Finish。丢弃若重取该锁将互相等待。路径复核限于丢弃时，记录与原内联路径相比增加的开销。
- **测试预算紧张** → 基线 P=99321、T=66188，`2P-3T=78`，业务行数不变时全仓仅余 26 行测试，脚本 4933/4933。优先保留仅删除失败和身份替换的最小回归，其余复用现有测试与隔离验收。两项共用余量，分别按当时工作树记录净增 P/T 和单项耗时。默认脚本不增长，不调整比例、fixture 或 race 清单。

## Migration Plan

无数据迁移。G35 可单独实施、验收和撤回。[Store.start](../../../../internal/session/artifact/store_unix.go) 装配捕获操作，G36 只处理打开与归属复核。G35 依赖现有完整 `attached()` 判据，不能依赖 G36 新增的部分初始化状态或为缺少线程句柄放行。合并时核对 `start`、`Open`、`attached` 及共用的 `checkEntry`。流结算复用按名复核逻辑，独立撤回时须保留 G36 和 G27 仍需的私有属性检查。回退将重新引入内联清理漏报，需标明风险，不能通过删除遗留产物或改写日志回退。归档时只同步本项增量，保留 G36 的独立要求及状态。
