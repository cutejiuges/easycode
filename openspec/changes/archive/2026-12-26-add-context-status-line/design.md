## Context

动机和范围见[提案](proposal.md)。当前 [QueryStatus](../../../../internal/runtime/status.go) 在一次命令中读取 owner 已安装的窗口和计量、工作模式及 effort。[状态面板](../../../../internal/tui/session_status.go)只在打开时取样，退出后不再显示。输入区的[模式行](../../../../internal/tui/work_mode.go)与[任务清单](../../../../internal/tui/task_progress_view.go)已经共享[高度预算](../../../../internal/tui/chat_space.go)。本方案沿用这些边界。

两个参考工程仅作只读设计依据。以下路径相对各自检出的工程，运行和构建不依赖它们。

| 参考及位置 | 采用的交互原则 | 本地约束 |
| --- | --- | --- |
| Claude Code `a8a678c`，`restored-src/src/components/StatusLine.tsx`、`PromptInput/PromptInputFooter.tsx`、`PromptInput/PromptInputFooterLeftSide.tsx` | 加载时保持高度，忽略失效结果，优先保留当前操作，小屏让出非必要内容 | 该状态组件支持配置外部命令。这里直接用内存数据，不引入脚本、计时防抖或额外常驻行 |
| 同版本的 `TokenWarning.tsx`、`PromptInput/Notifications.tsx` | 在压缩边界后重新判断当前压力，普通提示为重要操作让位 | 基于最新普通窗口，不照搬最后一条消息用量和警告阈值 |
| Codex `f8cc658d46`，`codex-rs/tui/src/bottom_pane/chat_composer/passive_hints.rs`、`bottom_pane/footer.rs` | 分离列宽分配和绘制顺序，按动作可用性选择完整或紧凑文案 | 保持 EasyCode 的模式切换、队列与审阅按键 |
| 同版本的 `chatwidget/status_surfaces.rs`、`chatwidget/tests/status_and_layout.rs` | 组合有独立语义的字段，恢复时不把未知解释成剩余 100% | 分母使用本地有效输入上限，不移植固定基线、累计用量或可配置字段系统 |

## Goals / Non-Goals

**Goals**

- 同一个 owner 对首份和持续状态负责。只增加一次挂载登记及有界的被动更新，既有控制输出仍按原顺序消费。
- 在已提交窗口、当前捕获和下次选择之间保持一致性。允许合并中间展示，不允许把无效时点组合给用户。
- 保持原有输入区高度和键盘所有权。面板负责解释，常驻行供快速判断。

**Non-Goals**

- 不通过观察控制执行、记录审计历史、统计用量或预测草稿的 token 数。不扩充持久化、外部流或模型配置。
- 不增加插件框架、全局状态、轮询、后台发送协程、独立事件消费者、第二套任务查询或新的按键。

## Decisions

### D1 由正式挂载的交互聊天发起一次登记

[协议与准入场景](specs/runtime/session-status/spec.md)区分长寿命观察和单次查询。先查询再订阅会遗漏中间发布，先订阅再查询则要协调两条返回路径。也不能在控制循环 ready 时主动发送，未接管的候选和启动已取消的会话可能没有消费者。

```text
正式挂载                     ChatSession / AgentLoop                有序输出
Init ── 既有读取链 ───────────────────────────────────────────────► 唯一消费者
     └─ 短登记操作 ─────────► 校验身份与首份，接纳时绑定观察
                              ├─ watching 回执 ───────────────────► 等待首份
                              ├─ 完整 A ──────────────────────────► 可用
                              └─ 后续变化 B、C ── 合并待发 ───────► 完整 C
```

- 在 [Model.Init](../../../../internal/tui/model.go) 的同一批命令中启动现有读取链和登记，二者可并发，不依赖谁先被调度。选择器、临时候选、渲染、resize 和恢复焦点不登记。沿用 [chat_shell.go](../../../../internal/tui/chat_shell.go) 的挂载代次封装。登记只需 TUI 侧一个小型会话能力接口和交互宿主的显式入口。
- 通过 [chatOperations](../../../../internal/app/chat_operations.go) 执行短操作。登记调用的取消信号只参与接纳，回调结束会取消短 Context，不能将它保存到观察状态。调用返回只报告交付失败，唯一成功确认来自控制流。
- [AgentLoop](../../../../internal/runtime/agent_loop.go) 复用当前交互宿主的身份核对和关闭检查。预构造回执、首份及关联控制项，接纳前复查取消和宿主寿命。接纳点是 owner 在一次有界状态转换中绑定身份与首份。接纳前取消沿用取消错误，宿主关闭沿用 `session_closing`，无效登记沿用 `invalid_command`。接纳后由原有必达输出路径先送回执再送首份，不与后续刷新合并，也不在锁内发送。无效首份整体拒绝，单独窗口不可用仍能形成合法首份。
- `watch_status` 独用 `watching` disposition，沿用既有 request identity 类型、校验和去重。与 [finishQuery](../../../../internal/runtime/agent_loop_command.go) 的差异是有效观察保留在 outstanding，不在首份后进入 recent。相同 ID 先按重复请求处理，另一 ID 的第二次登记按忙碌拒绝，后者仅完成自己的请求。同 ID 的迟到拒绝不能撤销先前已接纳的观察。唯一观察占一个实例内身份槽，不计入输入容量、活动操作和交接繁忙条件。
- [交接许可](../../../../internal/runtime/resume_permit.go)允许这一纯读命令。来源在选择期间继续消费原流，交接失败沿用，成功时原挂载失效，目标正式挂载后重新登记。退出、宿主脱离或进入退役时由原 owner 完成身份、释放待发值，沿用 [dispatchOutputs](../../../../internal/runtime/session.go) 的停止投递和排空机制。不依赖一个最终 idle、反向确认或额外的取消协议。

### D2 单次与持续状态共用一份有界投影

从 [status.go](../../../../internal/runtime/status.go) 提取仅访问 owner 内存的共同投影。单次查询另外投影父线程及累计 usage，保持 `accepted/queried → status_snapshot` 及 `panelQuery` 一次语义。持续推送完整的小型替换值，避免每次携带累计计量、拷贝任务文本或维护跨事件增量拼接状态。

| 位置 | 唯一来源及约束 |
| --- | --- |
| 控制项 | 已接纳观察的 RequestID。类型和 disposition 必须匹配，不以字符串前缀识别 |
| 事件 | `status_updated` 只以当前 SessionID、ThreadID 作为外层目标，沿用稳定编码、类型化构造、严格解码、校验和载荷及完整事件各 32 KiB 上限 |
| 模型、工作模式 | 复用 [statusModelIdentity](../../../../internal/protocol/status.go) 在编码前限制模型标识，使用已确认的普通请求模式，压缩期间不描述摘要实际模式 |
| 活动与选择 | 复用 [effortSnapshot](../../../../internal/runtime/effort_loop.go) 和 [EffortSnapshotPayload](../../../../internal/protocol/effort.go) 的 family、活动、捕获、来源、修订、选定值及 pending，保留内部活动身份约束 |
| 窗口 | `window_available` 与 [StatusWindowPayload](../../../../internal/protocol/status_metrics.go) 一致，可用时才有 window。已发布估算 unknown 与未配置分别编码。窗口失效时整段清空 |
| 任务与操作 | 不进入事件。任务沿用已 Sync 的投影，模式和审阅操作只由原控制确认，取消目标由现有实时活动管理 |

扩展内部命令、事件与关联控制项的封闭集合。禁止给外部 stream-json、一次性宿主或通用提交入口增加别名或转换。更新不保存到 Session、Catalog、回放、诊断或缓存。单个窗口失败可由下一次有效发布恢复，不能撤回已接受的设置。匹配观察的非法数据按现有安全协议错误路径处理，并使该展示失效，其他挂载或请求的结果直接隔离。禁止用最后一次成功数字掩盖失败。

### D3 在完整转换后更新，并保留一个待发值

owner 的实例私有观察状态只需要观察身份、上次完整转换的语义值和至多一份待发送完整更新。沿用 [控制循环](../../../../internal/runtime/agent_loop.go) 有界输出与唯一分发器。每次直接阻塞发送会增加不必要的等待，非阻塞发送失败就丢弃则可能永久丢失最后一个值。

1. 没有观察时跳过相关工作。只在下表中的变化标记需要复核。一次命令、worker 发布或结算及紧接的队列调度完成后，在下一次等待前统一取值。不要在通用回执函数里取样，手动压缩确认可能早于活动对象安装，批准 Plan 还会同时改变模式并启动输入。
2. 对窗口和设置按语义比较，纳入可用性、模式、活动种类、身份、阶段、取消、选择修订及实际数值。忽略时间戳、指针地址和不参与展示的历史修订。即使历史修订相同，模式或设置变化仍可能改变估算。与上次完整转换比较，只有语义变化才编码，禁止用编码后的时间戳当作变化。
3. 相邻语义相同则保持待发状态，否则以当前值覆盖。即使 A → B → A 的 B 尚未入流，也要保留最后一个 A。回合可能在首次提交前失败，TUI 已收到启动与失败事件并暂时隐藏旧状态，必须靠实际清理后的 A 解除等待。只有存在待发项时才启用循环的发送分支。成功入流才清空该项，无新输入时也有机会发送。已经入流的项目绝不撤回。该约束只限制额外待发空间，现有有界队列内可能仍有多份已发送更新。
4. 必达结果仍走原路径，禁止吞并、丢弃、重排或把审批结果放入合并槽。背压下无法承诺必达输出永不等待，需测量慢消费者下的控制延迟。退出时先撤销未入流刷新，保留现有控制流排空和 worker、writer、lease 清理顺序。

| 完整转换 | 复核依据 |
| --- | --- |
| 模式切换、审阅批准、effort 设置接纳 | 当前已安装设置、选择与对应窗口，拒绝不制造变化 |
| 普通回合或独立手动摘要捕获、发布身份、进入或退出自动压缩 | 当前操作真实身份和阶段 |
| [已提交窗口安装或刷新](../../../../internal/runtime/compaction_loop.go) | 仅原有发布，含可用性变化、压缩安装与后续上下文提交 |
| 取消接收、终态到达、[真实清理](../../../../internal/runtime/agent_loop_worker.go) | 取消标志、finishing、清理后实际空闲或已启动的下一项 |
| 文本、推理增量、独立缓存通知、编辑、光标移动 | 不触发状态构造、编码、重新规划或历史读取 |

### D4 分离实时展示、操作确认和命令快照

[控制投影](../../../../internal/tui/chat_control.go)先校验控制项，再按事件种类和当前 [chatScope](../../../../internal/tui/chat_scope.go) 分派。登记和安装均要求已绑定完整的 SessionID 与 ThreadID，不能沿用未绑定时仅匹配线程的宽松路径。宿主重新绑定身份时清除旧观察。常驻状态使用独立的登记等待、已接纳待首份、可用、失败状态，观察回执和更新不占用 `panelQuery`。安装更新后保留对原流的下一次读取，返回无需通用刷新的结果，避免触发文件候选、正文补读、变更详情或空闲提示。纯展示布局可随已安装值重算。

- 只在等待登记回执时接受匹配的失败。回执前的更新、旧挂载、外部线程及不匹配的观察身份不能占用本次首份。已接纳后的重复拒绝不重置观察。登记失败时保留工作模式和独立面板，不轮询，下次正式挂载可以重新登记。
- [工作模式](../../../../internal/tui/work_mode.go)和 [Plan 审阅](../../../../internal/tui/plan_review.go)继续消费各自的匹配确认。以挂载代次和观察身份隔离 A → B → A，利用已确认模式、操作身份和 [effort 选择水位](../../../../internal/tui/effort.go) 拒绝跨次组合。纯观察不能触发本地成功反馈或推进编辑状态。一个确认已经使原观察失配时，暂隐受影响的设置与窗口，等待最新完整值。只比较历史修订或只比较选择修订都不足以判断同一选择下的活动变化。
- 普通回合 starting 使用原输入 RequestID，durable started 后使用 TurnID，启动失败可直接以原 RequestID 进入 finishing。自动摘要仍属于原回合，独立摘要使用 CompactionID。取消是独立标志。终态到达后原实时取消目标按既有路径结束，允许保留相符的捕获用于只读展示，直至看到清理后的替换值。下一项直接启动时无须闪现 idle。
- [面板](specs/tui/session-status/spec.md)在打开时冻结并保留原焦点规则。命令反馈可标为 `At selection` 或 `At query`，在原两行内标明当时的捕获与后续值，保留来源、process 作用域、清除条件及帮助行数限制。`/context` 的详细快照与短通知共用的设置文案需要区分展示位置，不能把面板误标为新的设置成功。

### D5 窗口跟随已发布事实，展示层只做数值格式化

[CompactionCompleted 的创建](../../../../internal/runtime/compaction.go)早于 PostCompact 和 [SessionStart(compact)](../../../../internal/runtime/session_start_compact.go) 的后续提交，发送又可能晚于这些提交。从事件的 After、转录文本、缓存或 provider usage 推算最近窗口都会破坏顺序。使用完整的 `installPublication` 与原有 `refreshContextSnapshot` 结果。压缩前保留有效值，安装后重新判断警告，后续提交如从 18k 到 22k 应保留 22k。安装前失败不伪造新值，安装后取消不回滚。窗口不可用时立即撤掉对应数字和旧警告，可用时再依新值判断，即使压缩后仍有压力。原有压缩活动、历史边界和审批由原组件展示。

[预算规划器](../../../../internal/context/planning.go)仍是唯一决策来源。TUI 复用协议层已校验的窗口字段，把 /context 的 metrics 通过现有窗口投影转换为同一展示输入，在 TUI 内使用一个纯函数为常驻行、[Status](../../../../internal/tui/session_status_view.go) 和 [Context](../../../../internal/tui/context.go) 派生数值文案。避免从 TUI 导入规划器、改变原有 wire 或创建通用计算包。

| 场景 | 展示依据 |
| --- | --- |
| 完整容量 W，普通输出预留 R，安全余量 S | L = W − R − S，仅配置可用时计算。面板列出完整容量、两项预留、有效输入上限和预算状态。常驻数对分母为 L |
| 已提交估算 E | 沿用规划器总量，保留方法和不确定性。空历史也可能含工具、指令及稳定前缀，不累加分类重复项或未提交候选 |
| 0 < E < L | 仅对区间内数值做无溢出的整除和余数判断，可用标准库 `math/bits` 处理 E × 100。商为 0 用 <1%，商为 99 且余数非零用 >99%，其余为向下取整的已用比例 |
| E = 0、E = L、E > L | 已知零、达到上限、超过上限分支独立，恰好达到仍为 within_limit。先比较原数，再为宽度紧缩单位，缩写相同或会混淆时只保留明确文案 |
| 自动压缩策略 | [现有策略](../../../../internal/context/auto_compaction.go) 在可用时取 floor((W − S − max(R, C)) × 80 / 100)，C 为摘要输出预留。/context 原样显示实际阈值、状态和不可用原因，TUI 不再计算策略或预测下一次调度 |

例如 W = 100,000、R = 8,000、S = 2,000、C = 16,000 时，普通 L 为 90,000，策略阈值为 65,600。E = 66,000 对应 73% used。是否压缩还取决于下一安全点的候选输入、可压缩历史和抑制条件。未知状态和精确边界见[数值场景](specs/tui/context-commands/spec.md)。

### D6 复用模式行空间，先分配再绘制

由 [chatSpace 与 auxiliaryLayout](../../../../internal/tui/chat_space.go) 按原有模式行条件一次决定是否有行，再分配正文、任务、队列、补全、速查和通知。依据本次实际任务可见行数决定是否允许补位。状态片段只决定该行的列分配，不反向申请高度或改变任务计算，避免循环测量。紧凑与极端回退路径、弹层模式提示共用既有宽高守卫。

1. [模式动作](specs/tui/plan-mode/spec.md)与真实按键资格复用条件。待决取消、可审阅入口和可切换提示互斥，保留 88 列空闲时的完整切换提示和有邀请时的完整审阅提示。窄屏优先保留取消或审阅，普通切换提示在空间不足时让位给达到或超过上限的警告。弹层、候选及速查优先处理自己的动作。
2. 其余列按[状态行优先级](specs/tui/session-status/spec.md)先试短形态，再将余量分给能完整展示的长形态。按终端实际列宽计算文本、分隔和留白，长模型、警告、effort 组合和动作都按完整片段取舍，不能截断命令或单独留下含混的百分比。禁色时用文字保留相同语义。
3. 绘制时左侧放模式、动作、Provider 与模型、effort，右侧放上下文。任务统计若能[补位](specs/tui/task-progress/spec.md)，只使用已有计数及加载状态，保留 model report 和必要的失败标识。空间不足直接隐藏。无需建立通用控件注册表。

以下各行是互斥示例，非固定列宽模板。示例中的 demo 代指经过限制的模型名。

```text
Default · Shift+Tab: switch mode · OpenAI / demo · next high       Ctx ~32k/90k · 35% used
Default · OpenAI / demo · high · next low                         Ctx ~66k/90k · 73% used
Plan mode · read-only · /plan review                              Ctx over limit
Plan · /plan review                  Ctx 73% used
Default · high → low                 Ctx at limit
Default · next omitted               Ctx ~32k · limit unset
Default                              Ctx unknown · limit 90k
Default                              Ctx unavailable
```

## Risks / Trade-offs

- **合并会略过中间活动** → 只合并被动刷新。借助确定性阻塞检查最终值、启动首份、折返空闲、重复拒绝、停止消费退出与必达事件顺序。不得从观察事件数计算工具次数、用量或资源是否已释放。
- **单次快照和实时数据可以不同** → 单次面板标明打开时刻，短反馈标明命令时刻，常驻行随已发布事实变化。取消和审批始终由实时操作控制。
- **长会话成本可能隐藏在重绘与编码** → 实施前后以相同短历史、长历史和 1、64、1024 个分片的固定输出测量耗时、分配、状态构造与额外窗口遍历次数。另测慢消费下待发峰值、取消至清理耗时。分片额外状态构造和观察额外规划均为零，额外待发峰值不超过一。记录可复现条件和差异，不以当前基线代替新功能验收。
- **终端脚本依赖旧提示** → `scripts/plan-mode-smoke.py` 从 Context 返回后以编辑器恢复确认焦点，继续由 /context 的真实 idle 判定空闲，在可用场景单独断言完整动作。`scripts/completion-smoke.py` 用完整面板标题区分常驻文本。保留现有 28×10 队首、20×5 紧凑、1×1 光标、88×24 审阅、无色与终端恢复检查。脚本预算已达 4,933 行，计划原位调整，净增 0 行、无新进程或场景矩阵。若实测需要净增，先更新方案说明独立风险、净成本与耗时，不能放宽预算或压行。

## Migration Plan

内部命令、事件、真实交互消费者和验证在同一变更交付。无存储或配置迁移，无历史 reader、格式版本或临时开关。必要回退按整个变更撤回命令、事件、消费者和对应文档，原会话可按相同契约继续。只有完成实施与验收后才同步主规格、架构、用法和路线图。
