## Context

动机见[提案](proposal.md)。本设计对应[项目指令增量](specs/context/project-instructions/spec.md)、[上下文命令增量](specs/tui/context-commands/spec.md)和[输入补全增量](specs/tui/input-completion/spec.md)。基线为 EasyCode `628c9626`。参考工程只读，Claude Code 源码以 `restored-src/src/` 为根，Codex 源码以 `codex-rs/` 为根。

| 现有边界 | 已有事实 | 对 F05b 的约束 |
|---|---|---|
| `internal/context/projectinstructions/{secure_unix,loader}.go` | 以启动目录定位最近的项目边界，根到叶逐层选取，同层优先 AGENTS，缺失才用 CLAUDE。无项目边界只看启动目录 | 受信读取已完成，展示不能重新查找、补全或解析文件 |
| `internal/domain/project_instructions.go` | `renderBoundedProjectInstructions` 先扣公共头，再扣各文档边界，正文按 UTF-8 边界裁切。预算处理后保留入选文档，整个快照共用一个截断位 | 展示只能断言入选顺序与整体截断 |
| `internal/app/chat_environment.go`、`chat_binding.go`、`internal/runtime/runtime.go` | 同一交互环境复用首次成功加载的快照，装配时传给 Runtime 并克隆。普通采样与窗口规划使用该不可变值 | 来源与模型上下文共用同一份事实，不引入第二个加载器 |
| `internal/context/planning.go`、`internal/headless/context_event.go` | 有文档时才生成 `project_instructions`，估算覆盖完整渲染文本。外部 `context.snapshot` 仅投影已有指标 | 来源不能依赖分类是否出现，禁止扩张指标载荷 |
| `internal/tui/context.go`、`chat_control.go` | `/context` 通过现有接纳和关联快照打开，面板已有设置、分类、预算、缓存及滚动 | 只在成功安装该面板时读取一次来源，不改变控制协议 |

## Goals / Non-Goals

**设计目标**

- 使用户能回答“这个进程从哪些文件获得规则，按什么顺序，有没有因字节预算丢失内容”。区分当前本地配置、已提交窗口及服务端实际行为。
- 宿主只暴露两项必要事实。每次打开所做的额外工作受项目指令预算约束，与会话长度、工具调用次数、Provider 分片数无关。
- 保持现有审批、取消、输入返还、会话交接和双 Provider 恢复语义。无需接入 F08 的配置、服务选择或历史授权。

**设计边界**

不判断单条指令是否被模型遵守、不显示文件内容或上次修改时间、不记录遗漏文件、不增加实时监听与重载。不向 `/status`、`/cache`、主线或 headless 增加第二个入口。保留现有快照字段、字节预算及估算方法，不新增逐文件截断标志、磁盘索引、缓存段或公共协议类型。

## Decisions

### D1. 沿用 Claude Code 的分组方式，从已保留文档投影来源

**Claude Code `a8a678c`**

- `commands/context/context.tsx` 组织当前请求视图。`utils/analyzeContext.ts` 的 `countMemoryFileTokens` 筛选文件并逐份计量，即使计量降为零仍保留文件明细。总量为正才加入用量分类。`components/ContextVisualization.tsx` 独立按明细是否非空展示 Memory files。EasyCode 借用同一面板的摘要和详情分层，另给两种空态明确反馈。
- `context.ts` 的 `getUserContext` 和 `utils/claudemd.ts` 的 `getClaudeMds` 在实际拼装时还会受启用条件、文件类型及空内容影响。发现列表和计量结果都不足以证明某份规则已进入请求。`services/tokenEstimation.ts` 的计量可能联网，`services/compact/postCompactCleanup.ts` 在主线程压缩后重置记忆缓存，后续加载还可触发指令 Hook。F05b 只展示本地冻结结果，不复制这些副作用，也不沿用 `commands/context/context-noninteractive.ts` 的文件明细输出。
**Codex `f8cc658d46`**

- `core/src/agents_md.rs` 在字节限制后为保留条目记录来源，`sources()` 还可包含用户、线程来源。`core/src/agents_md_manager.rs` 按环境、项目可信状态和预算复用项目条目，`project_snapshot` 明确保留空结果。其按原文件字节裁切、跳过空白正文的做法与 EasyCode 的最终渲染字节口径不同。
- `core/src/session/mod.rs` 从 `get_loaded()` 取来源。`tui/src/app_server_session.rs` 从启动、恢复和分支响应接收来源，`tui/src/chatwidget/session_flow.rs` 在挂载时保存。`chatwidget/status_controls.rs` 与 `status/helpers.rs`（均在 `tui/src/`）在打开状态页时读取本地路径并明确标空。`app-server/tests/suite/v2/thread_resume.rs` 还覆盖磁盘删除后恢复仍在运行的线程，`core/tests/suite/agents_md_refresh.rs` 同时核对来源和请求。F05b 借鉴结果复用与两端核对，路径只留在进程内，不随协议传递。
**EasyCode 的取舍**

以 `renderBoundedProjectInstructions` 完成后的 `Documents()` 和 `Truncated()` 为准。无项目边界时启动目录就是相对路径基准。同层选中的空 `AGENTS.md` 不回退到 `CLAUDE.md`。不做 URI 转换、不相对历史工作目录重新计算。沿用 `/context` 解释普通上下文构成，避免在 `/status` 重复长列表。使用已有命令和页脚，不改补全描述及其参与的搜索匹配。

原 Loader 按真实目录描述符向上找根，却按逻辑 PWD 的层数还原来源。祖先链接可跨越多个实际层级，导致来源夹带项目外目录。仅在首次发现需要子目录来源时解析实际路径，以打开的父目录为基准，逐层不跟随链接地核对候选分量和已打开的子目录身份，再按根到叶组装来源。旧的文件选择、最终分量禁跟随与读取检查仍生效。失败不返回快照。普通路径字节不变，原来标错的别名与直接进入真实目录一致，按纠正后的路径计入预算和指纹。

### D2. 从当前 ChatSession 同步取得最小投影

```text
chatEnvironment -> chatPlan -> Runtime.projectInstructions
                                  |-- ordinary planning and sampling
                                  +-- ChatSession.ProjectInstructionSources()
                                                     |
query_context -> accepted -> context_snapshot        | local, memory only
                                      |              |
                                      v              v
                               TUI Update -> inspectionView -> View
```

新增宿主方法 `ProjectInstructionSources() (sources []string, truncated bool)`。第二个返回值只表达整体截断，`false` 表示未截断。方法对当前 Runtime 的 `projectInstructions` 调用一次 `Documents()`，按顺序将各文档的 `Source()` 放入独立切片，搭配同一快照的 `Truncated()` 返回。文档副本仅在宿主方法内短暂存在，字符串只取不可变来源。禁止把领域文档、正文、整个快照、canonical JSON 或 `RenderedText()` 交给 TUI。调用者可替换切片元素，不能改变下次读取结果。

现有 `ChatSession.HookEntries` 提供内存查询先例。这里没有 I/O、可取消操作或随回合变化的状态，不新增 Context、锁、goroutine、缓存或独立准入请求。读取开销随入选文档数增长。若将来批准热加载，须重新定义选择与窗口的一致性，本次不预埋版本或订阅机制。

TUI 在 `internal/tui/context.go` 按消费者将现有局部接口拆为 `contextQuerySession`（`QueryContext` 和来源读取）与 `compactionSession`（`CompactContext` 与 `CancelCompaction`）。这样引入只读方法不会改变压缩支持条件。缺少查询能力时沿用 `invalid_command: context control is unavailable`，在提交前返回并保留草稿，禁止伪装成零份文件。同步调整 `contextFixtureSession` 和 `chat_resume_test.go` 中嵌入旧接口的 `compactingResumeSession`，后者只需要压缩接口。

`Model.session` 在同一挂载内固定，成功准入后沿用该宿主。App 在 `assembleChatModel` 中已将具体会话交给 `tui.NewModel`，无需扩大最小 `tui.ChatSession`，TUI 与 Runtime 两包不互相导入。

备选路径中，直接添加 `ContextSnapshotPayload` 字段会将来源送入 RuntimeEvent，违反保密边界。像 `WithInferenceSettings` 一样在 App 预装一份路径列表虽然可行，但需维护另一份跨装配状态，未打开面板的候选也会得到路径。只读方法可复用同一实时挂载，减少与 F08 的共同改动。

### D3. 区分进程冻结和面板冻结

`context/project-instructions` 的旧措辞容易让实现者在启动选择器显示前读文件，而 `tui/session-picker` 禁止选择前读取。按 `internal/app/session_picker.go`、`picker_executor.go` 和 `chat_assembly.go` 的实际分工，将前者明确为正式聊天装配。冻结从首次成功加载开始，加载失败仍按既有错误终止该次装配，不能用空清单继续。成功加载后即使本次目标恢复随后失败，同一环境再试仍复用该快照。

| 操作 | 来源与展示归属 |
|---|---|
| 启动选择器列表、预览、跨目录确认 | 不提前发现文件。确认进入正式恢复时使用本进程启动目录，不使用历史 `creation_cwd` |
| 首次发现为空，随后新建指令文件 | `chatEnvironment.instructions` 非空指针已表示成功。零份入选也要冻结，禁止用 `HasDocuments()` 或路径数量决定是否重载。区分没有候选与预算导致零份入选 |
| 修改、删除指令文件，或切换 effort、手动或自动压缩 | 不重读文件。已打开的面板保留查询时的窗口与来源，重新打开时按新查询显示窗口，来源保持不变 |
| `/clear`、`/new`、`/resume`、`/branch`、`/fork` 等同进程交接 | 新挂载仅在打开自己的上下文面板时查询自身宿主，快照内容仍来自同一环境。不得把旧面板、选择序号或滚动位置搬过去 |
| 新进程 `--resume`、`--continue` 或选择器正式恢复 | 重新发现。若快照改变，允许普通请求对应的项目稳定段和指纹变化，已提交历史不变 |

`panel_query.go`、`chat_control.go` 和 `context.go` 保持原有顺序。

1. `startPanelQuery` 绑定请求身份和操作代次。异步调用返回只处理交付失败。关联接纳回执按原逻辑结算输入，尚不读取来源。
2. 经外层挂载代次、SessionID、ThreadID、请求身份、命令类型、接纳状态和操作代次过滤，再完成严格解码和 `effort.recordSelection` 校验。仅在原本会设置 `inspection.contextPanel` 的成功分支内，清旧面板、取得来源，将两者在同一次 Update 装入。无第二条输出流或等待状态。
3. Esc 在接纳前撤销保留草稿，接纳后关闭待展示查询不重复恢复。被 `/diff` 取代的 `retiredContext` 及过期操作仍可按原规则更新 effort 观测，不能读来源或抢焦点。拒绝、无效快照、迟到失败和重复回执沿用既有处理。
   对于已接纳、仍待展示的上下文和缓存查询，复用 `/diff` 的展示撤销逻辑，在 Update 结算后按当前焦点和待提交状态判定，让新输入、模式变更、方案审阅、标题操作、转录详情、插件和任务面板拥有取消键。候选可见时按 Esc 只收起候选，保留草稿，同时使待展示的查询失效，避免迟到快照抢走输入焦点。在接纳前更换聊天作用域时复用撤销路径，避免只清请求 ID，留下无法结算的草稿。
4. 区分撤销和遮挡。展示资格可被撤销或替换，例如发起新的 `/status` 查询或打开 `/diff`。更高优先级交互暂时遮挡面板时不必废弃查询。聊天内选择器覆盖原挂载时，`updateMounted` 仍可结算原挂载有效回执，选择器继续独占前台。取消或接管前失败可返回仍有效的来源会话。
5. `inspectionView.close()` 清除面板短期状态并保留启动推理设置。Esc、安装缓存面板、作用域更换均复用此清理。控制流关闭、聊天请求退出走 `retireOperations` 时，当前只撤销了面板查询，需一并清理仍打开的上下文面板及其路径行，保持其他面板退出行为。
6. 宿主接受交接后进入 `shellRetiring`，`chat_shell.go` 保留来源 Model 等待关闭结果，但屏蔽其消息与显示。此时不再读取来源。正式 `mount` 才替换 Model 并推进代次，即使 A → B → A 也不会接收第一次挂载的回执。外壳直接 `stop` 时随整个模型退出。两条外壳路径都不依赖 `retireOperations`，不要求提前销毁仍归宿主持有的会话或修改交接顺序。

### D4. 只展示预算处理后的事实

在预算和缓存摘要之后添加独立分组。常见 OpenAI 配置下，设置、effort、分类和预算可超过 80×24 终端的 23 行正文。保留首行 `Context · committed snapshot` 及原有各段顺序，排版时记下分组标题至状态摘要的行范围。若摘要尚未完整进入可见区且位于下方，在现有页脚的关闭、滚动提示之后加 `Project instructions ↓`，整体截断时再加 `· truncated`。状态来自同一份投影。若标题已滚出上方且快照已截断，保留不带箭头的截断提示。不得用固定行号或读取磁盘判断。

```text
Esc: close · ↑/↓ PgUp/PgDn: scroll · Project instructions ↓ · truncated
```

页脚只在余宽足够时显示完整附加提示，不能截去警告后留下误导文字。高度只有一行时保留原退出提示。分组正文始终给出状态、冻结范围和路径基准。PgDn 可按页查看，End 仅到列表底部，长列表可用 PgUp 回看分组开头。

```text
Project instructions · frozen for this process
Paths relative to project root
2 files · truncated by byte limit
  1. "AGENTS.md"
  2. "services/支付/CLAUDE.md"
```

| 入选数 | 截断 | 建议摘要 | 可核实的含义 |
|---|---|---|---|
| 0 | 否 | `0 files · none loaded` | 未加载指令 |
| 0 | 是 | `0 files · truncated by byte limit` | 有候选，但连第一份都未保留 |
| 正数 | 否 | `2 files · complete` | 入选列表完整 |
| 正数 | 是 | `1 file · truncated by byte limit` | 至少一部分正文或后续文档未纳入 |

数量从路径序列长度取得，1 用单数。完整边界进入快照就保留该来源，原文为空时可能未截断，正文因 UTF-8 回退到空时仍为截断。所有内容恰好填满预算时保持未截断。一个完全保留的文件后面可能恰好放不下下一份边界，因此禁止在最后一行标注截断，也不能把文件数写成“已加载 N / 共 M”。不要解析注入文本，正文可以包含类似标题。保留分类中的原有汇总估算，那里还计算了公共头和文档包装，不能按路径或正文长度平分给各项。

### D5. 安全展示和有界重绘

来源是经过路径校验的 UTF-8，目录名仍可能包含控制字符。沿用 `projectInstructionDocumentBoundary` 的 `strconv.Quote` 表达路径。通过可见引号和转义，保留可打印中文、空格、斜杠和层级，控制符、换行、制表、双向控制、行段分隔符和引号不会成为终端指令或新行。`safeComposerText` 有意保留换行，不能单独用于这里。转义只影响展示，不回写快照或模型请求。

复用 `inspectionView` 的滚动和页脚，不加焦点层。沿用 `session_status_view.go` 在面板安装和宽度变化时排版的做法，在 `inspectionView` 内保存本次已转义的来源逻辑行和当前宽度下的整份 Context 面板行。窗口、推理设置和来源同为打开时的稳定值，按顺序一次排完即可。宽度变化时从本次逻辑内容重新折行，再由 `navigate` 限制偏移。高度变化只影响可见范围。滚动上限与可见页读取同一组行，不逐帧复制、转义或折行长列表。清理随面板一起完成，不建立全局布局缓存。

普通字符也能在换行后冒充新编号。借鉴 `workspace_diff_preview.go` 的首行与续行区分，为每个条目预留编号的显示列宽，先扣除前缀宽度，再对带引号的文字执行保留空格的 `ansi.Hardwrap`。首行加编号，续行在同宽前缀内固定显示 `|`。路径行绕开普通行的 `TrimRight`，不得压缩空格。以下单个路径在 28 列下的首行含 22 个 a，续行开头的数字仍是路径内容。

```text
  1. "aaaaaaaaaaaaaaaaaaaaaa
  |    2. AGENTS.md/AGENTS.m
  |  d"
```

先用 `ansi.StringWidth` 扣除完整前缀。若剩余列数非正，或 `Hardwrap` 后任一片段的实际列宽超过剩余列数，则该宽度下暂隐整条路径，保留计数、状态和原始逻辑行，放大后重新排版。不能假设每个字素至多占两列。现有 `uniseg` 将 `⸻`（U+2E3B）计为四列，在七列终端扣除五列前缀后仍然放不下。普通信息行用 `ansi.Truncate` 限宽。

应用默认 32 KiB 注入预算包含引用后的路径和文档边界，约束来源文本总量。排版还要容纳行前缀，现有模型和其他元数据不计入这项预算。不另设条数上限。排版只访问内存，已有主线补读和后台工具不受影响。

↑/↓、PgUp/PgDn、Home/End 仍按原面板导航。窄屏允许多行，给页脚优先保留 Esc。极窄时允许暂隐路径，恢复宽度后从原逻辑行重排。无色时通过文字区分状态。审批、问卷、Hook 信任等继续由 `chat_focus.go` 决定优先级。面板获得焦点时 Esc 只关闭，Ctrl+C 关闭后仍交给 `handleCancelKey`，有活动工作时定向取消，空闲且输入为空等既有条件下可能退出聊天。使用说明推荐 Esc 返回。不新增文件打开、点击、复制或编辑动作。

### D6. 逐字输入时对齐可见选择

实际逐键输入时，`/co` 选中 `/compact`，该项因说明含 context 仍匹配到最后一个字符。原逻辑保留其身份，Enter 会发出 `compact_context`。整串一次输入绕过了这个时序。复用 `completion_state.go` 中 `/status` 等命令已有的精确命中条件，仅在完整首词刚变为小写 `/context` 且光标在名称末尾时对齐高亮。搜索说明、匹配等级、其他前缀和精确命中后的手动改选保持原行为，提交仍由当前可见项决定。

候选提交会补全名称和分隔空格。等待接纳时保留实际提交文本供本地回忆，拒绝、交付失败或接纳前撤销时恢复补全前的草稿与光标。以每字符一次输入事件验证直接 Enter、随后主动改选再 Enter 两条路径，并复核粘贴与 Tab 不直接执行。将候选抑制绑定到原首词，恢复 `/co` 时不自动高亮 `/compact`，允许 Tab 重开。成功后清除旧抑制，连续整词输入仍能出现候选。

## Risks / Trade-offs

| 风险 | 应对与验收 |
|---|---|
| 重新扫描或只冻结了文件名 | 在 `picker_handoff_test.go` 把 AGENTS 改为 CLAUDE 并更换正文。关闭候选前单独断言原宿主和候选均只返回 `AGENTS.md` 且未截断，不能仅比较两者相等。原用例的 `loads` 统计 Hook，不能证明项目文件读取次数 |
| 将边界保留误判为正文完整 | 以实际 `RenderedText()` 字节数构造上限。两份文档只给第一份完整文本的空间时，第二份边界被舍弃。第二份为 `AB`，比两份完整值少一字节时只保留 `A`。换成单个汉字再少一字节时正文回退到空，仍保留第二项。各组对照恰好放下全部文本的未截断值。另用正数 1 区分无文件与公共头放不下，保持生产预算不变 |
| 旧挂载的回执误开新面板 | 复用 `session_status_test.go` 的重挂载方式。两次使用相同 SessionID、ThreadID、`tui-panel-1` 和有效载荷。新查询已接纳时先送旧挂载代次，核对两个宿主读取均为零且新查询仍有效，再送当前代次，仅新宿主读取一次。另沿用 `workspace_diff_test.go` 的迟到观测 |
| 首屏没有指引或长路径伪造条目 | 以 80×24 检查滚动前的页脚与整体警告，以 28×10 检查上述伪编号、跨行空格和无色重排。把真正首行滚出屏幕后续行仍可辨识。缩至单列再恢复，检查末项、关闭与终端恢复 |
| 来源误入事件或持久化 | 在隔离项目中核对带文件名的完整相对路径与独立正文标记。仅搜索目录名会误报合法的 `creation_cwd`。检查下方披露矩阵 |
| 空快照使双协议对照失去检出力 | 两路首次装配前均放置短的非空指令。检查实际来源、请求和 `project_instructions` 缓存段。双方同时漏注入或同时漏记不得通过 |

### 跨层验收口径

在带 `.git` 边界的临时项目中从 `f05b-src` 启动。选用 `f05b-src/AGENTS.md` 和无敏感信息的独立 ASCII 正文标记，确保用户输入、工具结果及本地模拟回复不会回显两者。按解码后的字段检查，避免编码差异造成漏判。

| 观察位置 | 完整相对路径 | 正文标记 |
|---|---|---|
| 宿主结果和当前 Context 分组 | 按序可见，终端按规则转义 | 无 |
| 两家 Provider 各自的普通完整请求 | 已有临时项目指令块内一次 | 同一块内一次 |
| 控制回执、RuntimeEvent、主线、headless `context.snapshot`、Session journal、实际生成的 Catalog | 无 | 无 |
| 已有诊断输出 | 无 | 无 |

保留原有来源种类、revision、指纹和工作目录元数据。只读前后 journal 对照选没有并发写入的空闲窗口。检查主线时使用 Esc 关闭后的当前画面与历史视图，不能把包含合法路径的整个 PTY 录屏当作主线。控制流需在消费者筛选前检查实际回执和事件，`waitSwitchObservation` 会跳过其他消息，单凭目标快照不能证明无外泄。遥测只静态核对无新增接入。

上述矩阵的前提是模拟回复不回显。实测分别核对两种协议的新进程恢复、当前路径、实际回答与只读前后 journal。使用无敏感信息的合成指令，区分模型自行复述的来源或正文、历史中已存在的原生内容和产品直接写入。模型遵从性独立报告，不修改已生成的原生项。

使用本地模拟端点，在首次发送消息前完整打开、翻页、缩放和退出面板。核对该区间内所有 HTTP 方法与路径的请求增量为零，覆盖非采样的计量请求。退出面板后发送一次普通消息，确认现有采样链路可用。选用不启动外部工作、无插件回显的隔离项目。不要在测试记录中保存请求正文或凭据。

**冻结与重新发现**

- 一次性验收中在同一启动目录把文件 A 换成另一文件 B，使用不同来源和正文标记。同进程面板只列 A 路径，下一次普通请求只包含 A 路径和 A 正文。新进程正式恢复后面板只列 B 路径，下一次普通请求只包含 B 路径和 B 正文。独立覆盖先无文件再创建，避免将空清单误判为尚未发现。无需为每种交接重复采样。
- 复用同一个 `chatEnvironment` 区分失败发生处。首次读取无效 UTF-8 时应失败且未冻结。修正后正式装配，使用已占用的目标使 `openTarget` 在成功加载后失败。改变指令、释放占用再尝试，预期仍是先前加载的来源。用已持有的独占租约确定时序，无需 sleep。该检查针对装配边界，不改变启动选择器的错误处理。
- 查看与未查看的等价对照保持快照相同。磁盘内容或来源变化引起的 revision 和指纹差异独立验证。Provider 消费渲染文本，规划器用规范快照构造稳定段。请求 golden 无法独立证明快照 bytes 未变，用上述固定的无敏感信息截断样例，在实施前后各取一次 `CanonicalJSON()` 与 `Revision()`，逐字节比对并核对领域和 codec 的差异。临时对照仅在本地忽略目录留存至比对结束，验收只记录结论。

**双协议续写**

对 Messages 与 Responses 各复用两组已有本地模拟场景。每组内固定 ThreadID、配置与缓存策略、工具和技能目录、项目指令、原生历史、实际注入的 Hook 上下文及后续输入。只比完整逻辑请求，连接增量帧与重建连接后的完整帧按各自语义验收。

1. **查看的影响**。在 `internal/app/chat_resume_e2e_test.go` 中，聊天内交接和独立恢复使用同一日志的副本。沿用现有不匹配的通知 Hook 差异，保持实际注入一致。只在交接方复用同平台的 `branchContextFixture` 发出一次查询，取得匹配快照后显式读取宿主来源，核对路径和未截断状态。保留采样次数、journal、请求字节和原生顺序断言。让 `assertSwitchCacheEqual` 返回已取得的两份快照，保留原断言，其他调用方可以丢弃返回值。只在本组以 `assertOrdinaryPlanCacheBaseline` 比较完整 `Sources` 与 `ContentFingerprint`，并要求项目段 `Present`、revision 等于交接环境的冻结值。既不重复查询，也不要求其他空夹具有项目段。

2. **未中断与恢复**。上组两路都经过恢复。复用 `internal/app/plan_mode_test.go` 的 `TestPlanModeCompactionAndRestore` 两个 auto 场景，在首次装配前放置同一短指令。用 `assertApprovedPlanResume` 比较仍然存活的会话与其日志副本恢复后的普通续写。在原生顺序断言消费字节前确认来源与正文只注入一次。保留真实 HTTP 计数、完整字节、原生 item 顺序、普通缓存分段和指纹对照，不改变压缩阈值、调用次数或导入有平台限制的辅助函数。两家 `restore_test.go` 的请求编译对照和 `internal/app/cache_e2e_test.go` 的 key、TTL 检查继续各自承担原有风险。

## Migration Plan

本变更为同一二进制内的指令发现、宿主与 TUI 联合变更，无数据迁移或外部开关。按[任务清单](tasks.md)先完成宿主和实际消费者，再验收、同步主规格及归档。若需回退界面，可整体撤回只读接口和面板分组，继续使用原有窗口查询。目录身份核对和取消键归属修复可独立保留。无需修改用户文件、重写 Session、清理 Catalog 或重建历史。
