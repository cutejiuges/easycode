## Context

[提案](proposal.md)针对一次具体等待。用户批准了耗时两分钟的测试，十秒后想让模型先解释失败模块。现有 [调度器](../../../../internal/runtime/tool_scheduler.go) 必须等 [执行器](../../../../internal/tool/builtin/exec.go) 返回才提交结果。把界面中的 Running 折叠起来，模型仍然不能继续。

### 范围依据

按 [F 项实施计划](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)、[P3 剩余目标](../../../../docs/roadmap/product-roadmap.md) 和 [能力清单](../../../../docs/roadmap/capability-status.md) 复核 `2c139dee`。

| 候选 | 代码现状 | 取舍 |
|---|---|---|
| G29 | 产物预留的全根扫描有独立成本，已有[治理排期](../../../../docs/roadmap/architecture-governance.md#后续治理顺序) | 复用现有捕获和预留，不把存储优化并入功能 |
| F11 | 主线 [MCP](../../../../internal/extension/mcp/mcp.go) 仍是占位，另一工作树已提出本地 stdio、动态目录及独立进程管理 | 明确排除 MCP，不等待它合入 |
| F12 | F10 已提供受监督的 Darwin 与 Linux 命令。缺少结束前台等待的结果类型、跨回合的进程归属及退出后的结算 | 选择用户主动转后台，不改变模型的启动权限 |
| F13、F14 | [子线程](../../../../internal/subagent/control.go) 尚未接入。需要子历史、父子预算、权限隔离和完成通知，F14 还依赖 F13 | 与命令控制分开设计 |

### 参考工程与实际取舍

只读核对两个本地工程。下表路径分别相对 Claude Code 2.1.88 源码快照 `a8a678c` 的 `restored-src/src` 和 Codex `f8cc658d46` 的 `codex-rs`，不引入构建依赖。

| 源码入口 | 可复核的行为 | EasyCode 的选择 |
|---|---|---|
| Claude Code `tools/BashTool/BashTool.tsx` 的 `PROGRESS_THRESHOLD_MS`、`registerForeground`、`markTaskNotified` | 先给短命令 2 秒完成机会，再随进度轮询注册。交接与退出竞争时，若先拿到完整结果，会去掉后台标记、补回大输出信息并抑制重复通知 | 也延迟 2 秒，起点明确为受限 Shell 就绪。用独立控制信号唤醒，不等输出或下次轮询。以交接接纳和退出观察的先后决定唯一结果 |
| Claude Code `tools/BashTool/UI.tsx`、`keybindings/defaultBindings.ts`、`tasks/LocalShellTask/LocalShellTask.tsx` | 默认 Ctrl+B 交接所有符合条件的前台任务，tmux 中提示两次。原对象和输出继续使用。手动交接说明含任务 ID 和输出路径，完成通知可排入模型队列 | 只交接当前获准命令，提示默认 tmux 前缀的用法，保留原调用身份。通知仅供宿主，不把控制标识或宿主路径发给模型 |
| Claude Code `components/tasks/BackgroundTasksDialog.tsx`、`components/tasks/ShellDetailDialog.tsx`、`tasks/LocalShellTask/killShellTasks.ts` | 运行项优先，列表和详情均可按 x 停止，详情定期读取文件末尾。主动停止会标记已通知 | 两处统一用 x，增加默认保留运行的确认。读取内存尾部，真实停止结论只提示一次 |
| Claude Code `utils/ShellCommand.ts`、`utils/task/diskOutput.ts` | 转后台时撤销前台计时与取消监听，使用文件大小监控 | 原候选已冻结时限与保存上限。交接不清零，超出保存上限仍持续排空 |
| Codex `core/src/unified_exec/process_manager.rs` 的 `terminate_process`、`refresh_process_state`、`handoff_to_exit_watcher` | 从登记表取对象，在锁外等待，再比对真实对象。首次调用仍在处理时不抢先移除。特定排空策略下，等待收取残留输出的条目仍保留 | 重验本次执行对象和准入身份。工具结果与进程状态分别推进，运行、停止和排空期间由同一对象持有资源 |
| Codex `core/src/unified_exec/async_watcher.rs`、`core/src/unified_exec/async_watcher_tests.rs`、`core/src/unified_exec/process_manager_tests.rs` | 关闭信号先到仍收尾部数据。验证订阅前输出、跨块字符、缺失关闭、连续收取与省略标记 | 复用两路原始捕获，瞬态显示分别拼接 UTF-8。交接、订阅和背压均不影响最终输出 |
| Codex `tui/src/bottom_pane/unified_exec_footer.rs`、`tui/src/chatwidget.rs`、`tui/src/chatwidget/slash_dispatch.rs`、`tui/src/chatwidget/command_lifecycle.rs` | 底栏提示 /ps 和 /stop。/ps 向对话显示命令与近期输出，/stop 批量停止。恢复列表核对请求并排除查询时已结束项 | 采用底栏和 /ps，使用可返回的面板与逐项确认。合并已知结论，过期查询不能复活已停止项。/tasks 保留只读任务进度 |

可对照的回归入口包括 Codex 的 `completed_output_preserves_bytes_before_subscription`、`streaming_output_preserves_multibyte_characters_across_chunks`、`output_collection_stays_bounded_across_repeated_drains` 和 `tui/src/chatwidget/tests/exec_flow.rs`。仅将这些故障情形转为本工程的验证条件，不运行参考工程。

## Goals / Non-Goals

- 允许模型在原命令活着时生成下一条回复，用户能独立看输出、停止该命令并在重启后核对结果。保持原始调用、原生输出、执行事实和 UI 的不同职责。
- 同时只有一个可能写工作区的受管命令。后台不取得第二份工作区写权限，不向模型暴露可复用的控制句柄，不新增 Shell 参数或工具。
- 不处理主动脱离组的守护程序、宿主崩溃后的接管、批量停止、自动发消息、用户键入任意 Shell 文本、模型任务管理或子进程 PTY。宿主 PTY 只用于交互验收。

## Decisions

### 1. 让用户在原位置结束等待

以下示例中，用户查看停止确认后选择继续运行，测试最终以非零值退出。

```text
Shell  go test ./...                       Running
       ok   example/parser
       Ctrl+B  Run in background

Shell  go test ./...                       Background
1 command running  /ps to view
> Explain the parser while the tests run

Background commands
> Running      go test ./...               18s
  Exit 1       go vet ./...
Enter  Details     x  Stop     Esc  Back

Stop go test ./...?
> Keep running       Stop command

Shell  go test ./...                       Exit 2
Background command exited with code 2  /ps to view
```

- 保留 [命令审批](../../../../internal/tui/command_approval.go) 的完整有效命令、工作目录、超时、读写与网络范围、私有保存上限、脱离警示和默认 No。审批说明写明前台启动，用户稍后可在符合条件时转后台。此时尚不能转，审批区的 Ctrl+B 只服务原编辑焦点。
- 仅在受限 Shell 确认就绪后用单调时间计满 2 秒。到点重新核对活动对象和原截止时间，短命令、已超时或已进入回收的命令不出现提示。静默命令也能触发。焦点暂不可用时隐藏，恢复后重新验证，不从头计时。只在符合条件时启动一次可撤销的计时，退出或转入时释放。
- [编辑器](../../../../internal/tui/composer_input.go) 已将 Ctrl+B 绑定为左移。仅当草稿字节数为零、普通焦点、无候选、无速查或面板抢占、当前已显示帧包含匹配操作时消费此键。非空草稿即使全是空格也保留左移。失焦、过期帧、粘贴及额外修饰键均不产生控制。转入中重复键无效。已退出时显示真实结论。
- 宿主沿用终端探测，在 tmux 下说明默认前缀需要 `Ctrl+B Ctrl+B` 才会向程序发送一次按键。自定义前缀以用户的透传方式为准。应用不等待第二个按键，不修改终端或读取 tmux 配置。
- [首词分派](../../../../internal/tui/chat_composer.go) 与补全目录共用 /ps 识别。与 /diff 一样只消费预期的命令首词，不把命令写入回顾。支持 `$ps` 及命名空间技能，保留 /rewind 带回的字面输入意图。临时没有命令时显示空状态。查询失败保留旧内容并标明不可用。 正在采样、队列已满或本轮修改等待结算时，只要普通编辑可用，仍可先于会话输入准入打开 /ps。精确提交成功才消费该草稿，前缀候选打开或打开失败时保留原稿。关闭面板不重启任务、不抢占问卷、审批或取消清理。
- 列表先显示当前项，再按结算序号倒序显示本线程最近八项。选中项按调用身份保持，退出转为历史行时保留阅读位置，移出窗口时回到列表并撤销停止意图。祖先项只在原 transcript 按原权限阅读。当前已接管、尚未退出且仍能接收停止的行和详情都提供 `x`。其他焦点不拦截 x。
- 确认显示原有效命令及目录，过长可只读滚动。默认 Keep running，左右键明确选择 Stop command，普通 Enter 只提交已显示的选择。Esc 仅返回原列表或详情。身份变更、失焦、尺寸不足、人审抢占或进入清理均撤销肯定选择。仅有计时、统计或输出进度更新不应令确认无法提交。窄屏及 NO_COLOR 仍保留状态文字，不能辨认目标和选择时禁止提交。
- 运行页使用最多 4 KiB 的瞬态尾部，主线至多三行。分别列出双流计数。无输出的命令也能转入和停止。结束通知不打断当前编辑或强制返回底部。进入已结束项复用 [原调用详情](../../../../internal/tui/turn_review_detail.go)，旧页以来源校验失效。/changes 按原轮次更新，跨轮不得切回旧轮。 列表与底栏分别区分 Running、Stopping、Draining、Saving。实际进程已退出时停止计入运行数，仍可查看待结算项。停止请求的接纳提示不替代最终通知。

### 2. 进程所有权始终留在原执行器

保留 [ProcessExecution](../../../../internal/tool/builtin/process_execution.go) 与 [process.Owner](../../../../internal/executor/process/owner.go) 的组合。前者持有捕获、渲染与结果，后者控制放行、计时、流、信号和 Wait。Runtime 仅改变谁等待同一个结果。重启同一命令、附加 Shell 的 `&` 或移交 PID 都不能保持原执行、权限和超时。

**确认启动。** [执行准入](../../../../internal/runtime/input_selection.go) 早于真实进程。现有 `tool_execution_started`、进度文本或耗时无法证明用户 Shell 已启动。沿现有退出观察路径增加一次明确的受限 Shell 就绪通知和退出撤销，不增加 OS 轮询任务。

- [Darwin](../../../../internal/tool/builtin/exec_darwin.go) 目前在 Wait 才读私有 `sandboxReady`。该标记由已在沙箱内启动的 Shell 在执行用户命令前写出，只证明受限 Shell 已就绪，不能证明某个用户程序已运行成功。让原退出观察者在执行期读取该确认，保留 kqueue 先注册后放行。读端、标记和失败原因只有一个所有者，保留原有等待与失败分类。未收到合法标记时绝不开放控制，取消、缺失标记和早退均能收尾。无该标记的 Git 等路径不发布就绪。不能依据一条命令的 stdout 猜测就绪。
- [Linux](../../../../internal/tool/builtin/sandbox_control_linux.go) 仅在真实 `commandStarted` 回执通过阶段校验后开放。隔离就绪和 `releaseCommand` 均不足以证明启动。保留受控 PID 空间、pidfd、宿主消失清理及零重放。未支持平台不提供可操作入口。
- 进程层只报告就绪与等待结束，不认识工具、回合或 UI。保持同步 Hook、Git 与普通命令原有真实消费者。整个执行仍只用原超时，取消与超时不因切换重计。原组观察、温和终止、必要时强停、唯一 Wait、独立排空期限、捕获归还均保持，锁内不调用外部代码。

**控制归属。** 从 [executeWithProgress](../../../../internal/runtime/exec_progress.go) 提取一次执行的有界状态。持有最新进度、唯一结果、完成信号与取消函数，不复制执行器。结果由一个 worker 写入，等待方只读且只能有一个结算者。前台的进度投影仍由回合串行发出。交接后 worker 不持有回合的 emitter、工具组、预算票据或聊天组件，不向已结束的回合发事件。新的进度只替换实例内最新值，通知容量一。禁止每次轮询、关闭或等待新建 goroutine。

**分开记录工具位置和进程状态。** 两条路径独立推进，交接后下一刻退出也必须能表达。没有交接时维持原有同步执行和唯一结果。

| 维度 | 状态与决定 | 竞态处理 |
|---|---|---|
| 执行 | 准入已确认 → 启动中 → 受限 Shell 已就绪 → 退出与清理 → 已收齐结果 | 审批和进度不能替代就绪。退出、超时、停止及输出故障任一先进入清理即撤销交接入口 |
| 交接 | 前台等待 → 已接纳 → 已确认回执 → 整组已配对且提交完成 | 接纳时立即唤醒等待执行的 worker。交接之前先退出只走前台。接纳后先退出也保留原完整结果，不能退回前台或触发第二次调用 |
| 停止 | 可停止 → 已请求 → 清理中 | 交接确认后可停止仍在运行的对象。若退出已被观察，拒绝过期停止。请求本身不生成取消结论，取消、超时和自然退出按原执行器的实际判定 |
| 结算 | 等待完整结果与配对 → 等待可写点 → 写入并安装 → 历史可读 | 完整结果要求进程身份、Wait、两流与保存责任均已收口。回执先于完成。先有的结果只暂存在同一个槽中，禁止抢先发通知或授予引用 |

在 [进程所有者](../../../../internal/executor/process/owner.go) 现有 ObserveExit 和事件循环内报告一次就绪和进入清理。原截止时间与控制竞争共用同一时钟，接纳时即使超时通知尚在队列也必须检查是否已经到期。计时只控制提示，不改变原进程时限。执行状态变化唤醒控制循环，交接接纳也须主动唤醒 [前台等待](../../../../internal/runtime/exec_progress.go)。两者不能抢读同一个单次通知或等待下一块输出。结果由原 worker 写入一次并封闭完成信号。进度可合并，关键状态由持有者读回，先登记观察再读取当前值，防止丢失边界上的唤醒。

目标由当前激活实例、会话、线程、来源回合、invocation 和 started 序号确定，每次操作另有请求身份。执行身份及阶段决定控制是否有效，输出修订只供显示。锁内仅核实对象和转换内存状态。锁外发出取消，回到控制循环再次核对同一对象，旧回调不得清空新槽位。接纳只表示正在切换。回执 Sync 且安装后才能展示交接成功，原生输出也已确认才允许模型继续。

在唯一的运行入口为执行建立受会话生命周期控制的独立取消范围。前台同时联动原回合取消，提交前同步复核。交接接纳后由实例负责显式终止，正常释放 [回合 worker](../../../../internal/runtime/agent_loop_worker.go) 不取消后台任务。来源回合仍在活动时，用户定向中断会停止其此前接纳的工作。中断下一轮不误停上一轮。独立停止仅针对命令。关闭或故障路径均等待同一完成信号，长期状态只持有取消函数与通知，不保存 Context。 来源回合已完成后，即使原 worker 因清理而释放其上下文，也不能误作用户中断。若会话在回执与配对之间关闭，先停止进程并保留待收结果，能确定提交时按原顺序收口，否则保留已确认前缀。


### 3. 一次交接关闭工具位置，进程稍后独立收口

沿用 [exclusive.go](../../../../internal/runtime/exclusive.go) 的唯一审批与执行骨架。只有本组最后一个调用可以交接。中间命令可能有同批依赖它的读取或修改，保持原串行顺序更可预测。平台不支持、非交互、没有空位、执行开始未确认、后置检查有同步或异步匹配、前置检查需要同步模型反馈时均留在前台。已允许的 PreToolUse 改参及 PermissionRequest 仍对最终候选生效。用 [调用冻结的声明](../../../../internal/runtime/hook_gate.go) 按事件和能力判断，不能只检查同步 `postChecks` 或只看全局 `HasAsync`。未命中的文件 Hook 不限制 Shell。

- 在 [创建 Exec 候选](../../../../internal/runtime/exec.go) 时使用扣除改写说明后的正文额度。仅在有效选择及真实准入确定后，复用 [冻结逻辑](../../../../internal/tool/input_rewrite_output.go) 检查完整回执、已批准的工作目录和改写说明能否原样交付。预检不扣账、不提前发布结果。若无法完整表达，保持前台。禁止把通用错误缩写当成交接正文。
- 以冻结计划中是否有同步模型反馈义务判定，不由最终反馈字数决定。后置匹配同时检查成功和失败两条路由，即使实际结果可能只走其中一条。[后置选择](../../../../internal/tool/post_selection.go) 对交接不产生分支，独立结算不二次调度检查。异步前置检查仍沿原路径独立结算。

| 时点 | 持久化事实 | 允许的下一步 |
|---|---|---|
| 审批后 | 先 `tool_approval_decided(allow_once)`，后 `tool_execution_started` | 分别 Sync 才可派发一次。进程执行前失败按原规则处理 |
| 取得交接 | `tool_call_result` 的 Exec 专属 `backgrounded/user_backgrounded` | 校验当前准入、候选、有效输入说明和真实额度，收口调用预算，工具历史绑定回执 |
| 模型配对 | 一份有序 `provider_native_commit(tool_outputs)` | 整组提交和 finalize 完成后才交付追加输入、后续采样或下一轮 |
| 实际完成 | 独立单条 `background_exec_finished` | 清理完毕、写入和安装成功后显示结论并按来源授权可读输出。禁止生成第二份模型结果 |

**结果形状。** [工具结果](../../../../internal/tool/result.go) 增加封闭状态 `backgrounded`，仅适用于有执行准入的 structured Exec 且 code 固定为 `user_backgrounded`。沿用现有 `exec_metadata` 严格字段，只有有效相对目录承载业务值。未知退出、零统计、false 标志、两流 `not_needed` 且没有 descriptor 是交接回执的唯一空值组合，不向用户声称零退出、空输出或已完成保存。实际数据只来自独立结算。按既有 [输入选择证据](../../../../internal/tool/input_rewrite_output.go) 核对原调用、改写说明、started 及回执。单行先校验状态、字段、预算、固定正文及允许的改写外形，回放再验证前置事实与改写全文。不能仅放开全局状态枚举。

回执固定正文为 `The user moved this command to the background. Its exit status is unknown. Do not rerun it. Ask the user for the result if needed.`。保留必要的输入改写说明，按实际字节仅扣一次原调用额度。不得把真实结果伪装成失败、成功或取消。通过 [Messages 编码](../../../../internal/provider/anthropic/tool_output_preflight.go) 的正常配对写入单一 tool_result，交接不设置错误位。通过 [Responses 编码](../../../../internal/provider/openai/tool_output_preflight.go) 写入对应 function_call_output 的 status、code 和 content。使用同一规则作预检、离线比对及恢复补齐。两家原先的命令参数、名称、稳定描述和实际工具目录保持不变，模型仍只能请求前台启动。

[统一工具活动](../../../../internal/runtime/tool_activity.go) 目前使用 `ActivityText(..., 4096)`。保留这条受限显示路径，区分三种数据。运行中 recent 是两流合计最多 4 KiB 的最新文本。活动终态是冻结回执的安全摘要，允许省略，不能伪造零退出、零耗时或保存状态。完整冻结回执可含较长的改写说明，保留在 Session、模型原生输出及宿主详情。协议校验 [ToolTerminal](../../../../internal/protocol/tool_activity.go) 时仅允许 Shell 的合法交接形状，其他工具禁止借用。进度尾部和活动摘要均不得反向生成完整输出。

**最终记录。** envelope 绑定原 session、thread、turn，即使已进入另一回合。payload 绑定 invocation、原回执实际 seq、来源 `execution` 或 `recovery`、真实 status/code、冻结的本地预览与 Exec 终态元数据。只允许本命令的终态分支，不复用第二份工具槽或编造 Provider ID。

- 执行来源复用 [Exec 校验](../../../../internal/tool/exec_result.go)，仅接受启动后可能的 `success/ok`、`cancelled/cancelled`、`error/timed_out` 和已有的进程清理、排空及无效结果不确定分支。预览受原候选实际正文额度约束。禁止审批拒绝、尚未启动、重复交接和其他工具的错误码。
- 恢复来源只允许固定说明 `The session ended before the background command's outcome was recorded. Its exit status is unknown.`、`outcome_uncertain/background_interrupted`、原相对目录、未知退出和零输出证据。恢复记录不能替执行记录携带文件引用。结果预览从原有渲染生成，不能包含 PID、环境、内部诊断或宿主存储路径。
- 启动信号、匹配的检查声明和用户操作只在运行时裁决。离线只验证已持久化的事实及其互斥关系，包括不能同时存在适用的后置检查记录或同步反馈。恢复不得重新读取当前 Hook 声明来推翻过去的交接。

### 4. 后续工作有明确的读写边界

[调度](../../../../internal/runtime/tool_scheduler.go) 仍按原模型调用顺序。在已经配对后，允许现有五种只读工具、Question 和 Task 继续。读取期间命令可能修改工作区，读取结果只反映当时观察。Exec 准入时清除旧观察。后台未结算时读取不得进入 [覆盖证据表](../../../../internal/runtime/read_observations.go)，包括读取时仍活跃、安装时已经结束的结果。按批次开始时的状态冻结是否可积累证据。只有结算后新取得且已经送模的完整 Read 才能再次授权覆盖。

[读取观察表](../../../../internal/runtime/read_observations.go) 的 pending 以路径与代次失效。并行批次开始时冻结是否可用，重叠批次不暂存完整读取，不能只在 activate 时查看当前有没有后台进程。授权判断与呈现分开。若同组前一条 Read 在后台命令结束前开始，后一条 Write 在结算后仍不能借用它。上一批结束先收取可提交的结论，再给新批次判定资格。

下一个 Patch、Write 或 Exec 在任何工具检查、候选准备、预算票据、审批或副作用前等待后台结算。保持原调用顺序，不能越过等待项调度后序批次。显示 `Waiting for background command · /ps`。等待可取消，停止本轮不误伤其他回合的任务。完成后重新检查当前轮取消、实例健康、文件与权限，再沿原路径处理。相较自动拒绝并请求模型重试，等待不会凭空消耗新的采样。活动命令未结算时拒绝进入只读 Plan，避免对同一工作区作出冲突承诺。 具体等待点在 [scheduleToolCalls](../../../../internal/runtime/tool_scheduler.go) 调用 executeExclusiveCall 之前。模型调用的 ready 记录和整组位置预留可以已存在，等待不取得本项检查、预算票据或审批。取消时仍按原顺序给已确认的位置补齐取消结果和原生配对，不能丢弃后序位置或因等待重新采样。


### 5. 串行接纳控制并收取完成结果

沿用 [AgentLoop 分派](../../../../internal/runtime/agent_loop_command.go) 和 [状态观察](../../../../internal/runtime/status.go) 的请求关联与实例去重。交互控制增加 `watch_commands`、`background_exec` 和 `stop_background_exec`。为各自的输入、结果和 `command_update` 观察事件提供强类型构造、严格解码及校验。观察绑定本次激活与请求，更新带递增修订，只经交互控制流传递。拒绝失效目标、已消费的请求、关闭后请求或不合法的状态，返回稳定英文错误。调用者取消先于接纳时无作用，接纳后返回明确决定，不自动重发。控制入口不经用户输入队列，不增加 headless 事件或版本。

沿用 [状态观察的接纳机制](../../../../internal/runtime/status.go)。首次快照与已安装结算序号绑定本次订阅。控制流只带活跃摘要、阶段、可用操作、观察修订和已安装结算的最高序号。进度通知容量一，替换最新值。接纳结果按请求交付，不能被进度覆盖。关闭或失去挂载时撤销观察与查询。必须已建立有效观察才能启用控制，订阅失败时仅保留前台执行。

- 宿主以已处理的结算序号为游标，从同一已安装历史分批取回遗漏结论，逐项通知后推进。`/ps` 只展示最近八条，这个展示上限不能用作补取上限。只有一个在途补取，慢读者不阻塞执行。恢复或重新挂载以已安装序号起步，不重播历史。通知不写输入、会话或诊断，不触发模型、Hook 或额外费用。
- 首次列表、刷新、活动和详情回复都要校验挂载、请求和来源修订。查询期间已结束的调用不得被旧快照恢复为 Running。列表失败时只读展示旧内容并撤销控制。迟到交接应答不得覆盖已知终态。

[Runtime](../../../../internal/runtime/agent_loop.go) 仍只有一个可写事实的执行者。进程完成仅唤醒它，不从执行回调写 Session。沿用 [异步检查收取](../../../../internal/runtime/hook_background.go) 的安全点原则，保留独立命令语义。

1. 活动 worker 在完成原整组输出与 finalize 后、下一次采样前、后续调用准入前、等待后续修改时及回合结束前检查完成信号。仅可在已完成原生配对的空闲边界、后续组 ready 完成但尚未准备下一项的边界，或完整工具段之间写入。等待中的修改本身是可收取点。不能拆开输入选择、审批至准入、结果与检查、原生提交与 finalize、Stop 反馈、压缩与 SessionStart 或任何故障补偿的受保护前缀。回放检查相同的持久化边界。
2. 流式请求、人工交互、手动压缩或其他受保护区内，进程照常清理。收到退出后显示 Draining，取得真实结果后在可写点之前显示 Saving。此时不可停止。若出现无法确认的清理，独立唤醒控制循环并立即封锁新副作用，取消正在等待的流、问卷或压缩，不等下一条输入。写入职责仍归当前唯一执行者。
3. 在 worker 已归还所有权后，控制循环在空闲路径监听同一完成信号，并在派发下一操作和停机前收取。写入、Sync、安装与旧回合索引更新使用同一结算入口。安装后才释放槽位、授予产物引用、公布终态或唤醒等待修改。运行中及待保存均占位。锁只保护内存交接。

**故障顺序。** 能确认的进程不确定结论在原配对和日志边界合法时只允许写本条不确定结算并关闭，不得绕过 [当前轮提交检查](../../../../internal/runtime/tool_scheduler.go) 或宣布正常完成。若配对未确认、存在不能跳过的受保护前缀，或写入、Sync、安装失去确定性，则终止新工作并保留原前缀。已落盘的事实交给下次独占回放，禁止先发布成功再撤销。

[会话许可](../../../../internal/runtime/resume_permit.go) 未取得前不得换出仍有可写命令的会话。对需要实际许可的 /resume、/clear、/branch、/rewind 返回忙碌并提示等待或到 /ps 明确停止。纯浏览和取消选择都不会杀进程。禁止因仅仅打开选择器而终止测试。正常退出、宿主异常和会话关闭统一冻结新操作、请求终止、等待活动 worker 与唯一清理者、处理可确定结算并关闭观察。即使 Hook 清理失败也必须执行命令清理。[宿主关闭](../../../../internal/app/chat_shutdown.go) 超时后仍保留资源、writer 与租约，最终完成信号到达后才释放。 特别检查 AgentLoop 的 shouldExit 早于空闲收取、关闭 Hook 返回错误和正常输入排空三条出口。优雅关闭先按原规则处理已接纳输入，随后清理残留命令。显式停止与宿主断开立即取消。所有路径均须在释放 store、清空控制状态、关闭输出和 Done 前取得唯一清理结论。

### 6. 用原会话事实识别中断

在 [回放游标](../../../../internal/session/replay_batch.go) 中持有至多一个未结算命令，保存准入、回执序号、原候选与是否已配对。对 `background_exec_finished` 先作单行严格解码，再验证所属线程、来源回合、调用、回执序号、预算、改写证据、配对和可插入位置。仅更新来源工具历史及产物来源，不重开旧回合，不更新任务、模型上下文、使用量、计费或输入选择。未结算时禁止新修改准入及另一份交接，重放与实时共用同一约束。重复、孤立、错序与不可能的状态均按损坏拒绝，不能当尾部半行修复。

| 可验证的尾部 | 取得 writer 租约后的处理 |
|---|---|
| 仅有执行准入，没有交接回执 | 按现有执行结果未知规则补齐位置。没有可恢复的后台身份 |
| 已有回执，组输出缺失 | 按既有工具恢复顺序使用冻结回执补齐原生配对，禁止再次执行，禁止替换成进程终态 |
| 配对后缺结算，可能已有后续回合 | 保留既有回合与独立恢复义务，进入首个可写边界后追加一次恢复来源的未知结算。不能根据 PID、文件存在或退出猜测成功 |
| 已有合法结算 | 只恢复结果、来源和可用引用。再次激活不追加记录、不重复提示、不联络模型 |

把未结算项纳入 [独立恢复](../../../../internal/session/independent_recovery.go)。所有真实激活路径复用同一处理链，未获租约的历史浏览永不补写。

1. [会话恢复](../../../../internal/app/session_service.go) 独占加载后，对完整前缀做语义校验，再按原规则修尾。先处理原有独立压缩、激活、输入检查、可提前关闭的 Hook 等义务。若工具配对仍缺失，将后台待结项随已装配会话保留给 Runtime，不在 reconcileWriter 提前补写未知。
2. [openChatArtifacts](../../../../internal/app/chat_assembly.go) 在运行时补偿之前调用 CleanWithReport。清理使用的已验证引用集合必须包含本线程已有执行结算的描述符，防止合法输出被误删。未引用的暂存与已发布孤儿不能授权读取。遇到冲突 ID 或错误归属，在清理存储或修尾前拒绝。
3. [recoverChatRuntime](../../../../internal/app/chat_assembly.go) 沿原顺序完成 [工具补偿](../../../../internal/runtime/tool_recovery.go) 或 Stop 补偿和延后 Hook 结算。已有回执保留原 execution 输入证据，缺失原生输出用它补齐。待配对确认且其余前缀收口，在对外开放前仅为缺失项追加一次恢复未知并安装历史。记录恢复尝试的真实写入结果。重复中断只补未完成的义务。
4. [历史切点](../../../../internal/session/historical_cut.go) 排除切过未结算区间的起点，结算后的切点可用。不把后来结论倒灌给更早的子分支。分支按源线程保留祖先的冻结预览，不继承控制和读取授权。


### 7. 保存一次，按来源阅读

- [当前进度拼接](../../../../internal/tool/builtin/process_progress.go) 会逐块转换文字，遇到跨块字符会丢掉后半段。每个流独立保留至多 3 个尚可构成完整 UTF-8 字符的尾字节，到同流下一块后再解码。无效序列或流结束时残缺字符转为安全替代字符，禁止把不同流的半个字符拼接。原始字节数和换行数只按收到的数据统计一次。合并的近期文本以完整字符边界限制在 4096 字节，显示副本继续清理控制序列。输出不驱动权限或生命周期判定。
- 现有两条 reader 从执行开始持续写入同一捕获器。交接不清空缓存，不换读端，不重读文件。观察者订阅前的尾部立即可见。即使退出与最后一块同到也要等两个 reader 完成、各自处理末尾及保存收口。缺少 EOF 仍使用原有排空截止和不确定分类，不伪造完整保存。
- 复用现有捕获与 [配额](../../../specs/session/output-artifacts/spec.md)。内存每流最多 512 KiB，持久化连续前缀每流最多 16 MiB、每调用 32 MiB、每线程 256 MiB、每存储根 1 GiB。接管不释放或再申请预留。真实终态沿用两流固定顺序、EOF、截断说明、保存失败原因与实际 allowance，正文含引用最多 256 KiB。原调用在交接时释放的工具组预算与本地预览不再相互扣减。
- [工具历史](../../../../internal/session/tool_history.go) 保留原 Result，并按原始调用关联独立的完成详情。[产物历史](../../../../internal/session/artifact_history.go) 只索引已确认执行结算的 descriptor。ReadArtifact 仍需显式调用与同线程授权。交接回执、未引用文件、观察到的 ID、恢复未知和祖先只读详情都不授予权限。 在线和回放共享同一来源校验。提交前一次检查两流引用与已知 ID 的冲突。独立结算 Sync 后安装到原历史行和本线程授权表，两者都成功后才允许对外发布。历史回放按结算 seq 生效，禁止较早的 ReadArtifact 使用未来引用。任何安装错误均封锁本实例，不释放写屏障。
- [宿主读取](../../../../internal/app/transcript_queries.go) 统一处理主线、Ctrl+O、/ps 与 [回合审阅](../../../../internal/app/turn_changes.go)。分开呈现模型收到的回执与本地结果。详情游标绑定会话激活、来源线程、调用、结算序号与页面身份，替换或晚到时丢弃过期数据。沿用四页共享上限与私有文件读取校验。输出只进入已有受控正文，清理终端控制字符，禁止在 render、错误及诊断里打开文件或输出原文。 [活动详情](../../../../internal/app/transcript_owner.go) 选取实际结算的保存状态与描述符，保留原回执文本，不根据空的交接元数据重算预览。用户可在详情看到可用的本线程 artifact ID，再按需提供给模型。

## Risks / Trade-offs

- **观察到不一致的工作区** → 允许一条后台命令与只读探索重叠，显示运行中提示，屏蔽重叠读取产生的写证据。涉及文件的一致性判断应在结算后重读。
- **模型不知道真实结局** → 固定回执明确不可假设成功或自动重跑。完成通知只送到宿主，用户可以按需在下一次输入提供结果。没有自动产生的请求和费用。
- **等待结算的延迟** → 排空与终止独立执行，显式显示待保存。大输出、流式回复和人工等待不会引入无界队列。对可转与不可转原因作确定性检查。
- **受监督边界有限** → 继续说明平台对脱离进程的约束。持久化没有可复用系统身份，崩溃后的未知结论不能证明工作区未被改动。
- **F11 并行合并** → 当前 F11 方案单独处理受限 stdio 服务，明确不改 process.Owner 和平台命令启动器。以已批准的内置 Exec 身份识别可转对象，禁止按名称或独占属性推断。若另一变更先合入，保留其独立授权和路由，未明确允许重叠的独占能力在调度前等待结算，不能把 MCP 服务或 Hook 当成可控命令。复核共享结果联合、回放、输出授权、目录保留名与宿主装配。同步时保留在途审批、连续滚动与聊天层级的完整场景。

## Migration Plan

1. 以 [任务清单](tasks.md) 的顺序在同一变更内连通执行、契约、回放、激活和交互。首次对外提供时所有生产者与消费者一起生效，不投放空入口、双读器、历史迁移器或开关。无新依赖。只替换必要的当前固定样本。
2. 验证退出竞争、单次配对、保护前缀、故障注入及重启等价。复用原生双协议集成和 [Linux 验收](../../../../docs/testing.md#linux-前台命令验收)，分别记录 macOS 原生终端、Linux 两种架构原生沙箱与其他平台仅编译的证据。脚本净增长目标为零。执行分支检查、严格 OpenSpec、make verify 与 make smoke。不能以本次方案基线代替功能验收。
3. 回退前关闭活动实例并确认清理完成。未产生新记录时可回退整组代码。旧程序无法识别新的日志事实，必须保留原始日志并使用能读该契约的构建继续。不得截断、改写会话或用兼容分支绕过回放。
