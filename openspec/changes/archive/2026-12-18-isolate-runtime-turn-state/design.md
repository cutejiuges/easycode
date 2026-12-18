## Context

基线 `1cd420e` 已含 G01–G05 和 G08。目标及增量见[提案](proposal.md)与[回合规格](specs/runtime/chat-turn/spec.md)。以下路径默认相对 `internal/runtime/`，其他包路径相对 `internal/`，基线结论来自静态检查，实施后的故障注入结果见[验收记录](verification.md)。

- `runtime.go` 的 `runTurn` 同时处理互斥、输入、普通采样、工具、异步续轮、Stop 和失败。会话上既有 `profile` 又有靠 defer 复位的 `operationProfile`。`compaction.go` 的手动压缩也写同一个字段。`agent_loop_worker.go` 在执行函数争用 active 之前就安装 `snapshotPublisher`。
- `sample_commit.go` 已有批次准备、持久化和计量出口。普通成功、工具、Stop 分别安排丢弃。`async_delivery.go` 的联合候选与普通样本共享一次解决权，却另走写入路径，先安装再记录展示序号。若安装报错，可能把已确认的样本报告为未提交。该路径需要验证可达性，不能把内部防御分支直接记为已复现故障。
- `stop_hooks.go` 的 `decideStop` 在写入后先设 `Decision`，再执行 `publishStop` 和终态发送。`runTurn` 仅在决定为空时补发失败。`stop_hook_commit.go` 的观察者返回错误时可能已经有决定、尚未发送终态。`handleTurnFinished` 只能检测到缺终态。恢复中 `ReconcileStopTurn` 也按决定是否存在判断是否忽略错误，需一起区分决定本身的失败与投影故障。
- `agent_loop.go` 的 `loop.state` 只能防止同一循环重复执行。两个 `NewAgentLoop` 可引用同一 Runtime。`refreshContextSnapshot` 会初始化会话缓存，`Run` 在空闲排空 Hook，退出清理文件证据与授权。只在 `runTurn` 里争用 `active` 无法覆盖这些写入。实际 App 在聊天与 stream-json 中二选一启动，不能把这个可构造入口误当成生产已发生双启动。
- `input_queue.go` 的 `filterInputClaim` 会原地压缩领取切片，`startTurn` 把同一切片交给闭包和控制侧。当前握手约束了访问次序。`releaseClaimedInput` 特意保留承载回合的请求，`handleTurnFinished` 的未结算兜底却可能两次完成同一请求，依赖近期账本去重。拆分时要让输入额度和请求存续分别有明确的释放点。

## Goals / Non-Goals

- 能从单条调用链看清谁持有本轮状态、谁能提交下一步、哪次观察关闭展示、何时允许切换到下轮。每次修改都能用真实顺序与副作用次数验证。
- 不调整调度策略、工具组提交与账本算法、预算规则、Hook 声明、Provider 操作绑定、传输关闭、事件结构与 JSONL。保留一个 Runtime 包、一个输入控制循环、原有 worker 数量及通道背压。G07、G09、G10、G17 各自处理相应职责。

## Decisions

### D1 按生命周期移交写入权

`Config` 仍是一次构造输入。下表按 `1cd420e` 标识字段来源。若 G10 已合入，缓存与自动压缩策略改从已绑定会话取得，G06 不将它们写回 `Config`。表内私有类型名称用于说明所有权。使用普通具体值和显式参数，禁止复制带锁或原子字段的 Runtime，也不在 Runtime 上安装可变的“当前回合”指针供全包查找。

| 状态与来源 | 创建和唯一修改方 | 交接、保留与退出 |
|---|---|---|
| `Config` 中的 Session、Thread、Parent、Journal、ID 生成器、模型与预算、缓存策略、项目指令、工具绑定、观察者、交互开关、工件与输入依赖 | `New` 校验后按原规则克隆快照或借用已装配资源。输入源和 Hook 在启动前安装 | `Runtime` 保留基准 profile、只读目录和已绑定策略，资源关闭仍归原 owner。`InterruptedTail` 是接管检查，不变为本轮标志 |
| 标题、任务、用量、原生历史、缓存基线、自动压缩失败次数及修订、SessionStart 来源 | 恢复或构造初始化，操作提交者推进。改名由空闲控制 owner 接纳 | 提示全拒不消耗启动来源。无匹配时按原规则清空，有匹配时保留到计划接纳，普通候选预检拒绝不提前消费。`threadUsage` 继续复制后发布，跨轮保留 `cache.previous/priorNative/priorPolicy/snapshot` |
| 工件引用、已激活 Read 表、Patch/Write 独立授权、信任、Hook 后台工作及待交付反馈 | 会话和各自现有同步边界 | `readObservations.current/order` 跨回合，`pending/generations` 在激活或回合退出结清。保留失效与激活顺序，禁止跨组复活旧读证据。中毒清空读取表，工具恢复和会话退出按 `clearFileState` 撤销两类授权 |
| 控制选择、队列、额度、去重、交接许可、通知、计划邀请、已提交查询快照 | `agentLoopRunState` 在 Run 栈内唯一修改 | `activeLoopTurn` 与 `activeLoopCompaction` 只保留控制所需身份、选择修订、领取、取消、展示进度及完成事实。控制侧不读 worker 的半成品 |
| 当前操作 profile、事件和快照出口 | 启动普通回合或手动压缩时按值捕获，随 worker 传入 | 两者显式使用 `planWindowFor`、`samplingInputFor`、`contextSnapshotFor` 等入口。空闲使用当前选择，操作内始终用捕获值。自动压缩嵌在原回合，摘要请求用 Default 工具视图，普通窗口保留原模式 |
| 回合 ID、输入控制、显式技能、调用 ID 集合和 invocation ID 集合、计量列表、样本位置、提示与 Stop 时间额度、异步续轮标志 | 新的 `turnRun` 在互斥接纳后创建，只有原回合 worker 能推进 | 每个普通回合全新持有，续轮不重建。显式技能只在真实输入安装后进入本轮。结束即释放，不向控制面暴露可写引用 |
| `toolTurnState` 的调用表、活动通知、结果预算及当前票据 | 在线由 `turnRun` 独占，恢复按计划另建所需的调用证据 | 保留组内独占与并行屏障。`input_selection.go`、`approval.go`、`post_hooks.go`、`tool_activity.go`、`result_budget.go` 等使用显式传入的表或其方法。恢复不领取新预算、不生成新调用、不启动执行器 |
| 当前请求尝试、冻结的缓存来源、推理流与展示、原生候选、用量与批次 | 一次普通采样局部持有，独立摘要持有自己的冻结来源 | `cache.frozen` 随请求和提交批次传递，停止覆盖会话临时槽。已确认后才更新跨请求基线。展示解析后释放，失败结论保留到宿主发送完毕 |

**拆分尺度**　`Runtime` 保留会话资源和有独立同步边界的状态。启动参数只传操作快照和发布函数。`turnRun` 仅编排本轮，采样代码只接收本次位置、窗口和候选，工具代码只接收当前调用证据及所需依赖。沿用 `sampleBatch`、`modelAttempt`、`toolTurnState`、`loopWorker` 和 `activeLoopTurn`。删除 `operationProfile`、`snapshotPublisher`、`turnEmitter`、`explicitSkills`、`samplePresentation`、在线 `toolTurn` 与 `cache.frozen` 在会话上的临时槽。`hook_gate.go` 区分 Stop 的回合通知与工具组活动通知，`tool_history.go` 和 `stop_hook_commit.go` 的恢复调用不借用在线出口。无需为每种事件建立新接口或复制整个配置。

跨线程接收响应的审批、问题和 Hook 信任等待仍通过原锁与身份检查登记和撤销。只把等待发起方依赖的调用证据传入，外部响应路径不得穿透到 `turnRun`。子 worker 只读冻结的输入，返回原固定结果槽。拒绝用嵌入、转发全部 Runtime 方法或共享大状态表模拟隔离。

### D2 用实际提交点拆开回合和采样

1. `runTurn` 校验调用后取得排他权。只有成功接纳者才能安装本次操作的局部值和注册退出清理。沿用技能冻结时机。`beginTurn` 只有在 `turn_started` 同步后才发布开始事件。生成身份失败时 `protocol.validateRuntimeEvent` 不接受空 TurnID，直接经操作错误和请求清理退出。已有合法身份但写入启动失败时沿用可关联的失败路径。不得伪造开始、空身份或向不存在的回合写终态。
2. 首轮按现行顺序处理提示检查、可选自动压缩、启动来源、初始输入和提交后派发。保留 `inputCommitResult`、输入状态和预检拒绝。后续追加仅由工具或 Stop 安全点领取，不重新消费启动来源。普通输入和 Stop 纠正输入都在安装时才追加显式技能。
3. 采样函数只负责一次请求到样本提交。投影一次窗口，固定 profile、缓存来源、估算和请求收据关联。保留 `drainHookWork`、`beginModelAttempt`、`enter`、`endNetwork` 及协议失败分类。`hook_model_request.go` 的观察按需创建，未发出、已发送、Provider 错误、流错误、本地错误和取消仍分开。失败兜底置于单次函数内，不能把 defer 累积到循环退出。`request.complete` 只在原提交链成功后调用。工具执行、Stop 检查或提交后派发失败不重写已成功的模型观察，不额外触发 StopFailure。
4. `consumeProviderStream` 独占尚未移交的候选。协议错误保留首因，取消并排空到真实关闭。非法多余候选各自释放，同一引用只执行一次有效回调。只有唯一合法 completed 且流已收口才移交。复用 Provider 现有解决原语，不保存全流、不新增锁。
5. 接手后的采样函数持有唯一兜底丢弃责任，提交分支只处理自己的草稿与提交顺序。成功结果给出后续动作，如已完成、已提交调用组、待检查 Stop 或已接纳异步续轮。调用组执行、Stop 和下一次领取留在回合层。分支不能一边发终态一边把同一错误交给外层再收口。用现有事实和值返回，避免通用状态机、字符串标签或用一组互相矛盾的布尔值表示全部路径。

| 完整样本后的选择顺序 | 约束与下一步 |
|---|---|
| 有调用 | 使用冻结模式，先检查整组余量、Plan 限制和全部 Provider 调用身份，再按原顺序核对策略并分配本地身份。原生样本、用量及全部 ready 同批提交，安装并登记后交给既有执行流程。确认整组配对再进入后续输入点 |
| 工具后 | 保留结果不确定、正文预算耗尽、执行错误和取消的原有优先级。仅两种额度均有余量时领取追加并做提示检查、自动压缩。过滤后无追加才可走独立异步增量。有真实追加但输入预检拒绝时不补做独立交付 |
| 无调用且可异步续轮 | 每轮至多一次，先于 Stop，受 16 个普通样本与 64 个调用的剩余额度约束。试选只借用基础候选，无法合并时继续基础路径。联合写使用原 ctx 仲裁，接纳后仅由联合候选完成安装。工具后独立异步增量不拥有旧样本 |
| 无调用且需要同步 Stop | 同批保存样本、用量和检查计划。沿用同步决定和反馈交付顺序。continued 不等于终态，至多两次。提示与 Stop 各自的 30 秒预算、调用集合、计量与工具结果预算跨续轮保留 |
| 直接完成 | 沿用普通提交的取消规则。提交成功后完成投影和宿主通知，再完成请求观察，最后按原条件派发异步 Stop |

#### 样本提交与输入领取使用不同的结果

| 候选 | 接纳与提交 | 所有权和失败 |
|---|---|---|
| 普通完成、工具调用、Stop 计划 | 复用 `prepareSampleBatch`，前两项始终是原生样本和用量。后缀分别为完成、整组 ready、检查计划。`commitSampleBatch` 沿用 `WithoutCancel` | 写入前失败释放基础候选。写入成功先以首条原生记录绑定展示，再安装和记账 |
| 无调用样本的异步续轮 | `selectAsync` 只借用样本。`commitAsyncBatch` 用原 ctx 提交样本、用量、异步增量三条。接纳前取消整体放弃，接纳后等待确定结果，即使取消也完整安装并停止下一请求 | 联合与基础候选共享一次解决权。预算缩短后缀不丢弃基础候选。写入已确认时按原规则结清已消费反馈，先绑定样本序号再安装联合候选。禁止回退到普通完成、二次丢弃或调用基础 finalize |
| 真实输入带异步上下文，或工具后无输入的独立增量 | 前者在输入提交处处理，增量排在真实输入之前。后者由 `commitAsyncAfterTools` 单独持有，试选失败先释放独立候选再缩减 | 两者没有新的普通样本，不能改变上一个样本的绑定或用量。带输入时由输入 owner 报告结果，不借用样本展示状态 |
| Stop 已承诺反馈与可选纠正输入 | 保留 `stop_delivery.go` 的预览、丢弃、必要时压缩和重建。复合提交接纳前确定取消只返还真实输入，仍以 `WithoutCancel` 交付已承诺反馈。已经接纳则等真实结果 | 反馈单独一条，带纠正输入三条。写入未知不得拆批重试，输入按原边界报告 uncertain。`StopFeedbackCommitted` 失败与其后 `publishStop` 失败位置不同，已报告 committed 的输入不再返还 |

- `sampleDurable` 仅使用当前批次已确认的样本序号与预检绑定。确定未写入用 `not_committed`，写入未知或缺少可信位置用 `uncertain`，已确认而安装或必要投影失败用 `durable`。`emitSampleCommit` 一旦交付，本样本展示就结束。后续检查失败无活动样本时只发普通失败，不重建展示。输入状态与样本展示分别依据自己的提交点决定。
- `recordCommittedSample` 只在安装成功后推进一次线程计量及 `LastSample`，保留按值发布。`LastTurn` 使用全部已提交普通样本的聚合，不能发布部分用量。`commitFinalSample` 目前在 `NativeCommitted` 之前调用 `publishTurnUsage`，Stop passed 则在 `publishStop` 成功后才发布。统一为成功终态批次已确认且必要投影成功后、宿主完成通知前发布。普通成功仍先发布缓存再发样本提交通知。投影失败保留已安装的样本与上一份成功回合合计，不伪造成功。摘要计量及失败抑制保持独立。
- `provider/prepared_resolution.go` 的合法安装回调是 `func()`，不能注入可返回的磁盘错误。`Finalize` 返回错误涉及非法候选或重复解决。将联合路径先安装再绑定的差异作为顺序风险检查。用真实 writer 接纳、Sync 故障和 `NativeBatchCommitted` 安装后失败验证可达路径，复用已有解决竞争测试，不向生产添加故障开关或强行二次调用。

### D3 将持久化结果和宿主结果分开

交付权仅属于当前在线回合。保留普通失败、仅通知失败、成功和 G03 受限收尾的明确调用点。仅日志健康且允许写入普通失败终态时走 `failTurn`，共享发送函数只装饰并发送一次，不自行判断能否写日志。`terminalSeen` 仅记录控制面收到的事实。`session.go` 的 `dispatchOutputs` 遇终态便移除请求流，因此交付完成不能证明 worker 已退出，关闭一个空流也无法补偿漏发。

**Stop 的返回约定**　将 `decideStop` 中提交决定、必要投影和在线发送分开。用私有、按值的决定结果保留已确认的 disposition 及需要的终态载荷或业务失败原因。独立的 error 表示构造、写入、安装或必要投影失败。无需新增公开协议、另一张恢复状态表或把同一个错误在多层翻译。只有提交成功才有已保存的决定，投影也成功后才可据此推进在线路径。禁止从 `Decision != nil` 推断交付成功。

- passed、continued 维持原 ctx 仲裁。确定在接纳前取消且写入健康时，按当前规则改为取消决定，保留已有 finished 前缀。接纳后等待实际结果，未知不重试。终结决定与回合终态同批，continued 单独确立反馈义务。
- `runStopCheck` 的计划级和末条检查出口复用同一在线交付函数。保留 `publishStop`、必要的成功合计、宿主终态、末条活动通知 `publishResult` 及 `dispatchStop` 的成功相对顺序。continued 不发终态，确认决定后才计入额度，交付完反馈再派发并决定是否继续。活动通知不能代替决定投影或终态。
- 恢复直接调用共享提交及投影步骤。无需传入空宿主回调来表示“已经发送”。恢复时按原事实选择 `StopCancelled` 与 `HookStopInterrupted`、执行结果未知的 `StopUncertain` 或计划不可用的 `StopError`。这些业务结论正常落盘且投影成功即可返回成功。基础设施失败必须返回实际错误，App 依照 `recoveryAttempt` 的写入和清理结果拒绝交接。

| 已确认边界 | 原 worker 的动作 | 禁止事项 |
|---|---|---|
| 已开始，普通失败，日志健康且允许关闭 | 等待接纳项结算，按 `failTurn` 一次写失败并通知，失败写入出错则停止写入并报告 | 在未闭合调用或检查前写普通终态 |
| 工具结果不确定且满足 G03 | 仅当调用、检查、结果、有序输出、安装和必要观察均已确认且 writer 健康，沿 `confirmedToolUncertainty` 路径封存一次不确定失败 | 将 `poisoned` 一概解释为允许或禁止写入，或启动下一个副作用 |
| 写入、配对、安装或观察不可靠 | 保留真实前缀，阻止新操作。未发终态时报告一次失败，携带尚未解析样本的真实结论 | 伪造位置、重试原写入、重放外部动作或补写相反终态 |
| 同步 Stop 已决定 | 已经通过 `emitSampleCommit` 解析样本。`StopHooksCommitted` 在决定后失败则按必要投影失败处理，在线只调用失败通知，不经 `failTurn` 追加日志，不附加第二份样本解析。保留终结或待交付事实 | 根据决定存在推断已通知。恢复吞掉投影错误，或将已成功结算的中断业务结果当成恢复设施失败 |
| 宿主终态已发，后续派发失败 | 保留已交付结果。`handleTurnFinished` 依据 worker 错误抑制审阅，结合 Runtime 与 writer 健康决定是否关闭并退回排队项。不得把每个 worker 错误都当作宿主会话错误 | 启动补偿回合或把已提交成功重写为失败 |

`StopHistoryObserver`、`ToolHistoryObserver` 和 `NativeBatchHistoryObserver` 已安装时的提交错误必须传播。在线 `StopHooksCommitted` 失败与恢复中的同一错误使用相同的必要投影判据。`hook_model_request.go` 的尽力观察、`dispatchStop` 本来允许跳过的正文投影与上述必要投影分开。`releaseFailedContinuation` 仍由原 worker 在失败或取消退出时、释放 active 之前执行，已有主错误不由 reset 结果替换。传输升级、强制关闭归 G09，本次不承诺向已关闭的宿主转发每个清理错误。

G05 的 `ReconcileToolTurn` 与 `ReconcileStopTurn` 仍先验证计划并取得排他权。工具仅补未配对输出，已配对只收尾。Stop 未决定则本地决定，已终结不再补写，待交付仅交付已冻结的反馈，已交付只补中断终态。若恢复写入成功而投影失败，放弃交接。再次打开按日志重新分类，已写决定或原生反馈都不能重复。恢复不建立普通回合、不发宿主回合事件。

### D4 保留一个控制循环和一次完成交接

**两个不同的独占范围**

- `AgentLoop.Run` 先取得该循环的一次运行权，再在 `Ready`、首次刷新快照、排空 Hook 和注册会话清理前取得同一 Runtime 的唯一控制权。使用 Runtime 内的短小状态转换串行化接管、启动前恢复和最终退出。待接管时允许既有恢复操作排他执行，恢复期间不得接管。已接管后只有该循环发起普通回合或手动压缩，空闲也不重新开放恢复或启动前安装。退出清理完成后该 Runtime 不可重新启动。不要在 `NewChatSession` 或 `NewAgentLoop` 预占，App 的 `runStreamJSON` 可以选择不启动已构造的 ChatSession。
- 同一循环重复 `Run` 只返回错误，不能关闭原通道。另一实例争用失败只关闭自己的 `Outputs`、`Done` 并返回运行错误，不能宣告 `Ready`、清理文件授权、排空 Hook 或取消原 worker。核对 `ChatSession.Start/dispatchOutputs` 以及 `headless/stream_runner.go` 等待完成的分支，避免失败方永远等待就绪或输出关闭。已有技能冻结与正常 `Start` 的幂等行为保留。
- 会话控制权与短期 `active` 分开。空闲查询、Hook 管理和交接许可仍按实际活动判断。普通回合和手动压缩各自保留操作排他，自动压缩复用当前回合。不得用两次互不关联的 Load 与 Store 猜测恢复和控制谁先接管。沿用已有同步手段或小范围互斥转换，锁内不等待、不发送、不读写外部资源，无需新增调度器或长期持有 Context。

**循环内的职责与顺序**

1. `Run` 保持单一 select 和原通道容量。运行 ctx 通过参数传到启动、改名、通知、观察和清理，仅保留可置空的完成信号。不同 channel 无固定优先级。`handleTurnFinished` 与运行取消同时就绪时，在 `startNext` 实际启动前再看宿主运行取消，已知关闭不得领取新项。`CloseInput` 排空已接纳输入，立即关闭退回未领取项并取消活动操作。调用方取消与宿主生命周期取消分开。
2. `handleCommand` 保留去重与登记、closing/draining、resume 许可、输入准备拒绝的次序，再分派专用命令。`submitRequest` 交付前可取消，交付后等待确定回执，保留 `waitLoopCommandResponse` 在 done 同时可读时优先取已生成结果。需要提交前二次复核的命令仍由控制方检查目标、授权、代次及取消。保留关闭中的重复 shutdown 与匹配审批、问题、信任的原规则。
3. `startTurn` 在启动 goroutine 前从已领取项提取只读输入值和起始请求，worker 不捕获会被 `filterInputClaim` 原地改写的切片。`queuedBytes` 以 `ByteSize()` 统计排队和已领取输入（含附件），条数为队列加剩余 claim。领取和过滤均不二次扣费。以 `loopInputControl`、TurnID 及有序 InputID 对账，过期控制不得结算新领取。保留 `claim/filter/resolve` 的确定应答，取消不能跳过已交付的握手。当前领取内容不一致时停止继续，完成应答、取消和队列清理，不伪造提交。
4. 逐项释放已结算的额度，首请求即使被提示拒绝仍关联后续事件并保持 outstanding 到 worker 完成。完成兜底只处理未结项，复用 `releaseClaimedInput`，最后单独完成首请求一次。interrupt 只取消匹配活动操作，stop_turn 和审批 abort 另按现行规则返还未领取的自动项，严格下一轮项保持屏障。已经领取的项按实际提交结果处理。迟到中断不得影响下一轮或重复产生 HookInterrupt。
5. `startLoopWorker` 按值捕获 profile 和发布函数。`compaction_loop.go` 的 `publishContext` 按本操作 profile 生成不可变快照，普通与高频事件共享原有分类。`cacheOnly` 只替换缓存，`post_compact_hooks.go` 的已安装通知直接携带已验证快照。保留队列容量和背压，高频事件不重算历史。查询不得并发读取 worker 的半成品。
6. 最后一次发布完成后关闭事件流再给出 worker 结果，select 无需先看到通道关闭。控制侧观察到终态后仍保留活动身份，等真实完成才结清剩余领取、清空活动项、刷新快照并按原条件提供 Plan 审阅。缺终态是协议异常，控制侧不得补造。停机或超时也必须排空，`Done` 与资源交接不能提前。

### D5 与 G10 的接口与顺序

G10 独占绑定、能力校验和构造入参。G06 只调整构造后临时字段和操作消费方。两者可从同一基线分别实施，建议 G10 先完成，G06 沿用它交付的会话策略。若 G06 先做，仍使用现有绑定，原缺失分支留给 G10 统一处理。共同文件 `runtime.go`、`compaction.go`、`stop_recovery.go`、`hooks.go`、`session_start.go`、`agent_loop.go` 和测试装配要按职责合并。G10 判断安装内容是否可执行，G06 保护安装、恢复与接管的时序。工具调用的能力准入归 G10，调用顺序与当前样本的释放归 G06。双方均不得新增第二个终态或恢复分派者。

联合验收复用同一份合法 Stop continued 前缀。G10 在缺交付准备器时阻止修复和写入，准备器齐备时不要求新 Hook 或编码器。G06 在交付已确认后令必要投影失败，要求返回错误且不能交接，再开只补中断终态。两者共同核对原生顺序和下一请求，不重复扩展两套矩阵。G10 的 Hook 候选检查仍在管理许可内，G06 拆分命令时保留现有代次复核，禁止将管理操作搬入回合 worker。

## Risks / Trade-offs

- **生命周期搬迁牵动面广。** 逐个核对状态的读写方和并发访问，先迁只读快照，再迁写入权。重新统计 Runtime 方法、涉及文件、回合退出时逐项复位数和采样清理出口，结合实际依赖复查。仅拆文件或将所有方法迁给另一大对象不能验收。
- **出现覆盖空白。** 在 `stop_fault_test.go` 复用已有 Stop 场景，`TestStopCancellationAndSyncLinearization` 现有 `terminals > 1` 无法发现零终态。对已开始且宿主仍接收的路径要求恰好一次，在决定同步后的观察处注入错误，核对事件次数、日志、poison 与重开。联合候选用现有可控 writer 和观察者验证，不能通过新增生产故障开关或定时等待制造竞态。
- **验证预算。** 当前 `2P - 3T = 11`，业务行数不变时只余 3 行测试，脚本无余量。先审查夹具重复与相同成功断言，不删独立风险覆盖。迁移期间按完整工作树实测，记录净成本与耗时，不靠扩充业务行数、排除文件或缩小矩阵过门。

## Migration Plan

先固定当前行为并证明故障，再按操作快照、回合与工具证据、样本提交、终态、控制面顺序在包内替换。每一步迁完生产和测试调用方后删除原槽位，分别运行相应回归。无需数据迁移。失败时按相反顺序回退本变更的代码和已同步文档，保留 G10 独立绑定及第一阶段契约，不撤销真实日志。G07 开始前复验两个方案的交界。
