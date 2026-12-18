## Context

基线 `1025697`，对应[治理路线图](../../../../docs/roadmap/architecture-governance.md)第一阶段 G08。问题和验收要求分别见[提案](proposal.md)、[日志回放](specs/session/jsonl-store/spec.md)、[目录](specs/session/catalog/spec.md)和[预览](specs/session/preview/spec.md)。

`internal/session/replay.go` 的 `replayBatches` 在每个物理批次前检查取消。`replay` 还在入口和初始元数据之后的每个语义批次前检查。当前有两处调用在持有日志独占租约时切断这条链路。另有一段工作在最后一次批次检查之后执行，包含尾部关联校验、计划生成和 `tool_history.go` 的整段工具历史投影。外层已有的返回前检查只能阻止部分结果交付，不能让正在进行的回放及时结束。这里能从源码确认的是多做工作和延长占用的可能性，尚无永久泄漏或固定延迟的证据。

| 路径 | 基线实际调用链 | 变更后的责任 |
|---|---|---|
| 在线恢复、只读验证 | `app/session_service.go` 装配 `PlanContext` 方法值，`restore` 传来本次操作的 Context | 方法值改绑，调用者、错误识别与后续原生校验不变 |
| 创建、分支暂存 | `session/lifecycle.go` 和 `session/branch_stage.go` 已调用 `planMetadata(ctx, loaded)` | 改用相同的显式元数据入口，保持暂存清理和分支源安全判断 |
| 目录协调 | `session/catalog/reconcile.go` 从 `Load(ctx, lease)` 转到 `PlanMetadata(loaded)`，内部使用后台 Context | 元数据回放接收协调请求的 Context，错误经过租约关闭后再分类 |
| 会话预览 | `app/session_preview.go` 从 `deps.load(ctx, lease)` 转到 `Plan(loaded)`，内部使用后台 Context，随后又用原请求校验原生历史 | 全部阶段保有请求期限，失败沿现有清理路径返回，UI 不能接收半份预览 |

另有两处会改变取消结果的解释。`session_list.go` 的 `cleanupFailed` 目前只记录外层 Catalog 和仓库的关闭错误，`Reconcile` 内部的租约关闭错误只走普通报错分支。`picker_executor.go` 在宿主已持有根时通过 `borrowRepository` 和 `keepBorrowedRepository` 借用同一仓库。两者必须结合[选择器现有清理要求](../../../specs/tui/session-picker/spec.md)来处理。

## Goals / Non-Goals

**目标**　让缺少 Context 的回放在编译时暴露。两种模式共享取消检查和错误语义。每个调用者继续对自己取得的资源负责。取消响应按尚可执行的工作单元界定，能在确定的边界复现。

**范围外**　不引入新的退出计时器、后台 worker、锁或逐记录回调，不承诺中断正在进行的系统调用或单个解码操作。不更改设备上的格式、损坏与修复条件、Catalog 原子发布、Provider 还原算法、写入接纳点、CLI 错误码和 UI 请求仲裁。G05 另行决定回合状态和恢复计划表达，G09、G11 另管流与宿主资源生命周期。

## Decisions

### 1. 一个用途只保留一个显式入口

将 `ReplayPlanner` 对外方法收敛为 `Plan(ctx, loaded)` 和 `PlanMetadata(ctx, loaded)`，`context.Context` 为必需的首参，保持现有结果类型。删除无 Context 签名及 `PlanContext` 名称，同一步迁移所有调用与方法值。两者仍调用同一 `replay`。元数据的裁剪直接放到 `PlanMetadata`，同步迁移 `lifecycle.go` 和 `branch_stage.go` 的两个包内调用。原 `planMetadata` 和新方法将具有完全相同的参数和语义，移除这一层转发，不引入模式参数供包外选择。`NewReplayPlanner` 仍是纯内存构造，结构体不保存请求。

保留省略 Context 的包装会让下一个调用点再次丢失上游取消。仅在调用前后检查也无法覆盖中间数千批次。用调用方提供的 Context 沿既有同步栈向下传递即可。测试调用选用当前用例的 Context 或 `t.Context()`，保留刻意控制取消的上下文。无效入参继续由 `repository.go` 中的 `contextError` 拒绝。

### 2. 在批次与结果交界处检查

| 检查位置 | 允许完成的工作 | 观察到取消后禁止的工作 |
|---|---|---|
| 进入任一模式 | 入参 Context 的有效性检查 | 校验记录长度、切分批次或解码元数据 |
| `replayBatches` 每个物理批次前 | 已开始批次的边界检查 | 切分下一个批次。保持整段物理校验先于语义回放的顺序 |
| 初始元数据与每个后续语义批次前 | 一个完整批次的语义处理，包括同批余段和必要的关联校验 | 启动下一批次，即使下一批含有错误 |
| 最后一个语义批次之后 | 上一批内已经判定的结果 | 进入尾部身份、残批关联与恢复计划生成 |
| `projectToolHistory(ctx, samples)` 每个工具样本前 | 当前样本中按原序关联的调用、结果与 Hook 详情 | 处理下一个样本或返回局部历史。元数据模式保持不投影 |
| 共同的成功出口 | 最后一个工作单元 | 返回可用的 `ReplayPlan` 或 `ReplayMetadata`。含只有元数据和没有工具的路径 |

保留已存在的检查，补齐初始语义边界、尾部、工具样本和最终成功出口。一次批次的处理不能被拆成两份可观察结果。`contextError` 通过 `%w` 保留原因，`errors.Is` 区分 `context.Canceled`、`context.DeadlineExceeded`，失败返回对应零值。上一步已经返回的非法记录错误立即向上返回，不在错误出口再读取 Context 覆盖它。`artifacts.err` 等按既有顺序推迟到 EOF 判定的错误仍在原位置处理。批次切分先于语义检查，后段物理错误可能先于前段语义错误出现，故障对照必须分开。只有当前步骤成功才检查能否进入下一步。

### 3. Catalog 先结束当前租约，再决定是否继续

`catalog.Reconcile` 在调用者已打开 Catalog 的前提下枚举日志。`previous` 仅作旧行查询，`next` 与协调报告仅在本次操作中可见。每轮沿 `Open → Load → PlanMetadata → Project → Close` 处理一个线程。

1. 保持取得租约前的忙碌、已消失与打开失败分类。成功取得后，本轮只有一个关闭出口，不在外层循环累计 `defer`。加载或回放失败，以及投影前观察到取消时，跳过投影并进入清理。不能提前返回或将租约转给另一个 goroutine。
2. 保存加载、回放或投影的返回结果，同步关闭租约一次。在推进 `Valid`、`Invalid`、候选行或下一日志之前，检查返回错误链与此次请求的取消状态。操作本身已带取消原因时保留该原因，无需重复拼接。若操作已返回独立错误，随后在关闭期间才取消，可合并两个原因。协调必须停止，单行损坏不再被计入一份成功报告。
3. 租约关闭失败用一个可被 `errors.As` 识别的 `*catalog.JournalCloseError` 表达。只包装本次 `lease.Close` 的真实错误，支持 `Unwrap`。与已发生的取消、超时或操作错误同时存在时用 `errors.Join` 保留。普通取消不得带此分类。避免用英文消息、笼统 I/O 错误或新增报告状态猜测资源是否已清理。
4. 取消、超时或关闭失败都返回空报告和错误，丢弃全部候选。仅在请求未取消且租约成功关闭时，普通损坏才沿用排除规则。只有完成全部日志才能调用 `storage.go` 的 `publish`，包括内容相同的快速路径和空目录。未发布时原内存与磁盘内容均不变。首次构建前 `hasSnapshot` 仍为假，区分文件缺失和存在无效文件两种情况。`ready` 并不检查 `hasSnapshot`，禁止新增“无快照时所有查询必须报错”的规则。替换后的目录同步失败沿用 `errSnapshotPublicationUncertain`，不能宣称已回滚。

**如何交给宿主**

- `loadSessionCatalog` 识别上述错误并设置 `catalogSnapshot.cleanupFailed`。随后关闭 Catalog，按所有权处理仓库，已有的清理标志只做逻辑或。若只做 `errors.Join`，`pickerDiscovery.list` 仍会把内层关闭失败当作普通加载失败。应通过现有 `PickerResult.Fatal` 送到 `picker_owner.go`，在丢弃过期结果前处理。正常取消不升级为致命错误。无需更改 TUI 协议。
- 协调失败后不执行 `List` 或 `LatestCompatible`，不安装本轮缓存。原有可见行的保留与范围切换按选择器既有规则执行，不得冒充刷新成功。`ListSessions` 和 `selectContinueThread` 维持安全错误映射，不暴露路径或错误链，不自动选择更早记录。可识别的取消契约截止于内部操作边界。
- Catalog 锁仍由打开方释放。取得租约前的存储打开错误、快照发布后的处理及 CLI 关闭策略保持原状。本项不引入全仓资源错误分类框架。

### 4. 只读预览按所有权结束

`previewSession` 保持入口取消、身份校验、取得仓库与租约、读取的顺序。`Plan(ctx, loaded)` 失败直接进入清理。成功后确认请求仍有效，再核对线程和来源，执行 `validateSampleUsageEvidence`、`orderedRestoreRecords`、`ProjectStoredHistory` 和 `validateCompactionUsageEvidence`。只有这条路径能生成 `boundSessionPreview`、标题和 `Incomplete`。后续正式恢复重新取得租约并读盘，预览不修复、不写入、不建立在线连接。

| 资源 | 当前取得方式 | 本操作退出时 |
|---|---|---|
| 目标 journal 租约 | 预览及目录均自行打开 | 自行关闭一次，包括取消或验证失败，成功关闭后应可重取 |
| 私有仓库 | `defaultPreviewDependencies` 或 `defaultSessionListDependencies` 打开 | 预览先关租约再关仓库。目录逐笔关租约，随后由打开方关 Catalog 和仓库 |
| 宿主仓库 | `picker_executor.go` 检查 `roots.layout` 后借出 `roots.repository` | 仍走提交给本次操作的清理函数 `keepBorrowedRepository`。结束借用，宿主继续拥有根句柄和源 writer。不得直接调用 `Repository.Close` |

预览沿原有两层清理返回，保留操作错误和各次关闭错误。只有实际关闭失败才置 `cleanupFailed`，即使另一次关闭成功也不复位。清理前的操作成功时，在两层清理都结束后检查取消，再合并关闭错误。预览与列表遵循同一交付顺序，关闭错误不得挡住这次检查。已经返回的校验错误不被迟到的取消改写。任何失败清零整个 `tui.SessionPreview`，包括标题、父线程、正文及标志。`pickerOperations.execute` 将清理失败直接送入 `Fatal`，过期判断只丢弃展示结果。无需另造通用资源管理器。

### 5. 已经传递 Context 的调用点也要保持正确分类

- `sessionService.restore` 的 `resumeValidationError` 识别两类取消，语义回放中止不得进入后续原生还原、repair 和 writer 接管。`resume` 在 `Open`、`Load` 上另有既存错误映射，本项不承诺重定义整个 CLI 的取消提示。
- `branch_stage.go` 的暂存副本校验、`session_branch.go` 的目标完整还原与 `picker_rewind.go` 的源快照验证都可能决定是否调用 `MarkBranchSourceUnsafe`。单纯回放取消或超时不表示源损坏，不得使健康 writer 永久失效。保留真实损坏的原有处置。取消时保持 `stage.Close` 及其清理失败传递。
- 已接纳的写入、分支发布、Runtime 工具及 Stop 补偿继续按各自约定完成。不得把取消一个只读批次的逻辑复制到这些路径，也不统一替换其他用途的 `context.Background`。

### 6. 用不同证据验证三个取消阶段

**Session 的工作边界。** 使用真实 `Plan`、`PlanMetadata`，不在生产循环内添加探针。选择一个含相邻单记录批次的短输入，例如现有 `root.jsonl` 加 `session_title_updates.jsonl`。只有加载后的内存副本参与故障注入。

1. 把倒数第二批和最后一批分别设为首个非法关联，批次总数与物理边界不变。无取消时两份都应拒绝。测试 Context 可在第一个对照返回语义错误前记录已发生的检查数。在第二份输入的下一个检查处取消真实请求。若漏掉两批之间的检查，结果会变成真实损坏，测试应失败。该对照不绑定整个 App 的调用次数。直接在 `replayBatches` 验证物理切批上界，不能用物理损坏证明语义阶段已启动。
2. 用双工具组的真实输入验证 `projectToolHistory` 在样本间终止。无工具或仅元数据日志验证最后成功出口。检查 `errors.Is`、失败零值和未取消时的相同历史。只测试本阶段的独立风险，不在每条调用链重复同一矩阵。

**Catalog 的发布与清理。** 每次协调只需一个包内函数参数接收实际的 `planner.PlanMetadata` 方法值。生产入口直接传入，不给 Catalog 或公共配置增加可变策略。包内测试装饰这一次调用，只在目标日志进入真实规划器时启用请求取消，并记录规划器自己返回的错误。不能用假规划器直接返回取消替代此证据。

- `createCatalogJournal` 只有初始元数据。先建三份真实日志并成功协调，按 `EnumerateJournals` 的 `RelativePath` 顺序取目标，顺序不依赖创建时间。用 `appendCatalogTitle` 改动第一份，并让第二份带后续批次。在第二份的回放批次间取消。记录第一份已被读取、第二份回放返回取消，第三份未回放。用新的有效 Context 查询旧行并比较磁盘字节，重取第二份租约，确认 journal 未变。未安装快照的对照在首次回放处超时。
- 将真实关闭的返回值与操作结果分开判定，给这段错误合并逻辑传入确定的关闭失败。再通过已有 `sessionListDependencies.newCatalog` 让 App 收到同类组合错误，验证 `cleanupFailed`、`Fatal`、无查询和无新缓存。普通取消做反例。关闭错误合成不能代替真实租约重开。

**预览的两个独立阶段。**

- 语义回放使用 `previewDependencies.load` 在真实读取结束后启用取消，在副本后段留有语义错误。基线若继续走后台 Context 将报损坏，修复后应得到取消。断言不进入离线读取器，整个预览为空。结合原有 `closeLease` 与 `closeRepository` 验证两次清理的次序、借用根仍可用及同时失败的错误链。
- `TestPreviewCancellationDuringNativeValidationReleasesLease` 目前在 `load` 后第 2 次 `Err()` 阻塞。`input_only_*` 只有一条用户原生提交，`validateSampleUsageEvidence` 跳过它后就会再次检查 Context。该测试无法证明两个真实样本的原生证据在中途被打断。直接注入 `bindProvider` 会把联网工厂一并带入测试接口。在 `previewDependencies` 中只提供解析离线历史的函数，输入 family 和 wire，生产路径仍用 `bindProvider` 校验 wire 并仅返回 `provider.StoredHistoryReader`。
- 复用 `question_openai_complete.jsonl`、`question_anthropic_complete.jsonl`。测试装饰真实离线读取器，在首个 `ValidateSampleUsage` 成功后、返回给调用者前发出信号并等待释放。在确认目标租约忙后取消，释放前预览不能返回，释放后不再校验第二个样本或开始历史投影。检查租约可重取和日志字节不变。等待信号同时接收提前完成的错误，所有出口释放并等待 worker。超时仅防测试卡死，不以耗时判定正确性。

### 7. G05 合入时保留什么

G08 固定请求入口、切批、各语义批次、EOF、工具投影和成功出口的检查，对成功计划的恢复字段没有依赖。G05 移动循环时随职责迁移检查，不能给每个内部状态或同批余段再加一次检查来满足计数。`session_preview.go` 中，取消及资源清理归 G08，成功后的未完成标记归 G05。`session_service.go` 中，G08 只改方法装配与相关调用，G05 调整恢复值的交接。任一项先行都不应引入双入口或临时适配层。

## Risks / Trade-offs

- [边界检查增加少量开销] → 沿用单次顺序扫描与单次工具投影，不逐字段检查，不重新读取日志或为元数据生成历史。单批次或同步 I/O 越大，抵达下个检查点可能越慢。
- [新签名遗漏方法值或平台调用] → 同步检索构造点、方法表达式、函数赋值和测试辅助函数，结合实际编译验证。`PlanContext` 和后台入口不得残留。
- [把协调取消算成单行损坏] → 显式验证先释放、再分类、最后发布的顺序，复用未取消时的坏行与忙碌回归。不能靠 `publish` 自己拒绝取消来代替协调测试。
- [验证变成生产扩展点] → 只传当前操作实际使用的函数，既有调用栈内同步完成。测试装饰只留在测试文件。离线绑定与协调函数各有一个真实生产调用点，避免全局替换、按批次增加回调或为故障注入开放更多跨包接口。
- [G05 移动循环时丢失检查] → 先让取消回归通过，再在 G05 入口、批次和尾部职责迁移时复用验证。G08 不读取任何具体回合恢复字段。

## Migration Plan

1. 在基线确认两处后台入口和清理标志缺口，固定原生校验阶段和无取消对照。将两种签名、调用者与测试迁移作为同一个可编译步骤，保持现有 `sessionService` 方法值类型。
2. 完成回放检查点及错误传播，随后完成目录与预览的清理路径。验证公开入口、真实租约、原快照及未修改的日志。具体顺序与回写见[任务](tasks.md)。
3. 发布仅涉及同一仓库中一并编译的进程内调用方。出现回归时整体回退 G08 的签名、调用、检查点和配套错误分类，保留已独立通过的 P1 契约。若 G05 已调整内部结构，以相同边界在当前代码上回退，禁止恢复双入口、覆盖其他改动或回写历史数据。
