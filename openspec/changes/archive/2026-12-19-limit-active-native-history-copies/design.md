## Context

基于第五阶段合入后的 `7599be2b`。范围见[提案](proposal.md)，验收契约见[原生历史增量](specs/provider/native-history-persistence/spec.md)。评审保留“已验证前缀加活动后缀”的方向，收紧校验入口和状态所有权，去掉恢复前的逆向预扫描。

| 入口 | 当前实现 | 需要区分的成本或约束 |
| --- | --- | --- |
| [回合规划](../../../../internal/runtime/sample_stream.go) | `planTurnInput` 从 `ProjectContextWindow` 取视图。两家 [OpenAI](../../../../internal/provider/openai/window.go) 和 [Anthropic](../../../../internal/provider/anthropic/window.go) 均已用 `ActiveSnapshot` | [窗口](../../../../internal/provider/native_history.go) 截去前缀后将 `Offset` 归零。[规划](../../../../internal/context/planning.go) 的 `NewPlanningInput`、校验、估算与缓存计划还会复制语义视图，单独计量 |
| [Responses](../../../../internal/provider/openai/provider.go) 和 [Messages](../../../../internal/provider/anthropic/provider.go) 普通采样 | `samplingHistory` 完整快照、全序列验证并找前驱，`openSamplingPlan` 再找一次。请求编译才通过 `RequestEntries` 取有效条目 | 请求内容缩短无法消除之前的克隆和扫描。前驱提供采样资格和真实 TurnID |
| [输入与 Stop](../../../../internal/provider/native_prepare.go)、[SessionStart](../../../../internal/provider/session_start.go)、[异步交付](../../../../internal/provider/async_context.go) | 捕获 `Snapshot`，`appendCandidate` 追加后校验全部条目，`preview` 构造体量、展示和检查请求的闭包 | 激活、压缩补充及后续候选存在不同提交范围。异步扩展会重排本批候选 |
| [OpenAI 预检](../../../../internal/provider/openai/tool_output_preflight.go) 和 [Anthropic 预检](../../../../internal/provider/anthropic/tool_output_preflight.go)、`PrepareNativeToolOutputs` | 各取 `Entries()`，经 `pendingFunctionCalls` 或 `pendingToolUses` 重建待配对调用 | 单次预检和整组准备是不同入口。只改后者会留下问卷、任务更新的重复成本 |
| 压缩及恢复 | [压缩工作流](../../../../internal/provider/compaction_workflow.go) 分别对预检和实际运行取快照。[恢复](../../../../internal/provider/native_replay.go) 按记录增量验证 | 这是建立可信边界的地方，不能把离线恢复基准当作普通请求基准 |

**评审取证**　用 Go 1.24.13、darwin/arm64 和 `-covermode=atomic` 运行[双协议自动压缩与恢复](../../../../internal/app/auto_compaction_test.go)的 `TestAutomaticCompactionRealProvidersAndResume/.*/accepted`。两家合计经过 `Snapshot` 26 次，其中 `PrepareInputs` 12 次、`samplingHistory` 6 次、`PreflightCompaction` 6 次、`RunCompaction` 2 次。另有 `ActiveSnapshot` 86 次。这是整段现有场景的调用数，含压缩前和恢复后读取。它不能证明前缀复制字节、时间占比或节省幅度。尤其不能把六次压缩预检计为两次实际压缩。

## Goals / Non-Goals

**目标**

- 设最新 checkpoint 覆盖 `P` 条原生提交，后续有 `A` 条，本次候选有 `K` 条。普通路径原生条目的复制与时序验证按 `A + K` 及本次摘要计，归档条目复制和重验均为零。身份查询按本次出现的 ID 计。实际字节量另计，条目大小不假定相等。
- 每次操作独立捕获窗口。Runtime 估算、Provider 请求、单项预检与整组准备各自取得当时的事实，不共享跨操作的可变快照。沿用一个序列状态机、一个会话操作所有者和已有的发布时点。两家共享窗口规则，各自保留原生校验、编译与计量。
- 无 checkpoint 时全部历史都有效。先用测量验证收益，再决定是否引入前缀身份集合的常驻成本。

**范围外**

- 保留完整原生历史、[转录与样本查询](../../../../internal/provider/native_projection.go)、压缩源核验和全量恢复。`ProjectAssistantSample` 允许历史引用，不能换成只查最后回合的 `LatestNativeAssistantSample`。Hook 如显式请求完整历史需单列成本。不承诺整轮或总内存与历史长度无关。
- 不修改 journal、checkpoint、恢复计划、原生 wire、缓存算法、预算口径或工具协议。不把语义历史反编译为原生请求。G17 负责文本事件，与此处没有代码前置关系。

## Decisions

### 1. 先固定可复现的对照

Apply 开始先记录实际提交、Go 版本、GOOS/GOARCH、CPU、GOMAXPROCS、GC 设置、样本尺寸和驱动版本。若 HEAD 已变化，先核对上述调用关系。用同一份测试侧驱动在原实现和候选实现交替运行。复用现有 Provider 原生条目及合成工具结果，关掉外部网络和真实时间变量，预热 Sonic。历史构造、恢复、生成 ID、模拟摘要和比较预期移出计时。每次迭代正确释放 prepared 操作，避免累积历史或反复测到 busy。

| 组别 | 输入和观察点 |
| --- | --- |
| 固定有效窗口 | 两家分别用 8、64、256 组等长合法已闭合回合作归档前缀，固定最后真实前驱、摘要正文和同一组后缀。每组生成自己的合法来源、修订与 digest。分别测 `samplingHistory` 加请求构建、输入或 Stop 预览加 `CheckRequest`、预检、整组输出准备、窗口投影、已投影视图到规划。待调用与可采样使用各自合法末态 |
| 控制组 | 无压缩、空后缀、仅压缩补充、固定前缀扩大后缀。区分摘要复制、后缀验证、规划自身和完整请求的成本。另测多次压缩、恢复、常驻身份集合及新旧边界交替时峰值 |
| 正确性组 | 历史相同才比较前后及恢复结果。按协议固定模型、推理配置、工具目录、缓存基线、输入和分包。另留一组非法前缀或候选作失败对照 |

在现有用例的合法历史上复用同一驱动。计数时优先选能标识归档范围的测试侧条目或规则，分别记录归档条目克隆、时序观察、活动条目、候选、摘要和请求物化。对照热操作前后的计数差，避免把构造、安装、恢复或完整查询算入。并发路径使用 `-covermode=atomic` 复核实际入口，通用函数的总次数和 B/op 均不能证明零归档复制。计时另用无探针的 `go test -run '^$' -bench '<本次基准>' -benchmem -benchtime=1s`，只对主比较做五对，记录 ns/op、B/op、allocs/op 的中位数和范围。现有 [BenchmarkRestoreToolHistory](../../../../internal/provider/anthropic/history_replay_bench_test.go) 仅作恢复对照。单独测常驻和更替峰值。

**采纳条件**　先证实原始采样和候选、预检与整组准备存在前缀相关成本。各路径分别达到零归档复制与重验，活动条目量独立于前缀。两家大前缀主比较的 B/op 中位数下降，至少四对同向。对照无压缩组和已使用活动窗口的规划组，不能用额外复制换取局部计数下降。再按代表性回合的实际次数核算各路径的耗时差，计入重复压缩预检、运行、恢复和常驻内存。路径嵌套时只汇总彼此不重叠的段。没有可测收益、明显回退或无法判断净收益时暂停采纳并修订提案。计时不进入默认 CI。

### 2. 用一个窗口表达一种明确的校验范围

[窗口存储](../../../../internal/provider/native_history.go)用 `capture()` 的短读锁，一次捕获不可变条目切片头、checkpoint、原生与展示摘要、修订、绝对分界和与之对应的只读状态。先截取活动范围，再在锁外深拷贝所需值。禁止把共享底层数组传给 `appendCandidate`，也不能拿一个仅限制 capacity 的切片代替独立快照。

| 读取 | 条目坐标和校验起点 | 允许的消费者 |
| --- | --- | --- |
| 完整快照 | `Entries` 从第 0 条开始，`Offset` 是已覆盖条目数。序列验证从空状态开始，不附带可用于跳过条目的前缀 | 压缩预检及实际运行。只有生成请求、摘要 digest 或投影时才取有效范围 |
| 活动快照 | `Entries` 已截断，`Offset = 0`。有 checkpoint 时必须携带同次捕获的私有校验起点，从已覆盖的绝对序号后继续 | 采样、候选和 pending。投影只读相同范围，不遍历身份集合 |
| 无 checkpoint | 全部条目有效，绝对分界为零，不分配前缀状态 | 按原规则完整验证。完整查询与 `EntriesFrom` 仍按绝对序号取值 |

`NativeWindow` 不增加对外可设置的模式开关。把起点附在 `ActiveSnapshot` 创建的值上，完整验证接口仍接收完整序列。活动验证不得接收带非零相对偏移的完整窗口，也不得在 checkpoint 存在且起点缺失、错配时从零继续。起点与 checkpoint 在内部由一次安装绑定，身份表不出 provider 包。投影同样检查分界，区分保留绝对偏移的完整压缩预检与相对偏移为零的活动请求。`RequestEntries` 只拼一次原生摘要，`ProjectNativeWindow` 保留独立的语义摘要。

**修订账目**　设安装前最近一次捕获含 N 条原生提交、C 个既有 checkpoint。正常可表示范围下，来源 `CommittedRevision() = N`、`ContextRevision() = N + C`，来源中的 Previous 指向旧 checkpoint 或 root。成功安装新 ID 后，绝对分界为 N，`Count = C + 1`，空后缀的展示修订为 `N + C + 1`。以后追加 A 条，`Revision = N + A`，展示修订为 `N + A + C + 1`。不能把当前修订与安装时来源直接判等。`matchesSessionStartCheckpoint` 只在真实空后缀核验目标 ID、scope、安装后修订与来源 digest。保持既有单条饱和、批量及上下文溢出语义，不以计数差替代切片边界。

### 3. 延续现有序列规则，冻结最少的前缀事实

[现有序列状态机](../../../../internal/provider/native_sequence.go) 的 `observe / advance / complete` 继续定义合法性。把可安全跨 checkpoint 的部分提取为 provider 包内的值，排除具体条目、规则函数、待处理调用内容、错误及任何原始正文。

| 状态 | 延续规则 |
| --- | --- |
| 绝对 index、turn、lastRole、nextSample、stopCount | 保留错误定位、采样前驱和 Stop 目标。`session_start_context` 不改最后真实角色 |
| sampleAllowed、steeringAllowed、asyncContinued | 原样延续，不从最后一个可见条目推断。不能用 sampleAllowed 单独替代采样角色白名单 |
| seenInputs、seenTurns、seenRuns | 冻结前缀集合，只读共享。每次验证只为后缀和候选记录新增身份，查询同时检查只读前缀与当前局部集合，失败或丢弃即释放。不按请求复制整张表，不串联历次 checkpoint 的多级索引 |
| awaitingInitial、awaitingAsyncInitial、pending | 活跃序列继续处理。冻结前须无未履行的初始输入义务且无待配对调用。`complete()` 本身允许处于等待工具结果的合法历史，不能全局改成拒绝 pending |

在 provider 包内复用序列的标量位置和三组身份事实。所有 `acceptInputs`、`acceptSessionStart`、`acceptAsyncContext` 中的“是否见过”都必须同时读前缀和局部集合，包括压缩补充指向过期初始回合的判断。写入只落到本次局部集合。每次读取独立运行原 `observe` 与 `complete`，保留错误位置和返回顺序。`pendingCalls` 额外要求最后真实角色为 sample 且调用非空，冻结分界则要求调用已闭合。

两家继续用 `nativeSequenceRules()`。`NativeInputPreparation.Validate` 和 `PrepareNativeToolOutputs` 的准备回调一起改为接收带边界的窗口。采样借用现有 `SamplingStrategy` 的泛型参数把窗口和已验证的 TurnID 一并传给 Plan。工具输出从同一个序列结果取 TurnID 与有序调用，不依赖 `history[len(history)-1]`。不向 Runtime 暴露序列，不扩大 `Conversation` 接口。仅供测试构造完整历史的入口留在测试侧。

仅保存上一条记录不足以发现跨边界重复。按每次 append 克隆全量 ID 集合会转移线性成本，持有可变全局索引又会破坏并发读和丢弃语义。只在实际 checkpoint 更替时建立一份新的前缀集合，代价为已见唯一身份数量级。

### 4. 两条建立可信分界的路径

**在线压缩**　[OpenAI](../../../../internal/provider/openai/compaction.go) 和 [Anthropic](../../../../internal/provider/anthropic/compaction.go) 的 `nativeCompactionSourceChecked` 继续先找本次后缀的真实条目，再在原位置校验序列、排除 pending，并按当前原生摘要和后缀计算来源。预检及焦点变更后的重检仍只产生预览，均不得缓存可供安装的状态。实际运行仍核对完整历史，成本单列，禁止因预检通过而信任过期来源。

1. `RunCompaction` 取得独占权后重新捕获，沿用 checked 回调所在的校验位置。一次完整验证同时得到来源和可移交的前缀事实，禁止先验证再重扫。与 `preview.Source()` 逐值比较失败时，按原来源变化错误退出，不打开流。
2. 运行专用的强类型结果将可比较的 `CompactionSource` 与 provider 私有的前缀事实绑定，沿 `CompactionStream.Checkpoint → prepareCheckpoint` 传递。该结果只服务实际安装，不进入预检、公共来源、信封或 Session。让测试侧直接构建 checkpoint 的帮助函数走同一验证与来源比对。不要通过 Conversation 临时字段、捕获完整历史的长寿命闭包或第二次取窗口传递。
3. 校验和准备在返回 prepared 前完成。[Runtime](../../../../internal/runtime/compaction.go) 继续核对预算、任务、usage 和回执。确认完成记录 Sync 后，`CheckpointCandidate.Install` 在原操作独占期间重置 Provider 请求基线，随后一次锁内发布摘要、分界、计数与前缀事实，最后 `ResolvePrepared`。新增安装工作不得引入 Sync 后可失败的检查。
4. 打开失败、取消或丢弃不会替换历史。来源记录、失败计量和完成记录的职责不同。已接纳的写入等真实结果，不确定则按原规则禁止继续。`checkpointCommitted` 后的 finalize、历史登记或 PostCompact 失败不能反向改写已成功的记录。区分[连接生命周期](../../../../internal/provider/openai/websocket.go)与历史发布，摘要尝试可能已清掉 WebSocket 增量资格，即使最终没有安装。

**恢复和离线预览**　`RestoreNativeHistory` 与 `ProjectStoredNativeHistory` 共用[顺序回放](../../../../internal/provider/native_replay.go)。保留逐条 ctx、record、原生解码、ready、[工具结果证据](../../../../internal/provider/native_tool_evidence.go)、异步及 SessionStart 来源、checkpoint 和任务进度校验。保留 `observe` 暂存首错、工具输出及来源或终末检查点报告的顺序，不能提前对后续记录做验证。恢复过程中 `history.revision` 还未最终赋值，来源计算继续使用 `len(history.entries)`。

- `RestoreRecord.CompactionSource()` 仅核对来源并继续，不切换边界。只有 `IsCheckpoint()` 对应的合法完成记录在来源、去重、解码及任务进度全部通过后才移动分界。失败尝试不能清空上次有效分界。
- 一次正向回放即可。首个 checkpoint 取走本次新增身份表作为恢复私有前缀，后续 checkpoint 只合入上次分界以来的新增身份，覆盖保存最新标量位置并换空局部集合。每个身份至多移交一次，不能在每个 checkpoint 复制全部已见身份。此时尚未向读者发布任何集合。无需逆向定位最后一个 checkpoint，也不保留历次索引链。
- 用独立的 `nativeHistoryState` 回放。最终 `complete` 和 ctx 检查通过后，才将条目、修订、摘要与只读前缀一次发布给目标历史。失败时目标不接收任何中间结果。分界后的身份只能留在后缀，不能被计入前缀导致下次读取误报重复。无 checkpoint 不保留身份表。离线预览仍投影全部 `history.entries`，不持有校验状态。回放中的可写表绝不与在线已发布状态共享。

### 5. 逐一改造日常消费者

1. **采样**　`samplingHistory` 用活动窗口校验一次并连同前驱交给 `openSamplingPlan`。仅允许 `user_inputs`、`tool_outputs`、`hook_feedback`、`async_hook_context`。后缀为空或只有补充时仍能取到原回合。压缩资格仍只看分界后的真实条目，绝不借用该前驱制造重复压缩。
2. **候选**　输入、Stop、激活和压缩补充各自从活动快照开始。`Preview` 仅覆盖本次提交，`ContinuationPreview` 和 `CheckRequest` 可以包含已知后续输入。两次追加不得污染先前的切片、身份集合或检查闭包。`extend` 在已有 pending 所有权内按需取同一已提交版本，按实际顺序重新组合本批。初始异步在输入或激活前，无调用样本的续轮在样本后，`AsyncAfterTools` 独立准备。扩展与原批共用一次 resolution，无扩展时不为每个样本保留窗口。
3. **工具**　单项预检保留 `Busy`、invocation 和原生调用校验，只读捕获，不占用 pending。返回值只持有独立调用、InvocationID 和编码逻辑。整组准备先按原规则取得 pending，独立读取当时的事实。保留 [Responses](../../../../internal/provider/openai/tool_result.go) 的 function/custom 区分、[Messages](../../../../internal/provider/anthropic/tool_result.go) 的 tool_use/tool_result 配对、原始与改写结果证据。回合内 Provider call ID 去重仍由原 Runtime 与 Session 所有者负责，不加全历史调用 ID 集合。
4. **规划**　保持现有投影边界和[公开读取](../../../../internal/domain/compaction.go)的防御性复制。只在测试侧分离 `History()`、`estimateActiveContext`、`buildCachePlan` 的后缀成本。沿用 `max(semantic_visible, provider_native)` 的估算和真实原生修订，避免摘要与正文重复计量。若主要问题在语义视图自身，先提出范围调整，禁止借 G12 暴露可写共享视图或改变预算判定。

**自动压缩的例外顺序**　[自动准备](../../../../internal/runtime/auto_compaction.go)可先为预算临时准备并丢弃输入，随后只压缩旧提交。分界改变后必须重新准备原输入、附件、冻结反馈和可选 steering，不能把先前捕获的窗口留到新分界继续用。压缩补充的检查覆盖已知后续候选，包含工具后无 steering 的下一次采样。若补充会导致预算或编码不通过，按原规则跳过补充。保留输入返还与 Stop 反馈单独交付义务，不重复领取或重试摘要。

## Risks / Trade-offs

- **归档正确性被可见后缀掩盖** → 用相同原生序列分别跑完整验证和边界延续，核对首个失败位置、是否允许采样及 pending。覆盖旧 InputID、TurnID、RunID、过期位置、Stop 限额、异步续轮及只剩补充的窗口。
- **重复压缩与并发读保留旧集合** → 每个窗口只引用一个不可变前缀，使用完即释放。用受控发布顺序及 race 检查前后版本一致性，测多次压缩和恢复的峰值，不能靠 sleep 证明。
- **错误的等价标准** → 同一历史按相同传输状态比较前后规范字节、原生项顺序、OpenAI reasoning/encrypted content/phase、Anthropic thinking/signature/redacted thinking、fingerprint、来源修订、体量、预算临界、usage 及 known/unknown/not-applicable。恢复后没有连接复用时比较完整逻辑请求，另验 WebSocket 增量资格与回退、TTL 和 marker。不同前缀的修订可合法不同。
- **测试入口与真实路径不符** → `TestProjectHistoryConcurrentCommitReturnsCompleteSnapshots` 只测完整投影。`TestPrepareToolOutputsPairsResultsInModelOrder` 是单调用的内部帮助函数用例。保留这些对照，在现有 checkpoint 和任务样本上补最小的活动快照跨发布、真实预检和多调用整组拒绝断言。复用[规划](../../../../internal/context/planning_test.go)和[双协议应用对照](../../../../internal/app/cache_e2e_test.go)，遵守全仓 `2P >= 3T` 及脚本预算。

## Migration Plan

基线、序列起点、两条建立路径和双适配器消费者依次推进。内部签名与生产调用方、直接构造测试同批切换，不留并行实现或历史 reader。业务正确性与成本分别记录。若不采纳，撤回本项生产候选，先按证据修订提案、规格和任务，不能把未实现的要求同步进主规格。依照[第六阶段联合回归约定](../../../../docs/roadmap/architecture-governance.md#第六阶段历史与事件成本)移交对照，另一项的采纳决定不影响本项独立验收。
