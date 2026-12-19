## Context

基线 `main@9985f2f2`。动机和复现见[提案](proposal.md)与[复审记录](../../../../docs/roadmap/architecture-governance.md#第八阶段复审结论)。本次改变[单次命令的管道契约](specs/headless/text-output/spec.md)，继续遵守 [G11 宿主关停](../../../specs/runtime/input-control/spec.md#requirement-host-termination-can-escalate-before-a-runner-returns)和[流式控制](../../../specs/headless/stream-control/spec.md)的独立语义。

| 当前调用链 | 已有保证 | 取消缺口 |
|---|---|---|
| [main 与 run](../../../../cmd/easycode/main.go) → [ResolvePrompt](../../../../internal/headless/input.go) | SIGINT、SIGTERM 接入根上下文。用法优先，受限读取并验证最终 UTF-8 和 4 MiB | 单次命令直接在原 stdin 上等 EOF。普通位置参数也可能读附加输入。取消信号不能唤醒该读取 |
| [app.Run](../../../../internal/app/app.go) → [runSingle](../../../../internal/app/chat_headless.go) → [headless.Run](../../../../internal/headless/runner.go) | 会话启动后先写 JSON 首帧再 Submit，唯一消费者投影事件，终态后等事件通道关闭 | 首帧、增量、错误、终态和最终文本同步写入。阻塞期间选择语句看不到取消。断管与下游保持连接但停止读取是两种故障 |
| [runHeadless](../../../../internal/app/chat_headless.go) → [chatShutdown.finish](../../../../internal/app/chat_shutdown.go) | 首次停止开始一次等待。控制仍在运行才升级关闭 Provider，之后等原运行器，再清理 writer 和 lease | 即使终态已落盘，原运行器也可能停在输出。关闭 Provider 不能唤醒 stdout，直接跳过等待会遗失资源所有权 |
| [renderOutcome](../../../../cmd/easycode/main.go) | 启动失败或尚待报告的错误可在 App 返回后写机器帧 | 如果只改运行器，最后的 `WriteError` 依旧可能等不到读端。错误摘要写入同样阻塞的诊断管道也会卡住退出 |

| [outcomeFromHeadless](../../../../internal/app/chat_headless.go) → [runtimeFailure](../../../../internal/app/outcome.go) | 已报告的失败和不可用输出已有不同分类 | 成功写出后的清理失败走 `Completed && cleanup != nil`，回到 `ReportPending`。CLI 又用新 Encoder 发 `error`，原 Encoder 的失败位管不到它。这是源码可达路径，待独立注入验证 |

## Goals / Non-Goals

- **目标**　根取消能解除当前管道等待，后续操作不能再次依赖对端。正常背压、真实接纳点和 durable 结果不变。命令按输出是否完整交付和资源是否清理成功退出。
- **范围**　管道适配只用于 macOS、Linux 上完成模式分派后的单次 `--print` 和 `--json`，含 `--resume`、`--continue`。覆盖继承的匿名管道、FIFO 及本次输入和结果报告使用的诊断管道。单次成功交付后禁止再开机器流的判定属于 App，适用于所有单次输出介质。
- **非目标**　参数解析及模式冲突的早期诊断、`--version`、其他子命令、TUI 和 stream-json 保持原路径。普通文件、TTY、其他平台和任意注入的 Go 读写器沿用原 I/O 能力。不承诺固定退出时长。无 Provider、会话格式、Runtime 命令或 JSONL v1 词汇变更。WebSocket 与 capture 由 G25 单独处理。

## Decisions

### D1　保持一个入口和一条交付链

在 [run](../../../../cmd/easycode/main.go) 完成模式检查后，复用现有 `app.Options` 装配。仅单次分支包住 `ResolvePrompt`、`app.Run` 和 `renderOutcome`。在返回退出码前完成收尾。主函数用 `os.Exit`，不能把清理留给 main 的 defer。保留 `io.Reader`、`io.Writer` 和 Headless 的现有结果类型。

| 持有者 | 职责和边界 |
|---|---|
| CLI | 按需借入标准端点，持有本次私有副本与取消通知。受控输出同时供 `options.Output` 与最终报告使用，交付失败后即使更换 Encoder 也不再尝试。诊断单独处理 |
| Headless | [Runner](../../../../internal/headless/runner.go) 串行交付，活动期间失败就中断并排空。JSON 的 [writeJSONFrame](../../../../internal/headless/encoder.go) 只调用一次 Write 并要求全长，文本 `writeFull` 可推进短写。适配器内部处理正常分段，不能把中间进度当成功返回给 JSON |
| App 与 Runtime | [ChatSession](../../../../internal/runtime/session.go) 按根上下文控制生命周期，[AgentLoop](../../../../internal/runtime/agent_loop.go) 接收后等待确定回执。App 去重中断、掌握升级和关闭权，按实际交付与最终清理分类。CLI 不抢占 Session、Provider 或 lease |

[流式入口](../../../../cmd/easycode/stream_transport.go) 要求一对可关闭端点，取消会关闭尚能写入的输出。单次需要在取消后尽可能交付已有终态，不能套用流式关闭策略、统一设置过期 deadline、为每次写入创建可遗留的 goroutine 或另建输出队列。

### D2　取消通知只唤醒等待者，端点由串行使用者归还

**借入与配置。** 以实际 `*os.File` 为界，参考[现有 Unix 入口](../../../../cmd/easycode/stream_transport_unix.go)的 `SyscallConn.Control`。在有效描述符上用 `Fstat` 确认 FIFO 和端点身份，记录初始标志。仅对相关端点用 `F_DUPFD_CLOEXEC` 取得私有副本。不能在 Control 外保留借入的整数 fd，不能在其中阻塞等待。其他平台[原文件回传](../../../../cmd/easycode/stream_transport_unsupported.go)不授予关闭权。

- stdin 惰性准备，避免早于 `ResolvePrompt` 的参数检查。合法输入进入 App 前先确认 stdout 可控。复制后用 `F_GETFL` 的访问模式核对读写方向，保留双向 FIFO。方向错误与其他准备失败同样处理，不能等提交回合后才发现 stdout 只读。必需端点识别、复制、非阻塞设置或唤醒设施失败时按当前方向返回 `input_read_failed` 或 `output_failed`，不回退到失效端点。单独的诊断端点不可用时放弃诊断，不能把它变成成功请求的前置条件。
- 复制 fd 共享文件状态标志。只在需要时设置 `O_NONBLOCK`，后续不能再通过会恢复阻塞的 `File.Fd()` 或自行等待的 `os.File.Read/Write` 访问数据副本。命令期间由这一条路径独占读写和标志管理。原始文件及其别名仍由调用方持有，外部并发修改标志不在保证范围内。
- stdout、stderr 可能是 `2>&1` 后的不同 fd。比较实际管道的设备和 inode，不能只比较指针或 fd 值。相同或无法证明诊断管道独立时抑制诊断，包括输入失败时尚未初始化 stdout 和损坏后下游重新变得可写的情形。输入与输出指向同一 FIFO 时仍按方向管理副本。重定向到同一普通文件也会污染 JSONL，应同样抑制诊断。普通文件仍使用原始 I/O，TTY 不以相同设备为由抑制诊断。

**一次唤醒。** 单次入口发现需适配的管道时，使用一对本命令独有、exec 时关闭的唤醒管道。通过 `context.AfterFunc` 注册唯一回调，仅关闭唤醒写端并发布完成和错误。挂断持续可见，避免取消落在检查和等待之间丢失。读写者同时观察本次根 `Done`，不能仅靠回调已运行来判断取消。仅短期传入上下文，适配对象只保存取消信号。回调不关闭数据端、不调用 Interrupt。通过 `x/sys/unix` 同时等待数据端和唤醒端，不轮询定时器。

**复审修订。** macOS 原生实测，命名 FIFO 在正文读走后关闭写端，`poll` 与 `kqueue` 都可能漏报 EOF，满管道读端关闭时也可能漏报断管。macOS 改用 `Select`，每次重建集合，准备时拒绝超出 `FD_SETSIZE` 的数据副本或唤醒读端。Linux 沿用 `Poll`。挂断只提示再次做真实 I/O，取得进度后不能把先前的通知当成永久故障。

| 观察 | 处理 |
|---|---|
| stdin | 每次读和每次唤醒后优先检查取消，包括对端连续供数。非空缓冲读到零且无错误才是 EOF。正常数据与挂断同时到达时先读完。部分已读不代表可提交 |
| stdout 或独立 stderr | 先尝试非阻塞写，正进度只推进后缀。根取消后仍允许立即可写的字节，下一次需要等待即失败。零进度、断管及不可恢复错误停止写入，保留此前实际写入数。底层负返回值不得传给 Go 调用者或用于切片 |
| `EAGAIN` 或 `EWOULDBLOCK` | 有效上下文才同时等待所需方向和唤醒读端，取消后不再次阻塞等待。数据可写通知不保证整帧能写完。已在等待时收到取消与数据同时就绪，输入停止，输出仅尝试不等待的剩余进度 |
| 读写或等待被打断 | `EINTR` 后重新判断取消和进度。`POLLNVAL` 失败，数据端 `POLLHUP/POLLERR` 通过实际读取或写入判定 EOF 或错误，不在永久挂断上空转。唤醒端挂断只表示停止等待，不是 stdin EOF |

**收尾。** 所有用户退出后停止回调。停止成功由 CLI 关闭唤醒写端，否则等待已启动回调并取结果。再关唤醒读端。所有数据端停止使用后，按获取逆序仅恢复由本次改变的阻塞位，保留其他位，逐一关闭私有副本。部分初始化失败也走同一回收路径，失败仍继续清理其余项，不重复 Close。仅在仍有安全受控诊断出口时报告收尾错误，释放之后不得回到原 stderr 重试。

### D3　分开输入接纳、业务终态和进程报告

1. **应用前。** 保留 [ResolvePrompt](../../../../internal/headless/input.go) 对多参数、终端、显式 `-`、追加 stdin、UTF-8 和组合后 4 MiB 的检查。已判定的结构错误退出 2。读取中取消丢弃部分输入，按 `input_read_failed` 退出 1。合法输入已解析后在配置输出前和进入 [app.Run](../../../../internal/app/app.go) 前检查取消，已观察到取消则按 `user_cancelled` 退出 1。这些路径不写机器帧。最后一次检查是 CLI 交给 App 的边界，不能承诺其后才到达的取消能撤销配置读取或恢复写入。
2. **会话已启动。** 首帧失败不 Submit。首帧交付后、接纳前取消由现有 `ChatSession.Submit` 路径拒绝，不为本次输入产生新回合，仍可写时沿用无回合身份的 `error`。已交给控制循环的请求取回确定结果，不从管道状态反推接纳。不得把恢复阶段已有的会话事实算作新输入。
3. **活动与完成竞态。** 根取消传给原会话。若写入失败，唯一消费者中断并排空，`singleControl` 去重。即使输出还停在增量，Runtime 也可能已成功提交。只有取消实际胜出且日志写入健康时才断言一次 `turn_failed`。已提交的 `turn_completed`、用量和原生历史保持不变。Sync 不确定沿用已有封锁和恢复规则。

**合并结果。** 在 App 私有的 `runHeadless` 到 `outcomeFromHeadless` 路径显式传递已有输出模式。`headless.Result.Completed` 在单次表示最终答复交付完成，在流式还可能表示正常 EOF。不能按该字段全局禁止错误报告，也不能借用 `ready == nil` 推断输出协议。

| 观察到的事实 | App 与 CLI 的最终处理 |
|---|---|
| 输入合法但进入应用后启动失败，机器流尚未结束 | 仅 `ReportPending` 允许 `renderOutcome` 通过同一受控 stdout 尝试一条 JSON `error`。写失败转入不可用状态。文本模式向独立 stderr 报告 |
| 单次成功已交付，最终清理成功 | 退出 0，迟到的取消不改写结果 |
| 单次成功已交付，App 最终清理失败 | 在 [ReportState](../../../../internal/app/outcome.go) 增加 `ReportDiagnosticOnly`，由 App 设置、CLI 消费。退出 1，带安全清理摘要，仅向独立 stderr 报告一次。与损坏的 stdout 及已报告的失败分别表达，无新 wire 事件 |
| 已交付 `turn.failed` 或 `error`，清理又失败 | 保留 `ReportComplete` 和首个故障，清理结果仍由原 owner 保存，退出 1。未向文本用户报告过的失败仍由 stderr 报告 |
| 任意机器帧或最终文本写失败 | `ReportOutputUnavailable`，`output_failed`，退出 1，不再追加。即使最后一次机器报告由 CLI 发起也受此约束 |
| CLI 端点复原或关闭失败 | 在渲染后合并本次释放结果。单独失败将成功改为退出 1，已有错误不覆盖、不重复报告，结构错误仍为 2。不得为此再次调用 `renderOutcome` |
| 流式正常 EOF、单回合失败或整流失败 | 保留原分类。尤其 EOF 无已报告错误而仅输入关闭失败时仍为 `ReportPending`，流中一次普通回合失败不结束整流 |

**关停所有权。** G11 的首次停止预算不重开。控制仍在运行才按原规则升级关闭 Provider，随后继续等原运行器和 [chatShutdown.finish](../../../../internal/app/chat_shutdown.go)。控制已结束仅剩交付时，由管道适配解除等待。CLI 不提前归还 lease，不把正常背压当成 Provider 超时。App 在某些启动错误上已经释放会话，最终 `renderOutcome` 仍必须能被取消。

### D4　只用能区分故障的验证

[现有 CLI helper](../../../../cmd/easycode/main_test.go) 给单次入口传 `context.Background()`、空内存输入和终端标记。只在管道场景使用真实标准端点、根信号及终端判定。子进程先确认已注册 SIGINT 和 SIGTERM，再由父进程触发条件。正常返回的退出码与被信号杀死必须区分。隔离 HOME、配置、工作区和本地服务。超时只用于防挂，失败也要回收 helper、服务及全部端点。

| 入口 | 确定性屏障 | 验收 |
|---|---|---|
| 未完成 stdin | 写入有限标记并确认已被读走，写端不发 EOF。对照空附加输入、正常 EOF、读取前已取消及输入完成后的交接点 | 区分已读取与已接纳，stdout 为空，退出 1。用不可用配置的对照确保出现输入错误而非配置错误，并核对无数据目录变更、零请求 |
| 活动 JSON | 输出场景先令 stdin 正常 EOF。确认 thread 与 turn 已交付，服务持续保留未完成的样本。发送合法且足以触发背压的增量，确认前缀与真实不可写后发 SIGTERM | 取消胜出时健康日志仅一次失败。核对完整行及严格前缀。另以可写输出验证 `turn.failed`，以完成胜出对照验证日志不依赖当时输出位置 |
| 成功文本 | 返回完整样本，同时观察 `turn_completed` 和输出受阻，再取消。输出阶段不再读取 | 退出 1，成功记录和用量不变。对照健康慢读恢复后完整文本恰一次且退出 0 |
| 首帧、错误出口与坏流 | 进程内预填真实管道。分别经 Runner 和配置失败后的最终报告，包含 stdout 与 stderr 合并、独立 stderr 塞满。独立验证短写和对端断开 | 首帧失败不提交，损坏后恢复可写也没有第二次尝试。健康输出不损失终态，借入文件仍可用，正常与失败都复原阻塞位 |
| 已交付后清理失败 | 复用 [App 收尾用例](../../../../internal/app/app_test.go)注入独立清理错误，结合 CLI 渲染验证 D3 分类。使用流式 EOF 关闭失败作反例 | 单次成功后没有额外 `error`，原失败不重复，退出码和安全诊断符合预期。仅比较退出码无法检测该问题 |

输出用例按以下顺序区分主动释放与进程退出时操作系统自动解锁。

1. 写端探测副本只观察就绪，不注入数据。仅凭响应大小或服务端 Flush 不能证明子进程在等写。阻塞期间通过 [Repository.Open](../../../../internal/session/repository.go) 核对同一线程满足 `session.IsJournalBusy`，其他打开错误不算通过。
2. 发送取消信号。让 helper 在 `run` 返回后经独立测试管道通知并等待。此时父进程已可独占打开同一线程，检查真实终态并关闭。复用 [Host lease](../../../../internal/app/host_lease_test.go) 核对清理完成前仍被占用。
3. 放行子进程并核对原退出码，关闭探测副本后再读剩余业务输出。不可把排空后才退出算成功。两次重开核对日志字节、终态和请求数不变，不把一次新 prompt 当成恢复探测。

复用 [Runner](../../../../internal/headless/runner_test.go)、[App 断管](../../../../internal/app/headless_e2e_test.go)与[流式控制](../../../../internal/headless/stream_runner_test.go)。仅将现有用例不能检出的关键故障纳入常驻回归。信号和大规模组合不做全排列。取消回调与释放并发用最小进程内入口审核 race，在[正向清单](../../../../scripts/race_policy.json) 中限定 darwin、linux，复查实际命中与耗时。不得用静态构建、现有流式覆盖或整个子进程矩阵代替。

### D5　与 G21 的交付约定

优先用当前树的二进制、仓外管道与本地服务重现 R01。在隔离快照估计必要代码和最小回归的净差，未决定顺序前不把 G20 的待交付文件混入 [G21](../2026-12-19-reduce-redundant-test-cost/design.md) 的基线。普通未跟踪文件也参与计数，单纯不暂存无法隔离。

- 以首项开始前实测的 `S=2P−3T` 为准。当前 S=92，脚本 4,933/4,933。若 `S + 2ΔP20 − 3ΔT20 ≥ 0` 且独立质量门通过，先交 G20。否则，仅在比例不足时先独立验收 G21，所需净减测试行至少为 `max(0, ceil((3ΔT20−2ΔP20−S)/3))`。若实测顺序变化，回到干净快照，不能用预计收益放行。
- 两项各以自己的起点核算净差。后交付方在同一最终树上按 G21 D4 完成一次联合验证，既包含本项 D4 故障证据，也包含双协议恢复、缓存与测试集合。已有同树通过记录可以复用。各自的任务完成只代表独立验收或已交接，联合结果形成前不标记联合通过。

## Risks / Trade-offs

- 取消和真实交付有竞态 → 检查已交付的完整行和可能截断的当前帧，保留业务结果，不试图撤回内核已接收的字节。
- 描述符共享标志及诊断别名 → 在正常、取消和部分获取失败三种路径核对阻塞位。合并诊断时宁可省略人类提示，退出码仍可观察。
- 平台行为不同 → 原生验证标明系统及架构，Linux 无原生环境时明确缺口，交叉编译只说明构建通过。不可中止的普通文件 I/O 不在本次承诺内。

## Migration Plan

无数据迁移或历史 reader。先证明旧路径失败，按 D5 顺序隔离交付。回退时一起恢复 CLI、App 报告状态和相应规格与回归，R01 重新列为阻断项。已有会话不改写。撤回 G21 节省前复算比例，优先保留 G20 的故障修复与独立回归。
