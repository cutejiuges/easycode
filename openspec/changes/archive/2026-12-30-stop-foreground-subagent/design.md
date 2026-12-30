## Context

动机和范围见[提案](proposal.md)。本次核对基线为 `7fdf0a17`。指定的实施计划与本工作树逐字节一致。[实施计划](../../../../docs/roadmap/feature-development-plan.md#中期候选与进入条件)第 17 项把任务管理、后台驻留、通知和协作放在 F14 下。[P7 目标](../../../../docs/roadmap/product-roadmap.md#11-p7subagent)还包括列表、等待、单项中断、继承与独立恢复。F14b 是本提案对其中单项控制的命名。

| 候选 | 当前已经具备 | 还需解决的问题与取舍 |
| --- | --- | --- |
| 单项中断 | F13 的独立子连接、凭据和超时，F14a 的两个活动位置、逐项进度与原序交付 | 当前只能中断父回合。已有取消结论、终端操作和资源释放路径均可复用，能用一次真实双项调用验证，优先推进 |
| 后台驻留与完成通知 | F12 可把一个已批准的命令转入后台，父模型只收一次交接回执 | 子代理的结论是父模型需要的正文。跨回合须先确定谁接管子预算、何时允许工作区变更、通知怎样进入两个协议的历史及如何恢复未投递结果。沿用命令回执不能解决这些问题 |
| 跟进、上下文继承与协作 | 已有私有子日志和独立身份 | 当前子日志仅允许一个回合，首输入是唯一显式任务。开放多轮还要界定继承内容、权限、保留期限与接管资格，另行评审 |

[能力清单](../../../../docs/roadmap/capability-status.md)也记录了远程 MCP、平台执行和发布方面的缺口。当前计划将它们独立排期，本次不改变相关平台门禁。没有发现与本次同名或已承担单项停止的活动 change。

### 两个参考工程

只读核对本地 Claude Code 2.1.88 还原源码 `a8a678cb62`，下表路径相对 `restored-src/src`。Codex 为 `f8cc658d46`，路径相对 `codex-rs`。以下是对应代码路径的观察，部分路径受功能开关控制。

| 可核查的行为 | EasyCode 的选择 |
| --- | --- |
| Claude Code 的 `components/tasks/BackgroundTasksDialog.tsx` 122–125、223–274、309–310、325–379 与 `components/tasks/AsyncAgentDetailDialog.tsx` 64–84、159–170 通过同一任务 ID 停止。列表按索引选取，详情按 ID 保持。目标移除会退回列表或关闭对话框 | 沿用两处一致的 `x` 和就近提示。在 EasyCode 前台转录中增加默认继续的确认。列表刷新后按调用保持选择，原项结束仍可查看冻结结果 |
| Claude Code 的 `tasks/LocalAgentTask/LocalAgentTask.tsx` 281–303、339–348、412–455 只从运行态进入停止、完成或失败，停止时立即标记 killed 并撤掉控制器。后台 `tools/AgentTool/agentToolUtils.ts` 639–669 在中止通知中可带部分成果 | 借鉴一次性取得控制权。保留 EasyCode 先回执、后按持久结论交付的顺序。取消只交付原固定预览，不转发未完成的子消息 |
| Claude Code 的 `utils/abortController.ts` 55–98 提供父到子的单向传播。`tools/AgentTool/runAgent.ts` 520–528、808–844 的同步分支默认沿用父控制器，结束时集中清理。`tools/AgentTool/AgentTool.tsx` 1127–1166 的同步中断向上抛出 | 区分同步和后台两条路径。本项目沿用每项已有的独立期限上下文，取消不会向上变成父执行错误。回收仍由原执行者负责 |
| Codex 的 `tui/src/app/agent_picker.rs` 191–210、362–380 用根线程、请求 ID 和行身份抵御过期刷新。`tui/src/app/agents_overview_view.rs` 1135–1144 只对活动行发起停止，`tui/src/app/agents_overview.rs` 1876–1932 还会查询活动回合 | 复核挂载、列表、调用和回合。当前启动事件就能提供身份，无须从历史寻找可替代目标，历史详情不提供控制权 |
| Codex 的 `app-server/src/request_processors/turn_processor.rs` 1773–1859 同时核对监听器与执行中的回合，按目标登记等待。`app-server/src/request_processors/turn_interrupt_tests.rs` 184–275 特意延迟 A 的终态到 B 发起中断之后 | 在 EasyCode 控制循环核对直接父回合，在执行树核对真实占位。按请求和原目标分派回执，验收时让前一项的回执和查询跨过下一项的选择 |
| Codex 的 `core/src/agent/control/interrupt.rs` 17–71 拒绝根与调用者自身，V3 在确认期间保留工作线程。`core/src/session/worker_stop.rs` 20–48、73–85 在外部停止路径等待名额释放，`core/src/session/sampling_interrupt.rs` 33–65、78–119 在同一锁下核对采样与中断 | 区分操作资格与名额。EasyCode 的控制回执只确认请求已发出，父调度屏障负责等待真实退出。直接父子限制来自本项目单层模型。锁内只处理有界状态，取消、输出与清理均在锁外 |

### 本次复审发现的约束

1. [通用准入](../../../../internal/runtime/input_selection.go)在父日志确认并安装历史后发布启动事件，随后[委派准入](../../../../internal/runtime/agent_batch.go)才确认名额。若直接在后者附加取消函数，用户第一次看到可操作项时可能尚未登记。
2. [子执行](../../../../internal/runtime/agent_run.go)先取得终态，再写凭据、通知和关闭。等到 `Reservation.Finish` 才禁止停止会把正在清理的子操作算成仍在执行。后项的真实完成也可能远早于父工具结果。
3. [进度窗口](../../../../internal/runtime/agent_progress.go)允许丢失或重试。[主线投影](../../../../internal/tui/transcript_live.go)在前项终态到达时清掉后一项的等待提示。此时[状态文案](../../../../internal/tui/agent_view.go)可能回到 Working。后项仍须保持不可停止。
4. [活动摘要](../../../../internal/tool/presentation.go)会规整空白并截短。[协议校验](../../../../internal/protocol/tool_activity.go)限制摘要为 160 个 Unicode 码点。[详情原输入](../../../../internal/app/transcript_queries.go)返回的是任务正文。仅靠这些字段无法从摘要还原 256 字节的原始 description。采用 D1 的序号和既有详情。
5. [外部响应编码](../../../../internal/headless/stream_event.go)当前只用错误码与固定文案验证拒绝。仅在内部错误表追加枚举就会让已有外部命令也能通过新拒绝码的校验。D3 将错误限定在命令上。
6. [运行时装配](../../../../internal/runtime/runtime.go)只在启用 AgentHost 时构造执行树。[宿主控制流](../../../../internal/runtime/session.go)在界面退出时可丢弃向界面的转发。无树、正在关闭及已退役都需要明确结束请求，不能依赖界面一定会收到回执。

## Goals / Non-Goals

**设计目标**

- 停止的唯一作用对象是一次已确认的子执行。用户可在有任务排队、进度丢失或同伴先后完成的情况下辨认目标并获得准确反馈。
- 复用一条宿主控制流、一棵执行树、一个父提交者和原生配对路径。新增状态与至多两项实时委派有关，历史长度不影响单次控制成本。
- 将命令接纳、子终态写入、资源关闭、父交付分开验证。任何一个阶段都不能据前一阶段推断成功。

**边界**

- 单次停止不封禁某个角色、提示词或后续新调用。保留单层只读、每轮四次准入、同批最多两项、每项 120 秒和既有预算。无新设置、计费承诺、撤销远端请求保证或新权限。
- 已有运行中会话的生命周期负责所有工作，不增加后台队列、轮询、控制订阅、Session 记录、专用任务索引或持久面板状态。

## Decisions

### D1 在 Ctrl+O 核对一个明确的目标

[转录规格](specs/tui/tool-transcript/spec.md)规定交互。以下为拟议的无色示意。主线按原序展示，Ctrl+O 的列表沿用从新到旧的方向。序号表示本轮委派准入顺序。

```text
Transcript
> #2 Explore   Working    Trace configuration
  #1 Explore   Reading    Trace configuration
x Stop agent    Enter Details    Esc Back

Stop #2 Explore?
Trace configuration
Only this agent will receive a stop request.
› Keep running      Stop agent
←/→ choose · Enter · ↑/↓ read · Esc
```

- 普通聊天沿用 [Ctrl+O](../../../../internal/tui/chat_keys.go) 与现有折叠定位。单项运行也能发现入口，双项共用已有提示。选中项能操作时在列表或详情底部提示 `x`。[完整帮助](../../../../internal/tui/help_view.go)在 Reading 组解释适用范围和 Ctrl+C 的区别。增加独立列表会重复分页、选择、进度和详情核验，`/tasks` 与 `/ps` 也各有不同的事实来源。
- [工具输入](../../../../internal/tool/agent.go)允许至多 256 字节的原始简述。确认框只使用可靠启动中的现有 `Summary`，按[安全终端文本](../../../../internal/tui/approval_view.go)处理，保留已有截断标记。上下方向键和翻页滚动该摘要。允许从[详情](../../../../internal/tui/transcript_browser_view.go)先读原任务再按 `x`。不扩大事件、读取子日志、额外分页或把任务正文塞进确认页。
- 在当前父回合按 Agent 的可靠启动事件顺序分配 #1 至 #4。跨采样、翻页和前后两批保持序号，同一回合的第二批不能重新从 #1 开始。主线、列表、详情和确认读取同一序号。即使两个简述规整或截断后相同，也能按序号区分。序号仅供显示，恢复时不重建。标题和按钮占独立行，模型给出的文本不能占用决定或提示的位置。
- 只在原转录浏览层接管未修饰、未粘贴的单个小写 `x`。沿用[后台命令确认](../../../../internal/tui/command_view.go)的选择符、默认继续和左右移动。只共享两项选择的纯排版，保留前台委派自己的目标和状态。默认回车或 Esc 回到原列表或详情。提交后也在原处显示状态，保持调用、正文来源与阅读位置。Ctrl+O 关闭浏览，Ctrl+C 沿用父中断。普通聊天的 `x`、Ctrl+B、/ps 和 /tasks 不变。

### D2 只接受用户确实看见的选择

复用 [terminalFrame](../../../../internal/tui/terminal_frame.go) 与[实际写入确认](../../../../internal/tui/model_presentation.go)。渲染和按键共用同一可见性判定。只在转录焦点且实际尺寸足够时发布可操作帧，确认期间固定显示角色、序号、影响、两个决定和退出键。摘要可滚动。空间不足只允许安全返回和原有父中断。

1. **定位。** [聊天作用域](../../../../internal/tui/chat_scope.go)有效且与当前回合一致，当前页与查询归属本线程，选中项为同回合 Agent 调用。用 `InvocationID` 找到可靠[启动事件](../../../../internal/runtime/tool_activity.go)绑定的子线程。历史项只提供已提交的调用身份和展示内容，不能要求它携带仅启动事件才有的 `AgentChild`。角色与摘要用于展示。列表换页、定位失败、旧查询或详情来源不确定时暂停操作。
2. **确认。** 在帧的可比较布局中加入挂载代次、目标、所选游标、列表或详情来源、确认层、决定和可见区域。身份、决定或页面变化推进 epoch，A→B→A 也不能复用 A 的旧回执。只接受匹配当前代次与 epoch 的已写完帧。分别在打开、从默认继续切到停止、肯定回车时核对。合帧、缺标记、短写和未输出的新选择均不能解锁。纯统计变化不重置决定，布局变动仍须等真实画面。内部终端标记只带现有序号。
3. **失效。** 复用[焦点优先级](../../../../internal/tui/chat_focus.go)。缩放、失焦、恢复、粘贴（含空粘贴）、目标变化、父停止及问卷、授权或审批抢占均撤销肯定选择。在[根更新](../../../../internal/tui/terminal_frame.go)分派前检查上次显示的确认与当前焦点。当原确认已失效但替代层尚未写完时，消费原确认的选择、回车和返回按键，不能转交新层、保留到下一帧或越过现有审批保护。新层已显示后恢复原分派。确认期间在[指针分派](../../../../internal/tui/terminal_mouse.go)隔离下层点击与滚动。
4. **更新。** 在[现有实时活动](../../../../internal/tui/transcript_live.go)上按项保存控制状态，确认框只持有一个冻结目标。列表、详情、[主线](../../../../internal/tui/tool_presenter.go)共用同一状态判定。列表和详情查询可先于可靠事件返回，带结果的已核验行立即禁止操作，不能拿旧的运行态覆盖它。若只有查询提示已准入，继续等待可靠启动身份。改变控制状态时同步刷新已缓存主线行。将临时提示与 `ToolActivityPayload.Status` 分开存放，以免 `hasToolResult` 将停止请求识别成工具终态，或 `liveAgentPair` 提前清除同伴等待提示。

**焦点输入。** 当前 Bubble Tea 仅在焦点报告恰好位于读取末尾时识别它。真实终端可以把失焦和回车一次交给应用。由[既有终端读取器](../../../../internal/app/terminal_input_unix.go)在完整报告处结束本次读取，后续按键仍在原描述符等待，保持原取消路径。分片等待仍用原时限，不自行发布按键或解析粘贴内容。失焦期间绘制的下层画面不解除旧按键隔离，恢复后须等新画面。

以下按优先级从高到低取首个适用的状态。进入等待或明确失效后，普通进度只可补充有效统计。控制失败的提示独立于执行状态，不能覆盖已知结果。

| 已知事实 | 界面与动作 |
| --- | --- |
| 对应父结果已确认 | 使用实际终态，清除本项关联。终态事件按原调用匹配，不要求它重复携带子 ID |
| 父失败且无工具结论、控制输出中断或宿主退役 | 清理确认和请求。仍显示的未结项提示 已有的 `Result not confirmed`，不生成 `outcome_uncertain` 或写入记录 |
| 已收到有效等待快照 | 有前项时显示 `Waiting to deliver`，撤下等待原因后显示 `Awaiting result`，两者都不可操作 |
| 原目标收到 `subagent_mismatch` | 显示 `Stop unavailable`，等待真实交付。不解释为已成功、已取消或仍在运行 |
| 目标请求已接纳或尚在投递 | 分别显示 `Stop requested` 或 `Requesting stop`，本项不再提供动作。同伴独立 |
| 仍具备当前调用身份且未见结束 | 根据真实进度显示准备、读取或运行。仅此状态结合可见性和焦点开放动作 |

明确未投递时只清除该项对应的在途标记，给出固定提示。其他拒绝按原原因反馈，父回合失效、关闭或封锁时立即禁用该父回合的操作。重复回执不得撤销已经接纳的请求。只允许仍满足最后一行条件的目标从默认选项重新确认，禁止自动重发。

### D3 一条交互命令，两个核对位置

[输入控制规格](specs/runtime/input-control/spec.md)定义准入。沿用分层依赖，TUI 不导入 Runtime，执行树只依赖标准库和 `domain`。

```text
Ctrl+O  x  Right  Enter
  --> ChatSession.submitInteractive
  --> AgentLoop (host, session, parent, turn, request)
  --> Tree (invocation, child, active reservation)
  --> cancel selected child

AgentLoop  --> correlated command result  --> TUI
child      --> existing ordered collector --> parent result --> TUI
```

| 数据 | 核对方式 |
| --- | --- |
| 宿主资格 | [交互提交](../../../../internal/runtime/session.go)经 [AgentLoop.submitRequest](../../../../internal/runtime/agent_loop.go) 的当前实例检查，要求非空且与 `interactiveStopped` 相同的宿主停止信号，并携带本次提交的取消信号。普通 Submit、一次性宿主和外部 JSONL 无此资格。无需 Shell 观察订阅或新激活令牌 |
| 请求 | [Command](../../../../internal/protocol/command.go) 增加 `stop_foreground_subagent` 和可比较的专属值目标。独立构造、严格取值与校验，其他 kind 必须持有零目标，在提前返回的 Hook 和 MCP 分支前也要检查。目标内只用一份父回合 ID 与本地 UUIDv7 调用 ID，拒绝夹带旧字段，不接受 Provider call ID。内部命令不增加 JSON 格式 |
| 父身份 | [命令分派](../../../../internal/runtime/agent_loop_command.go)先走原去重、关闭与交接分支。复用当前宿主接纳检查，核对活动回合、会话及直接父线程。普通分支的当前线程可能不同于根线程。只在父仍可执行时访问执行树 |
| 调用和子线程 | [执行树](../../../../internal/subagent/control.go)在至多两个活动位置中核对同一份已确认保留的两项身份、可停止性和期限。仅当提交者尚未撤销请求时才取走这一项的取消函数 |
| 回执 | [CommandResult](../../../../internal/protocol/control.go)扩充封闭 kind 清单和接纳映射，沿用 `accepted` 与 `stopping`。保留命令种类及请求 ID，不含输入 ID、压缩 ID、子正文或工具结果。接纳和拒绝均经现有有序通道结束该请求，不占用父输入的关联身份 |

**回执边界。** 在 [ChatSession](../../../../internal/runtime/session.go)提供仅接收操作上下文、请求 ID 和强类型目标的小方法。TUI 在已有交互会话上以小接口识别，要求控制输出、查询、作用域和终端写完确认均可用。每次显式提交使用专属前缀和本挂载内不复用的递增序号组成请求 ID，不能只用本轮 #1、#2。在[有序回执分派](../../../../internal/tui/chat_control.go)按命令种类和请求 ID 找到原项，再核对挂载、父回合及原目标。两个目标可分别有一个在途请求。

通过[宿主操作](../../../../internal/tui/operation.go)捕获原宿主与冻结值。[挂载代次](../../../../internal/tui/chat_shell.go)隔离旧回调，关闭浏览不撤回已提交命令。方法返回有效 `CommandResult` 时，接纳或拒绝已进入有序流，不能再派发本地结果。确定未投递或接纳前已撤销且无控制回执时，才本地清掉仍匹配的在途项。等待结束却无法确认是否接纳时，按控制中断处理，不能开放重试。无论是否匹配，[控制流](../../../../internal/tui/model.go)均继续读取。输出关闭、父终态或宿主退役清理在途状态。退出后由 `dispatchOutputs` 继续排空。控制回执不等待子连接关闭，但受既有可靠通道背压约束。集成验证须独立消费 `Outputs`，不能在唯一消费者中同步等待提交返回。

**决定顺序。** 以下按首次命中处理。已送入控制循环的命令沿用原登记顺序。提交者撤销与宿主退役按 `acceptInteractiveControl` 核对，最终取走控制权前再检查一次。

| 检查 | 结果 |
| --- | --- |
| 形状非法或未绑定交互宿主 | 提交入口拒绝，无控制项 |
| 请求仍在途或仍在近期账本 | `duplicate_request`，不结束另一个同 ID 请求。淘汰后仍须核对实际目标资格 |
| 正在关闭或排空、交接许可占用 | 分别为 `session_closing`、`session_busy`。宿主已退役时不转递给新实例 |
| 当前提交者已撤销或宿主已停止 | 前者返回 `CodeUserCancelled`，完成登记清理且无控制项。后者拒绝为 `session_closing` |
| 已封锁、无已发布的父回合或父已开始停止 | 执行失效为 `session_failed`。回合缺失、已见终态、`stopping` 或 worker 已请求取消为 `no_active_turn` |
| 会话、直接父线程、父回合任一不匹配 | `turn_mismatch` |
| 缺少执行树或同轮没有匹配的可停项 | `subagent_mismatch` 和固定文案 `foreground subagent is no longer available to stop`。若最后核对时提交已撤销、宿主已关闭或执行已封锁，优先按其实际原因返回 |
| 匹配且首次取得控制权 | 锁外发出单项取消，按原请求发布一次已备好的回执 |

**拒绝码与外部协议。** 在协议层让命令种类参与拒绝校验，由内部结果验证与[外部编码](../../../../internal/headless/stream_event.go)复用，保持现有合法组合。新码只允许配本命令，其他命令即使复制正确文案也须拒绝。沿用 [stream-json 映射](../../../../internal/headless/stream_commands.go)，禁止把本命令直接映射为 `turn.stop`。内部丢弃项仍仅允许原来的关闭与失败原因。外部 `input.discarded` 也要拒绝夹带该新码，其余外部校验范围不变。固定外部 fixture 不变。

复用 `stop_turn` 会触发父取消、队列返还与 Interrupt 观察，直接从按键调用子连接的 Close 又会绕过控制循环。单独的内部命令避开这两条路径，不新增可执行模型工具或控制事件。

### D4 复用两项保留，不增加任务注册表

[执行规格](specs/runtime/foreground-subagent/spec.md)分别规定控制资格与资源所有权。每项已经有独立的期限上下文和取消函数。将现有函数绑定在本次保留上，无需常驻控制协程、每次等待协程或全局映射。

1. **登记。** [通用准入](../../../../internal/runtime/input_selection.go)继续写入父 `tool_execution_started`、核对序号与摘要并[安装历史](../../../../internal/app/transcript_owner.go)。仅将 Agent 的启动通知移至 [admitAgent](../../../../internal/runtime/agent_batch.go) 的名额确认之后。其余工具保持原位。由 Runtime 传入核验过的调用 ID、本项既有取消函数和完成信号，复用保留中的子 ID。不得在树中保存 Context、宿主或工具对象。在开放控制前构造并校验[启动事件](../../../../internal/runtime/tool_activity.go)，失败须显式返回，不能沿用当前忽略构造错误的分支。已持久准入但投影失败时仍计数，不开放控制，走原封锁与取消收尾。
2. **接纳。** 在取走控制权前构造并校验接受结果与控制项。在树的短临界区核对保留仍在原位置、已确认、调用和子 ID 均匹配，且未撤销、未结束、未到单调期限。使用已有只读信号非阻塞检查本项结束、批次封锁、提交者取消及宿主关闭，覆盖等待树锁的间隙。只传入本次判定所需的值与信号，不把宿主逻辑、协议错误或用户回调传进树。通过后一次取走原取消函数，该次检查决定接纳。未取得时由控制循环区分提交取消、关闭、封锁与目标失效。锁外立即取消，再通过 `emitResultItem` 发布确定回执并完成请求登记。
3. **生效。** 取消函数被取走后不可再次取得。生效点是本项上下文实际进入取消，早于成功回执。取走与生效之间若另一个动作已获准入，仍尊重原准入结果。[采样扣账](../../../../internal/runtime/sample_stream.go)沿用 `Charge` 的额度和上下文检查。不可因控制入口消失使扣账返回预算失败。已扣预留不退，只有已确认采样才补差。[读批](../../../../internal/runtime/readonly_batch.go)已获准入的工作携原上下文派发并收束，未准入的位置按原规则配对。不得取消批次 `execution`、父提交 `commit`、同伴或父 worker，不改变表示致命封锁的 `Blocked`。
4. **退出控制。** 在[私有写入](../../../../internal/runtime/agent_run.go)的 `agentRun.AppendBatch` 中，`AgentTrace.Accept` 核验到终态后立即在同一树锁下撤销资格，再返回写入结果。锁外完成写入与核验，锁内只撤销本项资格。未形成终态的启动失败在作出决定后、执行延迟回收前撤销。与请求并发时按该保留的取走或撤销先后决定回执，任何回执都不能改写已接收的终态。失去资格不等于 `Finish` 或 `Release`。
5. **回收。** [发布方](../../../../internal/session/agent_store.go)和[打开方](../../../../internal/app/agent.go)在交接前各自负责回滚。取消与交接相遇时，成功移交的句柄由子执行方接收并关闭。已有 `interruptOnCancel` 协调正常关闭与主动中断，阻塞时仍须等待同一完成信号。读取、连接、产物和 writer 全部退出后才 `Finish`，收集者等所有执行者退出才归还名额。每项完成清理后即释放自己的期限计时器，无需等父写入或同伴结束。读批收到捕获器关闭错误时先封锁父提交，再归还其余捕获器。任何旧保留或迟到请求不能访问复用槽。

**两次准入之间的停止。** A 已持久准入，B 尚未确认时停止 A，只取消 A 的上下文，B 仍使用自己的期限。B 确认时 A 仍占位，仍可完成两份预算分配。等整批准入结束才开始派发。A 的执行者按取消收尾，不能为了释放它而跳过第二项准入、改变配对区间或借出 A 的份额。若此时父也被中断，仍按父取消对整批和后缀的既有规则处理。

### D5 结论仍由子写入和父配对决定

[父回合规格](specs/runtime/chat-turn/spec.md)保留一个父提交者。若在控制回执处合成结果，已交给 [writer](../../../../internal/session/writer.go) 的终答仍可能成功，造成父子日志冲突。[候选提交](../../../../internal/runtime/sample_commit.go)继续使用子上下文。以成功入队对应的最后一次取消检查为写入接收点，已接收则等待 Sync、回执与安装。已接收的失败终态保留其冻结原因。写入中断、确认不明或安装失败涉及执行封锁时，优先按原故障规则处理。下表只描述可确认的正常收尾。

| 停止实际生效时的进度 | 子执行与观察 | 父调用收到的事实 |
| --- | --- | --- |
| 父已准入，子首输入尚未接收 | 只清理已打开资源，未启动子回合，不触发启停观察 | `subagent_cancelled`，无凭据，不推算用量 |
| 首输入写入已接收 | 等待写入确定。确认后视为已启动。[启动观察](../../../../internal/runtime/turn.go)只在原点按当时上下文和授权判定，已取消时不补跑脚本 | 若取消胜出，按已启动结算，产生一份含真实统计的取消凭据 |
| 采样或读取中 | 不再准入新操作，撤销尚可撤回的候选。已接收的读取组按实际位置完成配对，保持已扣额度。子回合收尾后写入一次 `subagent_finished` | 取消胜出时为 `ResultCancelled`，按[原编解码](../../../../internal/tool/agent_result.go)返回 `Subagent did not complete (subagent_cancelled)`，不含部分正文 |
| 子终答写入已接收 | 不撤回已接收写入。终态确认后收回控制资格，继续完成凭据与关闭 | 已确认的终答按原规则提取，保留真实结论。已成立的独立超时或其他失败同样不改判 |
| 子执行已结束，仍在关闭或等待父交付 | 拒绝新请求。只有符合原条件的后项能发出可丢弃的等待快照 | 等待不会提前公布成功或取消，只有可靠父工具结果使调用定案 |

**原因和观察。** [子执行](../../../../internal/runtime/agent_run.go)按已确立的取消来源分类，不能根据是否收到控制回执倒推。独立超时在首输入确认前为 `subagent_start_failed`，已启动后为 `subagent_timeout`。已成立的主动取消为 `subagent_cancelled`。保持[观察授权与时限](../../../../internal/runtime/hook_observers.go)，仅在完成凭据写入确认后按真实状态观察一次 `SubagentStop`。取消对应 `cancelled`，不额外触发父 Interrupt 或撤销父后台任务。

**顺序与预算。** [收集者](../../../../internal/runtime/agent_batch.go)按已就绪的连续前缀提交，后项先结束也要等前项。无凭据时走普通结果预算，有凭据时核验冻结份额。正常完成的单项取消作为业务结果，`executeAgents` 仅将父上下文的取消传给[调度器](../../../../internal/runtime/tool_scheduler.go)。整批清理且成功结算后才允许下一个区间准入。若父取消，仍按已处理区间保留事实并取消未启动的后缀。提交或清理不确定走现有致命封锁，终止同伴并保留可核验前缀。即使只剩一项或两项均被定向停止，也不把这一事实升级为父取消。

**进度。** 成功回执不调用 [cancelActiveTurn](../../../../internal/runtime/agent_loop_worker.go)，也不调用进度窗口的 `finish`。后者会清掉同伴正在重试的等待快照。停止 A 后保留 B 的等待重试。B 在首输入前被取消时没有凭据，不产生等待快照。父实际交付、父取消、故障与回合结束仍按原边界撤掉进度。

**续轮与恢复。** [父原生提交](../../../../internal/runtime/tool_output.go)继续按整组一次配对，Messages 使用原 `tool_use_id`，Responses 使用原 `call_id`。队列只在父安全点处理。控制意图不改变工具目录和稳定提示，不进入模型、Session 或诊断正文。[结算核验](../../../../internal/session/agent.go)和[顺序校验](../../../../internal/session/agent_order.go)已经接受上述结论。崩溃后由[原恢复流程](../../../../internal/app/agent_recovery.go)先持有租约、核验所有缺口，再决定是否可补交。有完整凭据则依凭据恢复，已准入且确认缺证则为 `outcome_uncertain`，忙碌或损坏时不改父日志。控制回执不作恢复依据，恢复不执行子任务或重放 Hook。父已交付的无凭据取消仍是有效的在线事实。若仅子日志存在取消终态而未写出完成凭据，且父结果缺失，恢复不能从终态猜出同样的在线结算。未配对的中断组在[补偿](../../../../internal/runtime/tool_recovery.go)后以失败收尾，不自动重启父采样。

## Risks / Trade-offs

- [进度丢失会留下过时的操作提示] → 保留从启动即可操作的体验。每次都在 Runtime 核对目标，收到终态或明确失效后移除动作。禁止为此新增可靠进度队列。
- [窄窗、刷新合帧和同名简述可能导致误停] → 保持序号、已显示的确认目标和调用身份一致。空间不足时仍可返回查看详情，不能确认停止。
- [停止已接纳但短时间仍无结论] → 在原项保留请求状态，允许查看另一项、继续排队或按原规则中断父回合。禁止把控制回执当作关闭完成信号。
- [测试代价与平台差异] → 现有脚本用量 4930/4933 行。复用既有 Go 测试和离线宿主，新增手工 PTY 验收步骤，不扩脚本预算。原生 macOS 终端结果仅覆盖实测平台。

## Migration Plan

实施时将命令、执行树、宿主与终端消费者一并交付。沿用现有 Session 记录和工具结果，无格式迁移、兼容读取、运行期开关或新增配置。若需回退，先让运行中的会话按既有关闭流程释放资源，再整体撤回此功能。已确认结果可按相同契约读取，未完成项仍以磁盘证据为准。
