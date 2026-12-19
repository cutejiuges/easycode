## Context

分析基线为 `main@3261c7c`。参见[提案](proposal.md)、[交互规格](specs/tui/basic-chat/spec.md)和[转录规格](specs/tui/tool-transcript/spec.md)。本节列出静态检查发现的路径，竞态场景需在实施时用确定性屏障验证。

| 边界 | 当前事实与设计约束 |
|---|---|
| 装配 | [assembleChatModel](../../../../internal/app/app.go) 将同一 `ctx` 传给 `StartInteractive` 和 `NewModel`。[初始进入](../../../../internal/app/session_picker.go)与[候选装配](../../../../internal/app/picker_executor.go)都有会话寿命。后者另有只负责准备工作的 `ctx`，接受候选时 [activate](../../../../internal/app/picker_owner.go) 会取消本次准备 |
| 投递 | [Model](../../../../internal/tui/model.go) 是值模型，`Init`、`Update` 返回的 `tea.Cmd` 可延迟、并发执行或永不执行。[外壳](../../../../internal/tui/chat_shell.go)在消息返回时检查挂载代次，包括嵌套批次，不能阻止旧命令在资源关闭后才开始 |
| 控制 | [ChatSession](../../../../internal/runtime/session.go) 为 Append、Retract 等生成请求 ID。`Append` 还会先准备输入。[submitRequest](../../../../internal/runtime/agent_loop.go) 交付后等待确定应答，部分命令在专属提交点检查取消。[队列](../../../../internal/runtime/input_queue.go)区分 starting 和 queued，[worker](../../../../internal/runtime/agent_loop_worker.go)按请求关联回合事件 |
| 查询 | [主线](../../../../internal/tui/transcript_state.go)、[详情](../../../../internal/tui/transcript_browser.go)、[补读](../../../../internal/tui/transcript_hydration.go)使用不同的 Context 来源。[压缩完成](../../../../internal/tui/context.go)只推进主线代次。旧补读可能因代次不匹配提前返回，留下 `hydrating`，使新页面无法补读 `receiveMainTranscript` 使用最后提交序号检查包括最新页在内的全部回复，读取失败只写错误，可能留下旧交接画面 |
| 退出 | [chatShutdown.finish](../../../../internal/app/chat_shutdown.go) 先取消会话并关闭控制器，再释放借用资源。[历史查询端口](../../../../internal/app/transcript_owner.go)已拥有其收到的读操作，仍需覆盖尚未进入该端口的命令及其他交互调用 |

## Goals / Non-Goals

**目标**

- 将会话寿命、短操作的执行期、UI 等待回执的时间和 Runtime 已接纳工作的寿命分开。每次交付能说明何时可以撤销，何时只能等待事实。
- 兼顾延迟命令、无消费者退出、同一线程重新挂载和候选失败。关闭完成后不再有交互操作借用资源。

**边界**

- 沿用已归档 G11 的唯一关闭方与 G08 的显式读取取消。保持 `ChatSession`、`AgentLoop`、Provider 请求、Session 记录和 headless 路径不变。内部装配签名一次性替换，无旧构造器或隐式默认入口。
- 本项负责执行期、身份、交付结算和失效时点，包括必须在两次控制消息之间生效的取消。仅为这些路径调整现有状态及按键处理。[G14](../2026-12-19-separate-tui-interaction-models/design.md) 在此基础上搬迁写入者、决定缓存内容有效性和焦点路由。典型交界是 G14 决定某内容已过期，调用 G13 的替换动作使旧请求和回执失效。

## Decisions

### 1. 把完成责任留在宿主

在 `tui` 声明单方法消费方接口 `OperationSource`，由 `app` 实现。建议形态为 `RunOperation(func(context.Context, context.CancelFunc)) error`。回调同步运行在当前 `tea.Cmd` 的执行栈上。宿主只传本次操作的 Context 与撤销能力，独占操作登记和归还。接口返回错误只表示回调未执行，业务结果与错误仍由闭包按现有消息类型交回。禁止回调启动脱离调用栈的借用或把 Context 放入模型、消息、队列、长期闭包。这样就没有 UI 可以提前调用的完成函数，也无需让 app 解释 `tea.Msg`。

**装配与执行**

1. `NewModel` 的首个参数由 Context 改为该入口，仍为纯内存值构造。`assembleChatModel` 先验证会话寿命，`StartInteractive` 成功后显式启动入口并立即交给 [chatResources](../../../../internal/app/chat_assembly.go)。任一步失败沿用既有回滚，headless 不启动。独立展示可以不发命令，凡确需入口而缺失时，以带身份的交付失败解除本次等待。
2. Bubble Tea 不向命令传递父 Context。启动时从会话 Context 派生操作专用的子 Context，停止入口只持有它的取消函数。每个已启动聊天保留一个可退出的宿主循环，所借出的寿命由 `run(ctx)` 栈持有。单独封闭操作入口不取消 `StartInteractive` 的会话寿命。循环在无缓冲通道向实际执行的调用者交接当前寿命，同时监听父取消、显式停止与 `ChatSession.Done()`。通道只在 app 内使用，唯一发送者退出时关闭以唤醒等待者。没有逐请求的应答通道、命令队列或新 worker。
3. `RunOperation` 对未启动、已关闭或交接通道已关闭的入口直接返回失败。取得寿命后通过短临界区检查关闭状态并登记，关闭端以同一临界区封住新登记。只要先停止，即使已经取得寿命也拒绝登记。登记成功后在锁外派生独立子 Context 并安排延迟清理，保留父值与期限。执行前再次检查寿命与控制器终止信号，实时撤销与目标接纳竞争按第 2、3 节处理。无论提前返回还是正常返回，宿主先取消子操作、再归还登记，均在消息投递之前。
4. 停止由同一幂等入口标记并在锁外取消本会话的操作来源。循环每次提供寿命前复核终止，不能依赖多路选择的随机顺序。父取消或控制器结束也走同一个停止入口。等待只发生在封闭登记之后，循环退出与在途调用归零共同证明完成。锁内不派生 Context、不执行回调、不做通道等待。沿用唯一清理方，不为每次等待创建协程。

**取舍**　提前登记会令永不调度的命令拖住关闭。直接保存返回父 Context 的工厂依然长期捕获寿命。仅桥接 Done 将丢失上游值、期限和已存在的传播测试。复用 picker 的循环会让它在关闭来源时等待自己受理命令。这里保留独立循环的成本，只有同时存在来源和候选时才短暂并存，禁止扩展成通用执行器。

### 2. 只保存身份与可撤销能力

只有在同一宿主内允许主动撤销或替换的命令才需要一次性句柄。它在 `Update` 产生，尚未调度时不占用宿主登记。值模型和命令共享撤销能力，不共享可被更新的 Model。命令捕获端口、不可变参数、请求身份与必要句柄。首次读取由绑定查询时准备的句柄覆盖，避免 `Init` 值接收者写入副本。

| 竞争顺序 | 谁决定结果 | 对 UI 的约束 |
|---|---|---|
| 撤销先于执行或绑定 | 句柄记录已撤销，绑定时拒绝开始。若已进入宿主回调，由回调返回触发清理 | 当前待提交仍须得到一次取消失败，已换代的查询直接忽略。不能因为键盘已请求取消就遗留 pending |
| 回调取得执行权后撤销 | 句柄只发出取消。先检查子 Context，再调用目标，实际接纳由目标的提交点决定 | 不得声称检查 `ctx.Err()` 就能排除同期接纳。控制器已交付的命令等确定答案，禁止用返回后的取消覆盖成功 |
| 结果已确定或目标已替换 | 回调结束清除句柄内的取消引用，宿主独自归还登记。UI 等待有序结果的时间可长于调用 | 旧失败先匹配身份，再决定能否清除等待。已退役操作不能解锁新提交、改写新错误或取消新目标 |

句柄内部只交换有限标志及取消函数，锁外取消。不把本地撤销翻译成 Runtime 的撤回或终态。无预分配 ID 的 Append、Retract、手动压缩沿用原有互斥条件，本地失败必须有具体种类与单调代次。`failSubmission` 的零代次旁路和无身份 `retractFailedMsg` 不再生效。面板交付失败先校验原请求再结束该请求，不复用无身份的提交失败。

### 3. 按操作确定结果来源

| 操作与源码 | 撤销和成功结算 |
|---|---|
| [提交和取回](../../../../internal/tui/input.go)、`submitComposer` | 提交前冻结原文、光标、历史与 rewind 意图。未接纳才恢复，已接纳按 `EntryID` 建预览、按输入状态更新，正式正文等待 committed。取回只有明确请求并获准才合并草稿，失败保留原队列。方法结果不重复投影 |
| `CompactContext`、`CancelCompaction`、`InterruptTurn` | 手动压缩以接纳结果分配的 `CompactionID` 为准。取消调用已明确返回拒绝时，沿用本次 ID 的失败反馈，不能再从有序项重复结算。自动压缩按所属 `TurnID` 停止。`InterruptTurn` 无 Context，保留其按 ID 投递机制，另取独立执行权，禁止沿用已撤销的提交范围 |
| [重命名](../../../../internal/tui/session_title.go)、[工作模式](../../../../internal/tui/work_mode.go)、[计划确认](../../../../internal/tui/plan_review.go) | 保留当前显式撤销键、请求 ID、提交点及回执和快照的顺序。交付后等待控制器结论。批准计划只允许现有请求启动实施，不能借取消重放 |
| 审批、[问卷](../../../../internal/tui/user_questions.go)、[信任](../../../../internal/tui/hooks.go) | 去除独立后台 Context，冻结本次选择与目标。关联 turn、请求及适用的 invocation 或 Hook target。失败仅解锁仍有效且未停止的等待，成功只由匹配的 resolved 或终态收口 |
| [Hook 管理](../../../../internal/tui/hook_review.go) | 保留直接 `HookReceipt` 路径，匹配请求与 Expected 版本。入口失败也必须携带足以结束本次等待的身份，不伪造成功或重复消费有序回执 |
| [状态、缓存与上下文](../../../../internal/tui/panel_query.go)、[任务](../../../../internal/tui/task_progress.go)、[effort](../../../../internal/tui/effort.go) | 接纳与快照分开。只对关联的查询完成局部结算。清除临时反馈不撤回已接纳的设置，不能丢失更高的有效设置修订或新的任务事实 |
| [提醒](../../../../internal/tui/hook_notification.go) | `tea.Tick` 只是本地计时，不登记。真正执行 `NotifyHook` 前检查本次等待仍有效、宿主未退役。沿用 [Hook 契约](../../../specs/tui/hooks/spec.md) 的等待目标与计时起点。已展示和已执行分别判断。即使 `shown` 已置位，活动重置、原等待解除或换代也要撤销未执行命令的句柄，不能在检查前直接返回。进入 [NotifyHook](../../../../internal/runtime/hook_notification.go) 后由 stop 或 loop.done 解除等待，控制器复核通知目标。无新确认协议 |

**接纳与停止**

- [emitResult](../../../../internal/runtime/agent_loop_command.go) 先排入有序项再回复方法调用。UI 可能先处理回执，也可能先收到方法返回。命令成功返回不再派发第二份结果，`RunOperation` 结束不影响已接纳目标的寿命。审批、问卷和信任由匹配事实解除等待，发送失败只解除对应提交锁。直接 Hook 回执保持独立。
- 从 `projectControlItem` 保留 `RequestID` 到开始和失败的匹配点。把 `interruptNext` 收窄为当前尚未接纳请求的显式停止意图。只有 starting 的接纳回执才能把该意图转交给相同 `RequestID` 的合法开始事件。`EntryID` 只跟踪输入，不能据此推算回合。queued、拒绝、交付失败、对应输入返还、启动失败、终止或卸载均清除相应等待。已有回合独立于随后追加的输入。
- 已有活动目标时先固定目标，撤销仍在准备的提交与定向停止是两件事。普通回合及其自动压缩归一到同一个 turn，跨焦点、压缩开始与结束按这个目标去重。独立压缩使用自己的 ID。保留 `compaction_presentation.go` 的已安装事实和清理等待，`CancelCompaction` 返回成功不代表压缩已收尾。停止根动作必须覆盖审批、问卷、信任和异常处理的直达调用点。尚未交付即失败时只撤销本次发送标记，保留真实活动身份及已确认决定，不自动重发。

**查询的两段交付**

[finishQuery](../../../../internal/runtime/agent_loop_command.go) 依次发布接纳和快照，两次 `Update` 之间用户仍可操作。[projectContextResult](../../../../internal/tui/context.go) 当前在接纳时清空 `pendingContext`，而 `handleKey` 仅靠这个字段识别等待。将等待快照的归属留在 `panelQuery`，不能由输入是否仍 pending 推断。

1. `/context` 与 `/cache` 以请求、种类、挂载及可用的 Session/Thread 身份匹配。接纳前取消或拒绝按原稿结算一次，接纳后保留已有历史处理，等待快照时仍允许关闭。关闭、替换、失败、换代或控制流关闭均使旧查询失效，快照只有在相应成功接纳后才能开页。已关闭请求的回执不得重新消费草稿。后到的旧错误不得恢复已被用户编辑的内容。
2. 保持 [状态面板](../../../../internal/tui/session_status.go) 独立的等待、接纳、失败与关闭体验。任务初始查询经 `initialTaskQueryMsg` 异步启动，不能顶掉用户已经打开或关闭的更新请求，也不能把一次过期查询当成空列表。任务更新继续依赖独立的来源序号。
3. `/effort` 的反馈与进程选择修订分开。旧操作携带的更高有效修订仍可更新选择，但不能恢复旧通知、消费新稿或夺取焦点。同修订冲突保持拒绝。`/context` 的操作代次已变时不能显示过期活动信息。不要把清理提示当作取消设置命令。

### 4. 转录读取有独立的替换边界

| 入口 | 新操作的范围 | 何时失效 |
|---|---|---|
| `LoadInitialTranscript(ctx)` | 候选准备方传入显式操作 Context。先验非空和存活，再查线程、首屏与内容，发布前再查取消 | 准备取消或校验失败即拒绝候选。成功沿用 `initialReady`，挂载后不重复读 |
| `Init` 首读、提交刷新和压缩刷新 | 按主线代次与请求的查询上界关联。`Init` 为值接收者，在绑定查询时预留首读撤销句柄，未执行不登记 | 每次替换先失效旧主线和补读，清除旧等待与尝试记录，保留必要的显示交接。绑定、关闭和退出一并撤销 |
| `scheduleHydration` | 主线代次、补读轮次与目标游标。撤销时立即释放 UI 的加载标志 | 新主线、改变阅读窗口、切换详情或重新绑定。旧响应不能清掉新等待，失败沿用有限尝试 |
| `loadTranscriptPage` | 详情代次和完整页键。一次命令内的正文、输入预取、输出共用同一次登记，各次读取前检查取消 | 翻页、选项替换、详情失效、关闭或重绑。缓存命中不创建操作，主线独立刷新不一律取消仍有效的详情 |

**区分最后一次提交、正在请求的上界和已经展示的内容**

- `TranscriptCommitted` 只推进严格递增的提交序号，绑定非零 `Through` 的回复才检查该上限。`commitReasoning` 之前先核对本次提交可接受，避免拒绝旧提交时已经清除预览。请求的代次与上界必须来自同一次发起，不能读取后来更新的字段解释旧回复。
- [CompactionCommitted](../../../../internal/app/compaction_transcript.go) 追加独立的压缩序号，[ListTranscript](../../../../internal/app/transcript_queries.go) 在 `Through=0` 时读取最新可见页。若上一提交为 40、压缩边界为 45，则 45 合法。不得拿 40 拒绝它，也不能把 45 当成一次新样本提交。用实际读取到的页头游标和已确认的 SessionStart 边界决定详情可见范围，不再让旧的非零 `main.sequence` 永久压住新页。最新页为空不能猜序号。保留有限页、主线类型与上下界校验，页面投影不能替代回合或输入的有序事实。
- 复用统一的主线替换动作，分别传入首读、提交和压缩的真实原因。换代同时取消旧主线与补读，重置 `hydrating`、尝试记录和等待投影标志。只在普通提交交接时按原语义剥离已确认的临时展示，压缩不得清掉仍在生成的文本。迟到的回复在清理新句柄前先判定代次。新提交赶在旧补读前到达时，只保留当前有界可见画面，不能层层追加交接副本。
- 当前读取失败、页校验失败或上界错误时，结束该次等待，释放 `handoff` 对后续绘制的遮挡，回到最后可用的已安装页和未结算增量，保留明确失败提示。无已安装页时不伪造成功。禁止自动循环重试。正文补读失败可降级到已验证摘要，不能阻塞下一次刷新。G14 接手缓存及基于内容的失效。

### 5. 清理顺序与交接

1. 来源与候选各自绑定会话寿命。`LoadInitialTranscript(ctx)` 位于准备流程，沿用该流程的等待责任，不再嵌套申请聊天操作。`Accept` 前允许取消准备、回收候选及恢复健康来源。成功接受后来源进入 `shellRetiring`，不再启动新的 UI 工作。窗口消息绕过 `receiveChat` 直接调用 `updateChat`，此时只能更新外壳尺寸，不能让来源触发未经过操作入口的 `FileQueries`。`activate` 先取消准备操作，再关闭来源，最后复核目标并发布。来源清理失败或目标失活必须按既有失败出口回收候选，禁止回装退役来源。已发布创建事实和提示不得丢失。
2. 在唯一 `chatShutdown.finish` 入口停止新登记、取消在途和会话寿命，启动既有文件准备关闭。先让 `session.Shutdown` 解除控制输出背压，按 G11 原预算与升级路径等到控制器结束，再确认交互调用全部完成，之后关闭文件、插件、转录端口、artifact、Provider、writer 及适用的根资源。保留既有 Provider 超时升级例外与首个期限，不另开等待预算。
3. 等待以调用返回为界，不依赖 UI 取走结果。`waitForControl`、`waitFileResult`、`waitPicker` 和提醒计时由原有通道及 owner 结束，不能纳入计数。`FileQueries` 仍由文件工作方管理。`MarkHookExit` 只在现有正常退出点标记。历史读端口继续等待实际读操作。保留最终错误、并发关闭共享结果和租约，超时不得提前释放。
4. 控制器可能先行结束，模型仍显示最后确认信息。此时 `ChatSession.Done()` 切断操作来源，`eventStreamClosedMsg` 使待处理身份失效，按既有标题、计划、模式与压缩规则保留已确认事实，未确认的交付不能被当作拒绝而自动重提。资源关闭方负责最终等待，不能等待用户再次按键。
5. `scopeChatCommand` 和 `receiveChat` 过滤返回消息，包括嵌套批次。成功接受后不得再启动延迟的来源命令。[pickerOwner.Accept](../../../../internal/app/picker_owner.go) 当前只能看到 `offered`，来源资源在 `pickerRun.current`。准备候选时只借出来源操作入口的停止能力，随该次候选保留。锁内仅取得停止能力的稳定副本，不捕获 `pickerRun` 或读取可能已经换代的 `current`。许可和身份核对成功后，在锁外、`Accept` 返回成功前封闭来源入口。与 worker 关闭并发时幂等。没有来源时无需处理。拒绝或取消候选不能封闭来源，不能通过 `candidate.cancel` 误伤目标。此处不等待、关闭会话或释放许可。目标直到 `PickerActivated` 才运行 `Init`。

## Risks / Trade-offs

- [屏障用例误判] → `TestModelQueuesInterruptUntilSubmitIsReady` 当前先按 Esc 才执行命令，假会话忽略已取消 Context。保留原来“接纳成功但尚未展示”的断言，将屏障明确放在完成接纳与 UI 消费之间，另用已有 `TestSkillPreparationCancellationAndStaleResponse` 区分目标未被调用和被调用后才拒绝。不能仅改期望使测试通过。
- [关闭互等] → 用无 UI 消费、已登记未返回、已生成未执行三种状态固定顺序。断言退出信号、最终错误、资源顺序和 lease，禁止用 sleep 证明。
- [身份误判] → 运行时请求、领域线程与 UI 挂载是不同维度。用相同线程重挂、旧错误先后抵达、并发主线和详情验证，禁止依赖 `tea.Batch` 返回次序。

## Migration Plan

1. 先以现有用例固定交付屏障、读取与关闭基线。准备宿主操作来源和命令适配后，将 `NewModel`、生产与测试装配及所有旧 Context 使用点放在同一个可编译迁移单元，包含 Darwin 专用终端测试。不能先删除唯一入口，再依赖未迁移的调用方逐项通过。
2. 接口切换后按提交与停止、阻塞回复、面板、读取和交接分别验证行为。核对 `internal/tui` 无长期 Context、后台兜底和未归属的取消路径。测试替身可以同步借用测试期 Context，但不得靠忽略取消让旧时序通过。
3. 独立验收并记录 [任务](tasks.md)要求的证据，再交给 G14。若发生协议或 Runtime 接纳点变化，停止并重审。回退按完整装配和全部消费者成组恢复，无持久化迁移。
