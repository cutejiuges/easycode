## MODIFIED Requirements

### Requirement: One owner controls process acceptance, output and cleanup

命令 SHALL 使用 `exclusive` 调度。只有 matching approval fact 和 `tool_execution_started` 依次 durable 后，唯一 process owner 才可恰好一次接受并启动命令。owner MUST 同时排空 stdout 与 stderr、等待进程退出、观察 timeout/cancellation、终止整个受控进程组并等待输出 reader 与 cleanup 完成；不得在锁内启动、等待、终止进程或阻塞 channel。

started 被接受前的取消 MUST 产生 cancelled result 且零进程副作用；started 被接受后，即使 context 已取消，owner MUST 调用 executor 恰好一次并返回确定结果。取消或 timeout SHALL 先请求温和终止，再沿有界升级路径强制终止原进程组；正常终态前 MUST 确认直接子进程Wait、原组退出、stdout/stderr reader和owned cleanup完成。正常退出也必须清理原组残留。无法确认终止或 durable result 时 SHALL 返回 `outcome_uncertain` 并 poison 当前 Session，不得宣称失败后可安全重试。

Darwin的进程组与Seatbelt SHALL NOT被声明为任意子孙进程的强制容器。主动setsid/setpgid脱离、double-fork和daemon化不属于支持模式，审批摘要 MUST说明脱离进程可能继续运行；关闭输出且脱离的进程无法可靠检测，正常结果仅代表直接命令与受控资源结束。MUST NOT用PID/PPID扫描或shell文本匹配宣称完整进程树清理。脱离不扩大继承的文件/网络sandbox权限。

直接命令退出或KILL后输出排空 MUST具有独立有界期限；超期由owner关闭读端、等待reader退出并冻结已捕获输出，使用`outcome_uncertain/output_cleanup_incomplete`收口，MUST NOT把关闭pipe视为writer退出。无法 Wait 的直接进程仍由唯一 reaper 持有。结果不能代替 cleanup done。此类清理未完成时不得释放 writer 或接受新 turn。健康执行在交接配对后才可与后续回合重叠。

交互用户只可在操作者已明确批准且受限 Shell 确认启动后，请求同一执行转后台。MUST 保持原进程、清理责任、剩余期限和输出捕获，不得再启动、重新放行、切换为无监督运行或根据 PID 恢复。交接只结束工具位置的等待，必须主动唤醒等待者，禁止依赖下一次输出、轮询或用户输入。真实进程及读写资源仍须满足完整清理契约。

#### Scenario: Detached writer keeps an output pipe open
- **WHEN** 子进程setsid脱离后保留输出句柄，直接命令退出且输出排空期限到达
- **THEN** owner关闭自身读端并等待reader完成，返回outcome_uncertain且Session失败关闭
- **THEN** 不宣称脱离进程已终止，测试通过独立控制通道回收夹具

#### Scenario: Preserve process identity until group signaling ends
- **WHEN** leader退出但owner尚需探测或终止原进程组
- **THEN** owner只观察退出而不回收leader，直到所有组信号和探测结束后才执行唯一Wait
- **THEN** Wait之后禁止按旧PID/PGID探测或发信号，即使编号立即复用也不会影响无关进程

#### Scenario: Register exit observation before command release
- **WHEN** Darwin adapter启动一个可能立即退出的命令
- **THEN** 内部helper在启动屏障等待，退出观察器注册成功后才允许执行sandbox命令
- **THEN** 注册或放行失败不得执行用户命令，并由唯一owner清理helper和资源

#### Scenario: Detached process closes its output
- **WHEN** 测试子进程setsid并关闭继承输出后仍存活
- **THEN** 测试记录该进程不在原组清理保证内，审批说明与正常结果不得宣称任意子孙退出
- **THEN** 夹具验证继承sandbox限制且自行回收，不将夹具清理当作executor能力

#### Scenario: Complete a foreground command
- **WHEN** 已准入命令正常退出且两个输出流关闭
- **THEN** owner 返回一次包含 exit code、duration、stdout/stderr 统计和终态的 typed result
- **THEN** Runtime durable result 后才把匹配 output 提交给下一 Provider sample

#### Scenario: Cancel before process acceptance
- **WHEN** turn 在 execution started 被接受前取消
- **THEN** invocation 获得 cancelled result且 executor 与 OS process 启动次数均为零

#### Scenario: Kill a timed-out process group
- **WHEN** 命令及其子进程超过冻结 timeout
- **THEN** owner 终止整个受控进程组、排空已产生输出、等待所有 owned cleanup 后返回 `timed_out`

#### Scenario: Fail closed when termination cannot be confirmed
- **WHEN** timeout 或取消后无法确认进程组退出
- **THEN** result 为 `outcome_uncertain`，Session 禁止新的 Provider 或工具副作用且命令不自动重试

输出保存 SHALL 属于同一 cleanup owner；磁盘写入失败不得阻断管道排空。阻塞写入未结束时即使 shutdown 超时，也 MUST 保留文件、配额 reservation、thread lease 与最终 done 的所有权，不接受新 turn。

#### Scenario: Retain ownership during blocked saving
- **WHEN** 注入确定性阻塞磁盘写入并取消命令、触发 shutdown 超时
- **THEN** 系统终止受控进程但不伪造 cleanup 完成；释放阻塞后 owner 恰好一次清理全部资源

#### Scenario: Observe launch independently of approval and output
- **WHEN** Darwin 的受限启动确认或 Linux 的 Shell 启动确认尚未到达，只有准入、辅助进程就绪、放行或输出文本
- **THEN** 不提供转后台能力。启动失败、退出、取消或超时先取得控制时仍按原前台路径收口

#### Scenario: Keep the remaining deadline and cleanup ownership
- **WHEN** 已使用部分时限的命令被转入后台，随后超时且子进程仍在写入
- **THEN** 从原起点计算到期，继续排空和升级终止，只有原所有者等待退出和释放资源。独立结算记录实际超时或不确定结论

### Requirement: Command output is bounded once and projected safely

stdout 与 stderr SHALL 独立计数并保留流 identity；TUI progress可按owner观察到的chunk顺序展示瞬态近期输出，但该跨流交错顺序不得持久化或影响模型preview。每个流的内存捕获硬上限 SHALL 为 512 KiB，聚合最多1 MiB；超过预算时分别采用确定性 head/tail 保留并记录 observed bytes、retained bytes、omitted bytes 和 truncated 状态。模型 preview MUST按固定stdout后stderr顺序在冻结结果时一次生成，UTF-8 bytes 不超过 256 KiB，并以稳定省略标记明确各流中间丢弃字节；resume 不得按新预算重新计算。

成功 result SHALL 区分 exit code 0 与非零退出；非零退出属于已确定命令结果而不是基础设施失败。错误和 metadata 不得包含绝对路径、完整环境、底层 cause、secret 或未授权输出。系统 SHALL 从首字节暂存各流；输出可完整内联时不长期保存，否则按 session/output-artifacts 发布有界连续前缀。模型预览 SHALL 包含保存状态、可用 artifact ID、保存长度及 partial 提示，并把这些信息计入 256 KiB 上限；内存省略不等于磁盘丢失，保存失败不改变确定的进程 exit。

转入后台的命令 SHALL 保留原捕获和保存判定，以下有关终态模型预览的内容、顺序及预算约束适用于其最终本地预览。给模型的交接回执不包含运行中或终态的输出与保存说明。

#### Scenario: Preserve the start and end of large output
- **WHEN** stdout/stderr 聚合输出超过 1 MiB
- **THEN** result 确定性保留稳定头尾、报告 omitted bytes，内存和模型 preview 均不超过各自预算

#### Scenario: Distinguish a non-zero exit from executor failure
- **WHEN** sandbox 中的命令正常退出且 exit code 为 2
- **THEN** result 表示已完成的非零退出并保留有界输出，而不伪造 `process_start_failed`

#### Scenario: Restore frozen preview bytes
- **WHEN** 命令 result 已 durable 但 Provider-native output commit 前进程退出
- **THEN** resume 从 Session 中逐字节恢复相同 preview 与非敏感 metadata，不重新执行命令或读取 workspace

#### Scenario: Report independently bounded output
- **WHEN** 一条命令输出超过内存预算但未超过磁盘预算
- **THEN** 预览省略中间内容且引用 complete artifact；ReadArtifact 可读取内存已省略的内容

#### Scenario: Keep process outcome on disk failure
- **WHEN** 输出写入达到上限或发生磁盘错误而命令 exit 为 0
- **THEN** 结果保留 exit 0，单独报告 partial 或 unavailable，继续排空且预览不超限

256 KiB SHALL 仅是单调用硬上限，最终渲染使用候选中冻结的实际 allowance，头尾、省略说明和 artifact 引用一并计入。capture needed SHALL 按该实际额度决定，不得先以硬上限判定 not_needed 并删除输出，再因 sample/turn 聚合预算丢失内容。

#### Scenario: Save output reduced by aggregate budget
- **WHEN** 命令输出 32 KiB 而候选实际 allowance 为 8 KiB
- **THEN** 最终 preview 不超 8 KiB，省略内容按保存策略发布，不因低于 256 KiB 宣称 not_needed

#### Scenario: Reassemble text without mixing output streams
- **WHEN** 同一个中文或四字节字符被拆到交接前后的 stdout，中间插入 stderr，随后出现无效字节或未完整的末尾字符
- **THEN** 每流独立保留至多 3 个未完字符字节。同流合法文字不丢失、不重复，无效内容安全替换。合并尾部按字符边界限制在 4096 字节，原始流、计数及保存内容不受显示转换影响

#### Scenario: Drain output already queued when exit is observed
- **WHEN** 用户查看前已有输出，命令退出和两流末块、关闭通知临近到达
- **THEN** 首次查看包含可用尾部，实际结算包含两路全部已捕获数据及真实省略量。进度丢弃不改变最终结论，排空超时不得声称完整

#### Scenario: Continue the same output capture
- **WHEN** 转入后台前后各有 stdout 与 stderr 输出且超过内存额度
- **THEN** 两段共同计数，完整性按原 EOF 与额度判定，本地详情沿用同一流的首尾与前缀，模型只收到交接说明

### Requirement: Command activity supports Claude-style host presentation

Runtime SHALL 发布强类型的统一 tool ready/started/progress/terminal 活动投影。仅实际请求人审时才发布独立 approval requested/resolved 投影，Hook 审查与运行状态单独呈现。高频 progress 不得写入 JSONL Session。progress MUST 绑定合法 session/thread/turn/invocation identity，携带规范化命令摘要、相对 workdir、elapsed time、累计行/字节、truncated 状态和有界近期输出，不得携带完整环境、绝对路径、PID、Provider wire 或未截断输出。

TUI SHALL 以 Claude Code 风格显示 Shell、紧凑命令、Waiting/Running、至多三行近期输出和最终 exit/timeout/cancelled/truncated 状态；完整命令、相对工作目录、耗时与精确输出规模可在详情查看；普通视图不得显示 ledger、sandbox 内部类型或 invocation ID。无交互headless SHALL按approval契约拒绝Exec；`--print`继续只在turn durable完成后输出最终assistant文本，JSONL模式不输出命令progress或内部RuntimeEvent。

当用户成功接管时，工具活动终态 SHALL 标明交接，后台观察在原命令行持续展示实际进程状态。交接不得宣称进程已退出，后续真实结算不再产生新的工具活动。

#### Scenario: Render an active command
- **WHEN** 已批准命令正在输出内容
- **THEN** TUI 主线显示命令摘要、Running 和有界近期输出，详情展示相对 workdir、elapsed time 与精确规模
- **THEN** composer 不允许开始并发 turn但定向取消仍可用

#### Scenario: Keep print output clean
- **WHEN** `--print` turn 拒绝一个命令后得到最终 assistant 回答
- **THEN** stdout 只包含 durable 完成的最终回答，不包含 approval、progress、命令输出或内部事件

#### Scenario: Do not persist progress frames
- **WHEN** 长命令产生多个 progress 更新
- **THEN** Session 保存既有 ready、approval、started、最终 result 和适用的 Hook 事实，不保存 spinner、elapsed tick 或输出 delta

terminal SHALL 携带冻结的各流保存状态和授权 descriptor，不携带磁盘路径；用户可通过宿主只读查询获取详情。headless 外部 JSONL v1 MUST 保持原输出边界。

#### Scenario: Omit a prompt for a blocked command
- **WHEN** 同步 PermissionRequest 在命令批准前拒绝该候选
- **THEN** 宿主显示实际拒绝，不出现命令批准弹窗、孤立的 resolved 或虚假 Running

#### Scenario: Present saving separately
- **WHEN** 命令完成且 stdout 仅保存前段
- **THEN** 主线明确显示部分保存，详情展示保存长度；不把保存失败显示为命令执行失败

progress SHALL 是仅对 Exec 合法的有界变体；ready/started/terminal 以对应 durable 事实为依据。显示名 Shell 不随 Provider facade 改变。完整 transcript 快捷键与已实现工具主线遵守 tui/tool-transcript，不维护旧命令浏览入口。

#### Scenario: Show a handoff without inventing a process exit
- **WHEN** 用户将仍运行的命令转入后台
- **THEN** 原行标明 Background，不显示零退出或已保存。实际结算后才展示相应进程结论

## ADDED Requirements

### Requirement: A foreground command has exactly one eligible handoff

只有交互用户明确触发且受限 Shell 就绪满 2 秒、仍在原时限内、收到有效观察且未进入停止或清理、本次调用是工具组最后一项、会话没有其他未结算命令时，系统才 SHALL 允许交接。冻结的调用若有匹配的同步或异步 PostToolUse 或 PostToolUseFailure 检查，或需随本次结果交付同步前置模型反馈，MUST 保持前台。以冻结声明是否有同步前置模型反馈义务为准，即便反馈正文尚空。必须能完整交付按原输入选择生成的回执和说明。保留改参、人审和权限检查。禁止根据时间自动交接、开放模型后台参数、提供终端输入或扩大网络、文件权限。

#### Scenario: Keep required checks in the foreground
- **WHEN** 命令后仍有同组调用、存在任一适用后置检查或尚需同步向模型交付前置反馈
- **THEN** 命令留在前台，照常完成全部检查与反馈，不得用交接提前宣布完成

#### Scenario: Use the effective command
- **WHEN** 合法前置改参后已逐次批准最终命令，不存在待交付反馈，仅文件工具有后置观察
- **THEN** 允许交接实际执行的已批准候选，保留相对目录、指纹和改写证据。无关声明不阻止操作

#### Scenario: Reject model control of background work
- **WHEN** 任一 Provider 在命令参数添加 `run_in_background` 或 `yield_time_ms`，或无交互宿主尝试启动
- **THEN** 未知字段在批准或执行前被拒绝，无交互执行仍按原权限契约关闭
