# EasyCode 架构治理与重构计划

Review 基线为 2026-12-16 的 `5812471`，本轮实施已同步到 `642f0aa`（新建根会话）。这份计划覆盖本次全仓 Review，P1 已于 2026-12-17 完成验收并归档，P2、P3 仍为候选。P1、P2、P3 只表示此次治理的风险优先级，产品 Roadmap 的 P0–P8 仍表示能力阶段。G01–G19 是文内索引，交付使用各行列出的 OpenSpec change 名称。

## 决策摘要

先保证已接纳的事实可以恢复，再调整状态所有权，最后依据证据减少重复工作。首批四项已实现并归档，后续十五项保留为候选，尚未创建 change 目录。每项按届时的主规格与已合入结果复核，必要时合并重复范围或撤销缺乏收益的候选，更新本表并注明理由。

- **先交付 G01 和 G02。** 两个故障均在本地双 Provider 服务上用真实 CLI 复现，有只改变一个条件的正常对照。它们分别阻止生成不可恢复的新记录、恢复已有的合法中断前缀。
- **G03 接续 G02。** 故障注入已确认收尾和恢复归因缺口。只有当前组已确认的不确定结论允许继续收尾，无法确认的写入由重开后核对。
- **G04 可独立推进。** 恢复现行约束对应的自动检查，同时修正 Catalog 的实际违规。后续重构用同一门禁核对边界。
- **按状态或资源实际归属拆分。** 保留单 writer、单回合提交者、Provider 原生历史、独立协议适配器及有明确生命周期的策略骨架。不给单文件长度、接口数或方法数设机械配额。

## 基线与验收口径

| 观察 | 可复核基线 | 用于判断治理效果 |
|---|---|---|
| 规模与改动集中 | 589 个业务 Go 文件，95,192 行，16 个文件至少 500 行。沿第一父提交回溯最近 12 次合并，`tui/model.go` 改过 11 次，`runtime.go`、`agent_loop.go`、`session/replay.go` 各 7 次 | 后续改变单一面板、工具规则或恢复分支时，能否只改相应状态的所有者及必要装配点 |
| 协调对象 | Runtime 56 个字段、204 个方法。TUI Model 82 个字段、261 个方法。回放主函数 357 行，活动回合 24 个字段 | 以谁可以改变状态、谁负责提交和清理为准。把同一接收者的方法移到更多文件不计交付 |
| 质量门 | Review 基线默认普通 736 项、重点 race 70 项、macOS 原生冒烟 61 个场景通过，两项恢复故障仍可触发 | 每项新断言必须能检出一项独立风险。记录新增或扩展用例的净成本与实测耗时，保留现行测试预算和执行范围 |
| 性能 | 已观察普通采样复制全量历史和流式事件重复编解码。尚无专门基准 | 在同一环境、相同输入和配置下先测后改，保留前后分配量、复制条目数和耗时。禁用凭空设定的收益百分比 |

## 交付顺序

箭头只列技术前置，省略箭头的项可独立设计。风险优先级决定默认排期。共享文件意味着需要协调合入顺序，不自动构成依赖。

```mermaid
flowchart LR
  G01["G01 调用 ID"] --> G05["G05 回放义务"]
  G02["G02 异步续轮恢复"] --> G03["G03 不确定结果收口"]
  G03 --> G05
  G01 --> G06["G06 回合状态"]
  G03 --> G06
  G05 --> G07["G07 工具组提交"]
  G06 --> G07
  G10["G10 能力绑定"] --> G07
  G09["G09 流建立与关闭"] --> G11["G11 资源装配与交接"]
  G10 --> G11
  G13["G13 UI 操作生命周期"] --> G14["G14 交互子模型"]
  G05 --> G15["G15 结果校验"]
  G07 --> G15
  G07 --> G16["G16 结果额度"]
  G04["G04 架构门禁"] --> G17["G17 事件解码"]
  G06 --> G17
  G14 --> G17
  G04 --> G18["G18 领域策略归属"]
  G10 --> G19["G19 无用接口清理"]
  G08["G08 回放取消"]
  G12["G12 有效窗口复制"]
```

| 建议批次 | 交付组合 | 合入协调和退出条件 |
|---|---|---|
| A　阻止新损坏、恢复合法前缀 | G01、G02、G04 | G01 和 G02 都触及 `replay.go`，先核对 ready 身份，再核对 EOF 分类。G04 独立。两项复现变为回归断言，违规样例稳定被拦截 |
| B　收口与生命周期 | G03 优先。G08、G09、G10、G13 可独立准备 | 先固定工具组输出与终态之间的证据。其余分别验证取消、连接释放、能力绑定和 UI 生命周期 |
| C　拆分状态所有权 | G05、G06、G11、G12、G14 | G05 与 G06 用同一组已验证前缀对照。G11 等待传输关闭与绑定契约。G12 独立测量。G14 继承 G13 的宿主边界 |
| D　收敛工具组编排 | G07 | 新旧采样、执行准入、结果及输出顺序保持一致，G01–G03 的关键回归继续通过 |
| E　降低维护与运行成本 | G15–G19 | 按下文各自依赖独立交付，性能项先证明收益，归属调整必须保持字节和行为一致 |

## P1　实施、验收与归档

2026-12-17 基于 `642f0aa` 完成 43/43 项任务并归档 G01–G04。四份主规格已同步。归档前 OpenSpec 严格校验通过 86/86 项，含 82 份主规格和 4 个活动变更。归档后活动变更为 0，主规格严格校验通过 82/82 项。

**实现复查。** G01 在异步续轮后仍拒绝回合内重复 ID。G02 将恢复后的原生历史与中断前实际请求逐项对照。G03 修复同步 Pre 检查结果已提交但活动仍显示运行中的问题。G04 在同一 JSON 元素跨次读取时响应取消，补齐命名容器、共享解码步骤和预留身份指针检查，排除普通业务词及额外元数据读取的误报。复查未新增协议、持久化字段、默认 race 或冒烟场景。

**复查验收。** 四个 change 的五段增量要求与四份主规格逐项一致。`make verify` 通过普通测试 753 项和重点 race 70 项，耗时 69.066 秒，其中架构包 4.277 秒。另选 6 项关键回归执行 race，四个包均通过。原生 macOS `make smoke` 通过 61 个场景，耗时 35.018 秒，56 个 PTY 场景均恢复终端，另有 5 个插件场景。复查较首次验收净增业务 Go 8 行、测试 Go 103 行，当前为 95,621 和 63,424 行，比例 1.5076:1，脚本仍为 4,933 行。使用本地双协议服务和故障注入，未执行全量 race、真实外部模型或其他平台原生终端验证。

同步主分支后，`/clear` 和 `/new` 仍由宿主创建独立根会话。新根没有旧回合的调用身份、配对状态或待交付反馈，恢复原线程仍按实际前缀处理。P1 测试复用 `mustStartTUIControlSession` 启动已有会话。`TestFreshSessionFirstRequestAndRecovery` 和 `TestFreshAcceptanceAndExitChooseOneRetirement` 共同核对首个请求、恢复和旧会话退役。

下表链接到各项归档内的提案、设计、任务和验收记录。各归档的 `specs/` 目录保留当次规格增量。

| 编号与归档 | 依赖与责任边界 | 验收结果与回归入口 |
|---|---|---|
| G01（9/9）[enforce-turn-provider-call-ids](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/design.md) · [任务](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-enforce-turn-provider-call-ids/verification.md) | 独立。Tool 提供身份判定，Runtime 和 Session 在各自可信边界消费 | 同一回合重复 ID 导致整个采样在提交前失败。前序输出保持可恢复，跨回合不误拒，损坏原日志仍拒绝。`TestProviderCallIDScopeAcrossSamplesAndTurns` 核对整组拒绝与重开续聊 |
| G02（11/11）[fix-async-continuation-recovery](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/design.md) · [任务](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-fix-async-continuation-recovery/verification.md) | 独立。Session 根据待完成工作分类，App 在原 lease 下收口 | 已配对工具后续轮中断仅补一次 `session_interrupted`。目录和预览接受合法前缀，新工具和 Stop 义务不被覆盖。`TestRestoreAsyncContinuationAfterTools` 覆盖残批、预览、目录及二次中断 |
| G03（12/12）[fix-uncertain-tool-turn-closure](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/design.md) · [任务](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-fix-uncertain-tool-turn-closure/verification.md) | 依赖 G02 的已配对组边界。Runtime 控制执行与提交，Session 保留恢复原因 | 健康 writer 可完成一次正确失败收尾。不可确认时不抢写，输出前后两种前缀及再次中断得到一致归因，宿主不发双终态。`TestExecTurnDurabilityAndFinalizersFailClosedAtEveryBoundary` 与双协议恢复用例核对输出前后归因 |
| G04（11/11）[restore-architecture-guards](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/proposal.md) · [设计](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/design.md) · [任务](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/tasks.md) · [验收](../../openspec/changes/archive/2026-12-17-restore-architecture-guards/verification.md) | 独立。架构测试、统一 codec、Catalog | 可定位的违规反例失败，合法边界通过。Catalog 流式解析保留原字节、严格条目检查、重建、取消与 I/O 错误区分。`TestContractBoundaries` 在迁移前仅命中 Catalog，迁移后通过，检测范围见[测试说明](../testing.md) |

**主规格同步结果**　G01 新增[回合内身份要求](../../openspec/specs/tool/invocation-loop/spec.md)。G02 和 G03 依次追加[续轮与配对输出恢复要求](../../openspec/specs/session/resume/spec.md)，G03 同时新增[不确定结果收尾要求](../../openspec/specs/runtime/chat-turn/spec.md)。G04 扩充[架构验证要求](../../openspec/specs/architecture/single-current-contract/spec.md)，保留原有场景。

## P2　状态所有权、资源与可扩展性

以下每项均为拟议 change。依赖表示开始实施前应成立的业务条件，允许提前讨论。各项列出的规格是拟核对范围，正式提案再决定哪些需要增量。

### G05　`refactor-session-replay-obligations`

**前置**　G01、G03，后者包含 G02。核对 `session/jsonl-store`、`session/resume`、`session/preview`。

- 在 `internal/session/replay.go` 先分开批次语法、活动回合迁移、投影收集与 EOF 计划生成。让一个明确状态描述当前回合的下一步，保留可并存的独立 Hook、压缩与启动义务。历史事实只用于检查历史。
- 逐组替换可导出的重复标志。先处理工具配对与续轮，再处理 Stop 和输入关联。完整回放和元数据回放继续消费相同的验证序列。跨层只共享纯业务不变量，Session 独立验证磁盘来源。
- **验收**　复用 `replay_test.go`、`session_start_test.go` 和 App 的实际前缀恢复用例。对同一批次边界比较合法性、计划种类、已提交原生顺序、usage 和下一请求。损坏前缀仍在 repair 前失败。所有者不增加写入或模型调用。

### G06　`isolate-runtime-turn-state`

**前置**　G01、G03。核对 `runtime/chat-turn`、`runtime/input-control`、`runtime/conversational-input`。

- 按生命周期列明 `Runtime`、`Config`、`agentLoopRunState` 各状态的创建、读写与清理责任。会话依赖、持久授权和资源留在会话层。把回合身份、当前配置快照、采样计量、预算、展示和失败出口收敛到本次操作。
- 从 `runTurn` 分离采样准备、接纳和收尾。`agent_loop.go` 按控制命令、活动操作、排队输入组织处理，保留单一事件消费循环和统一命令接纳顺序。不给每个分支新增一层接口或 goroutine。
- **验收**　用 `runtime_test.go`、`agent_loop_test.go` 和既有取消用例证明连续回合状态不串用，追加和中断仍绑定正确身份，每个样本唯一 finalize 或 discard，终态只发布一次，调用方取消不撤销已接纳输入。

### G07　`isolate-tool-group-commit`

**前置**　G05、G06、G10。核对 `tool/invocation-loop`、`tool/approval`、`runtime/chat-turn`。

- 让一个工具组持有冻结的调用顺序、执行准入、预算票据、结果、同步检查状态和待提交输出。复用现有独占执行策略与并行只读屏障，工作协程只返回固定位置的结果。
- 把可提交条件和失败原因集中到组完成边界。会话仍只有一个 writer，工具组不自行启动下一采样。保留原生配对与安全收口的决定顺序。
- **验收**　复用乱序完成、审批拒绝、started 前后取消、输出失败和 G01–G03 的关键路径，比较 journal 业务顺序、候选与执行次数、原生顺序及恢复行为。禁止产生第二个提交者。

### G08　`propagate-replay-cancellation`

**前置**　可独立推进。与 G05 协调 `replay.go` 的入口改动。核对 `session/catalog`、`session/preview` 和 `session/resume`。

- 从 `catalog/reconcile.go` 和 `app/session_preview.go` 传递调用者 Context，复用现有按批次取消的回放能力。清点无 Context 的包装入口，消除可取消业务路径中替换为 `Background` 的行为。
- 保留锁和 lease 的原有获取顺序。区分读取取消、损坏和已接纳的持久化动作，取消不能触发误判或部分目录发布。
- **验收**　在确定的批次边界取消，证明不再处理后续批次，预览不写 journal，旧 Catalog 快照保持，清理完成后另一持有者可取得租约。复用 `session_preview_test.go` 和 Catalog 现有发布、锁用例。

### G09　`bound-stream-opening-and-close`

**前置**　可独立推进。核对 `provider/http-stream-transport` 和 `provider/stream-lifecycle`。

- 在 `internal/provider/transport` 明确请求建立、等待响应头、压缩解码初始化、SSE 活动和关闭五个阶段。提案时结合现有 idle、调用方 deadline 与长推理场景确定建立超时预算，交接后停止建立计时，不给正常长流附加固定总期限。
- 明确停止请求、实际 body 关闭、活跃登记归零、空闲连接释放与最终完成信号。结合固定 Resty 版本验证实际连接池释放。关闭等待不得阻塞负责取消或注销的同一个执行者。
- **验收**　扩展 `transport/close_test.go`，以可控时钟、阻塞读取和明确释放信号覆盖无响应头、gzip 初始化停滞、活跃流与重复关闭。检查底层读取退出、空闲连接释放、无二次请求及长流正常工作。先确认缺口，不能把静态风险当作已证实的永久泄漏。

### G10　`validate-provider-operation-bindings`

**前置**　可独立推进。核对 `architecture/single-current-contract`、`provider/stream-lifecycle` 与工具声明能力。

- 对照 `runtime/provider_operations.go` 的十处绑定，按已声明能力和实际启用路径列出必须满足的编码、准备、预检、提交与恢复操作。保留真正可选的策略，避免把所有能力并成一个大接口。
- 在 App 形成可执行配置和 Runtime 接纳相应能力前验证完整性。无法形成配对输出的工具能力必须在执行前被阻止。保留协议无关的测试替身，不强迫其提供未启用能力。
- **验收**　两家正式装配保持同一请求与声明指纹，缺少必需策略的受控配置在首次相关副作用前明确失败，未启用能力不误拒。复用 Provider 策略分派检查，禁止在共享流程重新按厂商分支。

### G11　`separate-chat-resource-lifecycles`

**前置**　G09、G10。核对 `runtime/input-control`、`session/resume`、`session/branch`。

- 拆解 `app/app.go` 的 `openChatResourcesWithSnapshot`。把纯内存依赖绑定、根会话创建或恢复、资源启动、成功接管与失败回滚分开。`session_service.go` 继续负责租约、元数据和恢复证据，`picker_owner.go` 明确候选、源和交接接受点。
- 对每个真实资源说明取得、转交、取消、最终关闭及升级路径。复用既有清理责任，禁止在构造器打开资源或在超时后丢弃 owner。
- **验收**　复用 `file_shutdown_test.go`、`picker_handoff_test.go` 和 `session_service_test.go`，在启动失败、接管前取消及超时后最终清理处核对关闭次数、源会话可用性与 writer lease 释放顺序。

### G12　`limit-active-native-history-copies`

**前置**　可独立测量和设计。核对 `provider/native-history-persistence`、`provider/prompt-caching`、`context/planning` 与 `context/compaction`。

- 基准固定摘要和有效后缀，只扩大已归档前缀。分别测普通请求、准备工具输出和窗口规划的复制量、分配及耗时。定位 `native_history.go`、两家 `samplingHistory`、候选准备和 `context/planning.go` 的实际成本。
- 保留一次捕获的 checkpoint、revision 和活动条目，明确跨 checkpoint 的上一合法位置及配对证明。只在已验证的前缀上减少重复复制和扫描，恢复与完整历史查询继续严格验证全部原生事实。
- **验收**　固定活动窗口时普通规划复制条目数不随归档长度增加。复用两家 `compaction_test.go`、`restore_test.go` 和缓存对照，要求规范请求、opaque 内容、原生顺序、估算口径、usage 和 fingerprint 一致。不得直接丢掉前缀验证。

### G13　`move-ui-operation-contexts-to-host`

**前置**　可独立推进。核对 `runtime/chat-turn`、`runtime/input-control` 和 `tui/basic-chat`。

- 把 `tui.Model.submitContext` 的生命周期责任归还交互宿主。明确提交接纳、查询、定向取消和最终关闭各自的 Context，清除 `transcript_state.go` 等位置的静默兜底。UI 只保留必要的操作身份、撤销能力和结果代次。
- **验收**　复用 `composer_model_test.go` 和 `transcript_state_test.go`。验证缺失必需 Context 时无副作用，接纳前取消返回草稿，接纳后取消不撤回排队输入，切换会话前的迟到查询不污染新会话。

### G14　`separate-tui-interaction-models`

**前置**　G13。核对 `tui/basic-chat`、`tui/tool-transcript`、`tui/input-completion` 和 `tui/interactive-help`。

- 保留 Bubble Tea 根 Model 的焦点仲裁和顶层事件路由。先把 `transcript_browser.go` 的查询、分页、锚点及缓存交给同一会话内的子模型，再划分编辑与补全、审批与问卷、只读面板的转换职责。
- 减少 `projectRuntimeEvent` 对多个子状态的直接赋值。焦点抢占、草稿恢复、会话切换和定向停止仍由一个明确入口决策。Markdown 布局和语法数据只有在需要改变相关行为时才调整。
- **验收**　复用 `model_test.go`、`help_view_test.go`、`transcript_browser_test.go` 和原生冒烟。检查审批抢占、Esc 与 Ctrl+C、草稿、迟到结果、窄屏和终端恢复。独立面板内部改动无需触碰工具或 Session 实现。

## P3　收敛重复规则和低价值抽象

### G15　`separate-tool-result-validation`

**前置**　G05、G07。核对 `session/jsonl-store` 与 `tool/invocation-loop`。

- 把 `session/payload_codec.go` 的结果自身结构、内部语义和与真实 ready 调用的关联分开。在读取完整行时即可验证独立约束，取得真实调用和改参证据后再检查关联。移除 `payload-validation` 和虚构工具输入，核对 Task、Question 的专用分支。
- **验收**　合法工具结果及其持久化字节保持一致。非法 metadata、状态冲突、入参改写错配及残批中的非法完整行仍在原安全边界拒绝。不得将严格验证推迟到副作用之后。

### G16　`centralize-tool-result-limits`

**前置**　G07。核对 `tool/result-budget`、`tool/task-progress` 和 `tool/user-question`。

- 在 Tool 层统一静态结果上限，保留动态样本和回合预留、实际扣费、检查反馈与恢复各自的职责。对照 `tool/result_budget.go` 的初始额度与动态分配、`runtime/result_budget.go` 的空预算分支，先查明 Skill 分支可达性，再删除冗余或接入权威规则。
- **验收**　扩展 `result_budget_test.go` 的代表性边界。检查 Skill、Question、Task 与搜索结果的上限、冻结预览、截断、artifact、调用顺序与预算耗尽。恢复保持原有实际收费和已保存正文。

### G17　`reduce-stream-event-decoding`

**前置**　G04、G06、G14。核对 `runtime/chat-turn`、`provider/stream-lifecycle`、`headless/stream-control` 与 `tui/basic-chat`。

- 沿 `protocol/payload.go`、`provider/provider.go`、`runtime/runtime.go`、`protocol/control.go` 和 TUI 消费点统计同一文本增量的编解码与分配。以同一分包的短增量、长回复和取消作为对照。
- 只针对测得的热点评估不可变强类型载荷和一次边界解码，保留每层新增的身份、时序、归属和终态校验。禁止在仍可修改的原始字节旁缓存未经绑定的已验证标记。
- **验收**　相同输入下解码次数与分配下降，既有非法事件仍被拒绝，headless 外部 JSONL、TUI 展示、推理隐藏和取消顺序保持。若收益不足以抵消所有权复杂度，保留现状并记录测量结论。

### G18　`clarify-domain-policy-ownership`

**前置**　G04。核对 `runtime/plan-mode`、`extension/command-hooks` 与 `provider/prompt-caching`。

- 逐项核对 `domain/hooks.go` 及其关联文件的真实消费者。跨包所需的纯值、身份与封闭不变量保留在领域边界。仅由触发、执行或展示入口消费的规则回到对应所有者。
- 单独追踪 `domain/work_mode.go` 的 Plan 指令如何形成两家请求及稳定前缀，选择依赖方向正确且同时服务两个协议的现有策略位置。没有清晰收益的代码留在原处。
- **验收**　导入图无环且下层不依赖上层，命令 Hook 严格解码和实际调用范围不变。Plan 指令逐字节相同，两家请求、工具声明、缓存 fingerprint 与恢复对照不变。禁止再建无业务边界的共享包。

### G19　`remove-unused-tool-apis`

**前置**　G10 明确能力与策略的实际绑定。核对 `tool/invocation-loop` 与 `runtime/plan-mode`。

- 在全部平台文件、接口实现、装配点、文档和测试中复核 `ReadOnlyPolicy`、`ParseCapabilityID`、`CapabilityMismatchError`。删除没有生产职责的入口，修正过期权限说明。`task_test.go` 中真实要保护的权限断言转向当前实际策略或声明快照。
- **验收**　无遗留引用，Plan 可用能力、默认权限、任务工具授权和拒绝路径不变。不得以删除断言、恢复旧策略或增加未使用的替代接口通过质量门。

## Review 覆盖索引

| 原始发现 | 负责 change | 关键证据 |
|---|---|---|
| 同轮 ID 复用、工具后异步续轮、poisoned 收尾分叉 | G01、G02、G03 | 双协议受控复现、确定性故障注入、再次恢复 |
| 质量门退化、统一 JSON 入口、占位和版本规则 | G04 | 规则正负例、真实 Catalog、统一验证执行集合 |
| 上帝对象、大文件和修改集中 | G05–G07、G11、G14、G18 | 按回合、工具组、资源和交互状态分配写入权及清理责任 |
| Context 长期保存、预览及 Catalog 取消丢失 | G08、G13 | 取消屏障、lease 释放、宿主接纳语义 |
| SSE 建立及关闭边界、可选策略晚失败 | G09、G10 | 真实读取、连接释放、缺失能力在副作用前拒绝 |
| 归档历史复制、进程内事件反复解码 | G12、G17 | 受控规模与分包的前后测量、原生及外部协议对照 |
| 虚构调用、额度规则重复、领域策略归属、未使用 API | G15、G16、G18、G19 | 残批严格校验、预算口径、缓存字节和生产调用方 |
| 测试数量与真实风险错位 | 每个 change | 首选扩展已有业务用例，说明独立风险、净成本、耗时和未覆盖环境 |

## 每项交付的共同约束

1. **提案与评审。** 提案依托当前主规格和源码。候选项进入正式设计前重新检查 active changes、前置结果及测试余量。涉及同一 requirement 时先同步前项再核对后项。发现行为变化、协议扩大或假设不成立时先修订 artifacts。未经后续明确请求，不启动 apply。
2. **实施与回退。** 每个 change 可独立审核、验证、回退。修复先证明原故障，结构调整先固定原有行为。禁止双写、兼容 reader、版本门禁、恢复时重写日志和长期双路径。依赖变更若已交付，按逆依赖顺序评估撤回。
3. **验证。** 保留 `make verify`、原生 macOS `make smoke`、现行架构与严格 OpenSpec 校验，执行已有分支和提交钩子。维持 `2P >= 3T`，优先复用现有 Go 用例。当前脚本行数预算无余量，确需增长时按仓库约束先说明风险、净成本和时长。故障注入使用明确屏障，不靠 sleep。涉及 Provider、历史或缓存时补充必要 golden 和恢复等价性证据。
4. **关闭。** 记录实际覆盖、未验证平台及剩余风险。核对主规格、总体架构、Roadmap、踩坑记录、测试路径与实际记录名。完成验收后同步规格再归档，并更新本页状态和链接。日志、原始会话、性能剖析及临时输出不进入归档。
