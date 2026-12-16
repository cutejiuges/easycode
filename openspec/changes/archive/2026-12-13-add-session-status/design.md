## Context

### 为什么先做线程状态

基线为 EasyCode `ecd97f1`。对照 [能力清单](../../../../docs/roadmap/capability-status.md)、[Roadmap 的 P4、P5 与 P6](../../../../docs/roadmap/product-roadmap.md) 和当前实现，优先级按日常使用频率、已有可信数据及新增副作用评估。

| 候选 | 已有基础与实际缺口 | 本阶段判断 |
| --- | --- | --- |
| 状态与用量 | `internal/tui/context.go` 展示窗口，`cache.go` 展示进程内最近观测。两家都有逐样本和独立压缩证据 | 能直接回答长任务的累计开销和当前设置，跨恢复仍可核对，选定 |
| 帮助面板 | 已有命令、Skill 补全目录和简短描述，缺快捷键总览 | 可独立交付，但现有补全已部分解决命令发现 |
| 改动审阅 | `internal/app/transcript_queries.go` 对 Patch/Write 仅支持摘要。完整候选在事前审批可用 | 需要定义工作区 Git 读取与可信执行，或扩大持久化内容，不能用预览冒充最终改动 |
| 模型切换与跨 Provider 分支 | 同模型分支、压缩与恢复已有实现，恢复严格校验 family、wire 和 model | 涉及新模型上下文、凭据及独立摘要分支，不能直接改现有恢复条件 |
| MCP、后台任务与子代理 | 已有本地 Skill、Plugin、同步 Hook 和前台工具，仍缺外部服务与子线程的执行生命周期 | 需要独立设计授权、取消、配额、恢复和清理，保持原占位边界 |

### 两个参考工程

下列路径分别相对 Claude Code `a8a678c` 的 `restored-src/src/` 和 Codex `48056df0e4` 的 `codex-rs/`。两份检出均只读。

| 来源 | 查阅位置 | 采用的做法与调整 |
| --- | --- | --- |
| Claude Code | `commands/status/{index.ts,status.tsx}`、`commands/usage/{index.ts,usage.tsx}`、`components/Settings/{Settings,Status,Usage}.tsx`、`components/design-system/Tabs.tsx`、`keybindings/defaultBindings.ts` | 两命令传入不同的初始页签，标题栏先获焦，Tab、Shift+Tab 和左右键循环，Esc 退出。原版仅 status 声明 immediate，usage 依赖 claude-ai，失败才提供重试。EasyCode 两页均可运行中查询，关闭重开取新值 |
| Claude Code | `screens/REPL.tsx` 的即时命令分派与会话切换、`utils/sessionRestore.ts` 的 fork 分支 | 即时命令消费已提交文本，保留另存的草稿。恢复原会话与新建分支区分处理。沿用 EasyCode 前缀补全时保存原稿的约定 |
| Claude Code | `services/api/claude.ts` 的 `updateUsage`、`commands/cost/cost.ts`、`cost-tracker.ts` | 同一响应先归并，输入、输出、缓存读写分列。Usage 原页展示订阅限额，费用恢复依赖项目中匹配的 lastSessionId。这里使用已核验的本线程记录，保留缺失值，不补零或估价 |
| Codex | `tui/src/chatwidget/{slash_dispatch,status_controls,status_view,usage}.rs`、`tui/src/chatwidget/tests/status_command_tests.rs` | 状态取已接纳模型和设置，异步更新绑定目标报告，切线程关闭旧面板，短终端滚动。使用关联请求与挂载代次，省去账户分析、额度重置、外链与复制。Ctrl+C 遵循 EasyCode 已有活动取消规则 |
| Codex | `tui/src/status/card.rs`、`protocol/src/protocol.rs`、`core/src/session/mod.rs` 的 `recompute_token_usage`、`core/tests/suite/compact.rs` | 当前窗口与累计用量可独立变化。Codex 的 blended_total 是未缓存输入加输出，窗口比例扣固定基数。这里保留五项指标并展示实际配置的预留量。以压缩报告零、安装后估算非零验证隔离 |
| Codex | `core/src/session/mod.rs` 的 `InitialHistory::Forked`、`record_incomplete_response_usage`，`core/src/state/session.rs` | Codex 能从继承记录延续线程用量，也能单记未完成响应的开销。EasyCode 只继承上下文，按分支切点区分归属，未持久化的响应不作计量证据 |

## Goals / Non-Goals

- 单次查询同时取得本线程的已提交观察值与此刻的控制状态。用户在两页来回切换时能核对同一时点。
- 使用现有原生对账和提交顺序。运行中和查询时新增状态均为常量空间，恢复只遍历内存中已有的已验证计划。
- 状态展示不获取订阅、连接诊断、Git 状态或本地文件，也不改变模型、权限和窗口。保留现有工具、外部协议、默认测试预算与平台支持范围。

## Decisions

### 1. 一份有界查询，两页本地展示

```text
/status or /usage  (TUI keeps the requested tab)
           |
           v
ChatSession.QueryStatus --> AgentLoop --> accepted + status_snapshot
                               ^                     |
                               |                     v
verified replay --> Runtime --> committed view     Status <--> Usage
```

新增进程内 `query_status`，只带 RequestID。沿用 `ChatSession.submitInteractive`，在 `AgentLoop.submitRequest` 参照 `CommandApprovePlan` 校验当前交互宿主的停止信号身份，关闭、其他挂载和直接 `AgentLoop.Submit` 均不能绕过。接收前取消遵循既有交付规则，交付后等待确定结果。控制循环负责去重、关闭和排序。`allowsCommandDuringResume` 纳入纯读查询，查询不消费交接许可或 Plan 审阅机会。

控制循环通过 `acceptInteractiveControl` 检查宿主和循环的停止信号，覆盖父上下文取消与命令同时就绪的时序。沿用 `queryTasks` 的顺序，通过 `finishQuery` 在接纳前确认快照、关联项和结果均可交付，成功后依次发送一次 accepted/queried 和一份同请求快照。调用错误或拒绝不产生快照。命令沿用封闭值、专用构造和 `ValidateForAdmission`，不新增 JSON 命令解码器。

拆成 `/context`、`/cache`、`/effort` 多次查询可能跨越采样或回合边界，且缓存观测只有近期值。给已有 context 事件增加累计数据还会让 Usage 受窗口观测失败牵连。因此保持原查询不变，把组合逻辑放在同一控制 owner。

| 数据 | 唯一来源 | 约束 |
| --- | --- | --- |
| 会话与线程 | 现有事件信封 SessionID、ThreadID，装配时取直接 ParentThreadID | 根线程不带父，分支不查父文件。用户可用 ThreadID 恢复 |
| 版本、标题 | 当前挂载的版本和经 Sync 确认的 `title.value` | 打开时冻结，仅在 TUI 展示，标题不进入新协议 |
| Provider、模式和模型 | 已接纳的 `selectedProfile` 和 `effortSnapshot` | Provider family 只编码一次。模式指普通请求，`preflightCompactionFor` 仍以 Default 构造摘要请求 |
| 活动与设置 | `effortSnapshot` 的进程选择、捕获、阶段和取消标志 | 自动压缩关联所属回合，手动压缩使用独立身份。捕获只证明本操作选用了该设置，不能据此断言请求已发出 |
| 窗口 | 控制循环最近已发布的 `ContextMetricsPayload` | 只取 total、容量配置、预留、安全余量和预算状态。活动时依据已捕获设置，空闲时依据当前选择。观测失败给出 unavailable，丢弃旧数值 |
| 累计计量 | 与上述窗口同次发布的线程统计副本 | 分三组并另列无证据次数，独立于进程 cache baseline |

在 `internal/protocol` 复用 effort、estimate、usage 类型，按 `task_progress.go` 校验 `status_snapshot` 的线程作用域与关联。原始 payload 先限 32 KiB，再严格解码并限制稳定编码的完整 Event 至 32 KiB。拒绝重复键、未知字段、null、缺失的必需零值、矛盾状态、父线程等于自身和无关事件身份。控制项外层关联 RequestID，不扩展 headless v1。

模型名在投影时即受限。`CacheModelIdentity` 已处理超长值、绝对路径和控制字符，但可能原样保留 URL 或相对路径。状态投影复用其长度限制及 `sha256:` 加 `domain.ContentFingerprint` 的摘要方式。只原样接受常用的 `model`、`org/model` 及可选 `:tag`，各段以 ASCII 字母或数字开头，后续仅允许字母、数字、点、下划线和连字符。其余值统一摘要。构造与解码共用约束，解码遇到越界原文直接拒绝。禁止复制整个 ContextMetrics、端点、请求头和配置对象。实际请求模型、`/cache` 的投影及 fingerprint 保持不变。

窗口标为 committed，展示估算与完整容量，并分别列出两项预留。预算状态复用 `internal/context/planning.go` 的判定，输入上限等于容量减去预留输出与安全余量。配置存在但估算未知为 `indeterminate`，未配置为 `not_enforced`，均不绘制推测百分比。查询仅调用只读的 `effortSnapshot`，不调用会重新规划窗口的 `controlEffort` 或 `refreshContextSnapshot`。

### 2. 共享五指标计算，按事实类型独立统计

在 `internal/domain/usage.go` 所属边界提取可增量累加的值对象。现有 `AggregateSampleUsage` 复用相同的逐项加法和取值规则，仍拒绝空输入、无效样本和真实溢出。每项保留已知总数、是否有已知值、是否见过 unknown 和是否发生加法溢出。读取时先判 unknown，再判溢出，最后给出 known 或 not_applicable。即使先发生溢出，后续 unknown 仍能按全量聚合规则决定输出。禁止逐次把已溢出的整组丢弃或把溢出改成缺失值。

| 统计分组 | 计入时点 | 不计入的情况 |
| --- | --- | --- |
| 普通采样 | 终结、工具、Stop 三条路径共同在 sample Sync 和 finalize 后更新一次 | `turn_completed` 汇总、未提交的断流、工具结果、回放事件 |
| 压缩成功 | checkpoint 已保存且安装后，早于 PostCompact 或 SessionStart 检查 | 后置检查、最终展示通知 |
| 压缩失败且有用量 | `failScopedCompaction` 成功提交带 observed 的失败事实 | 只有临时返回值或写入失败 |
| 压缩失败且无证据 | 失败记录已保存为 unavailable，含恢复时成功补偿的中断 | 预检拒绝、未保存的 started 或失败通知 |

前三组各有次数和封闭状态。`empty` 只允许次数 0，`observed` 要求正次数和完整的五项归一化指标，即使五项全未知也保留这次观测。`overflow` 要求正次数且不携带合计。第四项只有次数，由日志单调序号限制事实数量。组内的比例从最终值调用 `domain.CacheReadRatio`，不存第二份比例。token 用整数，比例保留一位小数。未知字段只影响自身和依赖它的结果。

复用两家 `native.go` 的归一化和 `internal/provider/optional_usage.go` 的缺失规则。OpenAI 的 input 已含 cached，按已归一化的未缓存输入展示。缺少 cache_write 时它为 unknown，比例不可算。只有显式报告 0 才能按 0 计算。Anthropic 未缓存输入 20、缓存读取 60、写入 20 时，比例是 60.0%。两家推理量均包含于输出。领域中的 not_applicable 仅用于确实不适用的事实。

### 3. 提交与发布有相同的读取边界

- Runtime 的唯一活动 worker 在 `runtime.go` 和 `stop_hooks.go` 中把普通回答、工具调用和 Stop 续轮的已验证采样交给 `sample_commit.go`。各路径只追加各自的记录，统一由 `commitSampleBatch` 写入、安装原生历史并累计一次。与缓存观测共享提交时点，统计独立持有。不从 `LastTurn` 或 `LastSample` 倒推。
- `compaction.go` 在安装成功及失败事实写入确认点分别更新。提前读取 prepared 用量，失败时按实际落盘的 observed 或 unavailable 归类。若普通采样或压缩已 Sync 但 finalize 失败，沿用 poisoned 退出，本进程不发布尚未安装的结果。失败通知不能再记一次。下次成功恢复按已核验记录计入原组。
- 复用 `runtimePublication`，只在原有窗口发布点携带不可变的累计视图。每次计量变化才替换视图，已发布的值不再修改。普通回合与自动压缩沿用非瞬态发布，手动压缩覆盖 `post_compact_hooks.go` 直接发送的安装事件、SessionStart 和终态。纯文本或推理增量无需复制统计，`cacheOnly` 只更新原缓存面板。
- 控制循环按同一条发布同时替换窗口和统计。提交至通知之间继续展示上一份完整视图。窗口观测失败也要安装本次统计并清除旧窗口。启动、操作开始前、结束及空闲设置变更走既有 `refreshContextSnapshot`。活动中查询只读控制循环已拥有的值，不回读 worker 或 Conversation，不增加锁、轮询、订阅或逐次身份表。

### 4. 由已核验的回放计划恢复

`internal/app/session_service.go` 的 `restore` 同时覆盖显式恢复、聊天内切换和 `session_branch.go` 暂存分支。沿用 `validateSampleUsageEvidence`、原生恢复及 `validateCompactionUsageEvidence`，校验仍覆盖完整前缀。验证采样与压缩时逐条把已确认的本线程事实累计到局部变量，避免为计量再次遍历回放计划。仅在整份校验通过后经 `assembledSession` 和现有 Runtime 配置传递初值及直接父线程。预览只校验。新根线程零值即空统计。

根线程取下界 0，分支取最后一个 `ReplayPlan.Branch.SourceSequence`。只累计 `SampleUsages.Sequence` 和 `Compactions.TerminalSequence` 大于下界的项。切点位于已收口操作之间，故没有跨切点压缩。继承内容继续参与上下文规划。处理 `InterruptedCompaction` 时，仅在 `reconcileInterruptedCompaction` 实际补写成功后把本次 unavailable 加入已装配值。下一次恢复由已保存的失败事实接管。遍历检查取消信号，不改 repair、lease 或 writer 时序。

例如 A 有 2 个普通采样和 1 份摘要，从 A 派生 B。B 的窗口可以包含这份摘要，Usage 初始为空。B 完成一次工具采样并在后续请求断线，恢复 B 后显示普通采样 1 次，A 的数字不变。无需引入新 JSONL 记录、索引或持久化计数器。

### 5. 双页布局与键盘交互

```text
[Status]   Usage                       Snapshot at open
EasyCode <version>    OpenAI / <model>

Title       Parser review
Session     <session-id>
Thread      <thread-id>
Parent      <parent-thread-id>

Chat mode   Plan
Activity    Turn running
Captured    high
Next effort low (runtime)

Context     ~18,240 / 128,000 committed · within limit
Reserved    8,192 output · 2,048 safety
Details     /context   /cache
Tab / ← →  Switch    ↑ ↓  Scroll    Esc  Back    Ctrl+C  Stop current work
```

```text
 Status   [Usage]                      Snapshot at open
This thread only · Excludes parent history
Recorded tokens · Includes saved samples from failed turns

                          Samples      Compacted    Failed with usage
Count                           3              1                    0
Uncached input              1,200            400                    -
Cache read                  3,800          1,600                    -
Cache write               unknown              0                    -
Output                        500            200                    -
  Reasoning (included)        120        unknown                    -
Cache read ratio      unavailable          80.0%                    -

Failed compactions without usage    1
-  No observations
Tab / ← →  Switch    ↑ ↓  Scroll    Esc  Back    Ctrl+C  Stop current work
```

示例中，普通采样缺少缓存写入量，成功压缩明确报告 0。两个分组分别判定比例。未命名会话提示 `/rename`。宽度足够时按真实数值宽度对齐，窄屏按组纵排，完整线程 ID 折行保留。两页使用相同的可用高度，短屏独立滚动，缩放只收紧越界位置。复用安全文本和终端列宽计算，NO_COLOR 以文字和方括号标当前页。操作提示随可用宽度缩短，优先保留 Esc。Ctrl+C 提示根据实时可取消目标显示。

#### 输入与草稿

沿用 `completion.go` 的 `isHostSlashName`，让补全、`/skills` 和 `file_completion.go` 共用交互保留名，保持 `domain.IsReservedSkillSlashName` 不变。保留 `rewind.intent`、粘贴抑制和续行优先级。新编辑的首词精确命中两个命令时，`completion_state.go` 先将高亮定位到该内置项，避免沿用上个模糊结果。之后用户移动选项时，Tab 和 Enter 对可见高亮项生效。无可见候选时只按实际首词分派。

| 提交方式 | 打开与退出 |
| --- | --- |
| 完整小写命令，包括 Tab 填入后再 Enter | 接受合法本地命令并打开时消费命令。退出后编辑框为空，Enter 不会重开 |
| 接受候选前首词不同，如 `/sta` 直接 Enter | 用补全后的命令校验，保存接受前的原稿。退出还原原稿、字素光标与编辑位置，抑制旧候选 |
| 非法参数或本地不能打开 | 原稿与光标保持可编辑，不发查询或准备附件。查询发出后的错误在面板内显示，Esc 仍按上两条规则退出 |

#### 焦点与生命周期

1. `model.go` 按可提交条件打开独立面板，保存阅读锚点。`chat_scope.go` 集中保存聊天身份。`panel_query.go` 统一状态、缓存和上下文的异步查询、请求身份和代次，由现有唯一 `Outputs` 消费者接纳回执和数据。面板打开时使已接纳但还未展示的 `/cache`、`/context` 旧查询失效，不动真实压缩和设置。
2. 等待期间即可切页，接收结果只安装数据，不改变所选页。以 `chat_shell.go` 的挂载代次、SessionID、ThreadID、请求身份及当前查询代次隔离迟到消息。关闭、卸载或控制流终止即作废。已接纳的后台工作继续收口，失败没有旧值可见，重新打开才重查。
3. `chat_focus.go` 让审批、问卷和 Hook 信任优先。阻塞解除后恢复同一页、滚动位置和原稿，不重查。面板占据焦点时 Plan 审阅邀请按原规则留待 `/plan review`，不得自动覆盖。Enter、粘贴、Ctrl+O、Ctrl+T、Ctrl+R 和续行键均不穿透。
4. Esc 只关闭并按当前布局恢复阅读位置。Ctrl+C 先关闭，有实时可取消目标才定向停止一次。自动压缩指向所属回合，手动压缩使用其自身 ID。无目标时不退出、不设置延迟中断。普通回合和自动压缩沿用 `model.cancelling`，手动压缩单独检查 `compaction.cancelling`，两者清理中都不新开查询。保留手动压缩原有草稿和排队规则。

## Risks / Trade-offs

| 风险 | 处理与验证 |
| --- | --- |
| 静态面板在长操作中变旧 | 明示快照，关闭重开查询，按键始终使用实时活动身份。覆盖后台结束、排队接续与关闭前迟到回执 |
| 恢复/分支重复累计、Hook 多次通知 | 以提交位置为唯一计数点，按边界发布值副本。复用分支、压缩、Stop 和 Sync 故障注入验证 |
| 自定义服务缺失字段、未知与溢出交错 | 复用已有聚合优先级和比率计算，保留无观测状态，禁止暗示为完整账单 |
| 展示引入缓存或持久化变化 | 比对查询前后日志字节、网络计数、两家续写 canonical bytes、原生顺序与 fingerprint，核对外部协议不扩张 |
| 测试维护成本 | 优先扩已有集成与确定性屏障。复用原生 PTY harness 做定向验收，常驻测试脚本净增 0 行，保持现有预算。报告实测时长和验证平台 |

## Migration Plan

查询与投影随当前程序一起交付。已有合法事实无需重写，用户无需改配置。回退该变更即可移除 UI 和内存投影，现有会话继续使用同一格式。
