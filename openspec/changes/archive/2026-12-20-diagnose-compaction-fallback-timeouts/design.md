## Context

[G34 优先子项](proposal.md)仅处理 `TestPreCompactOpenAIHandshakeFallbackKeepsOneGateDecision` 的失败归因、有效验证及实现这部分所需的等价精简。行为目标见[测试执行增量](specs/engineering/test-execution/spec.md)。原始日志、trace 与报告留在临时目录或 CI artifact。

### 证据一　同一文件树，不同运行

[工作流](../../../../.github/workflows/verify.yml)经 [Makefile](../../../../Makefile) 调用 [test_suite.py](../../../../scripts/test_suite.py)。从三次 `verification-report` 的 `summary.json` 和普通阶段分片 JSONL 读取结果。基线和 PR 均成功，失败来自集成后 push 的第 1 次尝试。

| 运行及报告 ID | 普通阶段墙钟 | 目标用例 | 普通与选定 race |
|---|---:|---:|---|
| [上个 main a25eba76](https://github.com/cutejiuges/easycode/actions/runs/50596879456/job/156122813008) · 17354630113 | 72.875 s | 0.50 s | 773、72 通过 |
| [#75 候选 e7d82918](https://github.com/cutejiuges/easycode/actions/runs/50605520316/job/156149847084) · 17358045785 | 53.701 s | 0.52 s | 775、72 通过 |
| [main 36d97391](https://github.com/cutejiuges/easycode/actions/runs/50605887247/job/156150984178) · 17357753445 | 96.387 s | 11.51 s | 774 通过、1 失败，race 未启动 |

后两次父提交、文件树、源码摘要（前缀 `a5429dd823`）和普通测试清单相同。均为 Linux amd64、Go 1.24.13、4 个逻辑 CPU、约 16 GB 内存，`jobs=4`、`parallel=2`、`shards=2`、`heavy_jobs=2`，未使用测试结果缓存。App 的 113 个顶层入口分为 57、56 个。两次第 2 片实际 56 个顶层入口与顺序一致，目标均排第三，未列入当前默认 race。第 2 片顺序相同不能说明其余进程的时间线相同。编译、安装 Go 与作业排队都在该测试计时之外。

主线 `test2json` 于 09:16:09.646 UTC 记录目标 run，09:16:19.647 报 `compaction_e2e_test.go:147: context deadline exceeded`，09:16:21.158 记录 fail。从 run 到首次报错相隔约 10.001 秒，与源码的共享期限一致。这是事件观测的墙钟时间，不能精确还原计时器触发、调度或交付的先后。后约 1.51 秒含失败退出和延迟清理，现有事件不足以分配给某项资源。runner 未触发 20 分钟单进程上限，未启用整套总预算。

| 主线同一时间窗的独立工作（UTC） | 主线 | 同树 PR |
|---|---:|---:|
| App 第 1 片 `TestAutomaticCompactionRealProvidersAndResume/anthropic/provider_rejected`，09:16:07.644–16.277 | 8.63 s | 0.28 s |
| 同片 `anthropic/headless_match`，09:16:16.277–21.547 | 5.27 s | 0.27 s |
| Session `TestInvalidToolResultFactsBeforeRepair`，09:16:06.993–14.181 | 7.19 s | 0.23 s |
| Session `TestHistoricalBranchKeepsExactCutAndFullSourceWitness`，09:16:14.190–19.773 | 5.58 s | 0.24 s |

[调度器](../../../../scripts/test_suite.py)按清单分片，Session 受重包槽位限制，App 不计入该限制。按 `summary.json` 的分片进程耗时和 JSONL 的事件时间对照，PR 中 Session 约 4.035 秒，09:07:27.480 已结束，目标在 09:07:28.016 才开始。主线 Session 约 52.514 秒，09:15:36.826–09:16:29.327 覆盖整次等待。App 另一片的 [自动压缩组](../../../../internal/app/auto_compaction_test.go)也从 4.88 秒增至 47.93 秒。该组使用本地 `httptest`。相邻 [历史分支用例](../../../../internal/session/historical_cut_test.go)有真实 `stage.Sync`，但批量合成回合的 `historicalListFixtureFile.Sync` 直接返回，不能按回合数推算磁盘同步次数。

跨包同时变慢且其他进程仍有进展，支持宿主负载或共同慢路径挤压预算的假设。并发重叠也可能是变慢的结果。仅两次同树观察，缺少 CPU 调度、磁盘延迟、锁等待、目标操作序号、最后事件、请求计数及栈，无法归因到某个设备、Sync、调度组合或外部服务。

### 证据二　同一时限横跨多个 owner

下表行号和行为对应 `36d97391`，文件链接指向工作树。新入口及对照见[验收记录](verification.md)。

| 源码位置 | 真实执行边界与失效模式 |
|---|---|
| [App 测试第 81–112 行](../../../../internal/app/compaction_e2e_test.go)、[submitAppTurn](../../../../internal/app/resume_e2e_test.go) | 10 秒在建本地 HTTP 服务前开始。种子会话创建、长输入、采样与关闭都占墙钟，种子 Start 和 Submit 却用 Background。成功 seed 的时间不会返还。恢复还需加载日志、打开产物 Store 并绑定 Hook |
| [装配 helper](../../../../internal/app/fixture_setup_test.go)、[App 装配](../../../../internal/app/chat_assembly.go)、[ChatSession](../../../../internal/runtime/session.go) | helper 将同一 ctx 同时传给装配和服务生命周期。StartInteractive 继承它运行 AgentLoop。父期限同时取消等待者、会话和工作，单换 select 的 timer 仍会让控制循环提前退出 |
| [命令接纳](../../../../internal/runtime/agent_loop.go)、[手动压缩循环](../../../../internal/runtime/compaction_loop.go) | 交付前可由提交 ctx 取消，交付后等待 owner 给确定结果。accepted 后用 loop 上下文启动 worker。控制项关联 request ID 和 compaction ID。终态发布、worker 退出、清理完毕变为 idle 是不同节点 |
| [查询与回执](../../../../internal/runtime/agent_loop_command.go)、[投递与关闭](../../../../internal/runtime/session.go) | `emitResult` 先发控制项再答复调用者。查询可被拒绝且 Go 错误为空，此时不会有快照。内部输出缓冲 16 项，外部投递无缓冲，阻塞发送只监听 `session.stop`。提交后的 `waitLoopCommandResponse` 只等结果或 loop 退出，调用 ctx 到期不足以解除背压 |
| [前置检查](../../../../internal/runtime/pre_compact_hooks.go)、[压缩](../../../../internal/runtime/compaction.go) | 先提交 started，处理信任、检查准入、完成、决定。第一次拒绝另提交失败终态。第二次允许后才进入摘要。检查决定和部分收尾即使遇到取消仍须取得确定的持久化结果 |
| [OpenAI 摘要](../../../../internal/provider/openai/compaction.go)、[连接选择](../../../../internal/provider/openai/websocket.go)、[握手分类](../../../../internal/provider/transport/websocket.go) | 使用本机 httptest 服务和内存 Hook。握手 426 在生成请求写出前触发一次完整 HTTP/SSE 回退。摘要网络上限 120 秒仍受父取消影响，不需要外部模型服务。首次拒绝不会执行握手 |
| [安装后检查](../../../../internal/runtime/post_compact_hooks.go)、[JournalWriter](../../../../internal/session/writer.go) | checkpoint 批次 Sync 后安装，执行 PostCompact、收口，最后才交付完成事件。每个成功追加批次经过 Write 和 Sync。seed 和恢复装配还有其他文件操作，不能以握手次数估算总工作量 |
| [测试第 113–157、470 行起](../../../../internal/app/compaction_e2e_test.go)、[关闭](../../../../internal/app/chat_shutdown.go) | 两次循环在同一行报告超时，未标记是哪次。`waitCompactionIdle` 自建 10 秒并忽略非快照项，原会话计时仍继续。恢复资源延迟关闭未检查错误，清理和首因难以区分 |

只读诊断在 macOS arm64、Go 1.24.13 以 `GOMAXPROCS=2`、`-parallel=2 -count=1` 为原测试采集一次 Go trace，目标测试 0.18 秒通过。按 `Running→Syscall` 中带 `JournalWriter.append` 的 write 栈观察到两个 writer 分别 4 和 13 次写入，与种子及两次压缩的多批提交吻合。这只能说明本机经过多批写入，无法推算 Ubuntu 的 Sync 耗时或规定必须写入的批数。

**现场能确认的事实**是至少一次手动压缩已接纳，测试在终态等待循环选中 `ctx.Done()`。第 147 行不在握手、提交或 idle helper 内。无法判断是否已有同时就绪的终态，10 秒也不等于一次压缩实际等了 10 秒。现有设计把准备和两次有独立终态的业务决定累加，还让等待时限同时取消所在会话和 worker。优先检验累计耗时挤压，同时保留单阶段停滞、事件错配和清理迟滞三类假设。不能据此断言第二次握手已发生、确认丢失终态、排除生产缺陷或把失败归给 G35/G36。两项会影响装配，其中共享根多一次父目录同步，未改变压缩或握手逻辑。控制相同代码及输入的时段差异比跨版本耗时更有解释力。

## Goals / Non-Goals

- 用原集成入口验证真实串行顺序，在失败时定位准备、操作和清理，区分场景总耗时与某个操作停滞。按业务边界给一次性期限，保留原单次 10 秒尺度。
- 不改生产超时或提交语义，不删 Sync、不用内存 writer 替换真实持久化，不引入人工 sleep、额外服务、默认 trace、自动重跑、额外 CI 作业或并行度调优。不把 G34 扩成全仓精简。[恢复装配](../../../../internal/app/chat_assembly.go)会打开和维护产物存储，但用例未调用 G37 治理的 `ReadWindow`。不预支 G37 的行数。

## Decisions

### D1　固定三段期限，区分停止投递和收回资源

保留一个服务、同一线程、两次串行操作。阶段均受测试父取消和进程上限约束，分别从实际开始时起限时 10 秒，不在测试开始时同时创建三个 timer。原 10 秒约束会话，两次 idle 另有自身计时。新方案的三个业务阶段合计名义上限 30 秒，包含两次 idle，不再叠加旧 helper 的计时。记录累计跨过原 10 秒的位置。正常路径无固定等待。不可取消的系统调用与最终收尾可能晚于阶段期限，迟到完成仍算该阶段失败。

| 阶段 | 开始与成功条件 |
|---|---|
| 准备 | 从建服前计时。种子装配、Start、Submit、排空至恰好一次成功、确认关闭、重开同线程、StartInteractive 成功。仅在需要时把 `submitAppTurn` 的主体改为可传 ctx 的私有实现，原入口其余 24 处调用语义不变 |
| 首次拒绝 | 从调用 `CompactContext` 前计时，包含接纳、实际出现的信任交互、拒绝终态和关联 idle。确认无请求增量和 Hook 次数后结束 |
| 再次允许 | 前段成功交接后再计时，包含接纳、信任、握手、摘要、安装、后置检查、终态和关联 idle。任何事件或查询均不续期 |

恢复直接复用 `openChatResourcesWithHooks(准备 ctx, 会话生命期, …)`，`StartInteractive` 传会话生命期。它派生自测试父级，独立于三个短期限。不要更改把两个 ctx 绑定在一起的公共 helper。装配尚未交出资源时由装配方用准备 ctx 负责失败回收。已取得资源立即保证异常出口也能清理。

- **到期**。针对当前已取得的具体 session，可在启动或操作前用 `context.AfterFunc` 绑定本阶段。过期时用已结束的阶段 ctx 发起 `session.Shutdown`，同步关闭 stop 并通知 loop 取消，解除阻塞投递。不能仅取消父 ctx。回调只通知捕获的实例，不读可切换的 session 变量、不消费事件、不作测试断言、不负责 `resources.close`。种子与恢复实例分别绑定，不能让旧回调越过交接。
- **交接**。成功、失败和 `t.Fatal` 路径都先停止回调。若已触发，用回调完成信号等待其返回，再清理，不能把 stop 返回 false 解释为已完成。检查父取消、阶段错误和单调截止点，再撤销短 ctx。过期与事件同时就绪也不得报成功。不为每个等待新建 goroutine，不对未启动实例等待 `Done`。
- **退出**。种子关闭确认后才重开。失败或最终退出由测试持有者取消生命期，沿 [原收尾](../../../../internal/app/chat_shutdown.go) 对每份资源执行一次 `resources.close`，使用独立的 [shutdownTimeout](../../../../internal/app/app.go) 清理上下文。阶段到期时的 Shutdown 只发停止信号，最终结果以 owner 等到的退出、必要的 Provider 关闭升级和其他关闭结果为准。先记录原始失败，再单列清理失败和耗时，服务最后关闭。不要让旧 ctx 或清理超时替代最终完成。

**Ubuntu 准备条件补充**。实施前在临时 Ubuntu 24.04 arm64 上发现，`umask 0002` 下 `t.TempDir` 工作区可被同组写入，[Hook 加载](../../../../internal/extension/hook/config.go)按[实际句柄](../../../../internal/extension/localfile/open_unix.go)拒绝，种子回合报 `hook_config_invalid`。同一二进制在 `0022` 下可达两次压缩。复用 [privateAppTempDir](../../../../internal/app/headless_e2e_test.go) 建立确定的私有工作区，不修改进程 umask 或生产检查。该失败早于接纳，不能解释历史主线第 147 行。

### D2　用一个接收者证明操作、空闲和请求顺序

1. [目标用例](../../../../internal/app/compaction_e2e_test.go)保留一个 Outputs 消费者。两次 `CompactContext` 检查错误、accepted、有效且各自不同的 `RequestID()` 与 `CompactionID()`。用 [控制项](../../../../internal/protocol/control.go) 的请求 ID 和事件压缩 ID 关联手动压缩事件，保留信任请求自身身份，按实际请求解码并答复，不预设回调次数。无关通知不改变进度。提前关闭、异常拒绝、错配或多余终态立即失败。
2. 首次必须得到 durable `hook_denied`，第二次必须完成。终态后留在同一接收循环，最多一条 `QueryContext` 在途。检查错误、accepted 和查询 ID，快照必须同时匹配 `ControlItem.RequestID()`、恢复会话和线程。只有收到匹配的非空闲快照才发下一次查询。查询的 ID 独立于压缩 ID。[waitSwitchObservation](../../../../internal/app/plan_mode_test.go) 把所有失败终态视为异常，还会跳过其他种类，不能用于需要首次拒绝和检出重复成功的这条路径。不重复实现 Runtime 状态机。
3. 基线 `waitCompactionIdle` 在 10 个测试文件有 33 处调用，包括 [G37 的宿主恢复对照](../../../../internal/app/artifact_resume_darwin_test.go)和[分支产物](../../../../internal/app/session_branch_artifact_darwin_test.go)。现入口会跳过非快照项，不核对查询受理和关联，且未检查通道关闭。目标不再将终态后的流转交给它。其余 32 处调用保持原有过滤和计时语义，不全局收紧、不加第二个读者或通用事件框架。
4. 当前处理器忽略读错误，只按 Upgrade 与 `"tool_choice":"none"` 计数，额外普通 POST 可能漏过。复用原处理器，以原子请求序号和分类计数检查所有到达的请求。按次序只允许一次种子普通 POST、一次 WebSocket Upgrade 返回 426、一次完整摘要 POST 返回 SSE。首次 idle 计数仍为 1，Pre/Post 为 1/0。第二次 idle 后总计为 3，Pre/Post 为 2/1。服务排空后核对最终次数，未预期请求、读取失败、额外普通请求和顺序错误一律失败。不保留整份请求历史。
5. 按摘要的 `input` 顺序确认种子用户文本、助手原生回复及带获准重点的用户指令。检查顶层 `stream`、`tool_choice` 和 `previous_response_id`，避免其他字段中的片段使不完整请求通过。保留既有 Hook 输入范围、敏感内容排除、安装后仅收到语义摘要、模拟后置失败仍完成的断言。`runner.runs/postRuns` 是普通字段，只在确认 worker 已退出的 idle 或完整关闭后读取。失败回调、服务处理器和并行诊断只能用已同步的计数。

**观测**限定为阶段入口和结束、可能阻塞的调用前标记、失败现场及最终清理摘要。沿用 runner 的 `-test.v=test2json`，记录相对时间、操作序号、调用中或已接纳、最后相关事件种类或无、是否终态及 idle、原子计数。进入 idle 查询时只标记一次，重复查询只更新计数。每次事件只更新本地值，不逐条打印或积攒。同步调用晚返回时区分截止点、实际观察时间和清理完成时间。阶段收尾覆盖 `t.Fatal`，提交未获接纳也要保留上下文取消或超时证据。若进程先被终止，仅引用已留下的最后标记。禁止直接输出原始错误、payload、路径、历史、请求或凭据。

### D3　按观察结果分流，不能把所有超时归给机器慢

| 最后可靠证据 | 下一步及关闭条件 |
|---|---|
| 准备或多段均有进展，累计超过旧 10 秒而各自合法 | 用确定性控制证明旧共享期限会中止后一操作，新设计保留其独立预算。核对两次终态、空闲、调用和退出，结合相同配置的 Linux 证据判断是否已覆盖 |
| 已接纳，无 started 或仅到信任 | 先区分 started 提交、控制流投递、信任接收与答复。对照 [Hook 判断](../../../../internal/runtime/pre_compact_hooks.go) 与 writer 等待位置。此时不能归为 426 回退故障 |
| 已 summarizing，握手或摘要计数为零 | `EventCompactionSummarizing` 早于 `dispatchCompact` 和 `request.enter`。用处理器实际收到 Upgrade 和摘要 POST 的标记定位，避免将开始摘要当作已经联网 |
| 已收摘要或已见安装，缺终态 | 区分 SSE 完成、checkpoint 提交、`EventPostCompactInstalled`、`EventPostCompactClosed` 与终态交付。必要时单次定向 trace，不能从请求计数推断已提交 |
| 已见终态但无 idle，或返回后清理迟滞 | 对照 worker.finish、快照关联和关闭等待。清理失败单独报告，不得覆盖原断言 |

实施时只做以下有区分度的对照。优先复用同树现有报告，诊断材料只留本地或 CI artifact。

1. **先观测**。保留原时限、原输入、真实持久化和并行参数，仅加临时阶段标记，在可用的匹配 Linux 环境单次定向采样，改后同口径比较。记录两次接纳时距原截止还剩多久，各段、idle、累计和清理耗时。单跑无法复现分片争用，须与实际集成报告分列。仅有本机则注明平台缺口，不能补写原失败的未知阶段。
2. **交接对照**。用同一输入和摘要处理器屏障，确认首次拒绝已空闲、第二次已接纳且摘要 POST 到达。旧设计在此时触发共享 ctx 的取消，保持屏障直到确认后段等待或会话生命期被截断，再释放处理器。新设计须证实前段 ctx 已结束而会话和第二阶段仍有效，释放后完整成功。若交接时已取消前段，直接核对状态，不以重复 cancel 作为实验结果。若用显式 cancel，记录 `Canceled`，只证明传播机制，不声称重现 `DeadlineExceeded` 或宿主慢因。不得靠 sleep 或强制仅取消旧版的活动操作制造结论。
3. **停滞反例**。保持当前阶段有效，临时让本地摘要处理器通知已到达后停止交付，直到当前阶段确实到期。确认标记指向该次等待、有限预算生效、失败不会推进，故障端可经取消或独立释放信号退出。保证异常路径也先释放屏障再关服务。临时实验的预期失败不计作质量门通过，不加入常驻矩阵。
4. **关闭条件**。保留最早超时、后续停滞证据和未执行范围。累计越过旧期限只能说明旧预算可能不足。未自然复现时，明确历史触发因素未知，需机制对照、停滞反例、无未决异常和最终集成树 Ubuntu 普通及选定 race 的独立证据，才能评估恢复开发。

若仍有单阶段超时、重复调用、错误关联、疑似丢失终态或 owner 不能退出，保留失败与分段证据，不再次加时。涉及生产实现、工作流配置或更宽测试调整时先更新治理计划及相应 OpenSpec，停止在此变更内扩张。

### D4　预算、独立验收与交付

本项生产增量为零。基线 `2P−3T=7`，单独最多净增 2 行测试，优先做到不增。可复用 [requireNoError](../../../../internal/app/fixture_setup_test.go) 的候选来自 [PreCompact 恢复](../../../../internal/app/pre_compact_resume_test.go)、[PostCompact 恢复](../../../../internal/app/post_compact_recovery_test.go) 与 [stream 验证](../../../../internal/app/pre_compact_stream_test.go)。静态初筛分别有 11、5、3 处仅 `t.Fatal(err)` 的成功前置检查，若均等价，理论可减少 38 行。它们包括部分带 ctx 的关闭检查，必须在原调用点、原上下文和相同 goroutine 中保留返回值检查。仅按所需复用，实际净额以格式化后全树为准，不能把测算当作已有余量。

不替换带业务诊断的失败、负向断言、异步 handler 或需要继续清理的分支。改前分列预计新增诊断、时限交接、请求断言、被替换等待代码和可精简行数。在当前基线，若全取上述 38 行，其他改动含 helper 的净增上限也仅有 40 行。三处候选在同树 PR/main 普通阶段各自用时 0.85/0.63、0.11/0.07、0.27/0.22 秒，等价复用不能声称降低了这些场景的运行成本。预计超出先在同类装配中找等价复用，仍有缺口则先修订计划，禁止扩大至无关 PTY、压行、削弱断言或借用 G37 未来生产行数。

**实施前复算**。G37 独立验收后 M 为 31，仍以本项独立净增不超过 2 行为目标。临时草稿的时限、回收与准备约 70 行，进度记录约 15 行，请求及次数约 30 行，操作和查询约 75 行，替换旧入口约 80 行，净增约 110 行。仅前述 38 行不够。按下列顺序复用同一组真实准备，达标即停止。

- [手动压缩](../../../../internal/app/compaction_e2e_test.go)和[自动压缩](../../../../internal/app/auto_compaction_test.go)共用已有的请求记录器、两家文本采样、摘要样本及相同 SSE 收尾，保留两种不同的 reasoning 和 usage。手动压缩的普通回合复用 `appEffortTurn`，安装后只读快照复用 `waitSwitchObservation`。约可省 50 行。目标自身的接纳、拒绝和关联查询独立验证。
- PreCompact 恢复准备与自动压缩复用提交、信任和等待成功回合的控制循环。保留 Stop 信任和自动压缩不同作用域，恢复准备遇到压缩失败必须报错。扣除与前述 38 行重叠后预计再省约 16 行。
- 不足部分限于上述测试实际使用的 [PostCompact 前缀安装](../../../../internal/app/session_preview_test.go)、[回退配置](../../../../internal/app/cache_fixture_test.go)和[推理配置](../../../../internal/app/reasoning_config_test.go)，仅复用等价 `requireNoError` 成功检查，最多约 20 行。保留每个错误、关闭顺序和已有失败分支。

**实现复审核算**。请求和关联检查加强后，沿用自动压缩的同一套采样和 reasoning fixture，把手动场景的预期次数放回场景表。自动压缩按实际场景核对摘要及安装次数，不用被测配置推导预期。仅调整共用请求检查中错误的报告方式，HTTP 处理器用 `t.Errorf` 记录缺失字段，避免在非测试 goroutine 调用 `FailNow`，断言仍会使测试失败。独立净增 2 行，未借用 G37 的生产增量。

G37 仍按正确性优先。仅当它无法独立守住预算，且本项能净减少测试时才先交付本项。基于各自实际前置树计算 `M=2P−3T`，要求 `M+2ΔP−3ΔT≥0`。前项只有格式化后通过门禁、已进入后项基线的净节余可用。调序前先算缺口，若 G34 无法覆盖所需净节余，先修订精简方案。两项不互为运行前提，不让一个 change 的未交付 diff 遮住另一个的超支。

保持 1 个集成入口、1 个本地服务、1 次恢复、2 次业务决定。脚本已达 4,933/4,933 行，脚本、fixture、顶层入口、默认 race 与进程配置零增长。比较实际清单、分片及顺序，避免因顶层名称变化打乱同窗对照。记录改前后单测及受影响组耗时和行数。目标未入默认 race，针对变更的取消交接定向 race 一次。正常通过路径不增加固定等待。多项同时交付时，直接从最后一次完整验收报告核对目标、受影响组和选定 race，源码或执行输入未变时不追加相同整套回归。使用一次实际 `make verify` 和原生 `make smoke` 做本项验收，同一最终树复用已有证据。

## Risks / Trade-offs

- **隔离期限可能掩盖总耗时回退** → 仍统计准备、两次操作、退出和总墙钟，比较相同构建与并行参数。任何阶段超时仍失败。不要用增大整套预算或减少并发伪造对照。
- **报告仅保留有限时间** → [单轮证据](../../../../docs/roadmap/pitfall-log.md#压缩回退用例的共享超时)保留时间点、结果和范围。诊断材料不入库。原始报告过期后不得补造未知阶段。
- **错把测试改动当成生产修复** → 保持原有业务行为。若同环境、相同源码仍存在停滞，按 D3 分类，清楚记为未关闭。

## Migration Plan

无需数据迁移。获得实施授权后先测原用例和成本，再按 D1–D4 实施与验证。先完成仓内验收与归档，后续交付窗口独立核验 PR 两项检查、实际合入树和最终 Ubuntu 普通及选定 race，按[治理路线图](../../../../docs/roadmap/architecture-governance.md#最后一轮集中治理)回写。不得以主线尚未合并的检查作为归档前置，也不得在归档时提前宣称主线已绿。回退可单独还原测试与对应文档，旧超时风险恢复为未解决。G28 托管授权和 G37 读取治理各自独立。
